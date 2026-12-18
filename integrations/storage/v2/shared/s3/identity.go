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

	"github.com/aws/aws-sdk-go/aws/request"

	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
)

const (
	// callerUserAgentPrefix prefixes the authenticated caller marker appended to the S3 request User-Agent.
	callerUserAgentPrefix = "arangodb-storage-user/"
	// callerMetadataKey is the S3 object user-metadata key (stored as x-amz-meta-arangodb-user) that records
	// the authenticated caller which wrote the object.
	callerMetadataKey = "arangodb-user"
	// callerIdentityMaxLength caps the marker length so a pathological identity cannot bloat a header.
	callerIdentityMaxLength = 256
)

// callerIdentity returns the sanitized authenticated caller id carried by ctx (set by the auth interceptor
// and used for RBAC) and whether a usable one is present. It is header-safe: control characters - which could
// otherwise break or inject into an HTTP header - are dropped, and the result is length-capped. When no
// identity is present, or it reduces to nothing after sanitization, ok is false and callers add no marker.
func callerIdentity(ctx context.Context) (string, bool) {
	user := headerSafe(authenticator.GetIdentity(ctx).GetUser())
	if user == "" {
		return "", false
	}
	return user, true
}

// headerSafe reduces s to a value safe to place in an HTTP header: it keeps printable ASCII (0x21-0x7E),
// turns runs of other bytes (spaces, tabs, newlines, control and non-ASCII characters) into a single '_',
// trims a leading/trailing '_', and caps the length.
func headerSafe(s string) string {
	out := make([]byte, 0, len(s))
	pendingSep := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c > 0x20 && c < 0x7f {
			if pendingSep && len(out) > 0 {
				out = append(out, '_')
			}
			pendingSep = false
			out = append(out, c)
			if len(out) >= callerIdentityMaxLength {
				break
			}
		} else {
			pendingSep = true
		}
	}
	return string(out)
}

// callerIdentityUserAgentHandler builds an aws-sdk-go request handler that, per request, appends the
// authenticated caller marker to the User-Agent. The handler reads the identity from the request context
// (the per-call context the integration passes to the ...WithContext S3 operations), so it covers reads,
// writes, head, delete and list. Requests made without an authenticated identity are left untouched.
func callerIdentityUserAgentHandler() request.NamedHandler {
	return request.NamedHandler{
		Name: "arangodb.storage.v2.s3.CallerIdentityUserAgent",
		Fn: func(r *request.Request) {
			if user, ok := callerIdentity(r.Context()); ok {
				request.AddToUserAgent(r, callerUserAgentPrefix+user)
			}
		},
	}
}
