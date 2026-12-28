//
// DISCLAIMER
//
// Copyright 2026 ArangoDB GmbH, Cologne, Germany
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
	goStrings "strings"
	"time"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	sproxy "github.com/siderolabs/grpc-proxy/proxy"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	pbHealth "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/arangodb/kube-arangodb/pkg/util/cache"
)

type GatewayProxyRegisterer func(ctx context.Context, mux *runtime.ServeMux, conn *grpc.ClientConn) error

func ProxyGateway(name string, in GatewayProxyRegisterer) HandlerGateway {
	return proxyHandler{in: in, name: name}
}

type proxyHandler struct {
	name string
	in   GatewayProxyRegisterer
}

func (p proxyHandler) Name() string {
	return p.name
}

func (p proxyHandler) Health(ctx context.Context) HealthState {
	return Healthy
}

func (p proxyHandler) Register(registrar *grpc.Server) {

}

func (p proxyHandler) Gateway(ctx context.Context, mux *runtime.ServeMux, conn *grpc.ClientConn) error {
	return p.in(ctx, mux, conn)
}

func ProxyClientOpts() []grpc.DialOption {
	return []grpc.DialOption{
		grpc.WithDefaultCallOptions(grpc.ForceCodecV2(sproxy.Codec())),
	}
}

// proxyCall keeps the upstream connection which a forwarded call uses
type proxyCall struct {
	conn *grpc.ClientConn
}

type proxyCallKey struct{}

// proxyStream passes the proxyCall to the director with the context of the stream
type proxyStream struct {
	grpc.ServerStream

	ctx context.Context
}

func (p proxyStream) Context() context.Context {
	return p.ctx
}

// proxyFailed reports the failed call to a connection which can be replaced (ugrpc.Connection)
func proxyFailed(obj cache.Object[*grpc.ClientConn], conn *grpc.ClientConn, err error) bool {
	if conn == nil {
		return false
	}

	if c, ok := obj.(interface {
		Failed(conn *grpc.ClientConn, err error) bool
	}); ok {
		return c.Failed(conn, err)
	}

	return false
}

// proxyReset replaces a connection which can be replaced (ugrpc.Connection)
func proxyReset(obj cache.Object[*grpc.ClientConn], conn *grpc.ClientConn) {
	if c, ok := obj.(interface {
		Reset(conn *grpc.ClientConn)
	}); ok {
		c.Reset(conn)
	}
}

func ProxyServer(obj cache.Object[*grpc.ClientConn]) ([]grpc.ServerOption, Handler) {
	handler := sproxy.TransparentHandler(Proxy(obj))

	return []grpc.ServerOption{
		grpc.UnknownServiceHandler(func(srv any, stream grpc.ServerStream) error {
			method, _ := grpc.MethodFromServerStream(stream)
			start := time.Now()

			call := &proxyCall{}

			err := handler(srv, proxyStream{ServerStream: stream, ctx: context.WithValue(stream.Context(), proxyCallKey{}, call)})

			code := status.Code(err)
			l := logger.Str("method", method).Str("code", code.String()).Dur("duration", time.Since(start))

			// The connection stays on the Pod it reached first, also if this Pod is not ready anymore. If the
			// upstream did not answer, connect again, so the next call goes through the Service to a ready Pod.
			if err != nil && proxyFailed(obj, call.conn, err) {
				l.Err(err).Warn("Proxy upstream did not answer, the connection is replaced")
			}

			switch {
			case err == nil:
				// Every forwarded call (sidecar -> central) is traced at debug: method, code and duration.
				// Enable with --log.level=debug (or --log.level=grpc-service=debug).
				l.Debug("Proxy response")
			case code == codes.Unavailable || code == codes.Internal:
				l.Err(err).Warn("Proxy response error")
			default:
				// Other non-OK codes (Unauthenticated, PermissionDenied, NotFound, ...) are expected
				// application errors, so they are traced at debug rather than warned.
				l.Err(err).Debug("Proxy response error")
			}
			return err
		}),

		grpc.ForceServerCodecV2(sproxy.Codec()),
	}, &proxyHealthHandler{conn: obj}
}

type proxyHealthHandler struct {
	conn cache.Object[*grpc.ClientConn]
}

func (p *proxyHealthHandler) Name() string {
	return "proxy-upstream"
}

func (p *proxyHealthHandler) Health(ctx context.Context) HealthState {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	conn, err := p.conn.Get(ctx)
	if err != nil {
		logger.Err(err).Warn("Proxy upstream health check failed: connection error")
		return Unhealthy
	}

	// A failed health check always replaces the connection: it stays on the Pod it reached first, and only a new
	// connection goes through the Service to a Pod which is ready.
	resp, err := pbHealth.NewHealthClient(conn).Check(ctx, &pbHealth.HealthCheckRequest{})
	if err != nil {
		proxyReset(p.conn, conn)
		logger.Err(err).Warn("Proxy upstream health check failed")
		return Unhealthy
	}

	switch resp.GetStatus() {
	case pbHealth.HealthCheckResponse_SERVING:
		return Healthy
	case pbHealth.HealthCheckResponse_NOT_SERVING:
		proxyReset(p.conn, conn)
		logger.Warn("Proxy upstream health check: not serving")
		return Unhealthy
	default:
		proxyReset(p.conn, conn)
		logger.Str("status", resp.GetStatus().String()).Warn("Proxy upstream health check: unknown status")
		return Degraded
	}
}

func (p *proxyHealthHandler) Register(_ *grpc.Server) {}

func Proxy(obj cache.Object[*grpc.ClientConn]) sproxy.StreamDirector {
	return func(ctx context.Context, fullMethodName string) (sproxy.Mode, []sproxy.Backend, error) {
		if goStrings.HasPrefix(fullMethodName, "/grpc.health.v1.Health/") {
			logger.Str("method", fullMethodName).Debug("Proxy Request skipped - handled locally")
			return sproxy.One2One, nil, status.Errorf(codes.Unimplemented, "handled locally")
		}

		// Set by ProxyServer, to learn which connection the call used
		call, _ := ctx.Value(proxyCallKey{}).(*proxyCall)

		inMD, _ := metadata.FromIncomingContext(ctx)
		outCtx := metadata.NewOutgoingContext(ctx, inMD)

		logger.Str("method", fullMethodName).Debug("Proxy Request")

		return sproxy.One2One, []sproxy.Backend{
			&sproxy.SingleBackend{
				GetConn: func(ctx context.Context) (context.Context, *grpc.ClientConn, error) {
					conn, err := obj.Get(ctx)
					if err != nil {
						logger.Str("method", fullMethodName).Err(err).Warn("Proxy upstream connection failed")
						return outCtx, nil, status.Errorf(codes.Unavailable, "Upstream Service not available")
					}
					if call != nil {
						call.conn = conn
					}

					logger.Str("method", fullMethodName).Str("target", conn.Target()).Debug("Proxy upstream connected")
					return outCtx, conn, nil
				},
			},
		}, nil
	}
}
