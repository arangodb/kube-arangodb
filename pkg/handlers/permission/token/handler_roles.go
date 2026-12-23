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

	apiErrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	permissionApi "github.com/arangodb/kube-arangodb/pkg/apis/permission/v1alpha1"
	sharedApi "github.com/arangodb/kube-arangodb/pkg/apis/shared/v1"
	operator "github.com/arangodb/kube-arangodb/pkg/operatorV2"
	"github.com/arangodb/kube-arangodb/pkg/operatorV2/operation"
	sidecarSvcAuthzDefinition "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/definition"
)

// HandleTokenRoles resolves spec.roles into status.roles: the authorization sidecar roles the token user is
// bound to by HandleUserGroupBindings. A direct reference resolves to the sidecar role name as-is; a reference
// to an ArangoPermissionRole resolves to its sidecar role once the role is ready (the sidecar role is named
// after the ArangoPermissionRole).
func (h *handler) HandleTokenRoles(ctx context.Context, item operation.Item, extension *permissionApi.ArangoPermissionToken, st *permissionApi.ArangoPermissionTokenStatus, depl *api.ArangoDeployment, conn sidecarSvcAuthzDefinition.AuthorizationAPIClient) (bool, error) {
	var roles sharedApi.Objects

	for _, ref := range extension.Spec.Roles {
		if ref.Role.IsDirect() {
			roles = append(roles, sharedApi.Object{Name: ref.Role.GetReference()})
			continue
		}

		role, err := h.client.PermissionV1alpha1().ArangoPermissionRoles(extension.GetNamespace()).Get(ctx, ref.Role.GetReference(), meta.GetOptions{})
		if err != nil {
			if apiErrors.IsNotFound(err) {
				return false, operator.Stop("ArangoPermissionRole %s not found", ref.Role.GetReference())
			}

			return false, err
		}

		if !role.Ready() || role.Status.Role == nil {
			return false, operator.Stop("ArangoPermissionRole %s is not ready", ref.Role.GetReference())
		}

		roles = append(roles, sharedApi.NewObject(role))
	}

	if !st.Roles.Equal(roles) {
		st.Roles = roles
		return true, operator.Reconcile("Roles updated")
	}

	return false, nil
}
