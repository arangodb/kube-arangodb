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

package gateway

import (
	"fmt"
	goHttp "net/http"
	"testing"

	pbEnvoyBootstrapV3 "github.com/envoyproxy/go-control-plane/envoy/config/bootstrap/v3"
	pbEnvoyCoreV3 "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	httpConnectionManagerAPI "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/network/http_connection_manager/v3"
	upstreamHttpApi "github.com/envoyproxy/go-control-plane/envoy/extensions/upstreams/http/v3"
	"github.com/stretchr/testify/require"

	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/tests/tgrpc"
)

func requireListenerHTTP2AllowConnect(t *testing.T, hcm *httpConnectionManagerAPI.HttpConnectionManager) {
	t.Helper()
	require.NotNil(t, hcm)
	require.NotNil(t, hcm.Http2ProtocolOptions)
	require.True(t, hcm.Http2ProtocolOptions.AllowConnect)
}

func requireListenerHTTP2NoAllowConnect(t *testing.T, hcm *httpConnectionManagerAPI.HttpConnectionManager) {
	t.Helper()
	require.NotNil(t, hcm)
	require.Nil(t, hcm.Http2ProtocolOptions, "Extended CONNECT (allowConnect) must not be enabled without a websocket destination")
}

func renderAndPrintGatewayConfig(t *testing.T, cfg Config, validates ...func(t *testing.T, b *pbEnvoyBootstrapV3.Bootstrap)) string {
	require.NoError(t, cfg.Validate())

	data, checksum, obj, err := cfg.RenderYAML()
	require.NoError(t, err)

	t.Logf("Checksum: %s", checksum)
	t.Log(string(data))

	for id := range validates {
		t.Run(fmt.Sprintf("Validation%d", id), func(t *testing.T) {
			validates[id](t, obj)
		})
	}

	return checksum
}

