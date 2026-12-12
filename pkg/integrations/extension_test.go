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

package integrations

import (
	"testing"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"github.com/stretchr/testify/require"
)

func Test_incomingHeaderMatcher(t *testing.T) {
	// The forwarded scheme is passed through under a stable lowercase key so handlers can
	// read it to decide whether to mark cookies Secure.
	k, ok := incomingHeaderMatcher("X-Forwarded-Proto")
	require.True(t, ok)
	require.Equal(t, "x-forwarded-proto", k)

	// Every other header keeps the default grpc-gateway behaviour.
	for _, key := range []string{"Cookie", "Authorization", "X-Some-Custom-Header"} {
		ek, eok := runtime.DefaultHeaderMatcher(key)
		gk, gok := incomingHeaderMatcher(key)
		require.Equal(t, eok, gok, key)
		require.Equal(t, ek, gk, key)
	}
}
