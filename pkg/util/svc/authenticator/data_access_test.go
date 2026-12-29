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

package authenticator

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/arangodb/kube-arangodb/pkg/util"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

func Test_LogDataAccess(t *testing.T) {
	ctx := WithIdentity(t.Context(), &Identity{User: util.NewType("alice")})

	access := func(result error) (err error) {
		defer LogDataAccess(ctx, "meta", "Get", "key")(&err)

		return result
	}

	out := fipsLogger.Capture(t, true)

	require.NoError(t, access(nil))
	require.Error(t, access(status.Error(codes.NotFound, "Not found")))

	require.Equal(t, []string{"data-access: Data access succeeded", "data-access: Data access failed"}, out.Events(t))

	records := out.EventRecords(t)
	require.Equal(t, "NotFound", records[1]["code"])

	for _, record := range records {
		require.Equal(t, "alice", record["user"])
		require.Equal(t, "meta", record["service"])
		require.Equal(t, "Get", record["operation"])
		require.Equal(t, "key", record["resource"])
	}
}
