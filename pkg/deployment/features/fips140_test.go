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

package features

import (
	"crypto/fips140"
	"testing"

	"github.com/stretchr/testify/require"
)

// Test_FIPS140_Feature verifies the fips140 feature's registration and that its default tracks the Go
// runtime FIPS mode, so other compliance features can base their default on it.
func Test_FIPS140_Feature(t *testing.T) {
	f := FIPS140()

	require.Equal(t, "fips140", f.Name())
	require.False(t, f.EnterpriseRequired(), "fips140 applies to both editions")
	// The default must follow the Go runtime FIPS mode (GODEBUG=fips140=only), not a fixed value.
	require.Equal(t, fips140.Enabled(), f.EnabledByDefault())
	require.Equal(t, fips140.Enabled(), f.Enabled(), "a command which does not bind the flags follows the runtime")
}
