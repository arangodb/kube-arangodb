//
// DISCLAIMER
//
// Copyright 2016-2026 ArangoDB GmbH, Cologne, Germany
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

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
	core "k8s.io/api/core/v1"

	"github.com/arangodb/kube-arangodb/pkg/util"
)

// Test_BindFlags_Environment checks that the environment variable of a feature wins over its default. A sidecar gets the
// features of the operator this way, also the ones which are enabled by default and disabled in the operator.
func Test_BindFlags_Environment(t *testing.T) {
	var disabled Feature

	Iterate(func(_ string, feature Feature) {
		if disabled == nil && !feature.EnabledByDefault() {
			disabled = feature
		}
	})
	require.NotNil(t, disabled)

	enabled := SchedulerV2Workflow()
	require.True(t, enabled.EnabledByDefault())

	for name, tc := range map[string]struct {
		feature Feature
		value   string

		expected bool
	}{
		"Enabled by default":                        {feature: enabled, expected: true},
		"Enabled by default, enabled":               {feature: enabled, value: Enabled, expected: true},
		"Enabled by default, disabled":              {feature: enabled, value: Disabled},
		"Enabled by default, with an invalid value": {feature: enabled, value: "invalid", expected: true},
		"Disabled by default":                       {feature: disabled},
		"Disabled by default, enabled":              {feature: disabled, value: Enabled, expected: true},
		"Disabled by default, disabled":             {feature: disabled, value: Disabled},
	} {
		t.Run(name, func(t *testing.T) {
			// Restore the defaults once the environment variable is gone
			t.Cleanup(func() {
				require.NoError(t, BindFlags(&cobra.Command{}))
			})

			t.Setenv(util.NormalizeEnv(GetFeatureArgName(tc.feature.Name())), tc.value)

			require.NoError(t, BindFlags(&cobra.Command{}))
			require.Equal(t, tc.expected, *tc.feature.EnabledPointer())
		})
	}
}

// Test_EnabledEnvs checks the environment variables the operator passes to a sidecar. The sidecar has no other source
// of the features if it is injected by a profile.
func Test_EnabledEnvs(t *testing.T) {
	var disabled Feature

	Iterate(func(_ string, feature Feature) {
		if disabled == nil && !feature.EnabledByDefault() {
			disabled = feature
		}
	})
	require.NotNil(t, disabled)

	enabled := SchedulerV2Workflow()
	require.True(t, enabled.EnabledByDefault())

	t.Cleanup(func() {
		require.NoError(t, BindFlags(&cobra.Command{}))
	})

	env := func(feature Feature, value string) core.EnvVar {
		return core.EnvVar{Name: util.NormalizeEnv(GetFeatureArgName(feature.Name())), Value: value}
	}

	for name, tc := range map[string]struct {
		feature Feature
		enabled bool

		expected []core.EnvVar
	}{
		"Enabled by default":           {feature: enabled, enabled: true, expected: []core.EnvVar{env(enabled, Enabled)}},
		"Enabled by default, disabled": {feature: enabled, expected: []core.EnvVar{env(enabled, Disabled)}},
		"Disabled by default":          {feature: disabled},
		"Disabled by default, enabled": {feature: disabled, enabled: true, expected: []core.EnvVar{env(disabled, Enabled)}},
	} {
		t.Run(name, func(t *testing.T) {
			*tc.feature.EnabledPointer() = tc.enabled

			require.Equal(t, tc.expected, EnabledEnvs(tc.feature))
		})
	}
}
