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

package deployment

import (
	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	"github.com/arangodb/kube-arangodb/pkg/deployment/features"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

// validateSpecFeatures checks the rules of the spec which depend on the features of the Operator and therefore
// are not part of the validation of the spec itself.
func validateSpecFeatures(spec *api.DeploymentSpec) error {
	return validateSpecFIPS140(spec, features.FIPS140().Enabled())
}

// validateSpecFIPS140 checks the rules of the spec which apply in FIPS 140 mode only.
func validateSpecFIPS140(spec *api.DeploymentSpec, enabled bool) error {
	if !enabled || spec == nil {
		return nil
	}

	if err := spec.Gateway.GetUpstream().GetTLS().ValidateFIPS140(); err != nil {
		return errors.WithStack(errors.Wrap(err, "spec.gateway.upstream.tls"))
	}

	return nil
}
