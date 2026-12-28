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

package client

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	pbAuthorizationV1 "github.com/arangodb/kube-arangodb/integrations/authorization/v1/definition"
	sidecarSvcAuthzTypes "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/types"
	"github.com/arangodb/kube-arangodb/pkg/util"
)

// denyRepeats is how often each case is evaluated. Go randomizes the iteration order of maps, so a result which
// depends on the order of the bindings does not survive the repeats.
const denyRepeats = 200

func denyStatement(effect sidecarSvcAuthzTypes.Effect, action, resource string) *sidecarSvcAuthzTypes.PolicyStatement {
	return &sidecarSvcAuthzTypes.PolicyStatement{Effect: effect, Actions: []string{action}, Resources: []string{resource}}
}

func denyPolicy(statements ...*sidecarSvcAuthzTypes.PolicyStatement) *sidecarSvcAuthzTypes.Policy {
	return &sidecarSvcAuthzTypes.Policy{Statements: statements}
}

// Test_Evaluate_DenyAcrossBindings verifies that an explicit deny of the policies of a role wins across all bindings
// of the subject, of the user and of its groups, while the scope of a binding stays a boundary of that binding only.
func Test_Evaluate_DenyAcrossBindings(t *testing.T) {
	const (
		allow = sidecarSvcAuthzTypes.Effect_Allow
		deny  = sidecarSvcAuthzTypes.Effect_Deny
	)

	policies := map[string]*sidecarSvcAuthzTypes.Policy{
		"allow-read":    denyPolicy(denyStatement(allow, "database:read", "*")),
		"deny-read":     denyPolicy(denyStatement(deny, "database:read", "*")),
		"deny-read-db1": denyPolicy(denyStatement(deny, "database:read", "db1")),
		"deny-write":    denyPolicy(denyStatement(deny, "database:write", "*")),
	}

	roles := map[string]*sidecarSvcAuthzTypes.Role{
		"reader":      {Policies: []string{"allow-read"}},
		"reader-b":    {Policies: []string{"allow-read"}},
		"blocker":     {Policies: []string{"deny-read"}},
		"blocker-db1": {Policies: []string{"deny-read-db1"}},
		"blocker-w":   {Policies: []string{"deny-write"}},
		"mixed":       {Policies: []string{"allow-read", "deny-read-db1"}},
		"empty":       {},
		"dangling":    {Policies: []string{"missing-policy"}},
	}

	var (
		scopeAll = denyPolicy(denyStatement(allow, "*", "*"))
		scopeDB1 = denyPolicy(denyStatement(allow, "*", "db1"))
		scopeDB2 = denyPolicy(denyStatement(allow, "*", "db2"))
		// Covers everything except db1, through an explicit deny in the scope
		scopeNotDB1 = denyPolicy(denyStatement(allow, "*", "*"), denyStatement(deny, "*", "db1"))
	)

	type binding struct {
		// subject is the group of a group binding, empty for a binding of the user
		subject string
		role    string
		scope   *sidecarSvcAuthzTypes.Policy
	}

	user := func(role string, scope *sidecarSvcAuthzTypes.Policy) binding {
		return binding{role: role, scope: scope}
	}
	group := func(name, role string, scope *sidecarSvcAuthzTypes.Policy) binding {
		return binding{subject: name, role: role, scope: scope}
	}

	for name, tc := range map[string]struct {
		bindings []binding
		// groups are the groups of the token, "g1" and "g2" if not set
		groups   []string
		action   string
		resource string

		effect  sidecarSvcAuthzTypes.Effect
		message string
	}{
		// An explicit deny in one binding wins over the allow of another one
		"user allow + user deny": {
			bindings: []binding{user("reader", scopeAll), user("blocker", scopeAll)},
			resource: "db1", effect: deny, message: messageExplicitDeny,
		},
		"user allow + group deny": {
			bindings: []binding{user("reader", scopeAll), group("g1", "blocker", scopeAll)},
			resource: "db1", effect: deny, message: messageExplicitDeny,
		},
		"group allow + user deny": {
			bindings: []binding{group("g1", "reader", scopeAll), user("blocker", scopeAll)},
			resource: "db1", effect: deny, message: messageExplicitDeny,
		},
		"group allow + group deny": {
			bindings: []binding{group("g1", "reader", scopeAll), group("g2", "blocker", scopeAll)},
			resource: "db1", effect: deny, message: messageExplicitDeny,
		},
		"same group allow + deny": {
			bindings: []binding{group("g1", "reader", scopeAll), group("g1", "blocker", scopeAll)},
			resource: "db1", effect: deny, message: messageExplicitDeny,
		},
		"many allows + one deny": {
			bindings: []binding{
				user("reader", scopeAll), user("reader-b", scopeAll), group("g1", "reader", scopeAll),
				group("g2", "reader", scopeAll), group("g2", "blocker", scopeAll),
			},
			resource: "db1", effect: deny, message: messageExplicitDeny,
		},
		"deny of a group the token does not carry": {
			bindings: []binding{user("reader", scopeAll), group("g3", "blocker", scopeAll)},
			resource: "db1", effect: allow, message: messageAccessGranted,
		},
		"deny of another action": {
			bindings: []binding{user("reader", scopeAll), group("g1", "blocker-w", scopeAll)},
			resource: "db1", effect: allow, message: messageAccessGranted,
		},
		"deny of another resource": {
			bindings: []binding{user("reader", scopeAll), group("g1", "blocker-db1", scopeAll)},
			resource: "db2", effect: allow, message: messageAccessGranted,
		},
		"deny of the resource": {
			bindings: []binding{user("reader", scopeAll), group("g1", "blocker-db1", scopeAll)},
			resource: "db1", effect: deny, message: messageExplicitDeny,
		},

		// The deny applies only within the scope of the binding which carries it
		"deny role, scope does not cover the resource": {
			bindings: []binding{user("reader", scopeAll), user("blocker", scopeDB2)},
			resource: "db1", effect: allow, message: messageAccessGranted,
		},
		"deny role, scope covers the resource": {
			bindings: []binding{user("reader", scopeAll), user("blocker", scopeDB2)},
			resource: "db2", effect: deny, message: messageExplicitDeny,
		},
		"group deny role, scope does not cover the resource": {
			bindings: []binding{group("g1", "reader", scopeAll), group("g2", "blocker", scopeDB1)},
			resource: "db2", effect: allow, message: messageAccessGranted,
		},
		"deny role, scope denies the resource": {
			bindings: []binding{user("reader", scopeAll), group("g1", "blocker", scopeNotDB1)},
			resource: "db1", effect: allow, message: messageAccessGranted,
		},
		"deny role, scope with a deny covers the resource": {
			bindings: []binding{user("reader", scopeAll), group("g1", "blocker", scopeNotDB1)},
			resource: "db2", effect: deny, message: messageExplicitDeny,
		},

		// A deny inside a scope disables only the binding of that scope
		"scope deny disables only its binding": {
			bindings: []binding{user("reader", scopeNotDB1), group("g1", "reader", scopeAll)},
			resource: "db1", effect: allow, message: messageAccessGranted,
		},
		"scope deny in every binding": {
			bindings: []binding{user("reader", scopeNotDB1), group("g1", "reader", scopeNotDB1)},
			resource: "db1", effect: deny, message: messagePermissionDenied,
		},
		"scope no match disables only its binding": {
			bindings: []binding{user("reader", scopeDB2), group("g1", "reader", scopeDB1)},
			resource: "db1", effect: allow, message: messageAccessGranted,
		},

		// Unchanged behaviour
		"single binding allow": {
			bindings: []binding{user("reader", scopeAll)},
			resource: "db1", effect: allow, message: messageAccessGranted,
		},
		"single binding deny": {
			bindings: []binding{user("mixed", scopeAll)},
			resource: "db1", effect: deny, message: messageExplicitDeny,
		},
		"single binding deny of another resource": {
			bindings: []binding{user("mixed", scopeAll)},
			resource: "db2", effect: allow, message: messageAccessGranted,
		},
		"single binding scope deny": {
			bindings: []binding{user("reader", scopeNotDB1)},
			resource: "db1", effect: deny, message: messagePermissionDenied,
		},
		"no match": {
			bindings: []binding{user("reader", scopeAll), group("g1", "reader", scopeAll)},
			action:   "database:write", resource: "db1", effect: deny, message: messagePermissionDenied,
		},
		"no bindings": {
			resource: "db1", effect: deny, message: messagePermissionDenied,
		},
		"nil scope deny role is skipped": {
			bindings: []binding{user("reader", scopeAll), user("blocker", nil), group("g1", "blocker", nil)},
			resource: "db1", effect: allow, message: messageAccessGranted,
		},
		"nil scope allow role is skipped": {
			bindings: []binding{user("reader", nil)},
			resource: "db1", effect: deny, message: messagePermissionDenied,
		},
		"missing role is skipped": {
			bindings: []binding{user("reader", scopeAll), user("ghost", scopeAll), group("g1", "ghost", scopeAll)},
			resource: "db1", effect: allow, message: messageAccessGranted,
		},
		"only a missing role": {
			bindings: []binding{user("ghost", scopeAll)},
			resource: "db1", effect: deny, message: messagePermissionDenied,
		},
		"role without policies": {
			bindings: []binding{user("reader", scopeAll), user("empty", scopeAll), group("g1", "dangling", scopeAll)},
			resource: "db1", effect: allow, message: messageAccessGranted,
		},
	} {
		t.Run(name, func(t *testing.T) {
			userBindings := map[string]*sidecarSvcAuthzTypes.UserRoleBinding{}
			groupBindings := map[string]*sidecarSvcAuthzTypes.UserRoleBinding{}

			for _, b := range tc.bindings {
				item := &sidecarSvcAuthzTypes.UserRoleBinding{Role: b.role, Scope: b.scope}

				if b.subject == "" {
					userBindings[sidecarSvcAuthzTypes.RoleBindingKey("alice", b.role)] = item
				} else {
					groupBindings[sidecarSvcAuthzTypes.RoleBindingKey(b.subject, b.role)] = item
				}
			}

			// Bindings of other subjects never apply
			userBindings[sidecarSvcAuthzTypes.RoleBindingKey("bob", "blocker")] = &sidecarSvcAuthzTypes.UserRoleBinding{Role: "blocker", Scope: scopeAll}
			groupBindings[sidecarSvcAuthzTypes.RoleBindingKey("other", "blocker")] = &sidecarSvcAuthzTypes.UserRoleBinding{Role: "blocker", Scope: scopeAll}

			groups := tc.groups
			if groups == nil {
				groups = []string{"g1", "g2"}
			}

			req := &pbAuthorizationV1.AuthorizationV1PermissionRequest{
				User:     util.NewType("alice"),
				Roles:    groups,
				Action:   util.BoolSwitch(tc.action == "", "database:read", tc.action),
				Resource: tc.resource,
			}

			for i := 0; i < denyRepeats; i++ {
				// The cache and the bindings are resolved each time, as their maps define the order
				c := newCache(policies, roles, userBindings, groupBindings)

				resp, err := c.extractGroups(req.GetUser(), req.GetRoles()).Evaluate(req)
				require.NoError(t, err)
				require.Equal(t, tc.effect, resp.GetEffect(), "repeat %d", i)
				require.Equal(t, tc.message, resp.GetMessage(), "repeat %d", i)
			}
		})
	}
}

