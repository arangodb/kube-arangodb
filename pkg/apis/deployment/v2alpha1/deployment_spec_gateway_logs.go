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

package v2alpha1

import (
	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
)

// DeploymentSpecGatewayLogs defines the logging of the gateway.
type DeploymentSpecGatewayLogs struct {
	// Access defines the access log of the gateway
	Access *DeploymentSpecGatewayLogsAccess `json:"access,omitempty"`
}

// GetAccess returns the access log spec.
func (d *DeploymentSpecGatewayLogs) GetAccess() *DeploymentSpecGatewayLogsAccess {
	if d == nil {
		return nil
	}

	return d.Access
}

// Validate the given spec
func (d *DeploymentSpecGatewayLogs) Validate() error {
	if d == nil {
		return nil
	}

	return shared.WithErrors(
		shared.PrefixResourceErrors("access", d.Access.Validate()),
	)
}

// DeploymentSpecGatewayLogsAccess defines the access log of the gateway.
type DeploymentSpecGatewayLogsAccess struct {
	// Enabled setting enables/disables the access log of the gateway.
	// When enabled, the gateway writes one line per handled request to its standard output.
	// +doc/default: false
	Enabled *bool `json:"enabled,omitempty"`

	// Format defines the format of the access log line, using the Envoy access log command operators.
	// A new line is added at the end when it is missing. When not set, the default format of the Operator is used.
	// The format is not validated by the Operator. The gateway rejects a configuration with an invalid format:
	// a running gateway keeps serving its previous configuration, a starting one does not come up.
	// +doc/link: Envoy Access Log Command Operators|https://www.envoyproxy.io/docs/envoy/latest/configuration/observability/access_log/usage#command-operators
	Format *string `json:"format,omitempty"`
}

// IsEnabled returns whether the access log of the gateway is enabled.
func (d *DeploymentSpecGatewayLogsAccess) IsEnabled() bool {
	if d == nil || d.Enabled == nil {
		return false
	}

	return *d.Enabled
}

// GetFormat returns the format of the access log line, or an empty string when the default one is used.
func (d *DeploymentSpecGatewayLogsAccess) GetFormat() string {
	if d == nil || d.Format == nil {
		return ""
	}

	return *d.Format
}

// Validate the given spec
func (d *DeploymentSpecGatewayLogsAccess) Validate() error {
	return nil
}
