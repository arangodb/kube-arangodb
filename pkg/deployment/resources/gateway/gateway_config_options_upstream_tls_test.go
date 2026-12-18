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
	"testing"

	pbEnvoyClusterV3 "github.com/envoyproxy/go-control-plane/envoy/config/cluster/v3"
	tlsApi "github.com/envoyproxy/go-control-plane/envoy/extensions/transport_sockets/tls/v3"
	"github.com/stretchr/testify/require"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/tests/tgrpc"
)

func upstreamTLSContext(t *testing.T, c *pbEnvoyClusterV3.Cluster) *tlsApi.UpstreamTlsContext {
	require.NotNil(t, c)
	require.NotNil(t, c.TransportSocket, "a https destination must render a transport socket")
	require.Equal(t, "envoy.transport_sockets.tls", c.TransportSocket.GetName())

	var o tlsApi.UpstreamTlsContext
	tgrpc.GRPCAnyCastAs(t, c.TransportSocket.GetTypedConfig(), &o)

	return &o
}

func Test_GatewayConfig_UpstreamTLS_Versions(t *testing.T) {
	https := ConfigDestination{
		Type:    util.NewType(ConfigDestinationTypeHTTPS),
		Targets: []ConfigDestinationTarget{ConfigDestinationTargetEndpoint{Host: "127.0.0.1", Port: 12345}},
	}

	v12 := util.NewType(api.DeploymentSpecGatewayUpstreamTLSVersion12)
	v13 := util.NewType(api.DeploymentSpecGatewayUpstreamTLSVersion13)

	params := func(t *testing.T, options *ConfigOptions) *tlsApi.TlsParameters {
		c, err := https.RenderCluster("test", options)
		require.NoError(t, err)

		return upstreamTLSContext(t, c).GetCommonTlsContext().GetTlsParams()
	}

	t.Run("Without options TLS 1.3 is enabled", func(t *testing.T) {
		for _, options := range []*ConfigOptions{
			nil,
			{},
			{UpstreamTLS: &ConfigOptionsUpstreamTLS{}},
		} {
			p := params(t, options)

			require.NotNil(t, p, "the version range must always be rendered: Envoy stops at TLS 1.2 on its own")
			require.Equal(t, tlsApi.TlsParameters_TLSv1_2, p.GetTlsMinimumProtocolVersion())
			require.Equal(t, tlsApi.TlsParameters_TLSv1_3, p.GetTlsMaximumProtocolVersion())
		}
	})

	t.Run("TLS 1.2 only", func(t *testing.T) {
		p := params(t, &ConfigOptions{UpstreamTLS: &ConfigOptionsUpstreamTLS{MaxVersion: v12}})

		require.Equal(t, tlsApi.TlsParameters_TLSv1_2, p.GetTlsMinimumProtocolVersion())
		require.Equal(t, tlsApi.TlsParameters_TLSv1_2, p.GetTlsMaximumProtocolVersion())
	})

	t.Run("TLS 1.3 only", func(t *testing.T) {
		p := params(t, &ConfigOptions{UpstreamTLS: &ConfigOptionsUpstreamTLS{MinVersion: v13}})

		require.Equal(t, tlsApi.TlsParameters_TLSv1_3, p.GetTlsMinimumProtocolVersion())
		require.Equal(t, tlsApi.TlsParameters_TLSv1_3, p.GetTlsMaximumProtocolVersion())
	})

	t.Run("The other TLS settings of the destination are kept", func(t *testing.T) {
		d := https
		d.TLS.Insecure = util.NewType(true)

		c, err := d.RenderCluster("test", nil)
		require.NoError(t, err)

		ctx := upstreamTLSContext(t, c).GetCommonTlsContext()
		require.Equal(t, []string{"http/1.1"}, ctx.GetAlpnProtocols())
		require.Equal(t, tlsApi.CertificateValidationContext_ACCEPT_UNTRUSTED, ctx.GetValidationContext().GetTrustChainVerification())
		require.Equal(t, tlsApi.TlsParameters_TLSv1_3, ctx.GetTlsParams().GetTlsMaximumProtocolVersion())
	})

	t.Run("Invalid ranges are refused", func(t *testing.T) {
		for _, options := range []*ConfigOptionsUpstreamTLS{
			{MinVersion: v13, MaxVersion: v12},
			{MinVersion: util.NewType(api.DeploymentSpecGatewayUpstreamTLSVersion("TLSv1.1"))},
			{MaxVersion: util.NewType(api.DeploymentSpecGatewayUpstreamTLSVersion(""))},
		} {
			_, err := https.RenderCluster("test", &ConfigOptions{UpstreamTLS: options})
			require.Error(t, err)
		}
	})

	t.Run("A http destination has no transport socket", func(t *testing.T) {
		d := https
		d.Type = util.NewType(ConfigDestinationTypeHTTP)

		c, err := d.RenderCluster("test", &ConfigOptions{UpstreamTLS: &ConfigOptionsUpstreamTLS{MinVersion: v13}})
		require.NoError(t, err)
		require.Nil(t, c.TransportSocket)
	})

	t.Run("Every https cluster of the gateway gets the options", func(t *testing.T) {
		cfg := Config{
			DefaultDestination: https,
			Destinations: ConfigDestinations{
				"/route/": https,
			},
			Options: &ConfigOptions{UpstreamTLS: &ConfigOptionsUpstreamTLS{MinVersion: v13}},
		}

		clusters, err := cfg.RenderClusters()
		require.NoError(t, err)
		require.Len(t, clusters, 2)

		for _, c := range clusters {
			p := upstreamTLSContext(t, c).GetCommonTlsContext().GetTlsParams()

			require.Equal(t, tlsApi.TlsParameters_TLSv1_3, p.GetTlsMinimumProtocolVersion(), c.GetName())
			require.Equal(t, tlsApi.TlsParameters_TLSv1_3, p.GetTlsMaximumProtocolVersion(), c.GetName())
		}
	})
}

