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

// DeploymentSpecGatewayUpstreamTLSCurve is an elliptic curve the gateway can offer to a destination for the TLS
// key exchange.
type DeploymentSpecGatewayUpstreamTLSCurve string

const (
	// DeploymentSpecGatewayUpstreamTLSCurveX25519 is Curve25519. It is not a NIST curve.
	DeploymentSpecGatewayUpstreamTLSCurveX25519 DeploymentSpecGatewayUpstreamTLSCurve = "X25519"
	// DeploymentSpecGatewayUpstreamTLSCurveP256 is the NIST curve P-256 (secp256r1)
	DeploymentSpecGatewayUpstreamTLSCurveP256 DeploymentSpecGatewayUpstreamTLSCurve = "P-256"
	// DeploymentSpecGatewayUpstreamTLSCurveP384 is the NIST curve P-384 (secp384r1)
	DeploymentSpecGatewayUpstreamTLSCurveP384 DeploymentSpecGatewayUpstreamTLSCurve = "P-384"
	// DeploymentSpecGatewayUpstreamTLSCurveP521 is the NIST curve P-521 (secp521r1)
	DeploymentSpecGatewayUpstreamTLSCurveP521 DeploymentSpecGatewayUpstreamTLSCurve = "P-521"
)

// DeploymentSpecGatewayUpstreamTLSDefaultCurves returns the curves used when spec.gateway.upstream.tls.curves
// is not set: only the NIST curves in FIPS 140 mode, with X25519 in front of them otherwise.
func DeploymentSpecGatewayUpstreamTLSDefaultCurves(fips140 bool) []DeploymentSpecGatewayUpstreamTLSCurve {
	nist := []DeploymentSpecGatewayUpstreamTLSCurve{
		DeploymentSpecGatewayUpstreamTLSCurveP256,
		DeploymentSpecGatewayUpstreamTLSCurveP384,
		DeploymentSpecGatewayUpstreamTLSCurveP521,
	}

	if fips140 {
		return nist
	}

	return append([]DeploymentSpecGatewayUpstreamTLSCurve{DeploymentSpecGatewayUpstreamTLSCurveX25519}, nist...)
}

// IsNIST returns true when the curve is one of the NIST curves, the ones allowed in FIPS 140 mode.
func (c DeploymentSpecGatewayUpstreamTLSCurve) IsNIST() bool {
	switch c {
	case DeploymentSpecGatewayUpstreamTLSCurveP256, DeploymentSpecGatewayUpstreamTLSCurveP384, DeploymentSpecGatewayUpstreamTLSCurveP521:
		return true
	default:
		return false
	}
}

// Validate the given curve
func (c DeploymentSpecGatewayUpstreamTLSCurve) Validate() error {
	switch c {
	case DeploymentSpecGatewayUpstreamTLSCurveX25519, DeploymentSpecGatewayUpstreamTLSCurveP256,
		DeploymentSpecGatewayUpstreamTLSCurveP384, DeploymentSpecGatewayUpstreamTLSCurveP521:
		return nil
	default:
		return errors.Errorf("Unknown curve `%s`, allowed are `%s`, `%s`, `%s` and `%s`", string(c),
			string(DeploymentSpecGatewayUpstreamTLSCurveX25519), string(DeploymentSpecGatewayUpstreamTLSCurveP256),
			string(DeploymentSpecGatewayUpstreamTLSCurveP384), string(DeploymentSpecGatewayUpstreamTLSCurveP521))
	}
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

	// Curves defines the elliptic curves the gateway offers to a `https` destination for the key exchange, in
	// the order of preference. With TLS 1.2 a destination with an ECDSA certificate is accepted only when the
	// curve of its key is one of them.
	// Possible values are:
	// - `X25519`: Curve25519, not a NIST curve.
	// - `P-256`: NIST curve P-256 (secp256r1).
	// - `P-384`: NIST curve P-384 (secp384r1).
	// - `P-521`: NIST curve P-521 (secp521r1).
	// When not set, the gateway offers `X25519`, `P-256`, `P-384` and `P-521`. In FIPS 140 mode (the `fips140`
	// feature of the Operator) it offers the NIST curves `P-256`, `P-384` and `P-521` only, and a list with
	// any other curve is not accepted.
	// +doc/type: []string
	Curves []DeploymentSpecGatewayUpstreamTLSCurve `json:"curves,omitempty"`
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

// GetCurves returns the curves the gateway offers to a destination: the ones of the spec, or the default ones
// (see DeploymentSpecGatewayUpstreamTLSDefaultCurves) when the spec does not set any.
func (d *DeploymentSpecGatewayUpstreamTLS) GetCurves(fips140 bool) []DeploymentSpecGatewayUpstreamTLSCurve {
	if d == nil || len(d.Curves) == 0 {
		return DeploymentSpecGatewayUpstreamTLSDefaultCurves(fips140)
	}

	return d.Curves
}

// ValidateFIPS140 checks the rules which apply in FIPS 140 mode only: the curves of the spec need to be NIST
// curves. It is not part of Validate, as the mode is a setting of the Operator and not of the spec.
func (d *DeploymentSpecGatewayUpstreamTLS) ValidateFIPS140() error {
	if d == nil {
		return nil
	}

	return shared.WithErrors(
		shared.PrefixResourceErrorFunc("curves", func() error {
			for _, curve := range d.Curves {
				if !curve.IsNIST() {
					return errors.Errorf("Curve `%s` is not allowed in FIPS 140 mode, allowed are `%s`, `%s` and `%s`", string(curve),
						string(DeploymentSpecGatewayUpstreamTLSCurveP256), string(DeploymentSpecGatewayUpstreamTLSCurveP384),
						string(DeploymentSpecGatewayUpstreamTLSCurveP521))
				}
			}

			return nil
		}),
	)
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
		shared.PrefixResourceErrorFunc("curves", func() error {
			seen := map[DeploymentSpecGatewayUpstreamTLSCurve]bool{}

			for _, curve := range d.Curves {
				if err := curve.Validate(); err != nil {
					return err
				}

				if seen[curve] {
					return errors.Errorf("Curve `%s` is defined more than once", string(curve))
				}

				seen[curve] = true
			}

			return nil
		}),
	)
}
