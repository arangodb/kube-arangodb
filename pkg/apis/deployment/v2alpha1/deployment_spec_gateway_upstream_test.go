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
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/arangodb/kube-arangodb/pkg/util"
)

func Test_DeploymentSpecGateway_UpstreamTLS_Versions(t *testing.T) {
	tls := func(min, max *DeploymentSpecGatewayUpstreamTLSVersion) *DeploymentSpecGateway {
		return &DeploymentSpecGateway{Upstream: &DeploymentSpecGatewayUpstream{TLS: &DeploymentSpecGatewayUpstreamTLS{
			MinVersion: min,
			MaxVersion: max,
		}}}
	}

	v12 := util.NewType(DeploymentSpecGatewayUpstreamTLSVersion12)
	v13 := util.NewType(DeploymentSpecGatewayUpstreamTLSVersion13)

	t.Run("Nil gateway", func(t *testing.T) {
		var g *DeploymentSpecGateway

		require.Equal(t, DeploymentSpecGatewayUpstreamTLSVersion12, g.GetUpstream().GetTLS().GetMinVersion())
		require.Equal(t, DeploymentSpecGatewayUpstreamTLSVersion13, g.GetUpstream().GetTLS().GetMaxVersion())
		require.NoError(t, g.Validate())
	})

	t.Run("Not set", func(t *testing.T) {
		for _, g := range []*DeploymentSpecGateway{
			{},
			{Upstream: &DeploymentSpecGatewayUpstream{}},
			tls(nil, nil),
		} {
			require.Equal(t, DeploymentSpecGatewayUpstreamTLSVersion12, g.GetUpstream().GetTLS().GetMinVersion())
			require.Equal(t, DeploymentSpecGatewayUpstreamTLSVersion13, g.GetUpstream().GetTLS().GetMaxVersion())
			require.NoError(t, g.Validate())
		}
	})

	t.Run("TLS 1.2 only", func(t *testing.T) {
		g := tls(nil, v12)

		require.Equal(t, DeploymentSpecGatewayUpstreamTLSVersion12, g.GetUpstream().GetTLS().GetMinVersion())
		require.Equal(t, DeploymentSpecGatewayUpstreamTLSVersion12, g.GetUpstream().GetTLS().GetMaxVersion())
		require.NoError(t, g.Validate())
	})

	t.Run("TLS 1.3 only", func(t *testing.T) {
		g := tls(v13, nil)

		require.Equal(t, DeploymentSpecGatewayUpstreamTLSVersion13, g.GetUpstream().GetTLS().GetMinVersion())
		require.Equal(t, DeploymentSpecGatewayUpstreamTLSVersion13, g.GetUpstream().GetTLS().GetMaxVersion())
		require.NoError(t, g.Validate())
	})

	t.Run("Explicit range", func(t *testing.T) {
		require.NoError(t, tls(v12, v13).Validate())
	})

	t.Run("Maximum below minimum", func(t *testing.T) {
		require.EqualError(t, tls(v13, v12).Validate(),
			"Received 1 errors: upstream.tls.maxVersion: MaxVersion `TLSv1.2` is lower than MinVersion `TLSv1.3`")
	})

	t.Run("Unknown versions", func(t *testing.T) {
		for _, version := range []string{"", "TLSv1.1", "TLSv1.4", "1.3", "tlsv1.3"} {
			v := util.NewType(DeploymentSpecGatewayUpstreamTLSVersion(version))

			require.Error(t, tls(v, nil).Validate(), version)
			require.Error(t, tls(nil, v).Validate(), version)
		}

		require.EqualError(t, tls(util.NewType(DeploymentSpecGatewayUpstreamTLSVersion("TLSv1.1")), nil).Validate(),
			"Received 1 errors: upstream.tls.minVersion: Unknown TLS version `TLSv1.1`, allowed are `TLSv1.2` and `TLSv1.3`")
	})
}

