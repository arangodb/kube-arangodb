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
	"testing"

	"github.com/stretchr/testify/require"
)

func Test_RoleBindingKey_Injective(t *testing.T) {
	// Distinct (subject, role) pairs that collide under a plain "subject:role" format must produce
	// different keys here. ("a", "b:c") and ("a:b", "c") both yield "a:b:c" naively.
	require.NotEqual(t, RoleBindingKey("a", "b:c"), RoleBindingKey("a:b", "c"))

	// The real-world shape: root's managed role vs a user crafted to look like a prefix of root's key.
	require.NotEqual(t,
		RoleBindingKey("root", "managed:predefined:root-all"),
		RoleBindingKey("root:managed", "predefined:root-all"))
	require.NotEqual(t,
		RoleBindingKey("root", "managed:predefined:root-all"),
		RoleBindingKey("root:managed:predefined", "root-all"))

	// The same (subject, role) is stable.
	require.Equal(t, RoleBindingKey("root", "reader"), RoleBindingKey("root", "reader"))

	// No key of one subject is a prefix-with-":" of another subject's key (what the old scan relied on).
	rootKey := RoleBindingKey("root", "managed:predefined:root-all")
	require.False(t, len(rootKey) > len("root:") && rootKey[:len("root:")] == "root:")
}

func Test_LegacyRoleBindingKey(t *testing.T) {
	// Legacy "<subject>:<role>" keys migrate to the length-prefixed form, recovering the subject via the
	// (known) role, including subjects and roles that contain ':'.
	for _, tc := range []struct {
		name, key, role, want string
		ok                    bool
	}{
		{name: "simple legacy key", key: "root:admin", role: "admin", want: "4:root:admin", ok: true},
		{name: "role with colon", key: "root:managed:predefined:reader", role: "managed:predefined:reader", want: "4:root:managed:predefined:reader", ok: true},
		{name: "subject with colon", key: "a:b:c", role: "c", want: "3:a:b:c", ok: true},
		{name: "already current format is skipped", key: "4:root:admin", role: "admin", ok: false},
		{name: "current format subject with colon skipped", key: "3:a:b:c", role: "c", ok: false},
		{name: "role not a suffix is skipped", key: "root:admin", role: "other", ok: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := LegacyRoleBindingKey(tc.key, tc.role)
			require.Equal(t, tc.ok, ok)
			if tc.ok {
				require.Equal(t, tc.want, got)
				// The migrated key is in the current format and is idempotent.
				_, ok2 := LegacyRoleBindingKey(got, tc.role)
				require.False(t, ok2, "a migrated key must not migrate again")
			}
		})
	}
}
