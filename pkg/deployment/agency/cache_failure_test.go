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

package agency

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

func Test_Cache_logFailure(t *testing.T) {
	c := NewAgencyCache("namespace", "name").(*cache)

	out := fipsLogger.Capture(t, true)

	// Logged once per reason, and again after the agency was available
	for _, err := range []error{nil, errors.Errorf("No Leader"), errors.Errorf("No Leader"), errors.Errorf("Quorum is not present"), nil, errors.Errorf("No Leader")} {
		c.logFailure(err)
	}

	var reasons []any
	for _, record := range out.EventRecords(t) {
		if record[fipsLogger.Field] != nil {
			reasons = append(reasons, record["error"])
		}
	}

	require.Equal(t, []any{"No Leader", "Quorum is not present", "No Leader"}, reasons)
}
