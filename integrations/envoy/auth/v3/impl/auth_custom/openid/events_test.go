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
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	goHttp "net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	pbEnvoyAuthV3 "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	jwt "github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	pbImplEnvoyAuthV3Shared "github.com/arangodb/kube-arangodb/integrations/envoy/auth/v3/shared"
	platformAuthenticationApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1/authentication"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

func Test_Events_LoginFailed(t *testing.T) {
	server := httptest.NewServer(goHttp.HandlerFunc(func(w goHttp.ResponseWriter, _ *goHttp.Request) {
		w.WriteHeader(goHttp.StatusBadRequest)
	}))
	defer server.Close()

	u, err := url.ParseRequestURI(platformAuthenticationApi.OpenIDRedirectURL + "?code=secret-code")
	require.NoError(t, err)

	request := &pbEnvoyAuthV3.CheckRequest{
		Attributes: &pbEnvoyAuthV3.AttributeContext{
			Request: &pbEnvoyAuthV3.AttributeContext_Request{
				Http: &pbEnvoyAuthV3.AttributeContext_HttpRequest{Path: u.String()},
			},
		},
	}

	out := fipsLogger.Capture(t, true)

	cfg := oauth2.Config{Endpoint: oauth2.Endpoint{TokenURL: server.URL}}
	require.Error(t, (&impl{}).handleOpenIDResponse(t.Context(), request, u, cfg, platformAuthenticationApi.OpenID{}))

	require.Equal(t, []string{"authentication: Gateway login failed"}, out.Events(t))
	require.NotContains(t, out.String(), "secret-code")
}

type sessions map[string]*Session

func (s sessions) Put(_ context.Context, _ time.Time, obj *Session) (string, error) {
	return "", errors.Errorf("Not implemented")
}

func (s sessions) Get(_ context.Context, key string) (*Session, bool, time.Duration, error) {
	v, ok := s[key]

	return v, ok, time.Minute, nil
}

func (s sessions) Invalidate(context.Context, string) (bool, error) {
	return false, nil
}

func Test_Events_Session(t *testing.T) {
	i := &impl{session: sessions{
		"secret-valid":   {Username: "alice", Token: oauth2.Token{AccessToken: "secret-token"}},
		"secret-expired": {Username: "alice", Token: oauth2.Token{AccessToken: "secret-token", Expiry: time.Now().Add(-time.Hour)}},
	}}

	for key, events := range map[string][]string{
		"secret-valid":   nil,
		"secret-expired": {"session-management: Session expired"},
		"secret-unknown": {"session-management: Session not found or ended"},
	} {
		t.Run(key, func(t *testing.T) {
			request := &pbEnvoyAuthV3.CheckRequest{
				Attributes: &pbEnvoyAuthV3.AttributeContext{
					Request: &pbEnvoyAuthV3.AttributeContext_Request{
						Http: &pbEnvoyAuthV3.AttributeContext_HttpRequest{
							Headers: map[string]string{"cookie": platformAuthenticationApi.OpenIDJWTSessionID + "=" + key},
						},
					},
				},
			}

			out := fipsLogger.Capture(t, true)

			var current pbImplEnvoyAuthV3Shared.Response
			require.NoError(t, i.handleOpenIDAuthentication(t.Context(), request, &current, oauth2.Config{}, platformAuthenticationApi.OpenID{}))

			require.Equal(t, events, out.Events(t))
			require.NotContains(t, out.String(), "secret-")
		})
	}
}

// provider is a token endpoint which repeats the credentials it received in its response, like some providers do
func provider(t *testing.T, code int, contentType string, body func(secret string) any) (string, *atomic.Int32) {
	var calls atomic.Int32

	server := httptest.NewServer(goHttp.HandlerFunc(func(w goHttp.ResponseWriter, r *goHttp.Request) {
		calls.Add(1)

		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(body(r.FormValue("code") + r.FormValue("refresh_token")))
	}))
	t.Cleanup(server.Close)

	return server.URL, &calls
}

