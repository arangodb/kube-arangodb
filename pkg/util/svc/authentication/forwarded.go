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

	"google.golang.org/grpc/metadata"
)

// NewForwardedAuthentication returns a client authentication that re-sends the authorization header of the
// request currently being served. A handler uses it for a call it makes on behalf of its caller (e.g. an
// authorization check against the central service), so the downstream service authenticates the original
// caller. A gRPC server does not propagate incoming metadata to outgoing calls by itself.
//
// Nothing is added when the incoming request carries no authorization header, or more than one (the
// server-side authenticators accept exactly one value).
func NewForwardedAuthentication() Authentication {
	return forwarded{}
}

type forwarded struct{}

func (forwarded) ExtendAuthentication(ctx context.Context) (string, bool, error) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return "", false, nil
	}

	v := md.Get("authorization")
	if len(v) != 1 || v[0] == "" {
		return "", false, nil
	}

	return v[0], true, nil
}
