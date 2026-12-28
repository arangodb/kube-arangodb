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

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbAuthorizationV1 "github.com/arangodb/kube-arangodb/integrations/authorization/v1/definition"
	pbImplAuthorizationV1Shared "github.com/arangodb/kube-arangodb/integrations/authorization/v1/shared"
	sidecarSvcAuthzTypes "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/types"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

type Identity struct {
	User   *string
	Groups []string
}

func (i *Identity) GetUser() string {
	if i == nil || i.User == nil {
		return ""
	}
	return *i.User
}

// IsAnonymous reports whether the identity is the anonymous one a permissive listener admits for a caller
// that presented no credentials (see Anonymous).
func (i *Identity) IsAnonymous() bool {
	return i != nil && i.User != nil && *i.User == AnonymousUser
}

func (i *Identity) GetGroups() []string {
	if i == nil {
		return nil
	}
	return i.Groups
}

func (i *Identity) EvaluatePermission(ctx context.Context, c pbImplAuthorizationV1Shared.Evaluator, action, resource string) error {
	if i == nil {
		fipsLogger.AccessControl().Str("action", action).Str("resource", resource).Warn("Permission check denied, no identity")

		return status.Error(codes.Unauthenticated, "Unauthenticated")
	}

	req := &pbAuthorizationV1.AuthorizationV1PermissionRequest{
		User:     i.User,
		Roles:    i.Groups,
		Action:   action,
		Resource: resource,
	}

	resp, err := c.Evaluate(ctx, req)

	pbImplAuthorizationV1Shared.LogDecision("Permission check", req, resp, err)

	l := logger.Str("user", i.GetUser()).Str("action", action).Str("resource", resource)
	switch {
	case err != nil:
		l.Err(err).Warn("Permission check failed")
	case resp.GetEffect() == sidecarSvcAuthzTypes.Effect_Allow:
		l.Debug("Permission granted")
	default:
		l.Str("reason", resp.GetMessage()).Info("Permission denied")
	}

	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}

	if resp.GetEffect() == sidecarSvcAuthzTypes.Effect_Allow {
		return nil
	}

	return status.Error(codes.PermissionDenied, resp.GetMessage())
}

func GetIdentity(ctx context.Context) *Identity {
	v := ctx.Value(identityContextKey)
	if v == nil {
		return nil
	}

	z, ok := v.(*Identity)
	if !ok {
		return nil
	}

	return z
}

// WithIdentity returns a context carrying the given authenticated identity, as the auth interceptor does.
func WithIdentity(ctx context.Context, identity *Identity) context.Context {
	return context.WithValue(ctx, identityContextKey, identity)
}