type tokenRequestCase struct {
	code        int
	contentType string

	// body returns the response, which is encoded as JSON
	body func(secret string) any

	// unreachable sends the request to a closed endpoint
	unreachable bool

	ctx func(t *testing.T) context.Context

	reason string
}

var tokenRequestCases = map[string]tokenRequestCase{
	"Error description with the secret": {
		code: goHttp.StatusBadRequest, contentType: "application/json",
		body: func(secret string) any {
			return map[string]string{
				"error":             "invalid_grant",
				"error_description": "Value " + secret + " is not valid",
				"error_uri":         "https://example.com/" + secret,
			}
		},
		reason: "Token request rejected by the provider: invalid_grant",
	},
	"Error description with the secret, with the OK code": {
		code: goHttp.StatusOK, contentType: "application/json",
		body: func(secret string) any {
			return map[string]string{"error": "invalid_client", "error_description": secret}
		},
		reason: "Token request rejected by the provider: invalid_client",
	},
	"Unknown error code with the secret": {
		code: goHttp.StatusBadRequest, contentType: "application/json",
		body: func(secret string) any {
			return map[string]string{"error": secret}
		},
		reason: "Token request rejected by the provider",
	},
	"Response with the secret": {
		code: goHttp.StatusBadRequest, contentType: "text/html",
		body: func(secret string) any {
			return "Unknown value " + secret
		},
		reason: "Token request rejected by the provider",
	},
	"Failure with the secret": {
		code: goHttp.StatusBadGateway, contentType: "text/html",
		body: func(secret string) any {
			return "Unable to handle " + secret
		},
		reason: "Token request failed at the provider",
	},
	"Response without a token": {
		code: goHttp.StatusOK, contentType: "application/json",
		body: func(secret string) any {
			return map[string]string{"request": secret}
		},
		reason: "Invalid token response of the provider",
	},
	"Response which is not a token": {
		code: goHttp.StatusOK, contentType: "application/json",
		body: func(secret string) any {
			return secret
		},
		reason: "Invalid token response of the provider",
	},
	"Not reachable": {
		unreachable: true,
		reason:      "Provider not reachable",
	},
	"Timeout": {
		ctx: func(t *testing.T) context.Context {
			ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
			t.Cleanup(cancel)

			return ctx
		},
		reason: "Token request timed out",
	},
	"Cancelled": {
		ctx: func(t *testing.T) context.Context {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()

			return ctx
		},
		reason: "Token request cancelled",
	},
}

// run prepares the endpoint and the context of the case, and returns the check of the logged records
func (tc tokenRequestCase) run(t *testing.T, secret, message string) (context.Context, oauth2.Config, func(out *fipsLogger.Captured)) {
	ctx := t.Context()
	if tc.ctx != nil {
		ctx = tc.ctx(t)
	}

	body := tc.body
	if body == nil {
		body = func(string) any { return nil }
	}

	endpoint, calls := provider(t, tc.code, tc.contentType, body)
	if tc.unreachable {
		closed := httptest.NewServer(goHttp.NotFoundHandler())
		endpoint = closed.URL + "/token?client=" + secret
		closed.Close()
	}

	return ctx, oauth2.Config{Endpoint: oauth2.Endpoint{TokenURL: endpoint, AuthStyle: oauth2.AuthStyleInParams}}, func(out *fipsLogger.Captured) {
		if tc.ctx == nil && !tc.unreachable {
			require.EqualValues(t, 1, calls.Load(), "The provider received the request")
		}

		// The security event and the standard log
		var messages []string
		for _, record := range out.Records(t) {
			messages = append(messages, record["message"].(string))

			require.Equal(t, tc.reason, record["error"], record["message"])
		}

		require.Contains(t, messages, message)
		require.Greater(t, len(messages), 1)

		require.NotContains(t, out.String(), secret)
	}
}

