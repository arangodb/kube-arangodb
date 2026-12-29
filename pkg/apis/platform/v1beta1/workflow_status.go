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

package v1beta1

import (
	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	sharedApi "github.com/arangodb/kube-arangodb/pkg/apis/shared/v1"
)

type ArangoPlatformWorkflowStatus struct {
	// Chart keeps the Deployment Reference
	Deployment *sharedApi.Object `json:"deployment,omitempty"`

	// Chart keeps the Chart Reference
	Chart *sharedApi.Object `json:"chart,omitempty"`

	// Conditions specific to the entire service
	// +doc/type: api.Conditions
	Conditions api.ConditionList `json:"conditions,omitempty"`

	// Values keeps the values of the Workflow
	Values sharedApi.Any `json:"values,omitempty,omitzero"`

	// ChartInfo keeps the info about Chart
	ChartInfo *ChartStatusInfo `json:"chartInfo,omitempty"`

	// Release keeps the release status
	Release *ArangoPlatformWorkflowStatusRelease `json:"release,omitempty"`

	// Created defines if the release was installed, upgraded or discovered by the Workflow, so it is uninstalled
	// together with it. It is false for a release which existed before the Workflow, until the Workflow upgrades it.
	Created *bool `json:"created,omitempty"`
}
