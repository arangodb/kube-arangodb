//
// DISCLAIMER
//
// Copyright 2025-2026 ArangoDB GmbH, Cologne, Germany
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

package auth_bearer

import (
	"context"
	"time"

	pbEnvoyAuthV3 "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"

	pbAuthenticationV1 "github.com/arangodb/kube-arangodb/integrations/authentication/v1/definition"
	pbImplEnvoyAuthV3Shared "github.com/arangodb/kube-arangodb/integrations/envoy/auth/v3/shared"
	integrationsShared "github.com/arangodb/kube-arangodb/pkg/integrations/shared"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
	"github.com/arangodb/kube-arangodb/pkg/util/strings"
	utilToken "github.com/arangodb/kube-arangodb/pkg/util/token"
)

func New(ctx context.Context, configuration pbImplEnvoyAuthV3Shared.Configuration) (pbImplEnvoyAuthV3Shared.AuthHandler, bool, error) {
	if !configuration.Enabled {
		return nil, false, nil
	}

	if !configuration.Extensions.JWT {
		return nil, false, nil
	}

	var z impl

	z.configuration = configuration

	if a, ok := integrationsShared.AuthClientContext.Get(ctx); ok {
		z.authClient = a
	} else {
		return nil, false, errors.Errorf("auth client not found")
	}

	z.cache = cache.NewCache[pbImplEnvoyAuthV3Shared.Token, pbImplEnvoyAuthV3Shared.ResponseAuth](func(ctx context.Context, in pbImplEnvoyAuthV3Shared.Token) (pbImplEnvoyAuthV3Shared.ResponseAuth, time.Time, error) {
		client, err := z.authClient.Get(ctx)
		if err != nil {
			return pbImplEnvoyAuthV3Shared.ResponseAuth{}, util.Default[time.Time](), err
		}

		resp, err := client.Validate(ctx, &pbAuthenticationV1.ValidateRequest{
			Token: string(in),
		})
		if err != nil {
			return pbImplEnvoyAuthV3Shared.ResponseAuth{}, util.Default[time.Time](), err
		}

		if !resp.GetIsValid() {
			if resp.GetMessage() == utilToken.ErrPathRestrictedToken.Error() {
				return pbImplEnvoyAuthV3Shared.ResponseAuth{}, util.Default[time.Time](), errPathRestrictedToken
			}

			return pbImplEnvoyAuthV3Shared.ResponseAuth{}, util.Default[time.Time](), errors.Errorf("Invalid Token: %s", resp.GetMessage())
		}

		if resp.Details == nil {
			return pbImplEnvoyAuthV3Shared.ResponseAuth{}, util.Default[time.Time](), errors.Errorf("Missing Details: %s", resp.GetMessage())
		}

		return pbImplEnvoyAuthV3Shared.ResponseAuth{
			User:   resp.GetDetails().GetUser(),
			Groups: resp.GetDetails().GetGroups(),
		}, time.Now().Add(pbImplEnvoyAuthV3Shared.DefaultTTL), nil
	})

	return z, true, nil
}

// errPathRestrictedToken reports a token limited to specific ArangoDB paths (the allowed_paths claim), which
// the authentication service does not accept as an identity.
var errPathRestrictedToken = errors.Errorf("Invalid Token: %s", utilToken.ErrPathRestrictedToken.Error())

type impl struct {
	configuration pbImplEnvoyAuthV3Shared.Configuration

	cache cache.Cache[pbImplEnvoyAuthV3Shared.Token, pbImplEnvoyAuthV3Shared.ResponseAuth]

	authClient cache.Object[pbAuthenticationV1.AuthenticationV1Client]
}

func (p impl) Handle(ctx context.Context, request *pbEnvoyAuthV3.CheckRequest, current *pbImplEnvoyAuthV3Shared.Response) error {
	if current.Authenticated() {
		// Already authenticated
		return nil
	}

	if auth, ok := request.GetAttributes().GetRequest().GetHttp().GetHeaders()["authorization"]; ok {
		parts := strings.SplitN(auth, " ", 2)
		if len(parts) == 2 {
			if strings.ToLower(parts[0]) == "bearer" {
				resp, err := p.cache.Get(ctx, pbImplEnvoyAuthV3Shared.Token(parts[1]))
				if err != nil {
					if errors.Is(err, errPathRestrictedToken) {
						// Expected for the probe and metrics tokens: they are not an identity, so the request
						// continues unauthenticated and the token is left for the upstream (ArangoDB) to
						// check against its allowed paths. Not worth a warning on every probe.
						logger.Err(err).Debug("Path-restricted token is not an identity")
						return nil
					}

					pbImplEnvoyAuthV3Shared.WithRequest(fipsLogger.Authentication(), request).Str("type", "bearer").Err(err).Warn("Gateway authentication failed")
					logger.Err(err).Warn("Auth failure")
					return nil
				}

				current.User = &pbImplEnvoyAuthV3Shared.ResponseAuth{
					User:   resp.User,
					Groups: resp.Groups,
					Token:  util.NewType(parts[1]),
				}
				return nil
			}
		}
	}

	return nil
}
