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

package v1

import (
	"testing"

	"github.com/stretchr/testify/require"

	pbAuthorizationV1 "github.com/arangodb/kube-arangodb/integrations/authorization/v1/definition"
	pbImplAuthorizationV1Shared "github.com/arangodb/kube-arangodb/integrations/authorization/v1/shared"
	"github.com/arangodb/kube-arangodb/pkg/util"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

func Test_Events_Evaluate(t *testing.T) {
	for name, tc := range map[string]struct {
		plugin pbImplAuthorizationV1Shared.Plugin
		events []string
	}{
		"Allowed": {
			plugin: pbImplAuthorizationV1Shared.NewAlwaysPlugin(),
			events: []string{"access-control: Access evaluation allowed"},
		},
		"Denied": {
			plugin: pbImplAuthorizationV1Shared.NewNeverPlugin(),
			events: []string{"access-control: Access evaluation denied", "violations: Access denied"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			out := fipsLogger.Capture(t, true)

			_, err := (&implementation{plugin: tc.plugin}).Evaluate(t.Context(), &pbAuthorizationV1.AuthorizationV1PermissionRequest{
				User: util.NewType("alice"), Action: "a:Read", Resource: "r",
			})
			require.NoError(t, err)
			require.Equal(t, tc.events, out.Events(t))

			for _, record := range out.EventRecords(t) {
				require.Equal(t, "alice", record["user"])
				require.Equal(t, "a:Read", record["action"])
				require.Equal(t, "r", record["resource"])
			}
		})
	}
}