func Test_GatewayConfig(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		renderAndPrintGatewayConfig(t, Config{
			DefaultDestination: ConfigDestination{
				Targets: []ConfigDestinationTarget{
					ConfigDestinationTargetEndpoint{
						Host: "127.0.0.1",
						Port: 12345,
					},
				},
			},
		}, func(t *testing.T, b *pbEnvoyBootstrapV3.Bootstrap) {
			require.NotNil(t, b)
			require.NotNil(t, b.StaticResources)
			require.NotNil(t, b.StaticResources.Clusters)
			require.Len(t, b.StaticResources.Clusters, 1)
			require.NotNil(t, b.StaticResources.Clusters[0])
			require.NotNil(t, b.StaticResources.Clusters[0].LoadAssignment)
			require.NotNil(t, b.StaticResources.Clusters[0].LoadAssignment.Endpoints)
			require.Len(t, b.StaticResources.Clusters[0].LoadAssignment.Endpoints, 1)
			require.NotNil(t, b.StaticResources.Clusters[0].LoadAssignment.Endpoints[0])
			require.NotNil(t, b.StaticResources.Clusters[0].LoadAssignment.Endpoints[0].LbEndpoints)
			require.Len(t, b.StaticResources.Clusters[0].LoadAssignment.Endpoints[0].LbEndpoints, 1)
			require.NotNil(t, b.StaticResources.Clusters[0].LoadAssignment.Endpoints[0].LbEndpoints[0])
			require.NotNil(t, b.StaticResources.Clusters[0].LoadAssignment.Endpoints[0].LbEndpoints[0].GetEndpoint())
			require.NotNil(t, b.StaticResources.Clusters[0].LoadAssignment.Endpoints[0].LbEndpoints[0].GetEndpoint().Address)
			require.NotNil(t, b.StaticResources.Clusters[0].LoadAssignment.Endpoints[0].LbEndpoints[0].GetEndpoint().Address.GetSocketAddress())
			require.EqualValues(t, "127.0.0.1", b.StaticResources.Clusters[0].LoadAssignment.Endpoints[0].LbEndpoints[0].GetEndpoint().Address.GetSocketAddress().Address)
			require.EqualValues(t, 12345, b.StaticResources.Clusters[0].LoadAssignment.Endpoints[0].LbEndpoints[0].GetEndpoint().Address.GetSocketAddress().GetPortValue())
		})
	})
	t.Run("Without WebSocket", func(t *testing.T) {
		renderAndPrintGatewayConfig(t, Config{
			DefaultDestination: ConfigDestination{
				Targets: []ConfigDestinationTarget{
					ConfigDestinationTargetEndpoint{
						Host: "127.0.0.1",
						Port: 12345,
					},
				},
			},
		}, func(t *testing.T, b *pbEnvoyBootstrapV3.Bootstrap) {
			require.NotNil(t, b)
			require.NotNil(t, b.StaticResources)
			require.NotNil(t, b.StaticResources.Listeners)
			require.Len(t, b.StaticResources.Listeners, 1)
			require.NotNil(t, b.StaticResources.Listeners[0])
			require.NotNil(t, b.StaticResources.Listeners[0].DefaultFilterChain)
			require.NotNil(t, b.StaticResources.Listeners[0].DefaultFilterChain.Filters)
			require.Len(t, b.StaticResources.Listeners[0].DefaultFilterChain.Filters, 1)
			require.NotNil(t, b.StaticResources.Listeners[0].DefaultFilterChain.Filters[0])
			var o httpConnectionManagerAPI.HttpConnectionManager
			tgrpc.GRPCAnyCastAs(t, b.StaticResources.Listeners[0].DefaultFilterChain.Filters[0].GetTypedConfig(), &o)
			requireListenerHTTP2NoAllowConnect(t, &o)
			rc := o.GetRouteConfig()
			require.NotNil(t, rc)
			require.NotNil(t, rc.VirtualHosts)
			require.Len(t, rc.VirtualHosts, 1)
			require.NotNil(t, rc.VirtualHosts[0])
			require.Len(t, rc.VirtualHosts[0].Routes, 1)
			require.NotNil(t, rc.VirtualHosts[0].Routes[0])
			r := rc.VirtualHosts[0].Routes[0].GetRoute()
			require.NotNil(t, r)
			require.Len(t, r.UpgradeConfigs, 0)
		})
	})

	t.Run("With WebSocket but feature disabled", func(t *testing.T) {
		renderAndPrintGatewayConfig(t, Config{
			DefaultDestination: ConfigDestination{
				Targets: []ConfigDestinationTarget{
					ConfigDestinationTargetEndpoint{
						Host: "127.0.0.1",
						Port: 12345,
					},
				},
				UpgradeConfigs: ConfigDestinationsUpgrade{
					{
						Type: "websocket",
					},
				},
			},
			// Options.WebSocketsHTTP2 left unset (feature off): the route keeps its websocket upgrade
			// (HTTP/1) but Extended CONNECT must not be enabled on the listener.
		}, func(t *testing.T, b *pbEnvoyBootstrapV3.Bootstrap) {
			require.NotNil(t, b)
			require.Len(t, b.StaticResources.Listeners, 1)
			var o httpConnectionManagerAPI.HttpConnectionManager
			tgrpc.GRPCAnyCastAs(t, b.StaticResources.Listeners[0].DefaultFilterChain.Filters[0].GetTypedConfig(), &o)
			requireListenerHTTP2NoAllowConnect(t, &o)
			r := o.GetRouteConfig().VirtualHosts[0].Routes[0].GetRoute()
			require.Len(t, r.UpgradeConfigs, 1, "the route websocket upgrade must still be configured even with the HTTP/2 feature off")
			require.EqualValues(t, "websocket", r.UpgradeConfigs[0].UpgradeType)
		})
	})

	t.Run("With WebSocket to HTTP1 upstream", func(t *testing.T) {
		// Feature on + websocket upgrade, but the upstream is HTTP/1: Extended CONNECT must NOT be
		// advertised on the listener (the websocket is served over the classic HTTP/1 Upgrade), while
		// the route keeps its websocket upgrade.
		renderAndPrintGatewayConfig(t, Config{
			DefaultDestination: ConfigDestination{
				Targets: []ConfigDestinationTarget{
					ConfigDestinationTargetEndpoint{
						Host: "127.0.0.1",
						Port: 12345,
					},
				},
				UpgradeConfigs: ConfigDestinationsUpgrade{
					{
						Type: "websocket",
					},
				},
			},
			Options: &ConfigOptions{
				WebSocketsHTTP2: util.NewType(true),
			},
		}, func(t *testing.T, b *pbEnvoyBootstrapV3.Bootstrap) {
			require.NotNil(t, b)
			require.NotNil(t, b.StaticResources)
			require.NotNil(t, b.StaticResources.Listeners)
			require.Len(t, b.StaticResources.Listeners, 1)
			require.NotNil(t, b.StaticResources.Listeners[0])
			require.NotNil(t, b.StaticResources.Listeners[0].DefaultFilterChain)
			require.NotNil(t, b.StaticResources.Listeners[0].DefaultFilterChain.Filters)
			require.Len(t, b.StaticResources.Listeners[0].DefaultFilterChain.Filters, 1)
			require.NotNil(t, b.StaticResources.Listeners[0].DefaultFilterChain.Filters[0])
			var o httpConnectionManagerAPI.HttpConnectionManager
			tgrpc.GRPCAnyCastAs(t, b.StaticResources.Listeners[0].DefaultFilterChain.Filters[0].GetTypedConfig(), &o)
			requireListenerHTTP2NoAllowConnect(t, &o)
			rc := o.GetRouteConfig()
			require.NotNil(t, rc)
			require.NotNil(t, rc.VirtualHosts)
			require.Len(t, rc.VirtualHosts, 1)
			require.NotNil(t, rc.VirtualHosts[0])
			require.Len(t, rc.VirtualHosts[0].Routes, 1)
			require.NotNil(t, rc.VirtualHosts[0].Routes[0])
			r := rc.VirtualHosts[0].Routes[0].GetRoute()
			require.NotNil(t, r)
			require.Len(t, r.UpgradeConfigs, 1)
			require.NotNil(t, r.UpgradeConfigs[0])
			require.EqualValues(t, "websocket", r.UpgradeConfigs[0].UpgradeType)
			require.NotNil(t, r.UpgradeConfigs[0].Enabled)
			require.True(t, r.UpgradeConfigs[0].Enabled.GetValue())
		})
	})

	t.Run("With WebSocket to HTTP2 upstream", func(t *testing.T) {
		// Feature on + websocket upgrade to an HTTP/2 upstream: Extended CONNECT is advertised on the
		// listener so an HTTP/2 client can tunnel the websocket end to end.
		renderAndPrintGatewayConfig(t, Config{
			DefaultDestination: ConfigDestination{
				Protocol: util.NewType(ConfigDestinationProtocolHTTP2),
				Targets: []ConfigDestinationTarget{
					ConfigDestinationTargetEndpoint{
						Host: "127.0.0.1",
						Port: 12345,
					},
				},
				UpgradeConfigs: ConfigDestinationsUpgrade{
					{
						Type: "websocket",
					},
				},
			},
			Options: &ConfigOptions{
				WebSocketsHTTP2: util.NewType(true),
			},
		}, func(t *testing.T, b *pbEnvoyBootstrapV3.Bootstrap) {
			require.Len(t, b.StaticResources.Listeners, 1)
			var o httpConnectionManagerAPI.HttpConnectionManager
			tgrpc.GRPCAnyCastAs(t, b.StaticResources.Listeners[0].DefaultFilterChain.Filters[0].GetTypedConfig(), &o)
			requireListenerHTTP2AllowConnect(t, &o)
			r := o.GetRouteConfig().VirtualHosts[0].Routes[0].GetRoute()
			require.Len(t, r.UpgradeConfigs, 1)
			require.EqualValues(t, "websocket", r.UpgradeConfigs[0].UpgradeType)
		})
	})

	t.Run("With WebSocket feature off keeps Extended CONNECT off for HTTP2 upstream", func(t *testing.T) {
		// Even with an HTTP/2 upstream websocket, the feature being off must keep Extended CONNECT off.
		renderAndPrintGatewayConfig(t, Config{
			DefaultDestination: ConfigDestination{
				Protocol: util.NewType(ConfigDestinationProtocolHTTP2),
				Targets: []ConfigDestinationTarget{
					ConfigDestinationTargetEndpoint{
						Host: "127.0.0.1",
						Port: 12345,
					},
				},
				UpgradeConfigs: ConfigDestinationsUpgrade{
					{
						Type: "websocket",
					},
				},
			},
			// Options.WebSocketsHTTP2 left unset (feature off).
		}, func(t *testing.T, b *pbEnvoyBootstrapV3.Bootstrap) {
			require.Len(t, b.StaticResources.Listeners, 1)
			var o httpConnectionManagerAPI.HttpConnectionManager
			tgrpc.GRPCAnyCastAs(t, b.StaticResources.Listeners[0].DefaultFilterChain.Filters[0].GetTypedConfig(), &o)
			requireListenerHTTP2NoAllowConnect(t, &o)
		})
	})

	t.Run("With Multi WebSocket", func(t *testing.T) {
		renderAndPrintGatewayConfig(t, Config{
			DefaultDestination: ConfigDestination{
				Targets: []ConfigDestinationTarget{
					ConfigDestinationTargetEndpoint{
						Host: "127.0.0.1",
						Port: 12345,
					},
				},
				UpgradeConfigs: ConfigDestinationsUpgrade{
					{
						Type: "websocket",
					},
					{
						Type:    "websocket",
						Enabled: util.NewType(false),
					},
				},
			},
		}, func(t *testing.T, b *pbEnvoyBootstrapV3.Bootstrap) {
			require.NotNil(t, b)
			require.NotNil(t, b.StaticResources)
			require.NotNil(t, b.StaticResources.Listeners)
			require.Len(t, b.StaticResources.Listeners, 1)
			require.NotNil(t, b.StaticResources.Listeners[0])
			require.NotNil(t, b.StaticResources.Listeners[0].DefaultFilterChain)
			require.NotNil(t, b.StaticResources.Listeners[0].DefaultFilterChain.Filters)
			require.Len(t, b.StaticResources.Listeners[0].DefaultFilterChain.Filters, 1)
			require.NotNil(t, b.StaticResources.Listeners[0].DefaultFilterChain.Filters[0])
			var o httpConnectionManagerAPI.HttpConnectionManager
			tgrpc.GRPCAnyCastAs(t, b.StaticResources.Listeners[0].DefaultFilterChain.Filters[0].GetTypedConfig(), &o)
			rc := o.GetRouteConfig()
			require.NotNil(t, rc)
			require.NotNil(t, rc.VirtualHosts)
			require.Len(t, rc.VirtualHosts, 1)
			require.NotNil(t, rc.VirtualHosts[0])
			require.Len(t, rc.VirtualHosts[0].Routes, 1)
			require.NotNil(t, rc.VirtualHosts[0].Routes[0])
			r := rc.VirtualHosts[0].Routes[0].GetRoute()
			require.NotNil(t, r)
			require.Len(t, r.UpgradeConfigs, 2)
			require.NotNil(t, r.UpgradeConfigs[0])
			require.NotNil(t, r.UpgradeConfigs[1])
			require.EqualValues(t, "websocket", r.UpgradeConfigs[0].UpgradeType)
			require.NotNil(t, r.UpgradeConfigs[0].Enabled)
			require.True(t, r.UpgradeConfigs[0].Enabled.GetValue())
			require.EqualValues(t, "websocket", r.UpgradeConfigs[1].UpgradeType)
			require.NotNil(t, r.UpgradeConfigs[1].Enabled)
			require.False(t, r.UpgradeConfigs[1].Enabled.GetValue())
		})
	})

	t.Run("Default", func(t *testing.T) {
		renderAndPrintGatewayConfig(t, Config{
			DefaultDestination: ConfigDestination{
				Targets: []ConfigDestinationTarget{
					ConfigDestinationTargetEndpoint{
						Host: "127.0.0.1",
						Port: 12345,
					},
				},
				Type: util.NewType(ConfigDestinationTypeHTTPS),
			},
			DefaultTLS: &ConfigTLS{
				CertificatePath: "/test",
				PrivateKeyPath:  "/test12",
			},
		})
	})

	t.Run("Default", func(t *testing.T) {
		renderAndPrintGatewayConfig(t, Config{
			DefaultDestination: ConfigDestination{
				Targets: []ConfigDestinationTarget{
					ConfigDestinationTargetEndpoint{
						Host: "127.0.0.1",
						Port: 12345,
					},
				},
				Path: util.NewType("/test/path/"),
				Type: util.NewType(ConfigDestinationTypeHTTPS),
			},
			DefaultTLS: &ConfigTLS{
				CertificatePath: "/test",
				PrivateKeyPath:  "/test12",
			},
		})
	})

	t.Run("Default", func(t *testing.T) {
		renderAndPrintGatewayConfig(t, Config{
			DefaultDestination: ConfigDestination{
				Targets: []ConfigDestinationTarget{
					ConfigDestinationTargetEndpoint{
						Host: "127.0.0.1",
						Port: 12345,
					},
				},
				Path: util.NewType("/test/path/"),
				Type: util.NewType(ConfigDestinationTypeHTTPS),
			},
			DefaultTLS: &ConfigTLS{
				CertificatePath: "/test",
				PrivateKeyPath:  "/test12",
			},
			Destinations: ConfigDestinations{
				"/test/": {
					Targets: []ConfigDestinationTarget{
						ConfigDestinationTargetEndpoint{
							Host: "127.0.0.1",
							Port: 12346,
						},
					},
					Path: util.NewType("/test/path/"),
					Type: util.NewType(ConfigDestinationTypeHTTPS),
				},
			},
		})
	})

	t.Run("Default", func(t *testing.T) {
		renderAndPrintGatewayConfig(t, Config{
			DefaultDestination: ConfigDestination{
				Targets: []ConfigDestinationTarget{
					ConfigDestinationTargetEndpoint{
						Host: "127.0.0.1",
						Port: 12345,
					},
				},
				Path: util.NewType("/test/path/"),
				Type: util.NewType(ConfigDestinationTypeHTTPS),
			},
			DefaultTLS: &ConfigTLS{
				CertificatePath: "/test",
				PrivateKeyPath:  "/test12",
			},
			Destinations: ConfigDestinations{
				"/_test/": {
					Targets: []ConfigDestinationTarget{
						ConfigDestinationTargetEndpoint{
							Host: "127.0.0.1",
							Port: 12346,
						},
					},
					Path: util.NewType("/test/path/"),
					Type: util.NewType(ConfigDestinationTypeHTTP),
				},
			},
		})
	})

	t.Run("Default", func(t *testing.T) {
		renderAndPrintGatewayConfig(t, Config{
			DefaultDestination: ConfigDestination{
				Targets: []ConfigDestinationTarget{
					ConfigDestinationTargetEndpoint{
						Host: "127.0.0.1",
						Port: 12345,
					},
				},
				Path: util.NewType("/test/path/"),
				Type: util.NewType(ConfigDestinationTypeHTTPS),
			},
			DefaultTLS: &ConfigTLS{
				CertificatePath: "/test",
				PrivateKeyPath:  "/test12",
			},
			SNI: []ConfigSNI{
				{
					ConfigTLS: ConfigTLS{
						CertificatePath: "/cp",
						PrivateKeyPath:  "/pp",
					},
					ServerNames: []string{
						"example.com",
					},
				},
			},
			Destinations: ConfigDestinations{
				"/_test/": {
					Targets: []ConfigDestinationTarget{
						ConfigDestinationTargetEndpoint{
							Host: "127.0.0.1",
							Port: 12346,
						},
					},
					Path: util.NewType("/test/path/"),
					Type: util.NewType(ConfigDestinationTypeHTTP),
				},
			},
		})
	})

	t.Run("Default", func(t *testing.T) {
		renderAndPrintGatewayConfig(t, Config{
			DefaultDestination: ConfigDestination{
				Targets: []ConfigDestinationTarget{
					ConfigDestinationTargetEndpoint{
						Host: "127.0.0.1",
						Port: 12345,
					},
				},
				Path: util.NewType("/test/path/"),
				Type: util.NewType(ConfigDestinationTypeHTTPS),
			},
			DefaultTLS: &ConfigTLS{
				CertificatePath: "/test",
				PrivateKeyPath:  "/test12",
			},
			SNI: []ConfigSNI{
				{
					ConfigTLS: ConfigTLS{
						CertificatePath: "/cp",
						PrivateKeyPath:  "/pp",
					},
					ServerNames: []string{
						"example.com",
					},
				},
				{
					ConfigTLS: ConfigTLS{
						CertificatePath: "/c2",
						PrivateKeyPath:  "/p2",
					},
					ServerNames: []string{
						"2.example.com",
					},
				},
			},
			Destinations: ConfigDestinations{
				"/_test/": {
					Targets: []ConfigDestinationTarget{
						ConfigDestinationTargetEndpoint{
							Host: "127.0.0.1",
							Port: 12346,
						},
					},
					Path: util.NewType("/test/path/"),
					Type: util.NewType(ConfigDestinationTypeHTTP),
				},
			},
		})
	})

	t.Run("Default", func(t *testing.T) {
		type td struct {
			Data string `json:"data"`
		}
		renderAndPrintGatewayConfig(t, Config{
			DefaultDestination: ConfigDestination{
				Targets: []ConfigDestinationTarget{
					ConfigDestinationTargetEndpoint{
						Host: "127.0.0.1",
						Port: 12345,
					},
				},
				Path: util.NewType("/test/path/"),
				Type: util.NewType(ConfigDestinationTypeHTTPS),
			},
			DefaultTLS: &ConfigTLS{
				CertificatePath: "/test",
				PrivateKeyPath:  "/test12",
			},
			SNI: []ConfigSNI{
				{
					ConfigTLS: ConfigTLS{
						CertificatePath: "/cp",
						PrivateKeyPath:  "/pp",
					},
					ServerNames: []string{
						"example.com",
					},
				},
				{
					ConfigTLS: ConfigTLS{
						CertificatePath: "/c2",
						PrivateKeyPath:  "/p2",
					},
					ServerNames: []string{
						"2.example.com",
					},
				},
			},
			Destinations: ConfigDestinations{
				"/_test/": {
					Targets: []ConfigDestinationTarget{
						ConfigDestinationTargetEndpoint{
							Host: "127.0.0.1",
							Port: 12346,
						},
					},
					Path: util.NewType("/test/path/"),
					Type: util.NewType(ConfigDestinationTypeHTTP),
				},
				"/_test2": {
					Type: util.NewType(ConfigDestinationTypeStatic),
					Static: &ConfigDestinationStatic[td]{
						Code: util.NewType[uint32](302),
						Response: td{
							Data: "TEST",
						},
					},
				},
			},
		})
	})

	t.Run("Default", func(t *testing.T) {
		cfg := Config{
			DefaultDestination: ConfigDestination{
				Targets: []ConfigDestinationTarget{
					ConfigDestinationTargetEndpoint{
						Host: "127.0.0.1",
						Port: 12345,
					},
					ConfigDestinationTargetEndpoint{
						Host: "127.0.0.1",
						Port: 12346,
					},
					ConfigDestinationTargetEndpoint{
						Host: "127.0.0.1",
						Port: 12347,
					},
				},
				Path: util.NewType("/"),
				Type: util.NewType(ConfigDestinationTypeHTTPS),
			},
			Destinations: ConfigDestinations{
				"/_test/": {
					Redirect: &ConfigDestinationRedirect{
						Code: goHttp.StatusTemporaryRedirect,
					},
					Path: util.NewType("/test/path/"),
					Type: util.NewType(ConfigDestinationTypeRedirect),
					ResponseHeaders: map[string]string{
						"A": "B",
						"C": "C",
						"D": "D",
					},
				},
			},
		}
		a := renderAndPrintGatewayConfig(t, cfg)

		for id := 0; id < 128; id++ {
			t.Run(fmt.Sprintf("id:%d", id), func(t *testing.T) {
				require.Equal(t, a, renderAndPrintGatewayConfig(t, cfg))
			})
		}
	})
}

