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

package gateway

import (
	"regexp"
	goStrings "strings"
)

const (
	accessLogHeaderPath         = ":path"
	accessLogHeaderOriginalPath = "x-envoy-original-path"
)

var (
	// accessLogRequestHeader matches %REQ(X)%, %REQ(X?Y)% and %REQ(X?Y):Z%
	accessLogRequestHeader = regexp.MustCompile(`%REQ\(([^()?%]*)(?:\?([^()%]*))?\)((?::\d+)?)%`)

	// accessLogPath matches %PATH%, %PATH(X)%, %PATH(X:Y)% and %PATH(X:Y):Z%
	accessLogPath = regexp.MustCompile(`%PATH(?:\(([^():%]*)(?::([^()%]*))?\))?((?::\d+)?)%`)

	// accessLogQueryParam matches %QUERY_PARAM(X)% and %QUERY_PARAM(X):Z%
	accessLogQueryParam = regexp.MustCompile(`%QUERY_PARAM\([^()%]*\)(?::\d+)?%`)
)

// AccessLogFormatWithoutQuery returns the access log format with the operators which write the query of the request
// replaced by the ones which write the path only. The query can carry credentials, like the authorization code of a
// login. The values of the other headers are written as the format asks for.
func AccessLogFormatWithoutQuery(format string) string {
	format = accessLogRequestHeader.ReplaceAllStringFunc(format, func(operator string) string {
		parts := accessLogRequestHeader.FindStringSubmatch(operator)

		header := goStrings.ToLower(goStrings.TrimSpace(parts[1]))
		alternative := goStrings.ToLower(goStrings.TrimSpace(parts[2]))

		source := ""

		switch {
		case header == accessLogHeaderPath:
			source = "PATH"
		case header == accessLogHeaderOriginalPath && alternative == accessLogHeaderPath:
			source = "ORIG_OR_PATH"
		case header == accessLogHeaderOriginalPath, alternative == accessLogHeaderOriginalPath:
			source = "ORIG"
		case alternative == accessLogHeaderPath:
			source = "PATH"
		default:
			return operator
		}

		return "%PATH(NQ:" + source + ")" + parts[3] + "%"
	})

	format = accessLogPath.ReplaceAllStringFunc(format, func(operator string) string {
		parts := accessLogPath.FindStringSubmatch(operator)

		if parts[2] == "" {
			return "%PATH(NQ)" + parts[3] + "%"
		}

		return "%PATH(NQ:" + parts[2] + ")" + parts[3] + "%"
	})

	return accessLogQueryParam.ReplaceAllString(format, "-")
}
