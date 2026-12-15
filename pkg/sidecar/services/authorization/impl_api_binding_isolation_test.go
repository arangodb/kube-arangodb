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
	"github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/pool"
	sidecarSvcAuthzTypes "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/types"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
)

// mapPooler is a stubPooler backed by an in-memory item map, so listing and evaluation can be exercised
// against a known set of bindings.
type mapPooler[T pool.PoolerObject] struct {
	stubPooler[T]

	items map[string]T
}

func (m *mapPooler[T]) Items() []string {
	keys := make([]string, 0, len(m.items))
	for k := range m.items {
		keys = append(keys, k)
	}
	return keys
}

func (m *mapPooler[T]) Item(name string) (T, uint32, bool) {
	v, ok := m.items[name]
	return v, 0, ok
}

func (m *mapPooler[T]) Copy() map[string]T {
	out := make(map[string]T, len(m.items))
	for k, v := range m.items {
		out[k] = v
	}
	return out
}

func isolationAllowAll() *sidecarSvcAuthzTypes.Policy {
	return &sidecarSvcAuthzTypes.Policy{Statements: []*sidecarSvcAuthzTypes.PolicyStatement{
		{Effect: sidecarSvcAuthzTypes.Effect_Allow, Actions: []string{"*"}, Resources: []string{"*"}},
	}}
}

// Test_APIListUserRoleBindings_ExactUser verifies listing a user's bindings returns only that user's, not
// a user whose name is a colon-prefix of another user's binding key.
func Test_APIListUserRoleBindings_ExactUser(t *testing.T) {
	ctx := authenticator.WithIdentity(context.Background(), &authenticator.Identity{User: util.NewType("admin")})

	const rootRole = "managed:predefined:root-all"
	const otherRole = "managed:predefined:other"

	users := map[string]*sidecarSvcAuthzTypes.UserRoleBinding{
		userRoleBindingKey("root", rootRole):          {Role: rootRole},
		userRoleBindingKey("root:managed", otherRole): {Role: otherRole},
	}

	a := &implementation{
		policies:          &stubPooler[*sidecarSvcAuthzTypes.Policy]{},
		roles:             &stubPooler[*sidecarSvcAuthzTypes.Role]{},
		userRoleBindings:  &mapPooler[*sidecarSvcAuthzTypes.UserRoleBinding]{items: users},
		groupRoleBindings: &mapPooler[*sidecarSvcAuthzTypes.UserRoleBinding]{},
		authType:          pbImplAuthorizationV1.ConfigurationTypeAlways,
	}

	resp, err := a.APIListUserRoleBindings(ctx, &sidecarSvcAuthzDefinition.AuthorizationAPIUserRequest{User: "root"})
	require.NoError(t, err)
	require.Len(t, resp.GetBindings(), 1, "listing root must return only root's binding")
	require.Equal(t, rootRole, resp.GetBindings()[0].GetRole())

	resp2, err := a.APIListUserRoleBindings(ctx, &sidecarSvcAuthzDefinition.AuthorizationAPIUserRequest{User: "root:managed"})
	require.NoError(t, err)
	require.Len(t, resp2.GetBindings(), 1, "listing root:managed must return only its own binding")
	require.Equal(t, otherRole, resp2.GetBindings()[0].GetRole())
}

// Test_APIListGroupRoleBindings_ExactGroup is the group counterpart of the user listing test.
func Test_APIListGroupRoleBindings_ExactGroup(t *testing.T) {
	ctx := authenticator.WithIdentity(context.Background(), &authenticator.Identity{User: util.NewType("admin")})

	const adminsRole = "managed:predefined:admins-all"
	const otherRole = "managed:predefined:other"

	groups := map[string]*sidecarSvcAuthzTypes.UserRoleBinding{
		groupRoleBindingKey("admins", adminsRole):        {Role: adminsRole},
		groupRoleBindingKey("admins:managed", otherRole): {Role: otherRole},
	}

	a := &implementation{
		policies:          &stubPooler[*sidecarSvcAuthzTypes.Policy]{},
		roles:             &stubPooler[*sidecarSvcAuthzTypes.Role]{},
		userRoleBindings:  &mapPooler[*sidecarSvcAuthzTypes.UserRoleBinding]{},
		groupRoleBindings: &mapPooler[*sidecarSvcAuthzTypes.UserRoleBinding]{items: groups},
		authType:          pbImplAuthorizationV1.ConfigurationTypeAlways,
	}

	resp, err := a.APIListGroupRoleBindings(ctx, &sidecarSvcAuthzDefinition.AuthorizationAPIGroupRequest{Group: "admins"})
	require.NoError(t, err)
	require.Len(t, resp.GetBindings(), 1, "listing admins must return only admins' binding")
	require.Equal(t, adminsRole, resp.GetBindings()[0].GetRole())

	resp2, err := a.APIListGroupRoleBindings(ctx, &sidecarSvcAuthzDefinition.AuthorizationAPIGroupRequest{Group: "admins:managed"})
	require.NoError(t, err)
	require.Len(t, resp2.GetBindings(), 1, "listing admins:managed must return only its own binding")
	require.Equal(t, otherRole, resp2.GetBindings()[0].GetRole())
}

