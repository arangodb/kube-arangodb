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
	"testing"

	"github.com/stretchr/testify/require"

	pbAuthorizationV1 "github.com/arangodb/kube-arangodb/integrations/authorization/v1/definition"
	sidecarSvcAuthzTypes "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/types"
	"github.com/arangodb/kube-arangodb/pkg/util"
)

func allowAllPolicy() *sidecarSvcAuthzTypes.Policy {
	return &sidecarSvcAuthzTypes.Policy{Statements: []*sidecarSvcAuthzTypes.PolicyStatement{
		{Effect: sidecarSvcAuthzTypes.Effect_Allow, Actions: []string{"*"}, Resources: []string{"*"}},
	}}
}

// Test_ExtractGroups_UserBindingExactSubject verifies a user binding is resolved only for the exact user
// it was created for. root's operator-managed allow-all binding is stored under a key that contains
// colons; a user whose name is a colon-prefix of that key (e.g. "root:managed") must inherit none of it.
func Test_ExtractGroups_UserBindingExactSubject(t *testing.T) {
	allowAll := allowAllPolicy()
	const rootRole = "managed:predefined:root-all"

	policies := map[string]*sidecarSvcAuthzTypes.Policy{"allow-all": allowAll}
	roles := map[string]*sidecarSvcAuthzTypes.Role{rootRole: {Policies: []string{"allow-all"}}}
	userBindings := map[string]*sidecarSvcAuthzTypes.UserRoleBinding{
		sidecarSvcAuthzTypes.RoleBindingKey("root", rootRole): {Role: rootRole, Scope: allowAll},
	}

	c := newCache(policies, roles, userBindings, map[string]*sidecarSvcAuthzTypes.UserRoleBinding{})

	req := func(user string) *pbAuthorizationV1.AuthorizationV1PermissionRequest {
		return &pbAuthorizationV1.AuthorizationV1PermissionRequest{
			User: util.NewType(user), Action: "database:read", Resource: "mydb",
		}
	}

	effect := func(user string) sidecarSvcAuthzTypes.Effect {
		resp, err := c.extractGroups(user, nil).Evaluate(req(user))
		require.NoError(t, err)
		return resp.GetEffect()
	}

	require.Equal(t, sidecarSvcAuthzTypes.Effect_Allow, effect("root"),
		"root must keep its own allow-all binding")
	require.Equal(t, sidecarSvcAuthzTypes.Effect_Deny, effect("root:managed"),
		"a user named root:managed must inherit none of root's bindings")
	require.Equal(t, sidecarSvcAuthzTypes.Effect_Deny, effect("root:managed:predefined"),
		"a user named root:managed:predefined must inherit none of root's bindings")
}

// Test_ExtractGroups_GroupBindingExactSubject is the group counterpart: a group binding is resolved only
// for the exact group it was created for, never a group whose name is a colon-prefix of its key.
func Test_ExtractGroups_GroupBindingExactSubject(t *testing.T) {
	allowAll := allowAllPolicy()
	const adminRole = "managed:predefined:admins-all"

	policies := map[string]*sidecarSvcAuthzTypes.Policy{"allow-all": allowAll}
	roles := map[string]*sidecarSvcAuthzTypes.Role{adminRole: {Policies: []string{"allow-all"}}}
	groupBindings := map[string]*sidecarSvcAuthzTypes.UserRoleBinding{
		sidecarSvcAuthzTypes.RoleBindingKey("admins", adminRole): {Role: adminRole, Scope: allowAll},
	}

	c := newCache(policies, roles, map[string]*sidecarSvcAuthzTypes.UserRoleBinding{}, groupBindings)

	req := &pbAuthorizationV1.AuthorizationV1PermissionRequest{
		User: util.NewType("alice"), Action: "database:read", Resource: "mydb",
	}

	effect := func(group string) sidecarSvcAuthzTypes.Effect {
		resp, err := c.extractGroups("alice", []string{group}).Evaluate(req)
		require.NoError(t, err)
		return resp.GetEffect()
	}

	require.Equal(t, sidecarSvcAuthzTypes.Effect_Allow, effect("admins"),
		"a member of admins must get the admins binding")
	require.Equal(t, sidecarSvcAuthzTypes.Effect_Deny, effect("admins:managed"),
		"a group named admins:managed must inherit none of admins' bindings")
}
