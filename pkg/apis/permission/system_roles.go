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

package permission

import goStrings "strings"

// ManagedSystemPrefix is the reserved name prefix of the operator-managed system roles in a deployment's
// authorization sidecar. Unlike the predefined roles these are not part of the role catalog offered to
// customers: the operator creates them and binds them itself, and a customer binding must not reference
// them.
const ManagedSystemPrefix = "managed:system:"

// SystemRoleRBACSync is the system role that lets a workload sync the RBAC state (policies, roles and
// bindings) from the authorization pool service, which the authorization integration of a Pod needs to
// evaluate permissions. The operator binds the user of every ArangoPermissionToken to it.
const SystemRoleRBACSync = "rbac-sync"

// The actions that authorize the streams of the authorization pool service, one per kind of RBAC object:
// both the snapshot of the current state and the stream of its changes need the action of their kind.
const (
	ActionRBACPoolPolicy           = "rbac:PoolPolicy"
	ActionRBACPoolRole             = "rbac:PoolRole"
	ActionRBACPoolUserRoleBinding  = "rbac:PoolUserRoleBinding"
	ActionRBACPoolGroupRoleBinding = "rbac:PoolGroupRoleBinding"
)

// RBACPoolActions returns the actions a workload needs to sync the whole RBAC state.
func RBACPoolActions() []string {
	return []string{
		ActionRBACPoolPolicy,
		ActionRBACPoolRole,
		ActionRBACPoolUserRoleBinding,
		ActionRBACPoolGroupRoleBinding,
	}
}

// ManagedSystemRoleName returns the reserved sidecar object name for a system role short identifier, e.g.
// "rbac-sync" -> "managed:system:rbac-sync".
func ManagedSystemRoleName(name string) string {
	return ManagedSystemPrefix + name
}

// IsSystemRoleName reports whether an authorization role name is one of the operator-managed system roles.
func IsSystemRoleName(name string) bool {
	return goStrings.HasPrefix(name, ManagedSystemPrefix)
}
