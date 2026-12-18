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

package v1

import (
	"context"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbAuthenticationV1 "github.com/arangodb/kube-arangodb/integrations/authentication/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
)

// authenticatorCacheTTL bounds how long a successful validation is reused, so a token is not re-validated
// on every call while a revoked signing key or an expired token stops being accepted quickly.
const authenticatorCacheTTL = 15 * time.Second

// NewAuthenticator returns a listener authenticator that validates the caller's token through the
// AuthenticationV1 service (Validate) instead of a local signing secret. It is meant for sidecars that
// do not hold the cluster JWT secret - e.g. a Pod served by the central integration service - where
// Validate is answered by the central service. Validate is a public method, so no credentials are needed
// to call it.
//
// The result follows the JWT authenticator: no (or an unusable) authorization header yields no identity,
// an invalid token or an unreachable authentication service is an error (the call is rejected), and a
// valid token yields its user and groups. A valid token without a user is a server (superuser) token.
func NewAuthenticator(client cache.Object[pbAuthenticationV1.AuthenticationV1Client]) authenticator.Authenticator {
	a := &remoteAuthenticator{
		client: client,
	}

	a.cache = cache.NewCacheWithTTL[string, authenticator.Identity](a.validate, authenticatorCacheTTL)

	return a
}

type remoteAuthenticator struct {
	client cache.Object[pbAuthenticationV1.AuthenticationV1Client]

	cache cache.Cache[string, authenticator.Identity]
}

func (r *remoteAuthenticator) ValidateGRPC(ctx context.Context) (*authenticator.Identity, error) {
	token, ok := authenticator.AuthorizationToken(ctx)
	if !ok {
		return nil, nil
	}

	identity, err := r.cache.Get(ctx, token)
	if err != nil {
		return nil, err
	}

	return &authenticator.Identity{
		User:   identity.User,
		Groups: append([]string(nil), identity.Groups...),
	}, nil
}

func (r *remoteAuthenticator) validate(ctx context.Context, token string) (authenticator.Identity, time.Time, error) {
	client, err := r.client.Get(ctx)
	if err != nil {
		return authenticator.Identity{}, util.Default[time.Time](), status.Error(codes.Unauthenticated, "Authentication service is not available")
	}

	resp, err := client.Validate(ctx, &pbAuthenticationV1.ValidateRequest{
		Token: token,
	})
	if err != nil {
		return authenticator.Identity{}, util.Default[time.Time](), status.Error(codes.Unauthenticated, "Unable to validate the token")
	}

	if !resp.GetIsValid() || resp.GetDetails() == nil {
		return authenticator.Identity{}, util.Default[time.Time](), status.Error(codes.Unauthenticated, "Invalid token")
	}

	expires := time.Now().Add(authenticatorCacheTTL)
	if l := resp.GetDetails().GetLifetime(); l != nil {
		if v := time.Now().Add(l.AsDuration()); v.Before(expires) {
			expires = v
		}
	}

	return authenticator.Identity{
		User:   resp.GetDetails().User,
		Groups: resp.GetDetails().GetGroups(),
	}, expires, nil
}
