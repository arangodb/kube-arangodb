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
	pbAuthorizationV1 "github.com/arangodb/kube-arangodb/integrations/authorization/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/logging"
	sidecarSvcAuthzTypes "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/types"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

func withRequest(l logging.Logger, req *pbAuthorizationV1.AuthorizationV1PermissionRequest) logging.Logger {
	return l.
		Str("user", req.GetUser()).
		Bool("superuser", req != nil && req.User == nil).
		Strs("roles", req.GetRoles()...).
		Str("action", req.GetAction()).
		Str("resource", req.GetResource())
}

// LogDecision logs the outcome of an authorization decision
func LogDecision(name string, req *pbAuthorizationV1.AuthorizationV1PermissionRequest, resp *pbAuthorizationV1.AuthorizationV1PermissionResponse, err error) {
	l := withRequest(fipsLogger.AccessControl(), req)

	switch {
	case err != nil:
		l.Err(err).Error("%s failed", name)
	case resp.GetEffect() == sidecarSvcAuthzTypes.Effect_Allow:
		l.Str("reason", resp.GetMessage()).Info("%s allowed", name)
	default:
		l.Str("reason", resp.GetMessage()).Warn("%s denied", name)
	}
}

// LogViolation logs a request which the authorization service denies
func LogViolation(req *pbAuthorizationV1.AuthorizationV1PermissionRequest, resp *pbAuthorizationV1.AuthorizationV1PermissionResponse) {
	withRequest(fipsLogger.Violations(), req).Str("reason", resp.GetMessage()).Warn("Access denied")
}
