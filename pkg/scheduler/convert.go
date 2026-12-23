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

package scheduler

import (
	"encoding/json"

	schedulerApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1"
	schedulerApiv1beta1 "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

// The ArangoProfile resource is served as scheduler.arangodb.com/v1, while the templates rendered into
// pods (and embedded in the ArangoDeployment and the scheduler resources) still use the v1beta1 types.
// Both versions have the same schema, so a template converts losslessly through its JSON form.

// ProfileTemplateToV1 converts a v1beta1 ProfileTemplate into the v1 ArangoProfile template.
func ProfileTemplateToV1(in *schedulerApiv1beta1.ProfileTemplate) (*schedulerApi.ProfileTemplate, error) {
	if in == nil {
		return nil, nil
	}

	return convertJSON[schedulerApi.ProfileTemplate](in)
}

// ProfileAcceptedTemplateFromV1 converts the accepted template of a v1 ArangoProfile into the v1beta1 type
// used to render pods.
func ProfileAcceptedTemplateFromV1(in schedulerApi.ProfileAcceptedTemplate) (schedulerApiv1beta1.ProfileAcceptedTemplate, error) {
	out, err := convertJSON[schedulerApiv1beta1.ProfileAcceptedTemplate](in)
	if err != nil {
		return schedulerApiv1beta1.ProfileAcceptedTemplate{}, err
	}

	return *out, nil
}

func convertJSON[OUT any](in any) (*OUT, error) {
	data, err := json.Marshal(in)
	if err != nil {
		return nil, errors.Wrapf(err, "Unable to marshal the profile template")
	}

	var out OUT
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, errors.Wrapf(err, "Unable to unmarshal the profile template")
	}

	return &out, nil
}
