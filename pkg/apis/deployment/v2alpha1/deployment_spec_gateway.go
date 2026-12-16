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

package v2alpha1

import (
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

// GatewayDynamicMode defines how the dynamic gateway configuration is delivered to the gateway.
type GatewayDynamicMode string

const (
	// GatewayDynamicModeConfigMap delivers the config via a mounted ConfigMap that the gateway watches for
	// live updates (kubelet ConfigMap sync).
	GatewayDynamicModeConfigMap GatewayDynamicMode = "configmap"
	// GatewayDynamicModePush keeps the ConfigMap mounted for bootstrap, but the operator additionally pushes
	// the config to the gateway over an authenticated API so changes propagate without waiting for the
	// kubelet ConfigMap sync. This is the default while the gateway-config-push feature is enabled.
	GatewayDynamicModePush GatewayDynamicMode = "push"
)

type DeploymentSpecGateway struct {
	// Enabled setting enables/disables support for gateway in the cluster.
	// When enabled, the cluster will contain a number of `gateway` servers.
	// +doc/default: false
	Enabled *bool `json:"enabled,omitempty"`

	// Dynamic setting enables/disables support dynamic configuration of the gateway in the cluster.
	// When enabled, gateway config will be reloaded by ConfigMap live updates.
	// +doc/default: true
	Dynamic *bool `json:"dynamic,omitempty"`

	// DynamicMode defines how the dynamic gateway config is delivered when Dynamic is enabled. When unset,
	// the mode defaults to push while the gateway-config-push feature is enabled (the default), otherwise
	// configmap.
	// +doc/enum: configmap|Gateway reloads its config from ConfigMap live updates
	// +doc/enum: push|Operator pushes the config to the gateway over an authenticated API; the ConfigMap is kept for bootstrap
	// +doc/default: push
	DynamicMode *GatewayDynamicMode `json:"dynamicMode,omitempty"`

	// Image is the image to use for the gateway.
	// By default, the image is determined by the operator.
	Image *string `json:"image,omitempty"`

	// CookiesSupport defines if Cookie based authentication via `X-ArangoDB-Token-JWT`
	// +doc/default: true
	CookiesSupport *bool `json:"cookiesSupport,omitempty"`

	// CreateUsers defines if authenticated users will be created in ArangoDB
	// +doc/default: false
	CreateUsers *bool `json:"createUsers,omitempty"`

	// DefaultTargetAuthentication defines if default endpoints check authentication via envoy (Cookie and Header based auth)
	// +doc/default: true
	DefaultTargetAuthentication *bool `json:"defaultTargetAuthentication,omitempty"`

	// Timeout defines default timeout for the upstream actions (if not overridden)
	// +doc/type: string
	// +doc/default: 1m0s
	Timeout *meta.Duration `json:"timeout,omitempty"`

	// Authentication defines the Authentication spec
	Authentication *DeploymentSpecGatewayAuthentication `json:"authentication,omitempty"`

	// Logs defines the logging of the gateway
	Logs *DeploymentSpecGatewayLogs `json:"logs,omitempty"`

	// Upstream defines how the gateway connects to its destinations
	Upstream *DeploymentSpecGatewayUpstream `json:"upstream,omitempty"`
}

// GetLogs returns the logging spec of the gateway.
func (d *DeploymentSpecGateway) GetLogs() *DeploymentSpecGatewayLogs {
	if d == nil {
		return nil
	}

	return d.Logs
}

// GetUpstream returns the spec of the connections to the destinations of the gateway.
func (d *DeploymentSpecGateway) GetUpstream() *DeploymentSpecGatewayUpstream {
	if d == nil {
		return nil
	}

	return d.Upstream
}

// IsEnabled returns whether the gateway is enabled.
func (d *DeploymentSpecGateway) IsEnabled() bool {
	if d == nil || d.Enabled == nil {
		return false
	}

	return *d.Enabled
}

// IsCookiesSupportEnabled returns whether the gateway cookie support is enabled.
func (d *DeploymentSpecGateway) IsCookiesSupportEnabled() bool {
	if d == nil || d.CookiesSupport == nil {
		return true
	}

	return *d.CookiesSupport
}

// IsCreateUsersEnabled returns whether the authenticated users will be created in ArangoDB.
func (d *DeploymentSpecGateway) IsCreateUsersEnabled() bool {
	if d == nil || d.CreateUsers == nil {
		return false
	}

	return *d.CreateUsers
}

// IsDefaultTargetAuthenticationEnabled returns whether the default target should have verified authentication.
func (d *DeploymentSpecGateway) IsDefaultTargetAuthenticationEnabled() bool {
	if d == nil || d.DefaultTargetAuthentication == nil {
		return true
	}

	return *d.DefaultTargetAuthentication
}

// IsDynamic returns whether the gateway dynamic config is enabled.
func (d *DeploymentSpecGateway) IsDynamic() bool {
	if d == nil || d.Dynamic == nil {
		return true
	}

	return *d.Dynamic
}

// IsDynamicModePush returns whether the dynamic gateway config should be delivered in push mode. Push is
// the default when DynamicMode is unset (including a nil spec); an explicit DynamicMode wins.
func (d *DeploymentSpecGateway) IsDynamicModePush() bool {
	if d == nil || d.DynamicMode == nil {
		return true
	}

	return *d.DynamicMode == GatewayDynamicModePush
}

// GetDynamicMode returns the dynamic config delivery mode, defaulting to ConfigMap.
func (d *DeploymentSpecGateway) GetDynamicMode() GatewayDynamicMode {
	if d == nil || d.DynamicMode == nil {
		return GatewayDynamicModeConfigMap
	}

	return *d.DynamicMode
}

// GetTimeout returns default gateway timeout.
func (d *DeploymentSpecGateway) GetTimeout() meta.Duration {
	if d == nil || d.Timeout == nil {
		return meta.Duration{
			Duration: utilConstants.DefaultEnvoyUpstreamTimeout,
		}
	}

	return *d.Timeout
}

// Validate the given spec
func (d *DeploymentSpecGateway) Validate() error {
	if d == nil {
		d = &DeploymentSpecGateway{}
	}

	return shared.WithErrors(
		shared.PrefixResourceErrorFunc("timeout", func() error {
			if t := d.GetTimeout(); t.Duration < utilConstants.MinEnvoyUpstreamTimeout {
				return errors.Errorf("Timeout lower than %s not allowed", utilConstants.MinEnvoyUpstreamTimeout.String())
			} else if t.Duration > utilConstants.MaxEnvoyUpstreamTimeout {
				return errors.Errorf("Timeout greater than %s not allowed", utilConstants.MaxEnvoyUpstreamTimeout.String())
			}
			return nil
		}),
		shared.PrefixResourceErrors("logs", d.Logs.Validate()),
		shared.PrefixResourceErrors("upstream", d.Upstream.Validate()),
		shared.PrefixResourceErrorFunc("dynamicMode", func() error {
			switch m := d.GetDynamicMode(); m {
			case GatewayDynamicModeConfigMap, GatewayDynamicModePush:
				return nil
			default:
				return errors.Errorf("Unknown dynamicMode %s", m)
			}
		}),
	)
}

// GetImage returns the image to use for the gateway.
func (d *DeploymentSpecGateway) GetImage() string {
	if d == nil || d.Image == nil {
		return ""
	}
	return *d.Image
}
