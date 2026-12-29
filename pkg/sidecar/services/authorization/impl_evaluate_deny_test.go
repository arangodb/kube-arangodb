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

package authorization

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	pbImplAuthorizationV1 "github.com/arangodb/kube-arangodb/integrations/authorization/v1"
	pbAuthorizationV1 "github.com/arangodb/kube-arangodb/integrations/authorization/v1/definition"
	sidecarSvcAuthzDefinition "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/definition"
	sidecarSvcAuthzTypes "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/types"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
)

func denyTestPolicy(statements ...*sidecarSvcAuthzTypes.PolicyStatement) *sidecarSvcAuthzTypes.Policy {
	return &sidecarSvcAuthzTypes.Policy{Statements: statements}
}

func denyTestStatement(effect sidecarSvcAuthzTypes.Effect, action, resource string) *sidecarSvcAuthzTypes.PolicyStatement {
	return &sidecarSvcAuthzTypes.PolicyStatement{Effect: effect, Actions: []string{action}, Resources: []string{resource}}
}

// newDenyTestImpl returns the central authorization service with a reader and a blocker role, and the given bindings
func newDenyTestImpl(users, groups map[string]*sidecarSvcAuthzTypes.UserRoleBinding) *implementation {
	return &implementation{
		policies: &mapPooler[*sidecarSvcAuthzTypes.Policy]{items: map[string]*sidecarSvcAuthzTypes.Policy{
			"allow-all": isolationAllowAll(),
			"deny-read": denyTestPolicy(denyTestStatement(sidecarSvcAuthzTypes.Effect_Deny, "database:read", "*")),
		}},
		roles: &mapPooler[*sidecarSvcAuthzTypes.Role]{items: map[string]*sidecarSvcAuthzTypes.Role{
			"admin":   {Policies: []string{"allow-all"}},
			"blocker": {Policies: []string{"deny-read"}},
		}},
		userRoleBindings:  &mapPooler[*sidecarSvcAuthzTypes.UserRoleBinding]{items: users},
		groupRoleBindings: &mapPooler[*sidecarSvcAuthzTypes.UserRoleBinding]{items: groups},
		authType:          pbImplAuthorizationV1.ConfigurationTypeCentral,
	}
}

