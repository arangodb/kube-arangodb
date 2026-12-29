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

package shared

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	pbAuthorizationV1 "github.com/arangodb/kube-arangodb/integrations/authorization/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/logging"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

func Test_Events_Permissive(t *testing.T) {
	failing := PluginFunc(func(context.Context, *pbAuthorizationV1.AuthorizationV1PermissionRequest) (*pbAuthorizationV1.AuthorizationV1PermissionResponse, error) {
		return nil, errors.Errorf("Broken")
	})

	for name, tc := range map[string]struct {
		plugin Plugin
		events []string
	}{
		"Allowed": {plugin: NewAlwaysPlugin()},
		"Denied":  {plugin: NewNeverPlugin(), events: []string{"access-control: Access denied, allowed by the permissive mode"}},
		"Failed":  {plugin: failing, events: []string{"access-control: Access evaluation failed, allowed by the permissive mode"}},
	} {
		t.Run(name, func(t *testing.T) {
			out := fipsLogger.Capture(t, true)

			_, err := Permissive(tc.plugin, logging.Global().Get("test")).Evaluate(t.Context(), &pbAuthorizationV1.AuthorizationV1PermissionRequest{
				User: util.NewType("alice"), Action: "a:Read", Resource: "r",
			})
			require.NoError(t, err)
			require.Equal(t, tc.events, out.Events(t))
		})
	}
}
