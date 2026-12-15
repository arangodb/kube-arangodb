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

// DeploymentSpecGatewayLogsAccessDefaultFormat is the format of the access log line used when
// spec.gateway.logs.access.format is not set. It carries what is needed to tell why a request failed at the
// gateway: the response flags and code details, the upstream transport failure reason (TLS / connect errors)
// and the upstream host and cluster the request was routed to. The path is logged without its query string
// and no header values are logged, so no credentials end up in the log. The "access" marker tells the lines
// apart from the gateway's own log on the same output.
const DeploymentSpecGatewayLogsAccessDefaultFormat = `[%START_TIME%] access "%REQ(:METHOD)% %PATH(NQ)% %PROTOCOL%" code=%RESPONSE_CODE% flags=%RESPONSE_FLAGS% details=%RESPONSE_CODE_DETAILS% upstream_failure="%UPSTREAM_TRANSPORT_FAILURE_REASON%" termination="%CONNECTION_TERMINATION_DETAILS%" duration_ms=%DURATION% upstream_ms=%RESPONSE_DURATION% attempts=%UPSTREAM_REQUEST_ATTEMPT_COUNT% upstream_host=%UPSTREAM_HOST% upstream_cluster=%UPSTREAM_CLUSTER% authority=%REQ(:AUTHORITY)% downstream=%DOWNSTREAM_REMOTE_ADDRESS_WITHOUT_PORT%`

// DeploymentSpecGatewayLogsAccess defines the access log of the gateway.
type DeploymentSpecGatewayLogsAccess struct {
	// Enabled setting enables/disables the access log of the gateway.
	// When enabled, the gateway writes one line per handled request to its standard output.
	// +doc/default: false
	Enabled *bool `json:"enabled,omitempty"`

	// Format defines the format of the access log line, using the Envoy access log command operators.
	// A new line is added at the end when it is missing.
	// The format is not validated by the Operator. The gateway rejects a configuration with an invalid format:
	// a running gateway keeps serving its previous configuration, a starting one does not come up.
	// +doc/default: [%START_TIME%] access "%REQ(:METHOD)% %PATH(NQ)% %PROTOCOL%" code=%RESPONSE_CODE% flags=%RESPONSE_FLAGS% details=%RESPONSE_CODE_DETAILS% upstream_failure="%UPSTREAM_TRANSPORT_FAILURE_REASON%" termination="%CONNECTION_TERMINATION_DETAILS%" duration_ms=%DURATION% upstream_ms=%RESPONSE_DURATION% attempts=%UPSTREAM_REQUEST_ATTEMPT_COUNT% upstream_host=%UPSTREAM_HOST% upstream_cluster=%UPSTREAM_CLUSTER% authority=%REQ(:AUTHORITY)% downstream=%DOWNSTREAM_REMOTE_ADDRESS_WITHOUT_PORT%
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

// GetFormat returns the format of the access log line: the configured one, or
// DeploymentSpecGatewayLogsAccessDefaultFormat when none is set.
func (d *DeploymentSpecGatewayLogsAccess) GetFormat() string {
	if d == nil || d.Format == nil || *d.Format == "" {
		return DeploymentSpecGatewayLogsAccessDefaultFormat
	}

	return *d.Format
}

// Validate the given spec
func (d *DeploymentSpecGatewayLogsAccess) Validate() error {
	return nil
}
