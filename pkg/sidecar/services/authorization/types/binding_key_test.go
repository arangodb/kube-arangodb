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
