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

package helm

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

func Test_Client_logOperation(t *testing.T) {
	out := fipsLogger.Capture(t, true)

	c := &client{cfg: Configuration{Namespace: "namespace"}}

	c.logOperation("Install", "release", nil)
	c.logOperation("Upgrade", "release", errors.Errorf("Broken"))

	require.Equal(t, []string{
		"configuration-changes: Helm operation succeeded",
		"configuration-changes: Helm operation failed",
	}, out.Events(t))

	for _, record := range out.EventRecords(t) {
		require.Equal(t, "release", record["release"])
		require.Equal(t, "namespace", record["namespace"])
	}
}
