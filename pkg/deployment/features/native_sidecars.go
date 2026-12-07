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

func init() {
	registerFeature(nativeSidecars)
}

var nativeSidecars = &feature{
	name: "native-sidecars",
	description: "Run the metrics exporter and the integration (central-services) sidecars as Kubernetes native sidecars " +
		"(init containers with the Always restart policy), so the ArangoDB container starts only after the integration " +
		"sidecar is ready",
	enterpriseRequired: false,
	enabledByDefault:   false,
	// Native sidecar containers (restartable init containers) are beta and enabled by default from Kubernetes
	// 1.29; startup probes on them are supported from 1.28. Gate on 1.29 so the feature is only ever used where
	// the API is available. The gate fails closed on an unknown cluster version.
	kubernetesVersion: ">= 1.29.0",
	// Native sidecars render the exporter and integration sidecars as init containers. The ArangoProfile
	// container.all template (which configures the integration sidecars) is only applied to init containers
	// when apply-profile-all-to-init-containers is enabled, so native-sidecars requires it: Enabled() returns
	// false (the feature stays off) unless apply-profile-all-to-init-containers is also enabled.
	dependencies: []Feature{ProfileAllInitContainers()},
}

// NativeSidecars reports the feature that injects the exporter and integration sidecars as Kubernetes native
// sidecars (init containers with the Always restart policy). It must additionally satisfy its Kubernetes
// version constraint for the discovered cluster (see SupportedKubernetesVersion).
func NativeSidecars() Feature {
	return nativeSidecars
}
