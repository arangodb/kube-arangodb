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
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

// DeploymentSpecGatewayUpstream defines how the gateway connects to its destinations (upstreams).
type DeploymentSpecGatewayUpstream struct {
	// TLS defines the TLS parameters the gateway uses as a client when it connects to a `https` destination.
	// It applies to every `https` destination of the gateway, the ArangoDB servers included.
	TLS *DeploymentSpecGatewayUpstreamTLS `json:"tls,omitempty"`
}

// GetTLS returns the upstream TLS spec.
func (d *DeploymentSpecGatewayUpstream) GetTLS() *DeploymentSpecGatewayUpstreamTLS {
	if d == nil {
		return nil
	}

	return d.TLS
}

// Validate the given spec
func (d *DeploymentSpecGatewayUpstream) Validate() error {
	if d == nil {
		return nil
	}

	return shared.WithErrors(
		shared.PrefixResourceErrors("tls", d.TLS.Validate()),
	)
}

// DeploymentSpecGatewayUpstreamTLSVersion is a TLS protocol version the gateway can use towards a destination.
type DeploymentSpecGatewayUpstreamTLSVersion string

const (
	// DeploymentSpecGatewayUpstreamTLSVersion12 is TLS 1.2
	DeploymentSpecGatewayUpstreamTLSVersion12 DeploymentSpecGatewayUpstreamTLSVersion = "TLSv1.2"
	// DeploymentSpecGatewayUpstreamTLSVersion13 is TLS 1.3
	DeploymentSpecGatewayUpstreamTLSVersion13 DeploymentSpecGatewayUpstreamTLSVersion = "TLSv1.3"

	// DeploymentSpecGatewayUpstreamTLSDefaultMinVersion is used when spec.gateway.upstream.tls.minVersion is not set
	DeploymentSpecGatewayUpstreamTLSDefaultMinVersion = DeploymentSpecGatewayUpstreamTLSVersion12
	// DeploymentSpecGatewayUpstreamTLSDefaultMaxVersion is used when spec.gateway.upstream.tls.maxVersion is not set
	DeploymentSpecGatewayUpstreamTLSDefaultMaxVersion = DeploymentSpecGatewayUpstreamTLSVersion13
)

// order returns the position of the version among the known ones, so two versions can be compared.
func (v DeploymentSpecGatewayUpstreamTLSVersion) order() (int, bool) {
	switch v {
	case DeploymentSpecGatewayUpstreamTLSVersion12:
		return 12, true
	case DeploymentSpecGatewayUpstreamTLSVersion13:
		return 13, true
	default:
		return 0, false
	}
}

// Validate the given version
func (v DeploymentSpecGatewayUpstreamTLSVersion) Validate() error {
	if _, ok := v.order(); !ok {
		return errors.Errorf("Unknown TLS version `%s`, allowed are `%s` and `%s`", string(v),
			string(DeploymentSpecGatewayUpstreamTLSVersion12), string(DeploymentSpecGatewayUpstreamTLSVersion13))
	}

	return nil
}

// DeploymentSpecGatewayUpstreamTLS defines the TLS parameters the gateway uses as a client towards its
// `https` destinations.
type DeploymentSpecGatewayUpstreamTLS struct {
	// MinVersion defines the lowest TLS version the gateway negotiates with a `https` destination.
	// +doc/enum: TLSv1.2|TLS 1.2
	// +doc/enum: TLSv1.3|TLS 1.3
	// +doc/default: TLSv1.2
	MinVersion *DeploymentSpecGatewayUpstreamTLSVersion `json:"minVersion,omitempty"`

	// MaxVersion defines the highest TLS version the gateway negotiates with a `https` destination.
	// It cannot be lower than MinVersion.
	// +doc/enum: TLSv1.3|TLS 1.3
	// +doc/enum: TLSv1.2|TLS 1.2
	// +doc/default: TLSv1.3
	MaxVersion *DeploymentSpecGatewayUpstreamTLSVersion `json:"maxVersion,omitempty"`
}

// GetMinVersion returns the lowest TLS version the gateway negotiates with a destination.
func (d *DeploymentSpecGatewayUpstreamTLS) GetMinVersion() DeploymentSpecGatewayUpstreamTLSVersion {
	if d == nil || d.MinVersion == nil {
		return DeploymentSpecGatewayUpstreamTLSDefaultMinVersion
	}

	return *d.MinVersion
}

// GetMaxVersion returns the highest TLS version the gateway negotiates with a destination.
func (d *DeploymentSpecGatewayUpstreamTLS) GetMaxVersion() DeploymentSpecGatewayUpstreamTLSVersion {
	if d == nil || d.MaxVersion == nil {
		return DeploymentSpecGatewayUpstreamTLSDefaultMaxVersion
	}

	return *d.MaxVersion
}

// Validate the given spec
func (d *DeploymentSpecGatewayUpstreamTLS) Validate() error {
	if d == nil {
		return nil
	}

	return shared.WithErrors(
		shared.PrefixResourceErrors("minVersion", d.GetMinVersion().Validate()),
		shared.PrefixResourceErrors("maxVersion", d.GetMaxVersion().Validate()),
		shared.PrefixResourceErrorFunc("maxVersion", func() error {
			min, minOK := d.GetMinVersion().order()
			max, maxOK := d.GetMaxVersion().order()

			if minOK && maxOK && max < min {
				return errors.Errorf("MaxVersion `%s` is lower than MinVersion `%s`",
					string(d.GetMaxVersion()), string(d.GetMinVersion()))
			}

			return nil
		}),
	)
}