func Test_Events_ExchangeFailed(t *testing.T) {
	u, err := url.ParseRequestURI(platformAuthenticationApi.OpenIDRedirectURL + "?code=secret-code")
	require.NoError(t, err)

	request := &pbEnvoyAuthV3.CheckRequest{
		Attributes: &pbEnvoyAuthV3.AttributeContext{
			Request: &pbEnvoyAuthV3.AttributeContext_Request{
				Http: &pbEnvoyAuthV3.AttributeContext_HttpRequest{Path: u.String()},
			},
		},
	}

	// Without the state check, which fails before the exchange
	ocfg := platformAuthenticationApi.OpenID{Features: &platformAuthenticationApi.OpenIDFeatures{StateMaxAge: util.NewType(0)}}

	for name, tc := range tokenRequestCases {
		t.Run(name, func(t *testing.T) {
			ctx, cfg, check := tc.run(t, "secret-code", "Request failure")

			out := fipsLogger.Capture(t, true)

			var denied pbImplEnvoyAuthV3Shared.DeniedResponse
			require.ErrorAs(t, (&impl{}).handleOpenIDResponse(ctx, request, u, cfg, ocfg), &denied)
			require.EqualValues(t, goHttp.StatusForbidden, denied.Code)

			require.Equal(t, []string{"authentication: Gateway login failed"}, out.Events(t))
			check(out)
		})
	}
}

func Test_Events_RefreshFailed(t *testing.T) {
	for name, tc := range tokenRequestCases {
		t.Run(name, func(t *testing.T) {
			ctx, cfg, check := tc.run(t, "secret-refresh", "Unable to Refresh the token")

			out := fipsLogger.Capture(t, true)

			session, cookie, err := (&impl{}).handleOpenIDRefresh(ctx, cfg, platformAuthenticationApi.OpenID{}, &Session{
				Username: "alice",
				Token:    oauth2.Token{AccessToken: "secret-token", RefreshToken: "secret-refresh", Expiry: time.Now().Add(-time.Hour)},
			}, true)
			require.NoError(t, err)
			require.Nil(t, session)
			require.Nil(t, cookie)

			require.Equal(t, []string{"session-management: Session refresh failed"}, out.Events(t))
			check(out)
			require.NotContains(t, out.String(), "secret-token")
		})
	}

	t.Run("Without a refresh token", func(t *testing.T) {
		out := fipsLogger.Capture(t, true)

		_, _, err := (&impl{}).handleOpenIDRefresh(t.Context(), oauth2.Config{}, platformAuthenticationApi.OpenID{}, &Session{
			Username: "alice",
			Token:    oauth2.Token{AccessToken: "secret-token", Expiry: time.Now().Add(-time.Hour)},
		}, true)
		require.NoError(t, err)

		require.Equal(t, []string{"session-management: Session refresh failed"}, out.Events(t))

		for _, record := range out.Records(t) {
			require.Equal(t, "Session without a refresh token", record["error"])
		}

		require.NotContains(t, out.String(), "secret-token")
	})
}

func Test_TokenRequestError(t *testing.T) {
	for code := range tokenErrorCodes {
		require.EqualError(t, tokenRequestError(&oauth2.RetrieveError{ErrorCode: code, ErrorDescription: "secret"}), "Token request rejected by the provider: "+code)
	}

	for _, code := range []string{"", "secret", "INVALID_GRANT", "invalid_grant secret", "access_denied"} {
		require.EqualError(t, tokenRequestError(&oauth2.RetrieveError{ErrorCode: code, ErrorDescription: "secret", Body: []byte("secret")}), "Token request rejected by the provider")
	}

	require.EqualError(t, tokenRequestError(errors.Wrapf(&oauth2.RetrieveError{ErrorCode: "invalid_grant"}, "secret")), "Token request rejected by the provider: invalid_grant")
	require.EqualError(t, tokenRequestError(errors.Errorf("secret")), "Invalid token response of the provider")
}

