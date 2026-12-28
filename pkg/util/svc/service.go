//
// DISCLAIMER
//
// Copyright 2024-2026 ArangoDB GmbH, Cologne, Germany
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//
// Copyright holder is ArangoDB GmbH, Cologne, Germany
//

package svc

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	goHttp "net/http"
	"sync"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsTransport "github.com/arangodb/kube-arangodb/pkg/util/fips/transport"
	ugrpc "github.com/arangodb/kube-arangodb/pkg/util/grpc"
	"github.com/arangodb/kube-arangodb/pkg/util/shutdown"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
)

type Service interface {
	Start(ctx context.Context) ServiceStarter

	StartWithHealth(ctx context.Context, health Health) ServiceStarter

	GetHandler(name string) (Handler, bool)

	Dial(opts ...grpc.DialOption) (*grpc.ClientConn, error)
}

type service struct {
	lock sync.Mutex

	grpc serviceGRPC
	http *serviceHTTP

	cfg Configuration

	handlers []Handler

	starter ServiceStarter

	tls bool
}

type serviceGRPC struct {
	network *grpc.Server
	unix    *grpc.Server
}

type serviceHTTP struct {
	network  *goHttp.Server
	external *goHttp.Server
	unix     *goHttp.Server
}

func (p *service) Dial(opts ...grpc.DialOption) (*grpc.ClientConn, error) {
	p.lock.Lock()
	defer p.lock.Unlock()
	if p.starter == nil {
		return nil, errors.Errorf("server not initialized")
	}

	// Internal service-to-service clients authenticate as the server (superuser), so they pass an
	// auth-enforcing unix listener. The HTTP gateway uses the internal dial (below) and is not given this
	// token, so a forwarded caller token is preserved.
	if p.cfg.ServerToken != "" {
		opts = append(ugrpc.TokenAuthInterceptors(p.cfg.ServerToken), opts...)
	}

	return p.dial(p.starter.Address(), p.starter.Unix(), opts...)
}

func (p *service) dial(address string, unix string, opts ...grpc.DialOption) (*grpc.ClientConn, error) {
	if p.tls {
		opts = append(opts, grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
			InsecureSkipVerify: true,
		})))
	} else {
		opts = append(opts, grpc.WithTransportCredentials(insecure.NewCredentials()))
	}

	if unix != "" {
		logger.Str("addr", fmt.Sprintf("unix://%s", unix)).Info("Connecting via UNIX Socket")
		opts = append(opts, grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) {
			// ignore addr; dial the unix socket directly
			return (&net.Dialer{}).DialContext(ctx, "unix", unix)
		}))
	} else {
		logger.Str("addr", fmt.Sprintf("http://%s", address)).Info("Connecting via Socket")
	}

	return grpc.NewClient(address, opts...)
}

func (p *service) StartWithHealth(ctx context.Context, health Health) ServiceStarter {
	return p.start(ctx, health)
}

func (p *service) start(ctx context.Context, health Health) ServiceStarter {
	p.lock.Lock()
	defer p.lock.Unlock()

	if p.starter != nil {
		return serviceError{errors.Errorf("SErvice already started")}
	}

	p.starter = newServiceStarter(ctx, p, health)
	return p.starter
}

func (p *service) Start(ctx context.Context) ServiceStarter {
	return p.start(ctx, emptyHealth{})
}

func NewService(cfg Configuration, handlers ...Handler) (Service, error) {
	return newService(cfg, handlers...)
}