// Test_Evaluate_DenyAcrossBindings_Order verifies with many bindings, where the order of the map varies the most, that
// a single explicit deny is always found and that it does not hide where it does not apply.
func Test_Evaluate_DenyAcrossBindings_Order(t *testing.T) {
	const (
		allow = sidecarSvcAuthzTypes.Effect_Allow
		deny  = sidecarSvcAuthzTypes.Effect_Deny
	)

	scopeAll := newPolicy(t, denyStatement(allow, "*", "*"))
	allowRead := newPolicy(t, denyStatement(allow, "database:read", "*"))
	denyDB1 := newPolicy(t, denyStatement(deny, "database:read", "db1"))

	bindings := ScopedPolicies{}
	for i := 0; i < 64; i++ {
		bindings[fmt.Sprintf("allow-%d", i)] = ScopedPolicy{Scope: scopeAll, Policies: PolicyList{allowRead}}
	}
	bindings["deny"] = ScopedPolicy{Scope: scopeAll, Policies: PolicyList{denyDB1}}

	for i := 0; i < denyRepeats; i++ {
		resp, err := bindings.Evaluate(evalReq("database:read", "db1"))
		require.NoError(t, err)
		require.Equal(t, deny, resp.GetEffect())
		require.Equal(t, messageExplicitDeny, resp.GetMessage())

		resp, err = bindings.Evaluate(evalReq("database:read", "db2"))
		require.NoError(t, err)
		require.Equal(t, allow, resp.GetEffect())
		require.Equal(t, messageAccessGranted, resp.GetMessage())
	}
}

