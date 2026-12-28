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

package transport

import (
	goHttp "net/http"
	goStrings "strings"

	"github.com/arangodb/kube-arangodb/pkg/logging"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

// ArangoDB logs the changes sent to ArangoDB, and the failed requests
func ArangoDB(parent goHttp.RoundTripper) goHttp.RoundTripper {
	return roundTripper{parent: parent, target: "arangodb", classify: classifyArangoDB}
}

func classifyArangoDB(req *goHttp.Request) request {
	path := req.URL.Path

	var events []logging.Logger
	if goStrings.HasSuffix(path, "/_api/agency/write") || goStrings.HasSuffix(path, "/_api/agency/transact") {
		events = append(events, fipsLogger.DataAccess())
	}

	return request{
		events: events,
		// Reads of the agency use the POST method
		write: isWrite(req) && !goStrings.HasSuffix(path, "/_api/agency/read"),
		fields: func(l logging.Logger) logging.Logger {
			return l.Str("path", path)
		},
	}
}
