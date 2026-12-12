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

	networkingApi "github.com/arangodb/kube-arangodb/pkg/apis/networking/v1beta1"
)

func Test_gatewayRouteAuthRequired(t *testing.T) {
	// Without RBAC enforcement the route's own authentication.type decides.
	require.False(t, gatewayRouteAuthRequired(networkingApi.ArangoRouteSpecAuthenticationTypeOptional, false))
	require.True(t, gatewayRouteAuthRequired(networkingApi.ArangoRouteSpecAuthenticationTypeRequired, false))

	// With RBAC enforced every route requires authentication, even an optional one.
	require.True(t, gatewayRouteAuthRequired(networkingApi.ArangoRouteSpecAuthenticationTypeOptional, true))
	require.True(t, gatewayRouteAuthRequired(networkingApi.ArangoRouteSpecAuthenticationTypeRequired, true))
}
