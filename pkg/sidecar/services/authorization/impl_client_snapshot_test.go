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
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbImplAuthorizationV1 "github.com/arangodb/kube-arangodb/integrations/authorization/v1"
	pbSharedV1 "github.com/arangodb/kube-arangodb/integrations/shared/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/apis/permission"
	sidecarSvcAuthzDefinition "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/definition"
	sidecarSvcAuthzTypes "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/types"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
)

// fakeSnapshotStream is the server side of a pool snapshot stream: it carries the caller's context and
// counts what is sent.
type fakeSnapshotStream[T any] struct {
	grpc.ServerStreamingServer[T]

	ctx context.Context
}

func (s *fakeSnapshotStream[T]) Context() context.Context { return s.ctx }

func (s *fakeSnapshotStream[T]) Send(*T) error { return nil }

// poolSnapshots are the snapshot streams of the pool service, by the action that authorizes them.
func poolSnapshots(a *implementation) map[string]func(ctx context.Context) error {
	return map[string]func(ctx context.Context) error{
		permission.ActionRBACPoolPolicy: func(ctx context.Context) error {
			return a.GetPolicy(&pbSharedV1.Empty{}, &fakeSnapshotStream[sidecarSvcAuthzDefinition.AuthorizationPoolPolicyResponse]{ctx: ctx})
		},
		permission.ActionRBACPoolRole: func(ctx context.Context) error {
			return a.GetRole(&pbSharedV1.Empty{}, &fakeSnapshotStream[sidecarSvcAuthzDefinition.AuthorizationPoolRoleResponse]{ctx: ctx})
		},
		permission.ActionRBACPoolUserRoleBinding: func(ctx context.Context) error {
			return a.GetUserRoleBinding(&pbSharedV1.Empty{}, &fakeSnapshotStream[sidecarSvcAuthzDefinition.AuthorizationPoolUserRoleBindingResponse]{ctx: ctx})
		},
		permission.ActionRBACPoolGroupRoleBinding: func(ctx context.Context) error {
			return a.GetGroupRoleBinding(&pbSharedV1.Empty{}, &fakeSnapshotStream[sidecarSvcAuthzDefinition.AuthorizationPoolGroupRoleBindingResponse]{ctx: ctx})
		},
	}
}

// snapshotTestUser is the named caller of the snapshot tests.
const snapshotTestUser = "alice"

// newSnapshotTestImpl builds an implementation in the given mode in which snapshotTestUser holds the given
// actions.
func newSnapshotTestImpl(authType pbImplAuthorizationV1.ConfigurationType, actions ...string) *implementation {
	a, policies, roles, userRoleBindings, _ := newRefreshTestImpl()
	a.authType = authType

	if len(actions) > 0 {
		allowAll := &sidecarSvcAuthzTypes.Policy{Statements: []*sidecarSvcAuthzTypes.PolicyStatement{
			{Effect: sidecarSvcAuthzTypes.Effect_Allow, Actions: []string{"*"}, Resources: []string{"*"}},
		}}

		policies.items["sync"] = &sidecarSvcAuthzTypes.Policy{Statements: []*sidecarSvcAuthzTypes.PolicyStatement{
			{Effect: sidecarSvcAuthzTypes.Effect_Allow, Actions: actions, Resources: []string{"*"}},
		}}
		roles.items["sync"] = &sidecarSvcAuthzTypes.Role{Policies: []string{"sync"}}
		userRoleBindings.items[userRoleBindingKey(snapshotTestUser, "sync")] = &sidecarSvcAuthzTypes.UserRoleBinding{Role: "sync", Scope: allowAll}
	}

	return a
}

// Test_PoolSnapshot_RequiresGrant asserts the snapshot streams of the pool service - which hand out every
// policy, role and binding - need the same rbac:Pool<Kind> grant as the stream of the changes of that kind,
// instead of being served to any authenticated caller.
func Test_PoolSnapshot_RequiresGrant(t *testing.T) {
	named := authenticator.WithIdentity(context.Background(), &authenticator.Identity{User: util.NewType(snapshotTestUser)})
	anonymous := authenticator.WithIdentity(context.Background(), &authenticator.Identity{User: util.NewType(authenticator.AnonymousUser)})
	superuser := authenticator.WithIdentity(context.Background(), &authenticator.Identity{})

	t.Run("A caller without an identity is unauthenticated", func(t *testing.T) {
		for action, snapshot := range poolSnapshots(newSnapshotTestImpl(pbImplAuthorizationV1.ConfigurationTypeCentral)) {
			require.Equal(t, codes.Unauthenticated, status.Code(snapshot(context.Background())), action)
		}
	})

	t.Run("An authenticated caller without the grant is denied", func(t *testing.T) {
		for action, snapshot := range poolSnapshots(newSnapshotTestImpl(pbImplAuthorizationV1.ConfigurationTypeCentral)) {
			require.Equal(t, codes.PermissionDenied, status.Code(snapshot(named)), action)
		}
	})

	t.Run("A grant for another action does not open the snapshots", func(t *testing.T) {
		for action, snapshot := range poolSnapshots(newSnapshotTestImpl(pbImplAuthorizationV1.ConfigurationTypeCentral, "rbac:ListPolicy", "meta:*")) {
			require.Equal(t, codes.PermissionDenied, status.Code(snapshot(named)), action)
		}
	})

	t.Run("Each snapshot is opened by the action of its kind only", func(t *testing.T) {
		for _, granted := range permission.RBACPoolActions() {
			for action, snapshot := range poolSnapshots(newSnapshotTestImpl(pbImplAuthorizationV1.ConfigurationTypeCentral, granted)) {
				if action == granted {
					require.NoError(t, snapshot(named), "%s must open its own snapshot", granted)
				} else {
					require.Equal(t, codes.PermissionDenied, status.Code(snapshot(named)), "%s must not open the snapshot of %s", granted, action)
				}
			}
		}
	})

	t.Run("The sync actions open every snapshot", func(t *testing.T) {
		for action, snapshot := range poolSnapshots(newSnapshotTestImpl(pbImplAuthorizationV1.ConfigurationTypeCentral, permission.RBACPoolActions()...)) {
			require.NoError(t, snapshot(named), action)
		}
	})

	t.Run("A superuser is allowed", func(t *testing.T) {
		for action, snapshot := range poolSnapshots(newSnapshotTestImpl(pbImplAuthorizationV1.ConfigurationTypeCentral)) {
			require.NoError(t, snapshot(superuser), action)
		}
	})

	t.Run("Permissive mode logs instead of denying, as for the change streams", func(t *testing.T) {
		for action, snapshot := range poolSnapshots(newSnapshotTestImpl(pbImplAuthorizationV1.ConfigurationTypeCentralPermissive)) {
			require.NoError(t, snapshot(named), action)
			require.NoError(t, snapshot(anonymous), action)
		}
	})
}