func Test_DeploymentSpecGateway_UpstreamTLS_Curves(t *testing.T) {
	tls := func(curves ...DeploymentSpecGatewayUpstreamTLSCurve) *DeploymentSpecGateway {
		return &DeploymentSpecGateway{Upstream: &DeploymentSpecGatewayUpstream{TLS: &DeploymentSpecGatewayUpstreamTLS{
			Curves: curves,
		}}}
	}

	all := []DeploymentSpecGatewayUpstreamTLSCurve{
		DeploymentSpecGatewayUpstreamTLSCurveX25519,
		DeploymentSpecGatewayUpstreamTLSCurveP256,
		DeploymentSpecGatewayUpstreamTLSCurveP384,
		DeploymentSpecGatewayUpstreamTLSCurveP521,
	}
	nist := all[1:]

	t.Run("Default follows the FIPS 140 mode", func(t *testing.T) {
		var g *DeploymentSpecGateway

		for _, g := range []*DeploymentSpecGateway{g, {}, {Upstream: &DeploymentSpecGatewayUpstream{}}, tls()} {
			require.Equal(t, all, g.GetUpstream().GetTLS().GetCurves(false))
			require.Equal(t, nist, g.GetUpstream().GetTLS().GetCurves(true))
			require.NoError(t, g.Validate())
			require.NoError(t, g.GetUpstream().GetTLS().ValidateFIPS140())
		}
	})

	t.Run("NIST curves", func(t *testing.T) {
		for _, curve := range nist {
			require.True(t, curve.IsNIST(), string(curve))
		}

		require.False(t, DeploymentSpecGatewayUpstreamTLSCurveX25519.IsNIST())
		require.False(t, DeploymentSpecGatewayUpstreamTLSCurve("P-224").IsNIST(), "only the supported curves count")
	})

	t.Run("Explicit list is kept in its order", func(t *testing.T) {
		g := tls(DeploymentSpecGatewayUpstreamTLSCurveP384, DeploymentSpecGatewayUpstreamTLSCurveP256)

		expected := []DeploymentSpecGatewayUpstreamTLSCurve{DeploymentSpecGatewayUpstreamTLSCurveP384, DeploymentSpecGatewayUpstreamTLSCurveP256}

		require.Equal(t, expected, g.GetUpstream().GetTLS().GetCurves(false))
		require.Equal(t, expected, g.GetUpstream().GetTLS().GetCurves(true))
		require.NoError(t, g.Validate())
		require.NoError(t, g.GetUpstream().GetTLS().ValidateFIPS140())
	})

	t.Run("X25519 is valid, but not in FIPS 140 mode", func(t *testing.T) {
		g := tls(DeploymentSpecGatewayUpstreamTLSCurveP256, DeploymentSpecGatewayUpstreamTLSCurveX25519)

		require.NoError(t, g.Validate())
		require.EqualError(t, g.GetUpstream().GetTLS().ValidateFIPS140(),
			"Received 1 errors: curves: Curve `X25519` is not allowed in FIPS 140 mode, allowed are `P-256`, `P-384` and `P-521`")
	})

	t.Run("Unknown curves", func(t *testing.T) {
		for _, curve := range []string{"", "P-224", "secp256r1", "x25519", "X448"} {
			require.Error(t, tls(DeploymentSpecGatewayUpstreamTLSCurveP256, DeploymentSpecGatewayUpstreamTLSCurve(curve)).Validate(), curve)
		}

		require.EqualError(t, tls(DeploymentSpecGatewayUpstreamTLSCurve("P-224")).Validate(),
			"Received 1 errors: upstream.tls.curves: Unknown curve `P-224`, allowed are `X25519`, `P-256`, `P-384` and `P-521`")
	})

	t.Run("Duplicates", func(t *testing.T) {
		require.EqualError(t, tls(DeploymentSpecGatewayUpstreamTLSCurveP256, DeploymentSpecGatewayUpstreamTLSCurveP384, DeploymentSpecGatewayUpstreamTLSCurveP256).Validate(),
			"Received 1 errors: upstream.tls.curves: Curve `P-256` is defined more than once")
	})
}
