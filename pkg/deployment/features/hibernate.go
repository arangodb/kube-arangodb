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
	registerFeature(hibernate)
}

var hibernate = &feature{
	name: "hibernate",
	description: "Honor spec.hibernate on an ArangoDeployment: enable maintenance mode, shut members down " +
		"group by group into the Hibernated phase, and force the deployment's platform Services and Workflows " +
		"into their hibernated form (set spec.hibernate back to false to wake up)",
	enterpriseRequired: false,
	enabledByDefault:   false,
}

// Hibernate reports the feature that drives whole-deployment hibernation from spec.hibernate.
func Hibernate() Feature {
	return hibernate
}
