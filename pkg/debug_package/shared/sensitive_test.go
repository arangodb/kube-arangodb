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
	"encoding/json"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"

	"github.com/arangodb/kube-arangodb/pkg/debug_package/cli"
	"github.com/arangodb/kube-arangodb/pkg/util"
)

func Test_HideSensitiveValues(t *testing.T) {
	cmd := &cobra.Command{}
	cli.Register(cmd)

	in := []byte(`{"license":{"key":"secret-key"},"replicas":3,"enabled":true,"list":["a",null],"empty":null}`)

	t.Run("Hidden", func(t *testing.T) {
		out := HideSensitiveValues(in)
		require.NotContains(t, string(out), "secret-key")

		var data map[string]any
		require.NoError(t, json.Unmarshal(out, &data))
		require.Equal(t, util.SHA256([]byte(`"secret-key"`)), data["license"].(map[string]any)["key"])
		require.Equal(t, util.SHA256([]byte("3")), data["replicas"])
		require.Equal(t, util.SHA256([]byte("true")), data["enabled"])
		require.Equal(t, []any{util.SHA256([]byte(`"a"`)), nil}, data["list"])
		require.Contains(t, data, "empty")
		require.Nil(t, data["empty"])
	})

	t.Run("Invalid", func(t *testing.T) {
		out := HideSensitiveValues([]byte("secret-key: {"))
		require.NotContains(t, string(out), "secret-key")
		require.Equal(t, `"`+util.SHA256([]byte("secret-key: {"))+`"`, string(out))
	})

	t.Run("Empty", func(t *testing.T) {
		require.Empty(t, HideSensitiveValues([]byte(nil)))
	})

	t.Run("Disabled", func(t *testing.T) {
		require.NoError(t, cmd.Flags().Set("hide-sensitive-data", "false"))
		defer func() {
			require.NoError(t, cmd.Flags().Set("hide-sensitive-data", "true"))
		}()

		require.Equal(t, in, HideSensitiveValues(in))
	})
}
