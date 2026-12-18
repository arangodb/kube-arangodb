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
	"testing"

	"github.com/stretchr/testify/require"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
)

func Test_validateSpecFIPS140(t *testing.T) {
	curves := func(curves ...api.DeploymentSpecGatewayUpstreamTLSCurve) *api.DeploymentSpec {
		return &api.DeploymentSpec{Gateway: &api.DeploymentSpecGateway{
			Upstream: &api.DeploymentSpecGatewayUpstream{TLS: &api.DeploymentSpecGatewayUpstreamTLS{Curves: curves}},
		}}
	}

	nist := curves(api.DeploymentSpecGatewayUpstreamTLSCurveP256, api.DeploymentSpecGatewayUpstreamTLSCurveP384, api.DeploymentSpecGatewayUpstreamTLSCurveP521)
	x25519 := curves(api.DeploymentSpecGatewayUpstreamTLSCurveP256, api.DeploymentSpecGatewayUpstreamTLSCurveX25519)

	t.Run("Outside of FIPS 140 mode every known curve is accepted", func(t *testing.T) {
		for _, spec := range []*api.DeploymentSpec{nil, {}, curves(), nist, x25519} {
			require.NoError(t, validateSpecFIPS140(spec, false))
		}
	})

	t.Run("In FIPS 140 mode the default and the NIST curves are accepted", func(t *testing.T) {
		for _, spec := range []*api.DeploymentSpec{nil, {}, curves(), nist} {
			require.NoError(t, validateSpecFIPS140(spec, true))
		}
	})

	t.Run("In FIPS 140 mode X25519 is refused", func(t *testing.T) {
		require.EqualError(t, validateSpecFIPS140(x25519, true),
			"spec.gateway.upstream.tls: Received 1 errors: curves: Curve `X25519` is not allowed in FIPS 140 mode, allowed are `P-256`, `P-384` and `P-521`")
	})
}
