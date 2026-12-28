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

package logging

import (
	"bytes"
	"net/url"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

func Test_WithoutQuery(t *testing.T) {
	for in, expected := range map[string]string{
		"":                                   "",
		"Broken":                             "Broken",
		"Is the member ready? No, it is not": "Is the member ready? No, it is not",
		"invalid character '?' looking for beginning of value": "invalid character '?' looking for beginning of value",
		"dial tcp 10.0.0.1:8529: connect: connection refused":  "dial tcp 10.0.0.1:8529: connect: connection refused",
		"/oauth2/callback":                                                  "/oauth2/callback",
		"/oauth2/callback?code=secret&state=secret":                         "/oauth2/callback",
		`parse "/oauth2/callback?code=secret%zz": invalid URL escape "%zz"`: `parse "/oauth2/callback": invalid URL escape "%zz"`,
		`Get "https://10.96.0.1:443/api/v1/namespaces/default/pods?labelSelector=app%3Dsecret&limit=500": dial tcp 10.96.0.1:443: i/o timeout`: `Get "https://10.96.0.1:443/api/v1/namespaces/default/pods": dial tcp 10.96.0.1:443: i/o timeout`,
		"Unable to fetch https://example.com/chart.tgz?X-Amz-Signature=secret and http://example.com/a?b=secret":                               "Unable to fetch https://example.com/chart.tgz and http://example.com/a",
		"Redirected to 'https://example.com/login?state=secret', which failed":                                                                 "Redirected to 'https://example.com/login', which failed",
		"https://example.com/?secret": "https://example.com/",
	} {
		t.Run(in, func(t *testing.T) {
			require.Equal(t, expected, WithoutQuery(in))
		})
	}
}

func Test_ErrWithoutQuery(t *testing.T) {
	require.NoError(t, ErrWithoutQuery(nil))

	plain := errors.Errorf("Broken")
	require.Equal(t, plain, ErrWithoutQuery(plain), "An error without a query is not replaced")

	failed := &url.Error{Op: "Get", URL: "https://example.com/oauth2/callback?code=secret-code", Err: plain}

	require.EqualError(t, ErrWithoutQuery(errors.Wrapf(failed, "Request failed")), `Request failed: Get "https://example.com/oauth2/callback": Broken`)
}

func Test_ErrorMapper(t *testing.T) {
	var out bytes.Buffer

	f := NewFactory(zerolog.New(&out))
	f.RegisterLogger("mapped", Info)

	failed := &url.Error{Op: "Get", URL: "https://example.com/oauth2/callback?code=secret-code", Err: errors.Errorf("Broken")}

	f.Get("mapped", WithErrorMapper(ErrWithoutQuery)).Str("user", "alice").Err(failed).Str("id", "1").Info("Failed")
	require.NotContains(t, out.String(), "secret-code")
	require.Contains(t, out.String(), `Get \"https://example.com/oauth2/callback\": Broken`)

	// Loggers without the mapper write the error as it is
	out.Reset()

	f.Get("mapped").Err(failed).Info("Failed")
	require.Contains(t, out.String(), "secret-code")
}
