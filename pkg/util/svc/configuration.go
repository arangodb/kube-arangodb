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
	goHttp "net/http"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"

	ktls "github.com/arangodb/kube-arangodb/pkg/util/k8sutil/tls"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
)

// RequestWrap if returns true execution is stopped
type RequestWrap func(w goHttp.ResponseWriter, r *goHttp.Request) bool

func (r RequestWrap) Wrap(handler goHttp.Handler) goHttp.Handler {
	if r == nil {
		return handler
	}

	return goHttp.HandlerFunc(func(w goHttp.ResponseWriter, req *goHttp.Request) {
		if r(w, req) {
			return
		}

		handler.ServeHTTP(w, req)
	})
}

type RequestWraps []RequestWrap

func (r RequestWraps) Wrap(handler goHttp.Handler) goHttp.Handler {
	for id := len(r) - 1; id >= 0; id-- {
		handler = r[id].Wrap(handler)
	}
	return handler
}

type Configuration struct {
	Address string

	Unix string

	Authenticator authenticator.Authenticator

	// ServerToken, when set, is attached to internal service-to-service client connections opened via Dial
	// (the exported method used by the in-process ServiceClients), so those calls authenticate as the
	// server (superuser) even when the unix listener enforces authentication. It is NOT attached to the
	// HTTP gateway's forwarding connection (which uses the internal dial), so a forwarded caller token is
	// preserved.
	ServerToken string

	// AuthenticateUnix makes the unix socket listener enforce the configured Authenticator instead of
	// trusting every caller as superuser (NewAlwaysAuthenticator). Internal clients must then present
	// ServerToken. Left false, the unix socket keeps its trusted-local behaviour (e.g. Envoy's ADS
	// subscription, which carries no token).
	AuthenticateUnix bool

	TLSOptions ktls.TLSConfigFetcher

	Options []grpc.ServerOption

	Wrap RequestWraps

	Gateway *ConfigurationGateway
}

type ConfigurationGateway struct {
	Address string
	Unix    string

	// ExternalAddress, when set, serves the same gateway mux on a second, routable listener (e.g.
	// 0.0.0.0). It is always served with the service TLS options when present (TLS on a secure
	// deployment, plain otherwise) - matching the ArangoDB server's own TLS mode - so a network-exposed
	// endpoint is never served plain while the service has TLS. Address stays the in-Pod (loopback)
	// listener; ExternalAddress is what an out-of-Pod client (the platform gateway) connects to.
	ExternalAddress string

	// Insecure requests that the HTTP gateway be served without TLS. It is honoured only when Address is a
	// loopback address (127.0.0.1/localhost/::1); a gateway bound to a routable address (e.g. 0.0.0.0) is
	// always served with TLS when the service has TLS options. The gRPC endpoint keeps its TLS regardless.
	// It applies to Address only; ExternalAddress always follows the service TLS options.
	Insecure bool

	MuxExtensions []runtime.ServeMuxOption
}

// newServeMux creates the mux of a gateway listener, which ignores the X-HTTP-Method-Override header.
func (c *ConfigurationGateway) newServeMux() *runtime.ServeMux {
	return runtime.NewServeMux(append([]runtime.ServeMuxOption{runtime.WithDisableHTTPMethodOverride()}, c.MuxExtensions...)...)
}

func (c *Configuration) GetTLSOptions(ctx context.Context) (*tls.Config, error) {
	if z := c.TLSOptions; z != nil {
		if tls, err := z.Eval(ctx); err != nil {
			return nil, err
		} else if tls != nil {
			return tls, nil
		}
	}
	return nil, nil
}

func (c *Configuration) RenderOptions() ([]grpc.ServerOption, error) {
	if c == nil {
		return nil, nil
	}

	ret := make([]grpc.ServerOption, len(c.Options))
	copy(ret, c.Options)

	return ret, nil
}
