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

	"github.com/stretchr/testify/require"

	pbAuthorizationV1 "github.com/arangodb/kube-arangodb/integrations/authorization/v1/definition"
	pbImplAuthorizationV1Shared "github.com/arangodb/kube-arangodb/integrations/authorization/v1/shared"
	sidecarSvcAuthzClient "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/client"
	sidecarSvcAuthzTypes "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/types"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/tests"
	utilToken "github.com/arangodb/kube-arangodb/pkg/util/token"
)

// denyBindingsPlugin evaluates a user binding which allows everything, and a binding of the group "restricted" which
// denies the read of db1
func denyBindingsPlugin(t *testing.T) pbImplAuthorizationV1Shared.Plugin {
	policy := func(effect sidecarSvcAuthzTypes.Effect, action, resource string) *sidecarSvcAuthzClient.Policy {
		p, err := sidecarSvcAuthzClient.NewPolicy(&sidecarSvcAuthzTypes.Policy{Statements: []*sidecarSvcAuthzTypes.PolicyStatement{
			{Effect: effect, Actions: []string{action}, Resources: []string{resource}},
		}})
		require.NoError(t, err)

		return &p
	}

	allowAll := policy(sidecarSvcAuthzTypes.Effect_Allow, "*", "*")
	denyDB1 := policy(sidecarSvcAuthzTypes.Effect_Deny, "database:read", "db1")

	return pbImplAuthorizationV1Shared.PluginFunc(func(_ context.Context, req *pbAuthorizationV1.AuthorizationV1PermissionRequest) (*pbAuthorizationV1.AuthorizationV1PermissionResponse, error) {
		bindings := sidecarSvcAuthzClient.ScopedPolicies{
			"user": {Scope: allowAll, Policies: sidecarSvcAuthzClient.PolicyList{allowAll}},
		}

		for _, group := range req.GetRoles() {
			if group == "restricted" {
				bindings["group"] = sidecarSvcAuthzClient.ScopedPolicy{Scope: allowAll, Policies: sidecarSvcAuthzClient.PolicyList{denyDB1}}
			}
		}

		return bindings.Evaluate(req)
	})
}

// Test_Service_DenyAcrossBindings verifies that every evaluation call of the service returns the deny of the group
// binding, although the binding of the user allows the request.
func Test_Service_DenyAcrossBindings(t *testing.T) {
	ctx, c := context.WithCancel(context.Background())
	defer c()

	const (
		allow = sidecarSvcAuthzTypes.Effect_Allow
		deny  = sidecarSvcAuthzTypes.Effect_Deny
	)

	directory, authn := NewAuthenticationHandler(t)
	directory.Set(t, tests.GenerateJWTToken())

	for name, plugin := range map[string]pbImplAuthorizationV1Shared.Plugin{
		"Direct": denyBindingsPlugin(t),
		"Cached": pbImplAuthorizationV1Shared.CachedPlugin(denyBindingsPlugin(t)),
	} {
		t.Run(name, func(t *testing.T) {
			client, _ := Client(t, ctx, Handler(plugin), authn)

			for _, tc := range []struct {
				name     string
				groups   []string
				resource string
				effect   sidecarSvcAuthzTypes.Effect
			}{
				{name: "Without the group", resource: "db1", effect: allow},
				{name: "With the group", groups: []string{"restricted"}, resource: "db1", effect: deny},
				{name: "With the group, other resource", groups: []string{"restricted"}, resource: "db2", effect: allow},
			} {
				t.Run(tc.name, func(t *testing.T) {
					token := directory.Sign(t, utilToken.WithDefaultClaims(), utilToken.WithUsername("alice"), utilToken.WithGroups(tc.groups...))

					t.Run("Evaluate", func(t *testing.T) {
						resp, err := client.Evaluate(ctx, &pbAuthorizationV1.AuthorizationV1PermissionRequest{
							User: util.NewType("alice"), Roles: tc.groups, Action: "database:read", Resource: tc.resource,
						})
						require.NoError(t, err)
						require.Equal(t, tc.effect, resp.GetEffect())

						if tc.effect == deny {
							require.Equal(t, "Explicit deny", resp.GetMessage())
						}
					})

					t.Run("EvaluateMany", func(t *testing.T) {
						resp, err := client.EvaluateMany(ctx, &pbAuthorizationV1.AuthorizationV1PermissionManyRequest{
							User: util.NewType("alice"), Roles: tc.groups,
							Items: []*pbAuthorizationV1.AuthorizationV1PermissionManyRequestItem{
								{Action: "database:read", Resource: "db3"},
								{Action: "database:read", Resource: tc.resource},
							},
						})
						require.NoError(t, err)
						require.Equal(t, tc.effect, resp.GetEffect())
						require.Len(t, resp.GetItems(), 2)
						require.Equal(t, allow, resp.GetItems()[0].GetEffect())
						require.Equal(t, tc.effect, resp.GetItems()[1].GetEffect())
					})

					t.Run("EvaluateToken", func(t *testing.T) {
						resp, err := client.EvaluateToken(ctx, &pbAuthorizationV1.AuthorizationV1PermissionTokenRequest{
							Token: token, Action: "database:read", Resource: tc.resource,
						})
						require.NoError(t, err)
						require.Equal(t, tc.effect, resp.GetEffect())
					})

					t.Run("EvaluateTokenMany", func(t *testing.T) {
						resp, err := client.EvaluateTokenMany(ctx, &pbAuthorizationV1.AuthorizationV1PermissionTokenManyRequest{
							Token: token,
							Items: []*pbAuthorizationV1.AuthorizationV1PermissionManyRequestItem{
								{Action: "database:read", Resource: tc.resource},
							},
						})
						require.NoError(t, err)
						require.Equal(t, tc.effect, resp.GetEffect())
					})
				})
			}
		})
	}
}