func Test_ParseRequestPath(t *testing.T) {
	request := func(path string) *pbEnvoyAuthV3.CheckRequest {
		return &pbEnvoyAuthV3.CheckRequest{
			Attributes: &pbEnvoyAuthV3.AttributeContext{
				Request: &pbEnvoyAuthV3.AttributeContext_Request{
					Http: &pbEnvoyAuthV3.AttributeContext_HttpRequest{Path: path},
				},
			},
		}
	}

	u, err := parseRequestPath(request(platformAuthenticationApi.OpenIDRedirectURL + "?code=secret-code&state=secret-state"))
	require.NoError(t, err)
	require.Equal(t, platformAuthenticationApi.OpenIDRedirectURL, u.Path)
	require.Equal(t, "secret-code", u.Query().Get("code"))

	for _, path := range []string{
		"",
		"secret-code",
		platformAuthenticationApi.OpenIDRedirectURL + "%zz?code=secret-code",
		"/\x7f?code=secret-code",
	} {
		_, err := parseRequestPath(request(path))
		require.EqualError(t, err, "Unable to parse request path", path)
	}
}

func Test_ProviderError(t *testing.T) {
	server := httptest.NewServer(goHttp.HandlerFunc(func(w goHttp.ResponseWriter, _ *goHttp.Request) {
		w.WriteHeader(goHttp.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"request": "secret-body"})
	}))
	defer server.Close()

	closed := httptest.NewServer(goHttp.NotFoundHandler())
	closed.Close()

	provider := func(issuer string) platformAuthenticationApi.OpenID {
		return platformAuthenticationApi.OpenID{
			Provider: platformAuthenticationApi.OpenIDProvider{Issuer: util.NewType(issuer)},
			Endpoint: "https://example.com",
		}
	}

	for name, tc := range map[string]struct {
		config platformAuthenticationApi.OpenID
		ctx    func(t *testing.T) context.Context
		reason string
	}{
		"Response with the secret": {
			config: provider(server.URL),
			reason: "Provider configuration or discovery failed",
		},
		"Not reachable": {
			config: provider(closed.URL + "/issuer?client=secret-body"),
			reason: "Provider not reachable",
		},
		"Timeout": {
			config: provider(server.URL),
			ctx: func(t *testing.T) context.Context {
				ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
				t.Cleanup(cancel)

				return ctx
			},
			reason: "Provider discovery timed out",
		},
		"Cancelled": {
			config: provider(server.URL),
			ctx: func(t *testing.T) context.Context {
				ctx, cancel := context.WithCancel(t.Context())
				cancel()

				return ctx
			},
			reason: "Provider discovery cancelled",
		},
		"Without the issuer": {
			config: platformAuthenticationApi.OpenID{Endpoint: "https://example.com"},
			reason: "Provider configuration or discovery failed",
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			if tc.ctx != nil {
				ctx = tc.ctx(t)
			}

			_, err := getOAuth2Config(ctx, tc.config)
			require.EqualError(t, err, tc.reason)

			_, err = getIDTokenVerifier(ctx, tc.config)
			require.EqualError(t, err, tc.reason)
		})
	}

	// The error of the discovery itself carries the response
	config := provider(server.URL)

	_, err := config.GetOAuth2Config(t.Context())
	require.ErrorContains(t, err, "secret-body")
}

// idToken returns an ID token of the issuer for the client, signed with a key the provider is asked for
func idToken(t *testing.T, expires time.Time) string {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": "https://issuer",
		"aud": "client",
		"sub": "alice",
		"exp": expires.Unix(),
		"iat": time.Now().Add(-time.Minute).Unix(),
	})
	token.Header["kid"] = "key"

	signed, err := token.SignedString(key)
	require.NoError(t, err)

	return signed
}

