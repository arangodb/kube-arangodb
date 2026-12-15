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
	"sort"

	sidecarSvcAuthzTypes "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/types"
	"github.com/arangodb/kube-arangodb/pkg/util"
)

type cachedRole struct {
	policies []string
}

func newCache(policies map[string]*sidecarSvcAuthzTypes.Policy, roles map[string]*sidecarSvcAuthzTypes.Role, userRoleBindings map[string]*sidecarSvcAuthzTypes.UserRoleBinding, groupRoleBindings map[string]*sidecarSvcAuthzTypes.UserRoleBinding) internalCache {
	parsedPolicies := make(map[string]*Policy, len(policies))

	for name, policy := range policies {
		p, err := NewPolicy(policy)
		if err != nil {
			logger.Err(err).Str("name", name).Warn("Failed to create policy")
			continue
		}

		parsedPolicies[name] = &p
	}

	parsedRoles := make(map[string]cachedRole)

	for name, role := range roles {
		if role == nil {
			continue
		}

		cr := cachedRole{}

		cr.policies = append(cr.policies, role.Policies...)

		cr.policies = util.UniqueList(cr.policies)
		sort.Strings(cr.policies)

		parsedRoles[name] = cr
	}

	return internalCache{
		roles:             parsedRoles,
		policies:          parsedPolicies,
		userRoleBindings:  userRoleBindings,
		groupRoleBindings: groupRoleBindings,
	}
}

type internalCache struct {
	roles             map[string]cachedRole
	policies          map[string]*Policy
	userRoleBindings  map[string]*sidecarSvcAuthzTypes.UserRoleBinding
	groupRoleBindings map[string]*sidecarSvcAuthzTypes.UserRoleBinding
}

// extractGroups resolves the scoped policies granting access to a request: the roles bound directly to
// the user, unioned with the roles bound to each group the request's token carries (its JWT groups
// claim). Group bindings live in a dedicated pool keyed groupName:role and are added under their own key
// so they augment - never replace - the user's direct bindings.
func (c *internalCache) extractGroups(user string, groups []string) ScopedPolicies {
	if c == nil {
		return nil
	}

	result := make(ScopedPolicies)

	// Resolve roles from user bindings
	if user != "" {
		for key, binding := range c.userRoleBindings {
			if binding == nil {
				continue
			}
			// Match on the exact (user, role) key rather than a "user:" prefix: role names may contain
			// ':', so a prefix scan would also apply bindings of a different user whose name is a prefix
			// of this key (e.g. user "root:managed" inheriting "root"'s allow-all binding).
			if key != sidecarSvcAuthzTypes.RoleBindingKey(user, binding.GetRole()) {
				continue
			}
			scope := binding.GetScope()
			if scope == nil {
				continue
			}
			p, err := NewPolicy(scope)
			if err != nil {
				continue
			}
			c.resolveGroupAs(binding.GetRole(), binding.GetRole(), &p, result)
		}
	}

	// Resolve roles from group bindings for each group carried by the request
	for _, group := range groups {
		if group == "" {
			continue
		}
		for key, binding := range c.groupRoleBindings {
			if binding == nil {
				continue
			}
			// Match on the exact (group, role) key rather than a "group:" prefix (role names may contain
			// ':'), so a binding never applies to a different group whose name is a prefix of this key.
			if key != sidecarSvcAuthzTypes.RoleBindingKey(group, binding.GetRole()) {
				continue
			}
			scope := binding.GetScope()
			if scope == nil {
				continue
			}
			p, err := NewPolicy(scope)
			if err != nil {
				continue
			}
			c.resolveGroupAs(key, binding.GetRole(), &p, result)
		}
	}

	return result
}

// resolveGroupAs resolves the role named roleName with the given scope and stores the result under
// resultKey, so callers can key user bindings by role name and group bindings by their unique storage key.
func (c *internalCache) resolveGroupAs(resultKey, roleName string, scope *Policy, result ScopedPolicies) {
	if _, exists := result[resultKey]; exists {
		return
	}

	g, ok := c.roles[roleName]
	if !ok || scope == nil {
		return
	}

	sp := ScopedPolicy{Scope: scope}

	for _, policyName := range g.policies {
		if p, ok := c.policies[policyName]; ok {
			sp.Policies = append(sp.Policies, p)
		}
	}

	result[resultKey] = sp
}
