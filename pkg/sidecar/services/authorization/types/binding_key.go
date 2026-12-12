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

import "fmt"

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
