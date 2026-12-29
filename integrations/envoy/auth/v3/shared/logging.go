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

package shared

import (
	goStrings "strings"

	pbEnvoyAuthV3 "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"

	"github.com/arangodb/kube-arangodb/pkg/logging"
)

// RequestPath returns the path of the request without the query, which can carry credentials
func RequestPath(request *pbEnvoyAuthV3.CheckRequest) string {
	path, _, _ := goStrings.Cut(request.GetAttributes().GetRequest().GetHttp().GetPath(), "?")

	return path
}

// WithRequest adds the fields which identify the request
func WithRequest(l logging.Logger, request *pbEnvoyAuthV3.CheckRequest) logging.Logger {
	http := request.GetAttributes().GetRequest().GetHttp()

	return l.
		Str("method", http.GetMethod()).
		Str("host", http.GetHost()).
		Str("path", RequestPath(request)).
		Str("peer", request.GetAttributes().GetSource().GetAddress().GetSocketAddress().GetAddress())
}
