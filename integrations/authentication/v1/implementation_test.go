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

package v1

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/durationpb"

	pbAuthenticationV1 "github.com/arangodb/kube-arangodb/integrations/authentication/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	utilConstantsContext "github.com/arangodb/kube-arangodb/pkg/util/constants/context"
	"github.com/arangodb/kube-arangodb/pkg/util/tests"
	utilToken "github.com/arangodb/kube-arangodb/pkg/util/token"
)

func Test_Basic(t *testing.T) {
	directory := tests.NewTokenManager(t)

	directory.Set(t, tests.GenerateJWTToken(), tests.GenerateJWTToken(), tests.GenerateJWTToken(), tests.GenerateJWTToken(), tests.GenerateJWTToken(), tests.GenerateJWTToken())

	ctx, c := context.WithCancel(context.Background())
	defer c()

	ctx = utilConstantsContext.ArangoDBClientCache.Set(ctx, cache.NewObject(tests.TestArangoClientCacheFunc(t)))

	s, err := newInternal(ctx, NewConfiguration().With(func(c Configuration) Configuration {
		c.Path = directory.Path()
		c.TTL = 0
		return c
	}))
	require.NoError(t, err)

	// Create token
	tokenResponse, err := s.CreateToken(context.Background(), &pbAuthenticationV1.CreateTokenRequest{
		Lifetime: durationpb.New(time.Minute),
		User:     util.NewType(DefaultUser),
	})
	require.NoError(t, err)

	validateResponse, err := s.Validate(context.Background(), &pbAuthenticationV1.ValidateRequest{
		Token: tokenResponse.Token,
	})

	require.NoError(t, err)

	require.True(t, validateResponse.IsValid)
	require.NotNil(t, validateResponse.Details)
	require.EqualValues(t, DefaultUser, validateResponse.Details.GetUser())
}

func Test_Flow_WithoutTTL(t *testing.T) {
	directory := tests.NewTokenManager(t)

	ctx, c := context.WithCancel(context.Background())
	defer c()

	ctx = utilConstantsContext.ArangoDBClientCache.Set(ctx, cache.NewObject(tests.TestArangoClientCacheFunc(t)))

	cfg := NewConfiguration()

	cfg.Path = directory.Path()
	cfg.TTL = time.Duration(0)

	s, err := newInternal(ctx, cfg)
	require.NoError(t, err)

	secret1 := tests.GenerateJWTToken()
	secret2 := tests.GenerateJWTToken()

	var token1, token2 string

	t.Run("Ensure we cant work without secrets", func(t *testing.T) {
		_, err := s.CreateToken(context.Background(), &pbAuthenticationV1.CreateTokenRequest{})
		require.EqualError(t, err, "no token found")
	})

	t.Run("Save secret1", func(t *testing.T) {
		directory.Set(t, secret1)
	})

	t.Run("Create token1", func(t *testing.T) {
		response, err := s.CreateToken(context.Background(), &pbAuthenticationV1.CreateTokenRequest{})
		require.NoError(t, err)
		require.NotNil(t, response)
		token1 = response.Token
	})

	t.Run("Validate token1", func(t *testing.T) {
		response, err := s.Validate(context.Background(), &pbAuthenticationV1.ValidateRequest{
			Token: token1,
		})
		require.NoError(t, err)
		require.NotNil(t, response)
		require.True(t, response.IsValid)
		require.EqualValues(t, cfg.Create.DefaultUser, response.Details.GetUser())
	})

	t.Run("Save secret2", func(t *testing.T) {
		directory.Set(t, secret2)
	})

	t.Run("Create token2", func(t *testing.T) {
		response, err := s.CreateToken(context.Background(), &pbAuthenticationV1.CreateTokenRequest{})
		require.NoError(t, err)
		require.NotNil(t, response)
		token2 = response.Token
	})

	t.Run("Validate token2", func(t *testing.T) {
		response, err := s.Validate(context.Background(), &pbAuthenticationV1.ValidateRequest{
			Token: token2,
		})
		require.NoError(t, err)
		require.NotNil(t, response)
		require.True(t, response.IsValid)
		require.EqualValues(t, cfg.Create.DefaultUser, response.Details.GetUser())
	})

	t.Run("Save secret1", func(t *testing.T) {
		directory.Set(t, secret1)
	})

	t.Run("Validate token2", func(t *testing.T) {
		response, err := s.Validate(context.Background(), &pbAuthenticationV1.ValidateRequest{
			Token: token2,
		})
		require.NoError(t, err)
		require.NotNil(t, response)
		require.False(t, response.IsValid)
		require.EqualValues(t, "signature is invalid", response.Message)
	})

	t.Run("Save secret2", func(t *testing.T) {
		directory.Set(t, secret2)
	})

	t.Run("Validate token1", func(t *testing.T) {
		response, err := s.Validate(context.Background(), &pbAuthenticationV1.ValidateRequest{
			Token: token1,
		})
		require.NoError(t, err)
		require.NotNil(t, response)
		require.False(t, response.IsValid)
		require.EqualValues(t, "signature is invalid", response.Message)
	})

	t.Run("Save secret1 & secret2", func(t *testing.T) {
		directory.Set(t, secret1, secret2)
	})

	t.Run("Validate token1", func(t *testing.T) {
		response, err := s.Validate(context.Background(), &pbAuthenticationV1.ValidateRequest{
			Token: token1,
		})
		require.NoError(t, err)
		require.NotNil(t, response)
		require.True(t, response.IsValid)
		require.EqualValues(t, cfg.Create.DefaultUser, response.Details.GetUser())
	})

	t.Run("Validate token2", func(t *testing.T) {
		response, err := s.Validate(context.Background(), &pbAuthenticationV1.ValidateRequest{
			Token: token2,
		})
		require.NoError(t, err)
		require.NotNil(t, response)
		require.True(t, response.IsValid)
		require.EqualValues(t, cfg.Create.DefaultUser, response.Details.GetUser())
	})
}