func Test_GatewayConfig_UpstreamTLS_Curves(t *testing.T) {
	https := ConfigDestination{
		Type:    util.NewType(ConfigDestinationTypeHTTPS),
		Targets: []ConfigDestinationTarget{ConfigDestinationTargetEndpoint{Host: "127.0.0.1", Port: 12345}},
	}

	curves := func(t *testing.T, options *ConfigOptionsUpstreamTLS) []string {
		c, err := https.RenderCluster("test", &ConfigOptions{UpstreamTLS: options})
		require.NoError(t, err)

		return upstreamTLSContext(t, c).GetCommonTlsContext().GetTlsParams().GetEcdhCurves()
	}

	t.Run("Without curves the Envoy default is kept", func(t *testing.T) {
		require.Empty(t, curves(t, nil))
		require.Empty(t, curves(t, &ConfigOptionsUpstreamTLS{}))
	})

	t.Run("Curves are rendered in their order", func(t *testing.T) {
		require.Equal(t, []string{"X25519", "P-256", "P-384", "P-521"}, curves(t, &ConfigOptionsUpstreamTLS{
			Curves: api.DeploymentSpecGatewayUpstreamTLSDefaultCurves(false),
		}))

		require.Equal(t, []string{"P-256", "P-384", "P-521"}, curves(t, &ConfigOptionsUpstreamTLS{
			Curves: api.DeploymentSpecGatewayUpstreamTLSDefaultCurves(true),
		}))

		require.Equal(t, []string{"P-384", "P-256"}, curves(t, &ConfigOptionsUpstreamTLS{
			Curves: []api.DeploymentSpecGatewayUpstreamTLSCurve{api.DeploymentSpecGatewayUpstreamTLSCurveP384, api.DeploymentSpecGatewayUpstreamTLSCurveP256},
		}))
	})

	t.Run("Unknown curves are refused", func(t *testing.T) {
		_, err := https.RenderCluster("test", &ConfigOptions{UpstreamTLS: &ConfigOptionsUpstreamTLS{
			Curves: []api.DeploymentSpecGatewayUpstreamTLSCurve{"P-224"},
		}})
		require.Error(t, err)
	})
}
