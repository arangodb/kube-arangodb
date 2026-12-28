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

package openid

import (
	"context"
	goHttp "net/http"
	"net/url"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

// tokenErrorCodes are the error codes a token endpoint answers with, RFC 6749 section 5.2
var tokenErrorCodes = map[string]struct{}{
	"invalid_request":        {},
	"invalid_client":         {},
	"invalid_grant":          {},
	"unauthorized_client":    {},
	"unsupported_grant_type": {},
	"invalid_scope":          {},
}

// tokenRequestError returns the reason of a failed request to the token endpoint, out of a fixed set of texts. The
// error itself is not logged: it carries what the provider answered (the error description, or the whole response),
// and a provider can repeat there the authorization code or the refresh token it received.
func tokenRequestError(err error) error {
	var rejected *oauth2.RetrieveError
	if errors.As(err, &rejected) {
		if _, ok := tokenErrorCodes[rejected.ErrorCode]; ok {
			return errors.Errorf("Token request rejected by the provider: %s", rejected.ErrorCode)
		}

		if rejected.Response != nil && rejected.Response.StatusCode >= goHttp.StatusInternalServerError {
			return errors.Errorf("Token request failed at the provider")
		}

		return errors.Errorf("Token request rejected by the provider")
	}

	if reason := requestError("Token request", err); reason != nil {
		return reason
	}

	return errors.Errorf("Invalid token response of the provider")
}

// providerError returns the reason the configuration of the provider is not available, out of a fixed set of texts.
// The error itself is not logged: the discovery repeats in it the whole response of the provider.
func providerError(err error) error {
	if reason := requestError("Provider discovery", err); reason != nil {
		return reason
	}

	return errors.Errorf("Provider configuration or discovery failed")
}

// idTokenError returns the reason an ID token is not verified, out of a fixed set of texts. The error itself is not
// logged: a failed request for the keys of the provider repeats in it the whole response of the provider.
func idTokenError(ctx context.Context, err error) error {
	var expired *oidc.TokenExpiredError
	if errors.As(err, &expired) {
		return errors.Errorf("ID token expired")
	}

	// The verification does not keep the cause of a failed request for the keys, the context tells if it did not finish
	if reason := requestError("ID token verification", ctx.Err()); reason != nil {
		return reason
	}

	return errors.Errorf("ID token verification failed")
}

// requestError returns the reason of a request which did not get a response, nil if it got one
func requestError(request string, err error) error {
	if errors.Is(err, context.Canceled) {
		return errors.Errorf("%s cancelled", request)
	}

	if errors.Is(err, context.DeadlineExceeded) {
		return errors.Errorf("%s timed out", request)
	}

	var failed *url.Error
	if errors.As(err, &failed) {
		if failed.Timeout() {
			return errors.Errorf("%s timed out", request)
		}

		return errors.Errorf("Provider not reachable")
	}

	return nil
}
