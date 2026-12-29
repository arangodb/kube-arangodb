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

package resources

import (
	"testing"

	"github.com/stretchr/testify/require"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	networkingApi "github.com/arangodb/kube-arangodb/pkg/apis/networking/v1"
	"github.com/arangodb/kube-arangodb/pkg/util"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

func Test_gatewayRouteAuthRequired(t *testing.T) {
	// Without RBAC enforcement the route's own authentication.type decides.
	require.False(t, gatewayRouteAuthRequired(networkingApi.ArangoRouteSpecAuthenticationTypeOptional, false))
	require.True(t, gatewayRouteAuthRequired(networkingApi.ArangoRouteSpecAuthenticationTypeRequired, false))

	// With RBAC enforced every route requires authentication, even an optional one.
	require.True(t, gatewayRouteAuthRequired(networkingApi.ArangoRouteSpecAuthenticationTypeOptional, true))
	require.True(t, gatewayRouteAuthRequired(networkingApi.ArangoRouteSpecAuthenticationTypeRequired, true))
}

func Test_gatewayConfigOptions_AccessLog(t *testing.T) {
	access := func(in *api.DeploymentSpecGatewayLogsAccess) api.DeploymentSpec {
		return api.DeploymentSpec{
			Gateway: &api.DeploymentSpecGateway{
				Logs: &api.DeploymentSpecGatewayLogs{
					Access: in,
				},
			},
		}
	}

	t.Run("No gateway spec", func(t *testing.T) {
		options, err := gatewayConfigOptions(api.DeploymentSpec{})
		require.NoError(t, err)

		require.False(t, options.GetAccessLog())
	})

	t.Run("Not set", func(t *testing.T) {
		options, err := gatewayConfigOptions(access(nil))
		require.NoError(t, err)

		require.False(t, options.GetAccessLog())
	})

	t.Run("Disabled with a format", func(t *testing.T) {
		options, err := gatewayConfigOptions(access(&api.DeploymentSpecGatewayLogsAccess{
			Enabled: util.NewType(false),
			Format:  util.NewType("%RESPONSE_CODE%"),
		}))
		require.NoError(t, err)

		require.False(t, options.GetAccessLog())
	})

	t.Run("Enabled", func(t *testing.T) {
		options, err := gatewayConfigOptions(access(&api.DeploymentSpecGatewayLogsAccess{
			Enabled: util.NewType(true),
		}))
		require.NoError(t, err)

		require.True(t, options.GetAccessLog())
		require.NotNil(t, options.AccessLogFormat)
		require.Equal(t, api.DeploymentSpecGatewayLogsAccessDefaultFormat, *options.AccessLogFormat)
		require.Equal(t, api.DeploymentSpecGatewayLogsAccessDefaultFormat+"\n", options.GetAccessLogFormat())
	})

	t.Run("Enabled with a format", func(t *testing.T) {
		options, err := gatewayConfigOptions(access(&api.DeploymentSpecGatewayLogsAccess{
			Enabled: util.NewType(true),
			Format:  util.NewType("%RESPONSE_CODE%"),
		}))
		require.NoError(t, err)

		require.True(t, options.GetAccessLog())
		require.Equal(t, "%RESPONSE_CODE%\n", options.GetAccessLogFormat())
	})
}

func Test_gatewayConfigOptions_SecurityEvents(t *testing.T) {
	t.Run("Disabled", func(t *testing.T) {
		fipsLogger.Capture(t, false)

		options, err := gatewayConfigOptions(api.DeploymentSpec{})
		require.NoError(t, err)

		// Not even set, so the rendered options do not change
		require.Nil(t, options.SecurityEvents)
		require.Nil(t, options.AccessLogFormat)
	})

	t.Run("Enabled", func(t *testing.T) {
		fipsLogger.Capture(t, true)

		options, err := gatewayConfigOptions(api.DeploymentSpec{})
		require.NoError(t, err)

		require.True(t, options.GetSecurityEvents())
		require.False(t, options.GetAccessLog())
		require.Equal(t, api.DeploymentSpecGatewayLogsAccessDefaultFormat+"\n", options.GetAccessLogFormat())
	})

	access := func(enabled bool) api.DeploymentSpec {
		return api.DeploymentSpec{Gateway: &api.DeploymentSpecGateway{Logs: &api.DeploymentSpecGatewayLogs{
			Access: &api.DeploymentSpecGatewayLogsAccess{
				Enabled: util.NewType(enabled),
				Format:  util.NewType("%REQ(:PATH)%"),
			},
		}}}
	}

	t.Run("Enabled with a format, without the access log", func(t *testing.T) {
		fipsLogger.Capture(t, true)

		options, err := gatewayConfigOptions(access(false))
		require.NoError(t, err)

		// The format belongs to the access log, which is not enabled
		require.True(t, options.GetSecurityEvents())
		require.False(t, options.GetAccessLog())
		require.Nil(t, options.AccessLogFormat)
		require.Equal(t, api.DeploymentSpecGatewayLogsAccessDefaultFormat+"\n", options.GetAccessLogFormat())
	})

	t.Run("Enabled with a format, with the access log", func(t *testing.T) {
		fipsLogger.Capture(t, true)

		options, err := gatewayConfigOptions(access(true))
		require.NoError(t, err)

		require.True(t, options.GetSecurityEvents())
		require.True(t, options.GetAccessLog())
		require.Equal(t, "%REQ(:PATH)%\n", options.GetAccessLogFormat())
	})
}

func Test_gatewayConfigOptions_UpstreamTLS(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		options, err := gatewayConfigOptions(api.DeploymentSpec{})
		require.NoError(t, err)

		require.Equal(t, api.DeploymentSpecGatewayUpstreamTLSVersion12, options.GetUpstreamTLS().GetMinVersion())
		require.Equal(t, api.DeploymentSpecGatewayUpstreamTLSVersion13, options.GetUpstreamTLS().GetMaxVersion())
		require.NotEmpty(t, options.GetUpstreamTLS().Curves)
	})

	t.Run("From the spec", func(t *testing.T) {
		options, err := gatewayConfigOptions(api.DeploymentSpec{Gateway: &api.DeploymentSpecGateway{
			Upstream: &api.DeploymentSpecGatewayUpstream{TLS: &api.DeploymentSpecGatewayUpstreamTLS{
				MinVersion: util.NewType(api.DeploymentSpecGatewayUpstreamTLSVersion13),
			}},
		}})
		require.NoError(t, err)

		require.Equal(t, api.DeploymentSpecGatewayUpstreamTLSVersion13, options.GetUpstreamTLS().GetMinVersion())
		require.Equal(t, api.DeploymentSpecGatewayUpstreamTLSVersion13, options.GetUpstreamTLS().GetMaxVersion())
	})
}

