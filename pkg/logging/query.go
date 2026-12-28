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
	"regexp"

	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

// queries matches a path or URL with its query: a text with a slash, followed by a question mark
var queries = regexp.MustCompile(`([^\s"'?]*/[^\s"'?]*)\?[^\s"']*`)

// WithoutQuery removes the queries of the paths and URLs in the text. A query can carry credentials, like the
// authorization code of a login, and errors of the requests repeat the URL they were sent to.
func WithoutQuery(in string) string {
	return queries.ReplaceAllString(in, "$1")
}

// ErrWithoutQuery returns the error with the queries of the paths and URLs removed from its text
func ErrWithoutQuery(err error) error {
	if err == nil {
		return nil
	}

	msg := err.Error()

	if clean := WithoutQuery(msg); clean != msg {
		return errors.New(clean)
	}

	return err
}
