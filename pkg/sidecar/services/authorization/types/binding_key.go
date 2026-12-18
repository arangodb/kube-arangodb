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

package types

import (
	"fmt"
	"strconv"
	goStrings "strings"
)

// RoleBindingKey returns the storage key for a role binding of the given subject (a user or a group) to
// the given role.
//
// Both the subject and the role may contain ':' - operator-managed roles are named like
// "managed:predefined:<name>" - so a plain "subject:role" key is ambiguous: it does not reveal where the
// subject ends, and two distinct pairs can collide (("a", "b:c") and ("a:b", "c") both yield "a:b:c").
// That let a binding leak to a different subject whose name is a prefix of the stored key. Length-prefixing
// the subject makes the encoding injective, so every key belongs to exactly one (subject, role) pair and a
// binding is attributable to a single subject.
func RoleBindingKey(subject, role string) string {
	return fmt.Sprintf("%d:%s:%s", len(subject), subject, role)
}

// LegacyRoleBindingKey maps a role-binding storage key written in the pre-length-prefixed
// "<subject>:<role>" format to the current length-prefixed key, given the binding's role (recovered from
// the stored value). It returns ok=false when the key is already in the current format or cannot be
// interpreted, so an upgrade migration re-keys only the stale entries.
//
// Because the legacy format is ambiguous (the whole point of the new format), a legacy subject that itself
// looks exactly like a length prefix (e.g. "2:ab", where the number equals the remaining length) cannot be
// told apart from a current key and is left untouched; such subjects are the collision case the new format
// exists to prevent and are not expected in practice.
func LegacyRoleBindingKey(key, role string) (string, bool) {
	suffix := ":" + role
	if !goStrings.HasSuffix(key, suffix) {
		return "", false
	}

	subject := goStrings.TrimSuffix(key, suffix)

	// Already current format: "<len>:<subject>:<role>" where <len> equals len(subject).
	if i := goStrings.IndexByte(subject, ':'); i > 0 {
		if n, err := strconv.Atoi(subject[:i]); err == nil && n == len(subject)-i-1 {
			return "", false
		}
	}

	newKey := RoleBindingKey(subject, role)
	if newKey == key {
		return "", false
	}

	return newKey, true
}
