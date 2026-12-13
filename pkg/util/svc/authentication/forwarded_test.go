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

package authentication

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"
)

// Test_ForwardedAuthentication asserts a handler's downstream call re-sends exactly the caller's
// authorization header, and adds nothing when the caller presented none or more than one.
func Test_ForwardedAuthentication(t *testing.T) {
	auth := NewForwardedAuthentication()

	t.Run("forwards the caller authorization", func(t *testing.T) {
		in := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "bearer caller-token"))

		out, err := applyClientAuthentication(in, auth)
		require.NoError(t, err)

		md, ok := metadata.FromOutgoingContext(out)
		require.True(t, ok)
		require.Equal(t, []string{"bearer caller-token"}, md.Get("authorization"))
	})

	t.Run("no incoming authorization adds nothing", func(t *testing.T) {
		out, err := applyClientAuthentication(context.Background(), auth)
		require.NoError(t, err)
		require.False(t, hasOutgoingAuthorization(out))
	})

	t.Run("more than one incoming authorization adds nothing", func(t *testing.T) {
		in := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "bearer a", "authorization", "bearer b"))

		out, err := applyClientAuthentication(in, auth)
		require.NoError(t, err)
		require.False(t, hasOutgoingAuthorization(out))
	})
}