func Test_Events_IDTokenFailed(t *testing.T) {
	// The endpoint of the keys fails, and answers with a body
	keys := httptest.NewServer(goHttp.HandlerFunc(func(w goHttp.ResponseWriter, _ *goHttp.Request) {
		w.WriteHeader(goHttp.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"request": "secret-body"})
	}))
	defer keys.Close()

	verifier := oidc.NewVerifier("https://issuer", oidc.NewRemoteKeySet(t.Context(), keys.URL), &oidc.Config{ClientID: "client"})

	i := &impl{
		id: cache.NewCache(func(ctx context.Context, in string) (*oidc.IDToken, time.Time, error) {
			v, err := verifyIDToken(ctx, verifier, in)
			return v, time.Now().Add(time.Minute), err
		}),
	}

	u, err := url.ParseRequestURI(platformAuthenticationApi.OpenIDRedirectURL + "?code=secret-code")
	require.NoError(t, err)

	request := &pbEnvoyAuthV3.CheckRequest{
		Attributes: &pbEnvoyAuthV3.AttributeContext{
			Request: &pbEnvoyAuthV3.AttributeContext_Request{
				Http: &pbEnvoyAuthV3.AttributeContext_HttpRequest{Path: u.String()},
			},
		},
	}

	// Without the state check, which fails before the exchange
	ocfg := platformAuthenticationApi.OpenID{Features: &platformAuthenticationApi.OpenIDFeatures{StateMaxAge: util.NewType(0)}}

	for name, tc := range map[string]struct {
		expires time.Time
		reason  string
	}{
		"Keys not available": {
			expires: time.Now().Add(time.Hour),
			reason:  "ID token verification failed",
		},
		"Expired": {
			expires: time.Now().Add(-time.Hour),
			reason:  "ID token expired",
		},
	} {
		t.Run(name, func(t *testing.T) {
			raw := idToken(t, tc.expires)

			endpoint, _ := provider(t, goHttp.StatusOK, "application/json", func(string) any {
				return map[string]any{
					"access_token":  "secret-token",
					"refresh_token": "secret-refresh",
					"token_type":    "Bearer",
					"expires_in":    3600,
					"id_token":      raw,
				}
			})

			cfg := oauth2.Config{Endpoint: oauth2.Endpoint{TokenURL: endpoint, AuthStyle: oauth2.AuthStyleInParams}}

			check := func(t *testing.T, out *fipsLogger.Captured, message string) {
				// The security event and the standard log
				var messages []string
				for _, record := range out.Records(t) {
					messages = append(messages, record["message"].(string))

					require.Equal(t, tc.reason, record["error"], record["message"])
				}

				require.Contains(t, messages, message)
				require.Contains(t, messages, "Request `id_token` is not able to be verified")
				require.Contains(t, messages, "Unable to extract token")

				require.NotContains(t, out.String(), "secret-body")
				require.NotContains(t, out.String(), raw)
			}

			t.Run("Login", func(t *testing.T) {
				out := fipsLogger.Capture(t, true)

				var denied pbImplEnvoyAuthV3Shared.DeniedResponse
				require.ErrorAs(t, i.handleOpenIDResponse(t.Context(), request, u, cfg, ocfg), &denied)
				require.EqualValues(t, goHttp.StatusForbidden, denied.Code)

				require.Equal(t, []string{"authentication: Gateway login failed"}, out.Events(t))
				check(t, out, "Gateway login failed")
			})

			t.Run("Refresh", func(t *testing.T) {
				out := fipsLogger.Capture(t, true)

				session, cookie, err := i.handleOpenIDRefresh(t.Context(), cfg, ocfg, &Session{
					Username: "alice",
					Token:    oauth2.Token{AccessToken: "secret-token", RefreshToken: "secret-refresh", Expiry: time.Now().Add(-time.Hour)},
				}, true)
				require.NoError(t, err)
				require.Nil(t, session)
				require.Nil(t, cookie)

				require.Equal(t, []string{"session-management: Session refresh failed"}, out.Events(t))
				check(t, out, "Session refresh failed")
			})
		})
	}

	raw := idToken(t, time.Now().Add(time.Hour))

	// The error of the verification itself carries the response
	_, err = verifier.Verify(t.Context(), raw)
	require.ErrorContains(t, err, "secret-body")

	t.Run("Timeout", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
		defer cancel()

		_, err := verifyIDToken(ctx, verifier, raw)
		require.EqualError(t, err, "ID token verification timed out")
	})

	t.Run("Cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, err := verifyIDToken(ctx, verifier, raw)
		require.EqualError(t, err, "ID token verification cancelled")
	})

	t.Run("Malformed", func(t *testing.T) {
		_, err := verifyIDToken(t.Context(), verifier, "secret-body")
		require.EqualError(t, err, "ID token verification failed")
	})
}