func newService(cfg Configuration, handlers ...Handler) (*service, error) {
	var q service

	var opts []grpc.ServerOption

	for _, handler := range handlers {
		if o, ok := handler.(HandlerInitService); ok {
			if err := o.InitService(&q); err != nil {
				return nil, errors.Wrapf(err, "Unable to init handler: %s", handler.Name())
			}
		}
	}

	tls, err := cfg.GetTLSOptions(shutdown.Context())
	if err != nil {
		return nil, err
	}

	if tls != nil {
		opts = append(opts, grpc.Creds(fipsTransport.ServerTLS(tls, logger)))
		q.tls = true
	}

	nopts, err := cfg.RenderOptions()
	if err != nil {
		return nil, err
	}

	opts = append(opts, nopts...)

	q.cfg = cfg

	// The network server enforces the configured authenticator.
	q.grpc.network = grpc.NewServer(append(append([]grpc.ServerOption{}, opts...), authenticator.NewInterceptorOptions(cfg.Authenticator)...)...)
	if unix := cfg.Unix; unix != "" {
		// By default the unix socket is a trusted, local-only (filesystem-gated) transport for in-process
		// service-to-service calls and must not enforce the network authenticator, otherwise strict
		// (rbac-enforced) mode would reject these internal calls (e.g. authorization.v1 ->
		// authentication.v1 Validate, or Envoy's ADS subscription) with Unauthorized.
		//
		// When AuthenticateUnix is set, the unix listener instead enforces the configured authenticator:
		// internal clients then authenticate with cfg.ServerToken (set up by Dial), and any HTTP request
		// forwarded onto the socket must carry a valid caller token. This closes the gap where a
		// network-exposed HTTP gateway forwarding onto the trusted socket let every caller act as superuser.
		unixAuth := authenticator.NewAlwaysAuthenticator()
		if cfg.AuthenticateUnix {
			unixAuth = cfg.Authenticator
		}
		q.grpc.unix = grpc.NewServer(append(append([]grpc.ServerOption{}, opts...), authenticator.NewInterceptorOptions(unixAuth)...)...)
	}

	q.handlers = handlers

	for _, handler := range q.handlers {
		handler.Register(q.grpc.network)
		if q.grpc.unix != nil {
			handler.Register(q.grpc.unix)
		}
	}

	if gateway := cfg.Gateway; gateway != nil {
		var http serviceHTTP

		// The HTTP gateway may be served without TLS (gateway.Insecure), but only when it is bound to a
		// loopback address - reachable solely from within the Pod. A gateway that opts into plain HTTP
		// while bound to a routable address (e.g. 0.0.0.0) is still served with TLS, so an endpoint exposed
		// on the network is never served plain. The gRPC endpoint always honours the service TLS options.
		httpTLS := tls
		if gateway.Insecure && isLoopbackListenAddress(gateway.Address) {
			httpTLS = nil
		}

		http.network = &goHttp.Server{
			ErrorLog:  fipsTransport.ServerErrorLog(logger),
			TLSConfig: httpTLS,
		}

		// The external listener is network-exposed, so it always follows the service TLS options (TLS on a
		// secure deployment, plain otherwise) regardless of gateway.Insecure - it is never served plain
		// while the service has TLS.
		if gateway.ExternalAddress != "" {
			http.external = &goHttp.Server{
				ErrorLog:  fipsTransport.ServerErrorLog(logger),
				TLSConfig: tls,
			}
		}

		if gateway.Unix != "" {
			http.unix = &goHttp.Server{ErrorLog: fipsTransport.ServerErrorLog(logger)}
		}

		q.http = &http
	}

	return &q, nil
}

// isLoopbackListenAddress reports whether addr (a "host:port" listen address) binds only to the loopback
// interface - i.e. the host is "localhost" or a loopback IP (127.0.0.0/8, ::1). An empty host, "0.0.0.0"
// or "::" binds to all interfaces and is therefore not loopback.
func isLoopbackListenAddress(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}

	switch host {
	case "":
		return false
	case "localhost":
		return true
	}

	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}

	return false
}

func (p *service) GetHandler(name string) (Handler, bool) {
	p.lock.Lock()
	defer p.lock.Unlock()

	for _, v := range p.handlers {
		if v.Name() == name {
			return v, true
		}
	}

	return nil, false
}
