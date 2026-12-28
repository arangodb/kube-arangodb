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
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/arangodb/kube-arangodb/pkg/logging"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

// call logs the authentication and the result of a single gRPC call
type call struct {
	method string
	peer   string
	start  time.Time

	// quiet calls are logged only if they fail
	quiet bool

	identity *Identity
}

// The probes of the operator, which the kubelet calls constantly. Hard-coded like the health check, to keep the
// package free of a dependency on a concrete service.
const (
	operatorLivenessFullMethod  = "/server.Operator/OperatorLiveness"
	operatorReadinessFullMethod = "/server.Operator/OperatorReadiness"
)

// isProbe returns true for the calls which repeat constantly without doing anything: only their failures are logged
func isProbe(fullMethod string) bool {
	return fullMethod == operatorLivenessFullMethod || fullMethod == operatorReadinessFullMethod
}

func newCall(ctx context.Context, method string) *call {
	c := &call{method: method, start: time.Now(), quiet: isProbe(method)}

	if p, ok := peer.FromContext(ctx); ok && p.Addr != nil {
		c.peer = p.Addr.String()
	}

	return c
}

func (c *call) fields(l logging.Logger) logging.Logger {
	l = l.Str("method", c.method).Str("peer", c.peer)

	if c.identity == nil {
		return l
	}

	// An identity without a user has the superuser permissions
	return l.Str("user", c.identity.GetUser()).Bool("superuser", c.identity.User == nil)
}

// authenticate runs the authenticator and returns the gRPC error if the call is rejected
func (c *call) authenticate(ctx context.Context, auth Authenticator) (*Identity, error) {
	identity, err := auth.ValidateGRPC(ctx)
	if err != nil {
		err = status.Error(codes.Unauthenticated, errors.ExtractGRPCCause(err).Error())

		c.fields(fipsLogger.Authentication()).Err(err).Warn("Authentication failed")
		c.finish(err)

		return nil, err
	}

	c.identity = identity

	switch {
	case identity == notAuthenticated:
		// The listener does not authenticate the callers
	case identity == nil && hasCredentials(ctx):
		c.fields(fipsLogger.Authentication()).Warn("Authentication failed, the credentials are not accepted")
		c.fields(logger).Warn("Credentials are not accepted, the call continues without an identity")
	case c.quiet:
		// Nothing to tell about a probe which is let in
	case identity == nil || identity.IsAnonymous():
		c.fields(fipsLogger.Authentication()).Info("Call without credentials")
	default:
		c.fields(fipsLogger.Authentication()).Info("Authentication succeeded")
	}

	return identity, nil
}

// finish logs the result of the call
func (c *call) finish(err error) {
	code := status.Code(err)

	result := func(l logging.Logger) logging.Logger {
		return c.fields(l).Str("code", code.String()).SinceStart("duration", c.start).Err(err)
	}

	switch code {
	case codes.OK:
		if c.quiet {
			return
		}

		result(fipsLogger.APICalls()).Info("API call succeeded")
		result(logger).Debug("Call succeeded")
	case codes.Unauthenticated, codes.PermissionDenied:
		result(fipsLogger.APICalls()).Warn("API call failed")
		result(fipsLogger.Violations()).Warn("API call rejected")
		result(logger).Warn("Call rejected")
	default:
		result(fipsLogger.APICalls()).Warn("API call failed")
		result(logger).Debug("Call failed")
	}
}

func hasCredentials(ctx context.Context) bool {
	md, ok := metadata.FromIncomingContext(ctx)

	return ok && len(md.Get("authorization")) > 0
}
