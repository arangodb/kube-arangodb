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

package logger

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

// Errors of requests repeat the URL the request was sent to, and its query can carry credentials
func Test_Events_WithoutQuery(t *testing.T) {
	out := Capture(t, true)

	failed := &url.Error{Op: "Get", URL: "https://example.com/oauth2/callback?code=secret-code", Err: errors.Errorf("Broken")}

	for _, l := range loggers {
		l.Err(errors.Wrapf(failed, "Request failed")).Str("user", "alice").Warn("Failed")
	}

	records := out.Records(t)
	require.Len(t, records, len(loggers))

	for _, record := range records {
		require.Equal(t, `Request failed: Get "https://example.com/oauth2/callback": Broken`, record["error"])
		require.Equal(t, "alice", record["user"])
	}

	require.NotContains(t, out.String(), "secret-code")
}