func Test_gatewayUpstreamTLSOptions_Curves(t *testing.T) {
	all := []api.DeploymentSpecGatewayUpstreamTLSCurve{
		api.DeploymentSpecGatewayUpstreamTLSCurveX25519,
		api.DeploymentSpecGatewayUpstreamTLSCurveP256,
		api.DeploymentSpecGatewayUpstreamTLSCurveP384,
		api.DeploymentSpecGatewayUpstreamTLSCurveP521,
	}
	nist := all[1:]

	t.Run("Default", func(t *testing.T) {
		for _, spec := range []*api.DeploymentSpecGatewayUpstreamTLS{nil, {}} {
			options, err := gatewayUpstreamTLSOptions(spec, false)
			require.NoError(t, err)
			require.Equal(t, all, options.Curves)
		}
	})

	t.Run("Default in FIPS 140 mode has the NIST curves only", func(t *testing.T) {
		for _, spec := range []*api.DeploymentSpecGatewayUpstreamTLS{nil, {}} {
			options, err := gatewayUpstreamTLSOptions(spec, true)
			require.NoError(t, err)
			require.Equal(t, nist, options.Curves)
		}
	})

	t.Run("Curves of the spec win", func(t *testing.T) {
		spec := &api.DeploymentSpecGatewayUpstreamTLS{Curves: []api.DeploymentSpecGatewayUpstreamTLSCurve{api.DeploymentSpecGatewayUpstreamTLSCurveP384}}

		for _, fips140 := range []bool{false, true} {
			options, err := gatewayUpstreamTLSOptions(spec, fips140)
			require.NoError(t, err)
			require.Equal(t, spec.Curves, options.Curves)
		}
	})

	t.Run("X25519 of the spec is used outside of FIPS 140 mode only", func(t *testing.T) {
		spec := &api.DeploymentSpecGatewayUpstreamTLS{Curves: []api.DeploymentSpecGatewayUpstreamTLSCurve{
			api.DeploymentSpecGatewayUpstreamTLSCurveX25519,
			api.DeploymentSpecGatewayUpstreamTLSCurveP256,
		}}

		options, err := gatewayUpstreamTLSOptions(spec, false)
		require.NoError(t, err)
		require.Equal(t, spec.Curves, options.Curves)

		options, err = gatewayUpstreamTLSOptions(spec, true)
		require.EqualError(t, err, "spec.gateway.upstream.tls: Received 1 errors: curves: Curve `X25519` is not allowed in FIPS 140 mode, allowed are `P-256`, `P-384` and `P-521`")
		require.Nil(t, options)
	})
}
