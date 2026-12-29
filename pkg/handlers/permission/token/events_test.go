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

package token

import (
	"encoding/json"
	goHttp "net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	adbDriverV2 "github.com/arangodb/go-driver/v2/arangodb"
	adbDriverV2Connection "github.com/arangodb/go-driver/v2/connection"

	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

func Test_ensureArangoDBUser_Events(t *testing.T) {
	for name, tc := range map[string]struct {
		code   int
		fails  bool
		events []string
	}{
		"Created": {code: goHttp.StatusCreated, events: []string{"account-management: User created"}},
		"Exists":  {code: goHttp.StatusConflict},
		"Failed":  {code: goHttp.StatusForbidden, fails: true, events: []string{"account-management: User creation failed"}},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(goHttp.HandlerFunc(func(w goHttp.ResponseWriter, _ *goHttp.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.code)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": tc.code >= 400, "code": tc.code, "user": "alice"})
			}))
			defer server.Close()

			client := adbDriverV2.NewClient(adbDriverV2Connection.NewHttpConnection(adbDriverV2Connection.HttpConfiguration{
				Endpoint:    adbDriverV2Connection.NewRoundRobinEndpoints([]string{server.URL}),
				ContentType: adbDriverV2Connection.ApplicationJSON,
			}))

			out := fipsLogger.Capture(t, true)

			err := (&handler{}).ensureArangoDBUser(t.Context(), client, "alice")
			require.Equal(t, tc.fails, err != nil)
			require.Equal(t, tc.events, out.Events(t))

			for _, record := range out.EventRecords(t) {
				require.Equal(t, "alice", record["user"])
			}
		})
	}
}
