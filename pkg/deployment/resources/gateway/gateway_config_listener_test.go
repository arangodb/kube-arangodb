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

	pbEnvoyCoreV3 "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	pbEnvoyListenerV3 "github.com/envoyproxy/go-control-plane/envoy/config/listener/v3"
	"github.com/stretchr/testify/require"

	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
	"github.com/arangodb/kube-arangodb/pkg/util"
)

// Test_GatewayConfig_ListenerAddress checks the address the downstream listener binds, in both forms the
// listener is delivered in: the static bootstrap and the dynamic (LDS) resource.
func Test_GatewayConfig_ListenerAddress(t *testing.T) {
	type testCase struct {
		options *ConfigOptions

		address    string
		ipv4Compat bool
	}

	testCases := map[string]testCase{
		"No options": {
			address:    "::",
			ipv4Compat: true,
		},
		"Unset": {
			options:    &ConfigOptions{},
			address:    "::",
			ipv4Compat: true,
		},
		"IPv6 enabled": {
			options:    &ConfigOptions{DisableIPv6: util.NewType(false)},
			address:    "::",
			ipv4Compat: true,
		},
		"IPv6 disabled": {
			options:    &ConfigOptions{DisableIPv6: util.NewType(true)},
			address:    "0.0.0.0",
			ipv4Compat: false,
		},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			cfg := Config{
				DefaultDestination: ConfigDestination{
					Targets: []ConfigDestinationTarget{
						ConfigDestinationTargetEndpoint{
							Host: "127.0.0.1",
							Port: 12345,
						},
					},
				},
				Options: tc.options,
			}

			check := func(t *testing.T, address *pbEnvoyCoreV3.Address) {
				socket := address.GetSocketAddress()
				require.NotNil(t, socket)

				require.Equal(t, tc.address, socket.GetAddress())
				require.Equal(t, tc.ipv4Compat, socket.GetIpv4Compat())
				require.EqualValues(t, shared.ArangoPort, socket.GetPortValue())
			}

			t.Run("Static", func(t *testing.T) {
				b, err := cfg.Render()
				require.NoError(t, err)

				listeners := b.GetStaticResources().GetListeners()
				require.Len(t, listeners, 1)

				check(t, listeners[0].GetAddress())
				require.Empty(t, listeners[0].GetAdditionalAddresses())

				// The admin interface is not part of the switch: it stays on the loopback endpoint.
				require.Equal(t, adminHost, b.GetAdmin().GetAddress().GetSocketAddress().GetAddress())
			})

			t.Run("Dynamic", func(t *testing.T) {
				lds, err := cfg.RenderLDS()
				require.NoError(t, err)
				require.Len(t, lds.GetResources(), 1)

				var listener pbEnvoyListenerV3.Listener
				require.NoError(t, lds.GetResources()[0].UnmarshalTo(&listener))

				check(t, listener.GetAddress())
				require.Empty(t, listener.GetAdditionalAddresses())
			})
		})
	}
}
