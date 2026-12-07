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
	"testing"

	"github.com/stretchr/testify/require"
)

// Test_NativeSidecars_Feature verifies the native-sidecars feature's registration and gating: it is off by
// default and declares the Kubernetes 1.29+ constraint that the pod builder enforces against the discovered
// cluster version (1.29+ supported, older rejected, and an unknown version fails closed).
func Test_NativeSidecars_Feature(t *testing.T) {
	f := NativeSidecars()

	require.Equal(t, "native-sidecars", f.Name())
	require.False(t, f.EnabledByDefault(), "native-sidecars must be disabled by default")
	require.False(t, f.EnterpriseRequired(), "native-sidecars applies to both editions")
	require.EqualValues(t, ">= 1.29.0", f.KubernetesVersion())

	// Native sidecars render the sidecars as init containers, so the profile container.all template must also
	// be applied to init containers: the feature requires apply-profile-all-to-init-containers.
	require.Equal(t, []string{ProfileAllInitContainers().Name()}, f.GetDependencies())

	require.True(t, f.SupportedKubernetesVersion("1.29.0"))
	require.True(t, f.SupportedKubernetesVersion("1.33.2"))
	require.False(t, f.SupportedKubernetesVersion("1.28.9"))
	// Unknown (not-yet-discovered) cluster version must fail closed, so the feature never acts on an
	// unverified version.
	require.False(t, f.SupportedKubernetesVersion(""))
}
