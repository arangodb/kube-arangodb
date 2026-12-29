//
// DISCLAIMER
//
// Copyright 2024-2026 ArangoDB GmbH, Cologne, Germany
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

package v1beta1

import api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"

const (
	ChartFoundCondition      api.ConditionType = "ChartFound"
	DeploymentFoundCondition api.ConditionType = "DeploymentFound"
	RouteFoundCondition      api.ConditionType = "RouteFound"
	SpecValidCondition       api.ConditionType = "SpecValid"
	ReleaseReadyCondition    api.ConditionType = "ReleaseReady"
	DiscoveredCondition      api.ConditionType = "Discovered"
	HibernatingCondition     api.ConditionType = "Hibernating"
	HibernatedCondition      api.ConditionType = "Hibernated"
	ReadyCondition           api.ConditionType = "Ready"

	// RequirementsFulfilledCondition indicates that the chart's reserved platform requirements
	// (the ArangoDB and Operator version constraints from its platform.yml) are satisfied.
	RequirementsFulfilledCondition api.ConditionType = "RequirementsFulfilled"

	// ConfigurationValidCondition indicates that the chart renders with the values of the release.
	ConfigurationValidCondition api.ConditionType = "ConfigurationValid"

	// InstalledCondition indicates that the release is installed, or upgraded, with the current chart and values.
	InstalledCondition api.ConditionType = "Installed"
)
