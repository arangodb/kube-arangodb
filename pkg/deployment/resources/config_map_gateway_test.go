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
	networkingApi "github.com/arangodb/kube-arangodb/pkg/apis/networking/v1beta1"
	"github.com/arangodb/kube-arangodb/pkg/util"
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
		options := gatewayConfigOptions(api.DeploymentSpec{})

		require.False(t, options.GetAccessLog())
	})

	t.Run("Not set", func(t *testing.T) {
		options := gatewayConfigOptions(access(nil))

		require.False(t, options.GetAccessLog())
	})

	t.Run("Disabled with a format", func(t *testing.T) {
		options := gatewayConfigOptions(access(&api.DeploymentSpecGatewayLogsAccess{
			Enabled: util.NewType(false),
			Format:  util.NewType("%RESPONSE_CODE%"),
		}))

		require.False(t, options.GetAccessLog())
	})

	t.Run("Enabled", func(t *testing.T) {
		options := gatewayConfigOptions(access(&api.DeploymentSpecGatewayLogsAccess{
			Enabled: util.NewType(true),
		}))

		require.True(t, options.GetAccessLog())
		require.NotNil(t, options.AccessLogFormat)
		require.Equal(t, api.DeploymentSpecGatewayLogsAccessDefaultFormat, *options.AccessLogFormat)
		require.Equal(t, api.DeploymentSpecGatewayLogsAccessDefaultFormat+"\n", options.GetAccessLogFormat())
	})

	t.Run("Enabled with a format", func(t *testing.T) {
		options := gatewayConfigOptions(access(&api.DeploymentSpecGatewayLogsAccess{
			Enabled: util.NewType(true),
			Format:  util.NewType("%RESPONSE_CODE%"),
		}))

		require.True(t, options.GetAccessLog())
		require.Equal(t, "%RESPONSE_CODE%\n", options.GetAccessLogFormat())
	})
}

func Test_gatewayConfigOptions_UpstreamTLS(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		options := gatewayConfigOptions(api.DeploymentSpec{})

		require.Equal(t, api.DeploymentSpecGatewayUpstreamTLSVersion12, options.GetUpstreamTLS().GetMinVersion())
		require.Equal(t, api.DeploymentSpecGatewayUpstreamTLSVersion13, options.GetUpstreamTLS().GetMaxVersion())
	})

	t.Run("From the spec", func(t *testing.T) {
		options := gatewayConfigOptions(api.DeploymentSpec{Gateway: &api.DeploymentSpecGateway{
			Upstream: &api.DeploymentSpecGatewayUpstream{TLS: &api.DeploymentSpecGatewayUpstreamTLS{
				MinVersion: util.NewType(api.DeploymentSpecGatewayUpstreamTLSVersion13),
			}},
		}})

		require.Equal(t, api.DeploymentSpecGatewayUpstreamTLSVersion13, options.GetUpstreamTLS().GetMinVersion())
		require.Equal(t, api.DeploymentSpecGatewayUpstreamTLSVersion13, options.GetUpstreamTLS().GetMaxVersion())
	})
}
