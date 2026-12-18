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

package gateway

import (
	tlsApi "github.com/envoyproxy/go-control-plane/envoy/extensions/transport_sockets/tls/v3"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

// ConfigOptionsUpstreamTLS defines the TLS parameters the gateway uses as a client towards its https
// destinations. Envoy on its own stops at TLS 1.2 on the upstream side, so the version range is always
// rendered explicitly.
type ConfigOptionsUpstreamTLS struct {
	// MinVersion is the lowest TLS version negotiated with a https destination. Defaults to TLS 1.2.
	MinVersion *api.DeploymentSpecGatewayUpstreamTLSVersion `json:"minVersion,omitempty"`

	// MaxVersion is the highest TLS version negotiated with a https destination. Defaults to TLS 1.3.
	MaxVersion *api.DeploymentSpecGatewayUpstreamTLSVersion `json:"maxVersion,omitempty"`

	// Curves are the elliptic curves offered to a https destination for the key exchange, in the order of
	// preference. When empty, the Envoy default is used.
	Curves []api.DeploymentSpecGatewayUpstreamTLSCurve `json:"curves,omitempty"`
}

func (c *ConfigOptionsUpstreamTLS) GetMinVersion() api.DeploymentSpecGatewayUpstreamTLSVersion {
	if c == nil || c.MinVersion == nil {
		return api.DeploymentSpecGatewayUpstreamTLSDefaultMinVersion
	}

	return *c.MinVersion
}

func (c *ConfigOptionsUpstreamTLS) GetMaxVersion() api.DeploymentSpecGatewayUpstreamTLSVersion {
	if c == nil || c.MaxVersion == nil {
		return api.DeploymentSpecGatewayUpstreamTLSDefaultMaxVersion
	}

	return *c.MaxVersion
}

// Render returns the Envoy TLS parameters of the upstream connections.
func (c *ConfigOptionsUpstreamTLS) Render() (*tlsApi.TlsParameters, error) {
	min, err := renderUpstreamTLSVersion(c.GetMinVersion())
	if err != nil {
		return nil, errors.Wrapf(err, "Invalid minimum upstream TLS version")
	}

	max, err := renderUpstreamTLSVersion(c.GetMaxVersion())
	if err != nil {
		return nil, errors.Wrapf(err, "Invalid maximum upstream TLS version")
	}

	if max < min {
		return nil, errors.Errorf("Maximum upstream TLS version `%s` is lower than the minimum `%s`",
			string(c.GetMaxVersion()), string(c.GetMinVersion()))
	}

	params := &tlsApi.TlsParameters{
		TlsMinimumProtocolVersion: min,
		TlsMaximumProtocolVersion: max,
	}

	if c != nil {
		for _, curve := range c.Curves {
			if err := curve.Validate(); err != nil {
				return nil, errors.Wrapf(err, "Invalid upstream TLS curve")
			}

			// The names of the API are the ones Envoy uses
			params.EcdhCurves = append(params.EcdhCurves, string(curve))
		}
	}

	return params, nil
}

func renderUpstreamTLSVersion(version api.DeploymentSpecGatewayUpstreamTLSVersion) (tlsApi.TlsParameters_TlsProtocol, error) {
	switch version {
	case api.DeploymentSpecGatewayUpstreamTLSVersion12:
		return tlsApi.TlsParameters_TLSv1_2, nil
	case api.DeploymentSpecGatewayUpstreamTLSVersion13:
		return tlsApi.TlsParameters_TLSv1_3, nil
	default:
		return tlsApi.TlsParameters_TLS_AUTO, errors.Errorf("Unknown TLS version `%s`", string(version))
	}
}
