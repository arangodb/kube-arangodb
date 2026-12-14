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
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"

	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	utilToken "github.com/arangodb/kube-arangodb/pkg/util/token"
	utilTokenLoader "github.com/arangodb/kube-arangodb/pkg/util/token/loader"
)

func Test_JWTAuthentication_Scheme(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, utilConstants.ActiveJWTKey), []byte("unit-test-cluster-jwt-secret"), 0o600))

	// Sign with the secret as the loader reads it, so the authenticator (same directory) validates it.
	secret, err := utilTokenLoader.LoadSecretSetFromDirectory(dir)
	require.NoError(t, err)

	serverJWT, err := secret.Sign(utilToken.NewClaims().With(utilToken.WithDefaultClaims(), utilToken.WithServerID("kube-arangodb")))
	require.NoError(t, err)
	userJWT, err := secret.Sign(utilToken.NewClaims().With(utilToken.WithDefaultClaims(), utilToken.WithUsername("root")))
	require.NoError(t, err)

	a := NewJWTAuthentication(dir)

	validate := func(header string) (*Identity, error) {
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", header))
		return a.ValidateGRPC(ctx)
	}

	t.Run("server token via the token scheme is a superuser (no username)", func(t *testing.T) {
		id, err := validate("token " + serverJWT)
		require.NoError(t, err)
		require.NotNil(t, id)
		require.Nil(t, id.User, "a server token must have no username so requireSuperuser passes")
	})

	t.Run("server token via the bearer scheme is a superuser", func(t *testing.T) {
		id, err := validate("bearer " + serverJWT)
		require.NoError(t, err)
		require.NotNil(t, id)
		require.Nil(t, id.User)
	})

	t.Run("a named user token carries the username", func(t *testing.T) {
		id, err := validate("token " + userJWT)
		require.NoError(t, err)
		require.NotNil(t, id)
		require.NotNil(t, id.User)
		require.Equal(t, "root", *id.User)
	})

	t.Run("an unknown scheme yields no identity", func(t *testing.T) {
		id, err := validate("basic " + serverJWT)
		require.NoError(t, err)
		require.Nil(t, id)
	})

	t.Run("a path-restricted token is rejected instead of becoming a superuser", func(t *testing.T) {
		restricted, err := secret.Sign(utilToken.NewClaims().With(utilToken.WithDefaultClaims(), utilToken.WithServerID("exporter"), utilToken.WithAllowedPaths("/_admin/statistics")))
		require.NoError(t, err)

		id, err := validate("bearer " + restricted)
		require.ErrorIs(t, err, utilToken.ErrPathRestrictedToken)
		require.Nil(t, id)
	})

	t.Run("more than one authorization value yields no identity", func(t *testing.T) {
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "bearer "+serverJWT, "authorization", "bearer "+userJWT))

		id, err := a.ValidateGRPC(ctx)
		require.NoError(t, err)
		require.Nil(t, id)
	})

	t.Run("a missing authorization header yields no identity", func(t *testing.T) {
		id, err := a.ValidateGRPC(context.Background())
		require.NoError(t, err)
		require.Nil(t, id)
	})
}