// Test_Validate_PathRestrictedToken asserts the token check does not report a token limited to specific
// ArangoDB paths (allowed_paths: the metrics exporter token, the probe tokens in the Pod spec) as valid.
// Such a token carries no username, so reporting it valid would make its holder a superuser for every
// caller of the check - the gateway and the authorization service. The message is what the gateway
// recognizes such a token by.
func Test_Validate_PathRestrictedToken(t *testing.T) {
	directory := tests.NewTokenManager(t)

	secret := tests.GenerateJWTToken()
	directory.Set(t, secret)

	ctx, c := context.WithCancel(context.Background())
	defer c()

	ctx = utilConstantsContext.ArangoDBClientCache.Set(ctx, cache.NewObject(tests.TestArangoClientCacheFunc(t)))

	s, err := newInternal(ctx, NewConfiguration().With(func(c Configuration) Configuration {
		c.Path = directory.Path()
		c.TTL = 0
		return c
	}))
	require.NoError(t, err)

	t.Run("A path-restricted token is reported invalid", func(t *testing.T) {
		response, err := s.Validate(context.Background(), &pbAuthenticationV1.ValidateRequest{
			Token: secret.Sign(t, utilToken.WithDefaultClaims(), utilToken.WithServerID("exporter"), utilToken.WithAllowedPaths("/_admin/statistics")),
		})
		require.NoError(t, err)
		require.NotNil(t, response)
		require.False(t, response.IsValid)
		require.Nil(t, response.Details)
		require.EqualValues(t, utilToken.ErrPathRestrictedToken.Error(), response.Message)
	})

	t.Run("A server token without a path restriction stays a valid superuser", func(t *testing.T) {
		response, err := s.Validate(context.Background(), &pbAuthenticationV1.ValidateRequest{
			Token: secret.Sign(t, utilToken.WithDefaultClaims(), utilToken.WithServerID("kube-arangodb")),
		})
		require.NoError(t, err)
		require.NotNil(t, response)
		require.True(t, response.IsValid)
		require.NotNil(t, response.Details)
		require.Nil(t, response.Details.User)
	})
}