// Test_Evaluate_UserBindingExactUser verifies the live evaluation path grants a user binding only to the
// exact user, so a user named root:managed gets none of root's (allow-all) binding.
func Test_Evaluate_UserBindingExactUser(t *testing.T) {
	ctx := context.Background()
	allowAll := isolationAllowAll()
	const rootRole = "managed:predefined:root-all"

	a := &implementation{
		policies: &mapPooler[*sidecarSvcAuthzTypes.Policy]{items: map[string]*sidecarSvcAuthzTypes.Policy{"allow-all": allowAll}},
		roles:    &mapPooler[*sidecarSvcAuthzTypes.Role]{items: map[string]*sidecarSvcAuthzTypes.Role{rootRole: {Policies: []string{"allow-all"}}}},
		userRoleBindings: &mapPooler[*sidecarSvcAuthzTypes.UserRoleBinding]{items: map[string]*sidecarSvcAuthzTypes.UserRoleBinding{
			userRoleBindingKey("root", rootRole): {Role: rootRole, Scope: allowAll},
		}},
		groupRoleBindings: &mapPooler[*sidecarSvcAuthzTypes.UserRoleBinding]{},
		authType:          pbImplAuthorizationV1.ConfigurationTypeCentral,
	}

	effect := func(user string) sidecarSvcAuthzTypes.Effect {
		resp, err := a.Evaluate(ctx, &pbAuthorizationV1.AuthorizationV1PermissionRequest{
			User: util.NewType(user), Action: "database:read", Resource: "mydb",
		})
		require.NoError(t, err)
		return resp.GetEffect()
	}

	require.Equal(t, sidecarSvcAuthzTypes.Effect_Allow, effect("root"))
	require.Equal(t, sidecarSvcAuthzTypes.Effect_Deny, effect("root:managed"),
		"a user named root:managed must get none of root's bindings")
	require.Equal(t, sidecarSvcAuthzTypes.Effect_Deny, effect("root:managed:predefined"))
}

// Test_Evaluate_GroupBindingExactGroup is the group counterpart: a group binding grants access only to the
// exact group carried by the request, never one whose name is a colon-prefix of its key.
func Test_Evaluate_GroupBindingExactGroup(t *testing.T) {
	ctx := context.Background()
	allowAll := isolationAllowAll()
	const adminsRole = "managed:predefined:admins-all"

	a := &implementation{
		policies:         &mapPooler[*sidecarSvcAuthzTypes.Policy]{items: map[string]*sidecarSvcAuthzTypes.Policy{"allow-all": allowAll}},
		roles:            &mapPooler[*sidecarSvcAuthzTypes.Role]{items: map[string]*sidecarSvcAuthzTypes.Role{adminsRole: {Policies: []string{"allow-all"}}}},
		userRoleBindings: &mapPooler[*sidecarSvcAuthzTypes.UserRoleBinding]{},
		groupRoleBindings: &mapPooler[*sidecarSvcAuthzTypes.UserRoleBinding]{items: map[string]*sidecarSvcAuthzTypes.UserRoleBinding{
			groupRoleBindingKey("admins", adminsRole): {Role: adminsRole, Scope: allowAll},
		}},
		authType: pbImplAuthorizationV1.ConfigurationTypeCentral,
	}

	effect := func(group string) sidecarSvcAuthzTypes.Effect {
		resp, err := a.Evaluate(ctx, &pbAuthorizationV1.AuthorizationV1PermissionRequest{
			User: util.NewType("alice"), Roles: []string{group}, Action: "database:read", Resource: "mydb",
		})
		require.NoError(t, err)
		return resp.GetEffect()
	}

	require.Equal(t, sidecarSvcAuthzTypes.Effect_Allow, effect("admins"))
	require.Equal(t, sidecarSvcAuthzTypes.Effect_Deny, effect("admins:managed"),
		"a group named admins:managed must get none of admins' bindings")
}
