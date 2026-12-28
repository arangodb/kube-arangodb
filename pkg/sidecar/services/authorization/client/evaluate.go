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

package client

import (
	pbAuthorizationV1 "github.com/arangodb/kube-arangodb/integrations/authorization/v1/definition"
	sidecarSvcAuthzTypes "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/types"
)

// decision is the result of an evaluation. Unlike the effect of a response it keeps an explicit deny apart from the
// deny which only means that nothing matched.
type decision int

const (
	// decisionNoMatch means that no statement matched the request
	decisionNoMatch decision = iota
	// decisionAllow means that an Allow statement matched the request, and no Deny statement did
	decisionAllow
	// decisionExplicitDeny means that a Deny statement matched the request
	decisionExplicitDeny
)

const (
	messageAccessGranted    = "Access Granted"
	messageExplicitDeny     = "Explicit deny"
	messagePermissionDenied = "Permission denied"
)

// response returns the response of the decision
func (d decision) response() *pbAuthorizationV1.AuthorizationV1PermissionResponse {
	switch d {
	case decisionAllow:
		return &pbAuthorizationV1.AuthorizationV1PermissionResponse{
			Message: messageAccessGranted,
			Effect:  sidecarSvcAuthzTypes.Effect_Allow,
		}
	case decisionExplicitDeny:
		return &pbAuthorizationV1.AuthorizationV1PermissionResponse{
			Message: messageExplicitDeny,
			Effect:  sidecarSvcAuthzTypes.Effect_Deny,
		}
	default:
		return &pbAuthorizationV1.AuthorizationV1PermissionResponse{
			Message: messagePermissionDenied,
			Effect:  sidecarSvcAuthzTypes.Effect_Deny,
		}
	}
}

// EvaluatePolicies evaluates the request against the policies: an explicit deny of any policy wins, otherwise the
// request is allowed if any policy allows it.
func EvaluatePolicies(req *pbAuthorizationV1.AuthorizationV1PermissionRequest, policies ...*Policy) (*pbAuthorizationV1.AuthorizationV1PermissionResponse, error) {
	return evaluatePolicies(req, policies...).response(), nil
}

func evaluatePolicies(req *pbAuthorizationV1.AuthorizationV1PermissionRequest, policies ...*Policy) (result decision) {
	// Debug tracing: the exact action/resource evaluated (e.g. arangod's external-RBAC UseApiVersion
	// check) and the resulting effect. Emitted at Debug so default (Info) operation is unaffected;
	// enable with --log.level=debug (or authz-pool-client=debug).
	defer func() {
		resp := result.response()

		logger.
			Str("user", req.GetUser()).
			Str("action", req.GetAction()).
			Str("resource", req.GetResource()).
			Int("policies", len(policies)).
			Str("effect", resp.GetEffect().String()).
			Str("message", resp.GetMessage()).
			Debug("AUTHZ-EVAL-DIAG EvaluatePolicies")
	}()

	context := req.GetContext().GetContext()

	result = decisionNoMatch

	for _, policy := range policies {
		switch policy.decide(req.GetAction(), req.GetResource(), context) {
		case decisionExplicitDeny:
			return decisionExplicitDeny
		case decisionAllow:
			result = decisionAllow
		}
	}

	return result
}