// Test_GatewayConfig_SDSRequiresNode is a regression guard: whenever the static bootstrap serves TLS
// via SDS, Envoy requires a node identity, otherwise it aborts with
// "TlsCertificateSdsApi: node 'id' and 'cluster' are required". The static bootstrap must therefore
// always set Node.Id and Node.Cluster.
func Test_GatewayConfig_SDSRequiresNode(t *testing.T) {
	cfg := Config{
		DefaultDestination: ConfigDestination{
			Targets: []ConfigDestinationTarget{
				ConfigDestinationTargetEndpoint{
					Host: "127.0.0.1",
					Port: 12345,
				},
			},
		},
		DefaultTLS: &ConfigTLS{
			Name:            "internal",
			CertificatePath: "/etc/gateway/tls/tls.crt",
			PrivateKeyPath:  "/etc/gateway/tls/tls.key",
			WatchDir:        "/etc/gateway/tls",
			SDSPath:         "/etc/gateway/sds/internal.yaml",
		},
	}

	// The listener must actually reference SDS for this test to be meaningful.
	sds, err := cfg.RenderSDS()
	require.NoError(t, err)
	require.NotEmpty(t, sds, "expected the config to render SDS secret files")

	b, err := cfg.Render()
	require.NoError(t, err)
	require.NotNil(t, b.Node, "static bootstrap must set Node when SDS is used")
	require.NotEmpty(t, b.Node.Id, "Envoy requires node.id when SDS is used")
	require.NotEmpty(t, b.Node.Cluster, "Envoy requires node.cluster when SDS is used")
}

