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
	"google.golang.org/grpc"

	"github.com/arangodb/kube-arangodb/pkg/apis/permission"
	permissionApi "github.com/arangodb/kube-arangodb/pkg/apis/permission/v1alpha1"
	sharedApi "github.com/arangodb/kube-arangodb/pkg/apis/shared/v1"
	operator "github.com/arangodb/kube-arangodb/pkg/operatorV2"
	"github.com/arangodb/kube-arangodb/pkg/operatorV2/operation"
	sidecarSvcAuthzDefinition "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/definition"
	sidecarSvcAuthzTypes "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/types"
)

// fakeBindingsClient is an in-memory view of the user-role bindings of the authorization sidecar. The
// embedded nil interface makes any other method panic, so the test fails loudly if the handler starts
// calling something else.
type fakeBindingsClient struct {
	sidecarSvcAuthzDefinition.AuthorizationAPIClient

	// bindings maps a role to the scope a user is bound to it with.
	bindings map[string]*sidecarSvcAuthzTypes.Policy

	writes int
}

func (f *fakeBindingsClient) APIListUserRoleBindings(_ context.Context, _ *sidecarSvcAuthzDefinition.AuthorizationAPIUserRequest, _ ...grpc.CallOption) (*sidecarSvcAuthzDefinition.AuthorizationAPIUserRoleBindingListResponse, error) {
	var out []*sidecarSvcAuthzTypes.UserRoleBinding
	for role, scope := range f.bindings {
		out = append(out, &sidecarSvcAuthzTypes.UserRoleBinding{Role: role, Scope: scope})
	}

	return &sidecarSvcAuthzDefinition.AuthorizationAPIUserRoleBindingListResponse{Bindings: out}, nil
}

func (f *fakeBindingsClient) APIAssignUserRole(_ context.Context, in *sidecarSvcAuthzDefinition.AuthorizationAPIUserRoleBindingRequest, _ ...grpc.CallOption) (*sidecarSvcAuthzDefinition.AuthorizationAPIUserRoleBindingResponse, error) {
	f.writes++
	f.bindings[in.GetRole()] = in.GetScope()

	return &sidecarSvcAuthzDefinition.AuthorizationAPIUserRoleBindingResponse{}, nil
}

func (f *fakeBindingsClient) APIRemoveUserRole(_ context.Context, in *sidecarSvcAuthzDefinition.AuthorizationAPIUserRoleRequest, _ ...grpc.CallOption) (*sidecarSvcAuthzDefinition.AuthorizationAPIUserRoleBindingResponse, error) {
	f.writes++
	delete(f.bindings, in.GetRole())

	return &sidecarSvcAuthzDefinition.AuthorizationAPIUserRoleBindingResponse{}, nil
}

// Test_HandleUserGroupBindings_RBACSync asserts the user of every permission token is bound to the RBAC
// sync system role - whatever the token itself grants - with a scope limited to the sync actions, so the
// authorization integration of the Pod carrying the token can sync the RBAC state it evaluates on.
func Test_HandleUserGroupBindings_RBACSync(t *testing.T) {
	syncRole := permission.ManagedSystemRoleName(permission.SystemRoleRBACSync)

	handle := func(f *fakeBindingsClient, st *permissionApi.ArangoPermissionTokenStatus) (bool, error) {
		return (&handler{}).HandleUserGroupBindings(context.Background(), operation.Item{}, &permissionApi.ArangoPermissionToken{}, st, nil, f)
	}

	withUser := func() *permissionApi.ArangoPermissionTokenStatus {
		return &permissionApi.ArangoPermissionTokenStatus{User: &sharedApi.Object{Name: "token-user"}}
	}

	t.Run("a token without any policy or role is bound to the sync role", func(t *testing.T) {
		f := &fakeBindingsClient{bindings: map[string]*sidecarSvcAuthzTypes.Policy{}}

		changed, err := handle(f, withUser())
		require.True(t, changed)
		require.True(t, operator.IsReconcile(err))

		require.Len(t, f.bindings, 1)
		scope, ok := f.bindings[syncRole]
		require.True(t, ok, "the token user must be bound to %s", syncRole)

		// The binding lets the sync actions through and nothing else.
		require.Len(t, scope.GetStatements(), 1)
		require.Equal(t, sidecarSvcAuthzTypes.Effect_Allow, scope.GetStatements()[0].GetEffect())
		require.ElementsMatch(t, permission.RBACPoolActions(), scope.GetStatements()[0].GetActions())
	})

	t.Run("idempotent - no writes once bound", func(t *testing.T) {
		f := &fakeBindingsClient{bindings: map[string]*sidecarSvcAuthzTypes.Policy{}}

		_, _ = handle(f, withUser())
		f.writes = 0

		changed, err := handle(f, withUser())
		require.False(t, changed)
		require.NoError(t, err)
		require.Equal(t, 0, f.writes)
	})

	t.Run("the sync binding is kept while a stale role is detached", func(t *testing.T) {
		f := &fakeBindingsClient{bindings: map[string]*sidecarSvcAuthzTypes.Policy{
			syncRole:     rbacSyncScope(),
			"stale-role": {},
		}}

		changed, err := handle(f, withUser())
		require.True(t, changed)
		require.True(t, operator.IsReconcile(err))

		require.Len(t, f.bindings, 1)
		require.Contains(t, f.bindings, syncRole)
	})

	t.Run("a token without a user yet is left alone", func(t *testing.T) {
		f := &fakeBindingsClient{bindings: map[string]*sidecarSvcAuthzTypes.Policy{}}

		changed, err := handle(f, &permissionApi.ArangoPermissionTokenStatus{})
		require.False(t, changed)
		require.NoError(t, err)
		require.Empty(t, f.bindings)
	})
}
