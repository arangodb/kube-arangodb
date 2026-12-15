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

func Test_DeploymentSpecGateway_Logs(t *testing.T) {
	t.Run("Nil gateway", func(t *testing.T) {
		var g *DeploymentSpecGateway

		require.False(t, g.GetLogs().GetAccess().IsEnabled())
		require.Equal(t, DeploymentSpecGatewayLogsAccessDefaultFormat, g.GetLogs().GetAccess().GetFormat())
		require.NoError(t, g.Validate())
	})

	t.Run("Not set", func(t *testing.T) {
		g := &DeploymentSpecGateway{}

		require.False(t, g.GetLogs().GetAccess().IsEnabled())
		require.Equal(t, DeploymentSpecGatewayLogsAccessDefaultFormat, g.GetLogs().GetAccess().GetFormat())
		require.NoError(t, g.Validate())
	})

	t.Run("Empty access log", func(t *testing.T) {
		g := &DeploymentSpecGateway{Logs: &DeploymentSpecGatewayLogs{Access: &DeploymentSpecGatewayLogsAccess{}}}

		require.False(t, g.GetLogs().GetAccess().IsEnabled())
		require.Equal(t, DeploymentSpecGatewayLogsAccessDefaultFormat, g.GetLogs().GetAccess().GetFormat())
		require.NoError(t, g.Validate())
	})

	t.Run("Enabled with a format", func(t *testing.T) {
		g := &DeploymentSpecGateway{Logs: &DeploymentSpecGatewayLogs{Access: &DeploymentSpecGatewayLogsAccess{
			Enabled: util.NewType(true),
			Format:  util.NewType("%RESPONSE_CODE%"),
		}}}

		require.True(t, g.GetLogs().GetAccess().IsEnabled())
		require.Equal(t, "%RESPONSE_CODE%", g.GetLogs().GetAccess().GetFormat())
		require.NoError(t, g.Validate())
	})

	t.Run("Enabled with an empty format", func(t *testing.T) {
		g := &DeploymentSpecGateway{Logs: &DeploymentSpecGatewayLogs{Access: &DeploymentSpecGatewayLogsAccess{
			Enabled: util.NewType(true),
			Format:  util.NewType(""),
		}}}

		require.True(t, g.GetLogs().GetAccess().IsEnabled())
		require.Equal(t, DeploymentSpecGatewayLogsAccessDefaultFormat, g.GetLogs().GetAccess().GetFormat())
		require.NoError(t, g.Validate())
	})
}
