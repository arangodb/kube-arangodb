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

package authenticator

import (
	"context"
	goStrings "strings"

	"google.golang.org/grpc"
)

// authenticationValidateFullMethod is the gRPC full-method name of the authentication token-check
// (AuthenticationV1.Validate). It is hard-coded here - rather than imported from the authentication
// definition - to keep this generic authenticator package free of a dependency on a concrete service,
// matching how isHealthCheck hard-codes the health full-method prefix.
const authenticationValidateFullMethod = "/authentication.AuthenticationV1/Validate"

// isHealthCheck returns true for gRPC health check methods which must be
// accessible without authentication (used by proxies, load balancers, and
// Kubernetes probes).
func isHealthCheck(fullMethod string) bool {
	return goStrings.HasPrefix(fullMethod, "/grpc.health.v1.Health/")
}

// isPublicMethod returns true for methods that must be reachable without authentication: gRPC health
// checks, and the authentication token-check (AuthenticationV1.Validate). Validate only verifies a token
// against the public signing-key pool and returns its validity - it is the call a client makes before it
// is authenticated, so requiring credentials would be circular. Privileged operations (e.g. CreateToken)
// are not listed here and stay gated.
func isPublicMethod(fullMethod string) bool {
	return isHealthCheck(fullMethod) || fullMethod == authenticationValidateFullMethod
}

type identityContext string

const identityContextKey identityContext = "identity_context_key"

func serverStreamWithAuth(ss grpc.ServerStream, auth *Identity) grpc.ServerStream {
	if auth == nil {
		return ss
	}

	return &serverStream{
		ServerStream: ss,
		ctx:          context.WithValue(ss.Context(), identityContextKey, auth),
	}
}

type serverStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *serverStream) Context() context.Context {
	return s.ctx
}

func NewInterceptorOptions(auth Authenticator) []grpc.ServerOption {
	if auth == nil {
		auth = NewAlwaysAuthenticator()
	}

	return []grpc.ServerOption{
		grpc.StreamInterceptor(func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
			if isHealthCheck(info.FullMethod) {
				return handler(srv, ss)
			}

			c := newCall(ss.Context(), info.FullMethod)

			if !isPublicMethod(info.FullMethod) {
				identity, err := c.authenticate(ss.Context(), auth)
				if err != nil {
					return err
				}

				ss = serverStreamWithAuth(ss, identity)
			}

			err := handler(srv, ss)
			c.finish(err)

			return err
		}),
		grpc.UnaryInterceptor(func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
			if isHealthCheck(info.FullMethod) {
				return handler(ctx, req)
			}

			c := newCall(ctx, info.FullMethod)

			if !isPublicMethod(info.FullMethod) {
				identity, err := c.authenticate(ctx, auth)
				if err != nil {
					return nil, err
				}

				if identity != nil {
					ctx = context.WithValue(ctx, identityContextKey, identity)
				}
			}

			resp, err = handler(ctx, req)
			c.finish(err)

			return resp, err
		}),
	}
}
