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
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	pbAuthenticationV1 "github.com/arangodb/kube-arangodb/integrations/authentication/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
	"github.com/arangodb/kube-arangodb/pkg/util/tests"
	utilToken "github.com/arangodb/kube-arangodb/pkg/util/token"
)

// Test_Authenticator covers the listener authenticator that validates caller tokens through the
// AuthenticationV1 service (used by sidecars that do not hold the cluster JWT secret).
func Test_Authenticator(t *testing.T) {
	ctx, c := context.WithCancel(context.Background())
	defer c()

	client, directory := Client(t, ctx)

	directory.Activate(t, tests.GenerateJWTToken())

	auth := NewAuthenticator(cache.NewObject(func(ctx context.Context) (pbAuthenticationV1.AuthenticationV1Client, time.Duration, error) {
		return client, time.Hour, nil
	}))

	validate := func(headers ...string) (*authenticator.Identity, error) {
		md := metadata.MD{}
		md.Append("authorization", headers...)

		return auth.ValidateGRPC(metadata.NewIncomingContext(ctx, md))
	}

	userToken := directory.Sign(t, utilToken.WithDefaultClaims(), utilToken.WithUsername("alice"), utilToken.WithGroups("team"))
	serverToken := directory.Sign(t, utilToken.WithDefaultClaims(), utilToken.WithServerID("kube-arangodb"))
	restrictedToken := directory.Sign(t, utilToken.WithDefaultClaims(), utilToken.WithServerID("exporter"), utilToken.WithAllowedPaths("/_admin/statistics"))

	t.Run("no authorization header yields no identity", func(t *testing.T) {
		id, err := auth.ValidateGRPC(ctx)
		require.NoError(t, err)
		require.Nil(t, id)
	})

	t.Run("a named user token yields the user and its groups", func(t *testing.T) {
		id, err := validate("bearer " + userToken)
		require.NoError(t, err)
		require.NotNil(t, id)
		require.NotNil(t, id.User)
		require.Equal(t, "alice", *id.User)
		require.Equal(t, []string{"team"}, id.Groups)
	})

	t.Run("the token scheme is accepted", func(t *testing.T) {
		id, err := validate("token " + userToken)
		require.NoError(t, err)
		require.NotNil(t, id)
		require.Equal(t, "alice", id.GetUser())
	})

	t.Run("a server token is a superuser (no username)", func(t *testing.T) {
		id, err := validate("bearer " + serverToken)
		require.NoError(t, err)
		require.NotNil(t, id)
		require.Nil(t, id.User)
	})

	t.Run("an invalid token is rejected", func(t *testing.T) {
		id, err := validate("bearer not-a-token")
		require.Error(t, err)
		require.Equal(t, codes.Unauthenticated, status.Code(err))
		require.Nil(t, id)
	})

	t.Run("a path-restricted token is rejected instead of becoming a superuser", func(t *testing.T) {
		id, err := validate("bearer " + restrictedToken)
		require.Error(t, err)
		require.Equal(t, codes.Unauthenticated, status.Code(err))
		require.Nil(t, id)
	})

	t.Run("more than one authorization value yields no identity", func(t *testing.T) {
		id, err := validate("bearer "+userToken, "bearer "+serverToken)
		require.NoError(t, err)
		require.Nil(t, id)
	})

	t.Run("an unknown scheme yields no identity", func(t *testing.T) {
		id, err := validate("basic " + userToken)
		require.NoError(t, err)
		require.Nil(t, id)
	})

	t.Run("required rejects a caller without an identity", func(t *testing.T) {
		_, err := authenticator.Required(auth).ValidateGRPC(ctx)
		require.Error(t, err)
		require.Equal(t, codes.Unauthenticated, status.Code(err))
	})
}

// Test_Authenticator_ServiceUnavailable asserts the authenticator fails closed when the authentication
// service cannot be reached: a caller presenting a token is rejected, never let through.
func Test_Authenticator_ServiceUnavailable(t *testing.T) {
	auth := NewAuthenticator(cache.NewObject(func(ctx context.Context) (pbAuthenticationV1.AuthenticationV1Client, time.Duration, error) {
		return nil, 0, errors.Errorf("not available")
	}))

	md := metadata.Pairs("authorization", "bearer some-token")

	id, err := auth.ValidateGRPC(metadata.NewIncomingContext(context.Background(), md))
	require.Error(t, err)
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	require.Nil(t, id)
}