// Test_Decision verifies that an explicit deny and a deny without a match stay apart inside, while both are a Deny in
// the response.
func Test_Decision(t *testing.T) {
	const (
		allow = sidecarSvcAuthzTypes.Effect_Allow
		deny  = sidecarSvcAuthzTypes.Effect_Deny
	)

	policy := newPolicy(t, denyStatement(allow, "database:read", "*"), denyStatement(deny, "database:read", "db1"))

	require.Equal(t, decisionExplicitDeny, evaluatePolicies(evalReq("database:read", "db1"), policy))
	require.Equal(t, decisionAllow, evaluatePolicies(evalReq("database:read", "db2"), policy))
	require.Equal(t, decisionNoMatch, evaluatePolicies(evalReq("database:write", "db1"), policy))
	require.Equal(t, decisionNoMatch, evaluatePolicies(evalReq("database:read", "db1")))
	require.Equal(t, decisionNoMatch, evaluatePolicies(evalReq("database:read", "db1"), nil))

	// The deny wins regardless of the order of the policies
	onlyAllow := newPolicy(t, denyStatement(allow, "*", "*"))
	onlyDeny := newPolicy(t, denyStatement(deny, "database:read", "db1"))
	require.Equal(t, decisionExplicitDeny, evaluatePolicies(evalReq("database:read", "db1"), onlyAllow, onlyDeny))
	require.Equal(t, decisionExplicitDeny, evaluatePolicies(evalReq("database:read", "db1"), onlyDeny, onlyAllow))

	require.Equal(t, deny, decisionExplicitDeny.response().GetEffect())
	require.Equal(t, messageExplicitDeny, decisionExplicitDeny.response().GetMessage())
	require.Equal(t, deny, decisionNoMatch.response().GetEffect())
	require.Equal(t, messagePermissionDenied, decisionNoMatch.response().GetMessage())
	require.Equal(t, allow, decisionAllow.response().GetEffect())

	// The public functions keep their results
	allowed, err := policy.Evaluate("database:read", "db1", nil)
	require.False(t, allowed)
	require.True(t, sidecarSvcAuthzTypes.IsPermissionDenied(err))

	allowed, err = policy.Evaluate("database:read", "db2", nil)
	require.True(t, allowed)
	require.NoError(t, err)

	allowed, err = policy.Evaluate("database:write", "db1", nil)
	require.False(t, allowed)
	require.NoError(t, err)
}
