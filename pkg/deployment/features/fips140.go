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

import "crypto/fips140"

func init() {
	registerFeature(fips140Feature)
}

var fips140Feature = &feature{
	name: "fips140",
	description: "Operate in FIPS 140 mode: prefer FIPS-approved algorithms and NIST-compatible behaviour. " +
		"Enabled by default when the Go runtime FIPS mode (GODEBUG=fips140=only) is active, and can be forced on or off with the feature flag",
	enterpriseRequired: false,
	// Default tracks the Go runtime FIPS mode: when the binary runs under GODEBUG=fips140=only the feature is
	// on unless explicitly disabled, and off otherwise unless explicitly enabled. Evaluated at init; the
	// runtime FIPS mode is fixed for the process lifetime.
	enabledByDefault: fips140.Enabled(),
}

// FIPS140 reports the feature that puts the operator into FIPS 140 mode. Its default follows the Go runtime
// FIPS mode (crypto/fips140.Enabled(), i.e. GODEBUG=fips140=only); the feature flag overrides it. Other
// compliance features (e.g. nist-compatible-logging) base their own default on this feature.
func FIPS140() Feature {
	return fips140Feature
}