// Test_GatewayConfig_UpstreamWebSocketAllowConnect verifies that a websocket upgrade also enables
// Extended CONNECT on an HTTP/2 upstream cluster, so a WebSocket tunnelled over the downstream
// connection can be forwarded when the upstream itself speaks HTTP/2. On an HTTP/1.1 upstream Envoy
// translates the tunnel into a standard HTTP/1.1 Upgrade, so no HTTP/2 option is set there.
func Test_GatewayConfig_UpstreamWebSocketAllowConnect(t *testing.T) {
	upstreamHTTP2 := func(t *testing.T, d ConfigDestination) *pbEnvoyCoreV3.Http2ProtocolOptions {
		c, err := d.RenderCluster("test", nil)
		require.NoError(t, err)
		require.NotNil(t, c)
		a, ok := c.TypedExtensionProtocolOptions["envoy.extensions.upstreams.http.v3.HttpProtocolOptions"]
		require.True(t, ok, "upstream HttpProtocolOptions must be rendered")
		var o upstreamHttpApi.HttpProtocolOptions
		tgrpc.GRPCAnyCastAs(t, a, &o)
		return o.GetExplicitHttpConfig().GetHttp2ProtocolOptions()
	}

	target := ConfigDestinationTargetEndpoint{Host: "127.0.0.1", Port: 12345}
	ws := ConfigDestinationsUpgrade{{Type: "websocket"}}

	t.Run("HTTP/2 upstream with websocket enables allowConnect", func(t *testing.T) {
		h2 := upstreamHTTP2(t, ConfigDestination{
			Type:           util.NewType(ConfigDestinationTypeHTTP),
			Protocol:       util.NewType(ConfigDestinationProtocolHTTP2),
			Targets:        []ConfigDestinationTarget{target},
			UpgradeConfigs: ws,
		})
		require.NotNil(t, h2)
		require.True(t, h2.AllowConnect, "an HTTP/2 upstream carrying a websocket must allow Extended CONNECT")
	})

	t.Run("HTTP/2 upstream without websocket keeps allowConnect off", func(t *testing.T) {
		h2 := upstreamHTTP2(t, ConfigDestination{
			Type:     util.NewType(ConfigDestinationTypeHTTP),
			Protocol: util.NewType(ConfigDestinationProtocolHTTP2),
			Targets:  []ConfigDestinationTarget{target},
		})
		require.NotNil(t, h2)
		require.False(t, h2.AllowConnect)
	})

	t.Run("HTTP/1.1 upstream with websocket sets no HTTP/2 options", func(t *testing.T) {
		require.Nil(t, upstreamHTTP2(t, ConfigDestination{
			Type:           util.NewType(ConfigDestinationTypeHTTP),
			Protocol:       util.NewType(ConfigDestinationProtocolHTTP1),
			Targets:        []ConfigDestinationTarget{target},
			UpgradeConfigs: ws,
		}), "an HTTP/1.1 upstream must not carry HTTP/2 protocol options")
	})
}

