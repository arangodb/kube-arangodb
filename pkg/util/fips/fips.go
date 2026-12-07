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

// Package fips is the single project-wide source of truth for whether the process runs in Go FIPS mode.
// Callers use fips.Enabled() instead of importing crypto/fips140 directly, so the decision lives in one
// place. It is a leaf package (imports only the standard library) and therefore safe to use from any
// package, including pkg/util and the features registry, with no import cycle.
package fips

import "crypto/fips140"

// Enabled reports whether the process runs in Go FIPS mode (GODEBUG=fips140=on or fips140=only), as
// reported by crypto/fips140.Enabled(). The value is fixed for the process lifetime.
//
// This reflects the actual runtime crypto capability, which is what algorithm-selection call sites
// (content/resource-name checksums, encryption) must key off: under fips140=only the non-approved
// algorithms are refused, and the selection must also stay stable across upgrades so resource names do
// not change. It is intentionally NOT an operator policy toggle; the fips140 feature gate (whose default
// follows this value) is the overridable policy switch for behaviour that can safely diverge from the
// runtime, such as logging.
func Enabled() bool {
	return fips140.Enabled()
}
