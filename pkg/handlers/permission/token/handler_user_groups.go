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

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	"github.com/arangodb/kube-arangodb/pkg/apis/permission"
	permissionApi "github.com/arangodb/kube-arangodb/pkg/apis/permission/v1alpha1"
	operator "github.com/arangodb/kube-arangodb/pkg/operatorV2"
	"github.com/arangodb/kube-arangodb/pkg/operatorV2/operation"
	sidecarSvcAuthzDefinition "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/definition"
	sidecarSvcAuthzTypes "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/types"
)

// rbacSyncScope is the scope of a token's binding to the RBAC sync system role: the pool actions only.
func rbacSyncScope() *sidecarSvcAuthzTypes.Policy {
	return &sidecarSvcAuthzTypes.Policy{
		Statements: []*sidecarSvcAuthzTypes.PolicyStatement{
			{
				Effect:    sidecarSvcAuthzTypes.Effect_Allow,
				Actions:   permission.RBACPoolActions(),
				Resources: []string{"*"},
			},
		},
	}
}

// bindingScopeHash returns the hash of a binding scope as the sidecar stores it: a missing scope is bound as an
// empty one, and the pool cleans (sorts and de-duplicates the actions and resources of) every scope it writes.
// Comparing these hashes avoids replacing a scope that only differs in the order or duplication of entries.
func bindingScopeHash(scope *sidecarSvcAuthzTypes.Policy) (string, error) {
	if scope == nil {
		scope = &sidecarSvcAuthzTypes.Policy{}
	}

	c := proto.Clone(scope).(*sidecarSvcAuthzTypes.Policy)
	if err := c.Clean(); err != nil {
		return "", err
	}

	return c.Hash(), nil
}

// HandleUserGroupBindings attaches/detaches groups to the user via the sidecar
// UserRoleBinding API. Groups come from resolved spec.roles (external roles)
// and the managed group (from spec.policy). Each group is bound to the user
// with its scope from the token spec; the scope of an existing binding is
// replaced when it differs from the desired one.
func (h *handler) HandleUserGroupBindings(ctx context.Context, item operation.Item, extension *permissionApi.ArangoPermissionToken, st *permissionApi.ArangoPermissionTokenStatus, depl *api.ArangoDeployment, conn sidecarSvcAuthzDefinition.AuthorizationAPIClient) (bool, error) {
	if st.User == nil {
		return false, nil
	}

	userName := st.User.GetName()

	// Build desired group set from resolved roles + managed group, each with its
	// scope boundary. The scope is carried on the user-role binding (the role's own
	// scope is deprecated and ignored during evaluation).
	scopeByRole := make(map[string]*sidecarSvcAuthzTypes.Policy)
	for _, ref := range extension.Spec.Roles {
		scope, err := h.renderBindingScope(ctx, extension.GetNamespace(), ref.Scope)
		if err != nil {
			logger.Err(err).Warn("Failed to render role binding scope")
			return false, err
		}
		scopeByRole[ref.Role.GetReference()] = scope
	}

	desired := make(map[string]*sidecarSvcAuthzTypes.Policy)

	for _, roleRef := range st.Roles {
		desired[roleRef.GetName()] = scopeByRole[roleRef.GetName()]
	}

	if st.Role != nil {
		scope, err := h.renderScope(extension.Spec.Scope)
		if err != nil {
			logger.Err(err).Warn("Failed to render managed role scope")
			return false, err
		}
		desired[st.Role.GetName()] = scope
	}

	// Every token is bound to the RBAC sync system role: the authorization integration of the Pod carrying
	// the token evaluates permissions on a copy of the RBAC state it syncs from the pool service with this
	// token, whatever the token is otherwise allowed to do. The binding scope is limited to the sync
	// actions, so the token gains nothing else through it.
	desired[permission.ManagedSystemRoleName(permission.SystemRoleRBACSync)] = rbacSyncScope()

	// Get current bindings for this user
	currentBindings, err := conn.APIListUserRoleBindings(ctx, &sidecarSvcAuthzDefinition.AuthorizationAPIUserRequest{
		User: userName,
	})
	if err != nil {
		if status.Code(err) != codes.NotFound {
			logger.Err(err).Warn("Failed to list user group bindings")
			return false, err
		}
	}

	current := make(map[string]*sidecarSvcAuthzTypes.Policy)
	if currentBindings != nil {
		for _, b := range currentBindings.GetBindings() {
			current[b.GetRole()] = b.GetScope()
		}
	}

	changed := false

	// Attach missing groups
	for groupName, scope := range desired {
		if currentScope, ok := current[groupName]; ok {
			// Already bound: replace the scope if it changed
			desiredHash, err := bindingScopeHash(scope)
			if err != nil {
				return false, err
			}

			currentHash, err := bindingScopeHash(currentScope)
			if err != nil {
				return false, err
			}

			if desiredHash == currentHash {
				continue
			}

			if scope == nil {
				scope = &sidecarSvcAuthzTypes.Policy{}
			}

			logger.Str("user", userName).Str("group", groupName).Info("Replacing group scope of user")

			if _, err := conn.APIReplaceUserRoleScope(ctx, &sidecarSvcAuthzDefinition.AuthorizationAPIUserRoleBindingRequest{
				User:  userName,
				Role:  groupName,
				Scope: scope,
			}); err != nil {
				if status.Code(err) != codes.NotFound {
					logger.Err(err).Str("group", groupName).Warn("Failed to replace group scope of user")
					return false, err
				}
			}

			changed = true
			continue
		}

		if scope == nil {
			scope = &sidecarSvcAuthzTypes.Policy{}
		}

		logger.Str("user", userName).Str("group", groupName).Info("Attaching group to user")

		_, err := conn.APIAssignUserRole(ctx, &sidecarSvcAuthzDefinition.AuthorizationAPIUserRoleBindingRequest{
			User:  userName,
			Role:  groupName,
			Scope: scope,
		})
		if err != nil {
			if status.Code(err) != codes.AlreadyExists {
				logger.Err(err).Str("group", groupName).Warn("Failed to attach group to user")
				return false, err
			}
		}

		changed = true
	}

	// Detach groups that are no longer desired
	for groupName := range current {
		if _, ok := desired[groupName]; ok {
			continue
		}

		logger.Str("user", userName).Str("group", groupName).Info("Detaching group from user")

		_, err := conn.APIRemoveUserRole(ctx, &sidecarSvcAuthzDefinition.AuthorizationAPIUserRoleRequest{
			User: userName,
			Role: groupName,
		})
		if err != nil {
			if status.Code(err) != codes.NotFound {
				logger.Err(err).Str("group", groupName).Warn("Failed to detach group from user")
				return false, err
			}
		}

		changed = true
	}

	if changed {
		return true, operator.Reconcile("User group bindings updated")
	}

	return false, nil
}
