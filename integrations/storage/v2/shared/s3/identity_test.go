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

package s3

import (
	"context"
	goHttp "net/http"
	goStrings "strings"
	"testing"

	"github.com/aws/aws-sdk-go/aws/request"
	"github.com/stretchr/testify/require"

	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
)

func withUser(user string) context.Context {
	return authenticator.WithIdentity(context.Background(), &authenticator.Identity{User: util.NewType(user)})
}

func Test_headerSafe(t *testing.T) {
	require.Equal(t, "alice", headerSafe("alice"))
	require.Equal(t, "user@example.com", headerSafe("user@example.com"))
	require.Equal(t, "ali_ce", headerSafe("ali ce"))
	require.Equal(t, "a_b", headerSafe("a\r\nb"), "control characters must not survive into a header")
	require.Equal(t, "a_b", headerSafe("a\tb"))
	require.Equal(t, "", headerSafe(""))
	require.Equal(t, "", headerSafe("   "))
	require.Equal(t, "ab", headerSafe("\x00ab\x00"), "leading/trailing separators are trimmed")
	require.LessOrEqual(t, len(headerSafe(goStrings.Repeat("x", callerIdentityMaxLength*2))), callerIdentityMaxLength)
}

func Test_callerIdentity(t *testing.T) {
	t.Run("No identity in context", func(t *testing.T) {
		_, ok := callerIdentity(context.Background())
		require.False(t, ok)
	})

	t.Run("Empty user", func(t *testing.T) {
		_, ok := callerIdentity(withUser(""))
		require.False(t, ok)
	})

	t.Run("User reduced to nothing by sanitization", func(t *testing.T) {
		_, ok := callerIdentity(withUser("\r\n"))
		require.False(t, ok)
	})

	t.Run("Authenticated user", func(t *testing.T) {
		v, ok := callerIdentity(withUser("alice"))
		require.True(t, ok)
		require.Equal(t, "alice", v)
	})

	t.Run("Sanitized user", func(t *testing.T) {
		v, ok := callerIdentity(withUser("alice\r\nX-Injected: 1"))
		require.True(t, ok)
		require.Equal(t, "alice_X-Injected:_1", v)
		require.NotContains(t, v, "\n")
		require.NotContains(t, v, "\r")
	})
}

func runUserAgentHandler(t *testing.T, ctx context.Context) string {
	httpReq, err := goHttp.NewRequest(goHttp.MethodGet, "https://s3.example.com", nil)
	require.NoError(t, err)

	req := &request.Request{HTTPRequest: httpReq}
	req.SetContext(ctx)

	callerIdentityUserAgentHandler().Fn(req)

	return req.HTTPRequest.Header.Get("User-Agent")
}

func Test_callerIdentityUserAgentHandler(t *testing.T) {
	t.Run("Authenticated request carries the caller marker", func(t *testing.T) {
		ua := runUserAgentHandler(t, withUser("alice"))
		require.Contains(t, ua, callerUserAgentPrefix+"alice")
	})

	t.Run("Unauthenticated request is left untouched", func(t *testing.T) {
		ua := runUserAgentHandler(t, context.Background())
		require.NotContains(t, ua, callerUserAgentPrefix)
	})
}

func Test_uploadInput_Metadata(t *testing.T) {
	i := &ios{config: Configuration{BucketName: "bucket"}}

	t.Run("Authenticated write records the caller as object metadata", func(t *testing.T) {
		in := i.uploadInput(withUser("alice"), "path/to/object")
		require.NotNil(t, in.Metadata)
		v, ok := in.Metadata[callerMetadataKey]
		require.True(t, ok)
		require.NotNil(t, v)
		require.Equal(t, "alice", *v)
		require.Equal(t, "bucket", util.TypeOrDefault(in.Bucket))
	})

	t.Run("Unauthenticated write sets no credentials metadata", func(t *testing.T) {
		in := i.uploadInput(context.Background(), "path/to/object")
		require.Nil(t, in.Metadata)
	})
}
