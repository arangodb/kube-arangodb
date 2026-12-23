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

package token

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	permissionApi "github.com/arangodb/kube-arangodb/pkg/apis/permission/v1alpha1"
	sharedApi "github.com/arangodb/kube-arangodb/pkg/apis/shared/v1"
	"github.com/arangodb/kube-arangodb/pkg/generated/clientset/versioned/fake"
	operator "github.com/arangodb/kube-arangodb/pkg/operatorV2"
	"github.com/arangodb/kube-arangodb/pkg/operatorV2/operation"
)

// Test_HandleTokenRoles asserts spec.roles are resolved into status.roles (the sidecar roles HandleUserGroupBindings
// binds the token user to): a ready ArangoPermissionRole resolves to its sidecar role, a direct reference resolves
// as-is, and a missing or not ready role stops the handler without binding anything.
func Test_HandleTokenRoles(t *testing.T) {
	const ns = "test"

	role := func(name string, ready bool) *permissionApi.ArangoPermissionRole {
		r := &permissionApi.ArangoPermissionRole{
			ObjectMeta: meta.ObjectMeta{Name: name, Namespace: ns, UID: types.UID("uid-" + name)},
		}
		if ready {
			r.Status.Role = &sharedApi.Object{Name: name}
			r.Status.Conditions.Update(permissionApi.ReadyCondition, true, "Ready", "Ready")
		}
		return r
	}

	token := func(refs ...permissionApi.ArangoPermissionBindingRef) *permissionApi.ArangoPermissionToken {
		tok := &permissionApi.ArangoPermissionToken{ObjectMeta: meta.ObjectMeta{Name: "token", Namespace: ns}}
		for i := range refs {
			tok.Spec.Roles = append(tok.Spec.Roles, permissionApi.ArangoPermissionScopedBindingRef{Role: &refs[i]})
		}
		return tok
	}

	handle := func(h *handler, tok *permissionApi.ArangoPermissionToken, st *permissionApi.ArangoPermissionTokenStatus) (bool, error) {
		return h.HandleTokenRoles(context.Background(), operation.Item{}, tok, st, nil, nil)
	}

	t.Run("Ready and direct roles are resolved", func(t *testing.T) {
		h := &handler{client: fake.NewSimpleClientset(role("viewer", true))}
		tok := token(permissionApi.ArangoPermissionBindingRef{Name: "viewer"}, permissionApi.ArangoPermissionBindingRef{Direct: "managed:predefined:coredb-reader"})

		var st permissionApi.ArangoPermissionTokenStatus

		changed, err := handle(h, tok, &st)
		require.True(t, changed)
		require.True(t, operator.IsReconcile(err))
		require.Len(t, st.Roles, 2)
		require.Equal(t, "viewer", st.Roles[0].GetName())
		require.Equal(t, "managed:predefined:coredb-reader", st.Roles[1].GetName())

		// A second pass is a no-op
		changed, err = handle(h, tok, &st)
		require.False(t, changed)
		require.NoError(t, err)
	})

	t.Run("Missing role stops the handler", func(t *testing.T) {
		h := &handler{client: fake.NewSimpleClientset()}

		var st permissionApi.ArangoPermissionTokenStatus

		changed, err := handle(h, token(permissionApi.ArangoPermissionBindingRef{Name: "missing"}), &st)
		require.False(t, changed)
		require.True(t, operator.IsStop(err))
		require.Empty(t, st.Roles)
	})

	t.Run("Not ready role stops the handler", func(t *testing.T) {
		h := &handler{client: fake.NewSimpleClientset(role("pending", false))}

		var st permissionApi.ArangoPermissionTokenStatus

		changed, err := handle(h, token(permissionApi.ArangoPermissionBindingRef{Name: "pending"}), &st)
		require.False(t, changed)
		require.True(t, operator.IsStop(err))
		require.Empty(t, st.Roles)
	})

	t.Run("Removed roles are dropped", func(t *testing.T) {
		h := &handler{client: fake.NewSimpleClientset()}

		st := permissionApi.ArangoPermissionTokenStatus{Roles: sharedApi.Objects{{Name: "viewer"}}}

		changed, err := handle(h, token(), &st)
		require.True(t, changed)
		require.True(t, operator.IsReconcile(err))
		require.Empty(t, st.Roles)
	})
}
