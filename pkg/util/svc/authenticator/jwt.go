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
	"time"

	"google.golang.org/grpc/metadata"

	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	utilToken "github.com/arangodb/kube-arangodb/pkg/util/token"
	utilTokenLoader "github.com/arangodb/kube-arangodb/pkg/util/token/loader"
)

func NewJWTAuthentication(path string) Authenticator {
	return &jwtAuthentication{
		cache: cache.NewObject(utilTokenLoader.SecretCacheDirectory(path, 10*time.Second)),
	}
}

type jwtAuthentication struct {
	cache cache.Object[utilToken.Secret]
}

func (j *jwtAuthentication) ValidateGRPC(ctx context.Context) (*Identity, error) {
	secret, err := j.cache.Get(ctx)
	if err != nil {
		return nil, err
	}

	token, ok := AuthorizationToken(ctx)
	if !ok {
		return nil, nil
	}

	user, groups, _, err := secret.Details(token)
	if err != nil {
		return nil, err
	}

	return &Identity{
		User:   user,
		Groups: groups,
	}, nil
}

// AuthorizationToken extracts the caller's token from the incoming gRPC metadata. A token is returned
// only when the request carries exactly one authorization value using the "bearer" scheme
// (browser/gateway callers) or the "token" scheme (the operator's internal gRPC clients,
// ugrpc.TokenAuthInterceptors). A missing header, an unknown scheme or more than one value yields no
// token, so the caller is treated as unauthenticated rather than guessing which value to trust.
func AuthorizationToken(ctx context.Context) (string, bool) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return "", false
	}

	v := md.Get("authorization")
	if len(v) != 1 {
		return "", false
	}

	z := goStrings.SplitN(v[0], " ", 2)
	if len(z) != 2 {
		return "", false
	}

	switch goStrings.ToLower(z[0]) {
	case "bearer", "token":
	default:
		return "", false
	}

	if z[1] == "" {
		return "", false
	}

	return z[1], true
}