func Test_GatewayConfig_AltStatName(t *testing.T) {
	// A route-backed destination carries an AltStatName (the owning ArangoRoute's namespace/name); the
	// rendered Envoy cluster keeps its hashed Name for routing but emits upstream stats under the readable
	// alt_stat_name, so per-route gateway traffic is attributable to the route.
	renderAndPrintGatewayConfig(t, Config{
		DefaultDestination: ConfigDestination{
			Targets: []ConfigDestinationTarget{
				ConfigDestinationTargetEndpoint{Host: "127.0.0.1", Port: 12345},
			},
		},
		Destinations: ConfigDestinations{
			"/my-app": ConfigDestination{
				AltStatName: util.NewType("my-ns/my-route"),
				Type:        util.NewType(ConfigDestinationTypeHTTP),
				Targets: []ConfigDestinationTarget{
					ConfigDestinationTargetEndpoint{Host: "10.0.0.1", Port: 8529},
				},
			},
		},
	}, func(t *testing.T, b *pbEnvoyBootstrapV3.Bootstrap) {
		require.NotNil(t, b)
		require.NotNil(t, b.StaticResources)

		wantName := fmt.Sprintf("cluster_%s", util.SHA256FromString("/my-app"))

		var route, def bool
		for _, c := range b.StaticResources.Clusters {
			switch c.GetName() {
			case wantName:
				route = true
				require.Equal(t, "my-ns/my-route", c.AltStatName,
					"route-backed cluster must emit stats under the ArangoRoute namespace/name")
			case "default":
				def = true
				require.Empty(t, c.AltStatName, "default cluster must not carry an alt_stat_name")
			}
		}
		require.True(t, route, "route-backed cluster %q must be rendered", wantName)
		require.True(t, def, "default cluster must be rendered")
	})
}