// Test_Evaluate_DenyAcrossBindings verifies the central service: an explicit deny of any binding of the subject wins,
// within the scope of that binding.
func Test_Evaluate_DenyAcrossBindings(t *testing.T) {
	const (
		allow = sidecarSvcAuthzTypes.Effect_Allow
		deny  = sidecarSvcAuthzTypes.Effect_Deny
	)

	scopeAll := isolationAllowAll()
	scopeDB2 := denyTestPolicy(denyTestStatement(allow, "*", "db2"))

	type bindings map[string]*sidecarSvcAuthzTypes.UserRoleBinding

	type entry struct {
		key     string
		binding *sidecarSvcAuthzTypes.UserRoleBinding
	}

	user := func(role string, scope *sidecarSvcAuthzTypes.Policy) entry {
		return entry{userRoleBindingKey("alice", role), &sidecarSvcAuthzTypes.UserRoleBinding{Role: role, Scope: scope}}
	}
	group := func(name, role string, scope *sidecarSvcAuthzTypes.Policy) entry {
		return entry{groupRoleBindingKey(name, role), &sidecarSvcAuthzTypes.UserRoleBinding{Role: role, Scope: scope}}
	}
	join := func(entries ...entry) bindings {
		r := bindings{}
		for _, e := range entries {
			r[e.key] = e.binding
		}
		return r
	}

	for name, tc := range map[string]struct {
		users, groups bindings
		resource      string
		effect        sidecarSvcAuthzTypes.Effect
		message       string
	}{
		"user allow + user deny": {
			users:    join(user("admin", scopeAll), user("blocker", scopeAll)),
			resource: "db1", effect: deny, message: "Explicit deny",
		},
		"user allow + group deny": {
			users:    join(user("admin", scopeAll)),
			groups:   join(group("g1", "blocker", scopeAll)),
			resource: "db1", effect: deny, message: "Explicit deny",
		},
		"group allow + group deny": {
			groups:   join(group("g1", "admin", scopeAll), group("g2", "blocker", scopeAll)),
			resource: "db1", effect: deny, message: "Explicit deny",
		},
		"deny role, scope does not cover the resource": {
			users:    join(user("admin", scopeAll)),
			groups:   join(group("g1", "blocker", scopeDB2)),
			resource: "db1", effect: allow, message: "Access Granted",
		},
		"deny role, scope covers the resource": {
			users:    join(user("admin", scopeAll)),
			groups:   join(group("g1", "blocker", scopeDB2)),
			resource: "db2", effect: deny, message: "Explicit deny",
		},
		"deny role without a scope is skipped": {
			users:    join(user("admin", scopeAll)),
			groups:   join(group("g1", "blocker", nil)),
			resource: "db1", effect: allow, message: "Access Granted",
		},
		"deny of a group the token does not carry": {
			users:    join(user("admin", scopeAll)),
			groups:   join(group("g3", "blocker", scopeAll)),
			resource: "db1", effect: allow, message: "Access Granted",
		},
		"only allow": {
			users:    join(user("admin", scopeAll)),
			resource: "db1", effect: allow, message: "Access Granted",
		},
		"no bindings": {
			resource: "db1", effect: deny, message: "Permission denied",
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := newDenyTestImpl(tc.users, tc.groups)

			for i := 0; i < 100; i++ {
				resp, err := a.Evaluate(context.Background(), &pbAuthorizationV1.AuthorizationV1PermissionRequest{
					User:     util.NewType("alice"),
					Roles:    []string{"g1", "g2"},
					Action:   "database:read",
					Resource: tc.resource,
				})
				require.NoError(t, err)
				require.Equal(t, tc.effect, resp.GetEffect(), "repeat %d", i)
				require.Equal(t, tc.message, resp.GetMessage(), "repeat %d", i)
			}

			// The validation API goes through the same evaluation
			ctx := authenticator.WithIdentity(context.Background(), &authenticator.Identity{User: util.NewType("alice"), Groups: []string{"g1", "g2"}})

			resp, err := a.ValidateSelfPermission(ctx, &sidecarSvcAuthzDefinition.AuthorizationAPIValidateSelfRequest{
				Action: "database:read", Resource: tc.resource,
			})
			require.NoError(t, err)
			require.Equal(t, tc.effect, resp.GetEffect())
		})
	}
}

// Test_Evaluate_DenyAcrossBindings_Root documents that the deny does not exempt anybody who is evaluated: a subject
// with an allow-all binding, like the root user, loses the access a deny in another of its bindings takes away. Only
// the superuser, which has neither a user nor groups, is not evaluated.
func Test_Evaluate_DenyAcrossBindings_Root(t *testing.T) {
	scopeAll := isolationAllowAll()

	a := newDenyTestImpl(
		map[string]*sidecarSvcAuthzTypes.UserRoleBinding{
			userRoleBindingKey("root", "admin"): {Role: "admin", Scope: scopeAll},
		},
		map[string]*sidecarSvcAuthzTypes.UserRoleBinding{
			groupRoleBindingKey("everyone", "blocker"): {Role: "blocker", Scope: scopeAll},
		},
	)

	effect := func(user *string, groups []string, action string) sidecarSvcAuthzTypes.Effect {
		resp, err := a.Evaluate(context.Background(), &pbAuthorizationV1.AuthorizationV1PermissionRequest{
			User: user, Roles: groups, Action: action, Resource: "db1",
		})
		require.NoError(t, err)

		return resp.GetEffect()
	}

	root := util.NewType("root")

	require.Equal(t, sidecarSvcAuthzTypes.Effect_Allow, effect(root, nil, "database:read"), "root without the group keeps its access")
	require.Equal(t, sidecarSvcAuthzTypes.Effect_Deny, effect(root, []string{"everyone"}, "database:read"), "the deny of the group applies to root")
	require.Equal(t, sidecarSvcAuthzTypes.Effect_Allow, effect(root, []string{"everyone"}, "database:write"), "other actions of root are not affected")
	require.Equal(t, sidecarSvcAuthzTypes.Effect_Allow, effect(nil, nil, "database:read"), "the superuser is not evaluated")
}
