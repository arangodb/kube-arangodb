//
// DISCLAIMER
//
// Copyright 2025-2026 ArangoDB GmbH, Cologne, Germany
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
	"encoding/base64"
	goHttp "net/http"
	"net/url"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	pbEnvoyCoreV3 "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	pbEnvoyAuthV3 "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	typev3 "github.com/envoyproxy/go-control-plane/envoy/type/v3"
	jwt "github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"
	"google.golang.org/genproto/googleapis/rpc/status"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/arangodb/kube-arangodb/integrations/envoy/auth/v3/impl/session"
	pbImplEnvoyAuthV3Shared "github.com/arangodb/kube-arangodb/integrations/envoy/auth/v3/shared"
	platformAuthenticationApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1/authentication"
	integrationsShared "github.com/arangodb/kube-arangodb/pkg/integrations/shared"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/arangod/db"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	utilConstantsContext "github.com/arangodb/kube-arangodb/pkg/util/constants/context"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
	operatorHTTP "github.com/arangodb/kube-arangodb/pkg/util/http"
)

func New(ctx context.Context, configuration pbImplEnvoyAuthV3Shared.Configuration) (pbImplEnvoyAuthV3Shared.AuthHandler, bool, error) {
	c := cache.NewConfigFile[platformAuthenticationApi.OpenID](configuration.Auth.Path, time.Minute)

	i := &impl{
		fileConfig:   c,
		oauth2Config: cache.NewHashedConfiguration(c, getOAuth2Config),
		verifier:     cache.NewHashedConfiguration(c, getIDTokenVerifier),
		client: cache.NewHashedConfiguration(c, func(ctx context.Context, in platformAuthenticationApi.OpenID) (*goHttp.Client, error) {
			return in.HTTP.Client()
		}),
	}

	client, ok := utilConstantsContext.ArangoDBClientCache.Get(ctx)
	if !ok {
		return nil, false, errors.Errorf("client not found")
	}

	dbn, ok := integrationsShared.DatabaseNameContext.Get(ctx)
	if !ok {
		return nil, false, errors.Errorf("dbname not found")
	}

	source, ok := integrationsShared.DatabaseSourceContext.Get(ctx)
	if !ok {
		return nil, false, errors.Errorf("dbname not found")
	}

	col := db.NewClient(client).Database(dbn).
		CreateCollection("_gateway_session", source).
		Get()

	i.session = session.NewManager[*Session](ctx, "Auth_Custom_OpenID", col)

	i.id = cache.NewCache(func(ctx context.Context, in string) (*oidc.IDToken, time.Time, error) {
		verifier, err := i.verifier.Get(ctx)
		if err != nil {
			logger.Err(err).Error("Unable to get verifier")
			return nil, util.Default[time.Time](), err
		}

		v, err := verifyIDToken(ctx, verifier, in)
		return v, time.Now().Add(5 * time.Minute), err
	})

	return i, true, nil
}

// verifyIDToken verifies the ID token with the keys of the provider. Only the fixed reason of a failure is returned,
// see idTokenError.
func verifyIDToken(ctx context.Context, verifier *oidc.IDTokenVerifier, in string) (*oidc.IDToken, error) {
	token, err := verifier.Verify(ctx, in)
	if err != nil {
		return nil, idTokenError(ctx, err)
	}

	return token, nil
}

// getOAuth2Config returns the configuration of the provider, which is discovered. Only the fixed reason of a failure
// is returned, see providerError.
func getOAuth2Config(ctx context.Context, in platformAuthenticationApi.OpenID) (oauth2.Config, error) {
	cfg, err := in.GetOAuth2Config(ctx)
	if err != nil {
		return oauth2.Config{}, providerError(err)
	}

	return cfg, nil
}

// getIDTokenVerifier returns the verifier of the provider, which is discovered. Only the fixed reason of a failure
// is returned, see providerError.
func getIDTokenVerifier(ctx context.Context, in platformAuthenticationApi.OpenID) (*oidc.IDTokenVerifier, error) {
	verifier, err := in.GetIDTokenVerifier(ctx)
	if err != nil {
		return nil, providerError(err)
	}

	return verifier, nil
}

type impl struct {
	fileConfig cache.ConfigFile[platformAuthenticationApi.OpenID]

	oauth2Config cache.HashedConfiguration[oauth2.Config]

	verifier cache.HashedConfiguration[*oidc.IDTokenVerifier]

	client cache.HashedConfiguration[*goHttp.Client]

	id cache.Cache[string, *oidc.IDToken]

	session session.Manager[*Session]
}

func (i *impl) Handle(ctx context.Context, request *pbEnvoyAuthV3.CheckRequest, current *pbImplEnvoyAuthV3Shared.Response) error {
	if current.Authenticated() {
		return nil
	}

	file, _, err := i.fileConfig.Get(ctx)
	if err != nil {
		logger.Err(err).Error("Unable to get config")
		return err
	}

	cfg, err := i.oauth2Config.Get(ctx)
	if err != nil {
		logger.Err(err).Error("Unable to get config")
		return err
	}

	if client, err := i.client.Get(ctx); err != nil {
		logger.Err(err).Error("Unable to get client")
		return err
	} else if client != nil {
		ctx = oidc.ClientContext(ctx, client)
	}

	requestUrl, err := parseRequestPath(request)
	if err != nil {
		logger.Str("path", pbImplEnvoyAuthV3Shared.RequestPath(request)).Error("Unable to parse request path")
		return err
	}

	if requestUrl.Path == platformAuthenticationApi.OpenIDRedirectURL {
		// We got a response, auth flow initiated
		//nolint:staticcheck // handleOpenIDResponse returns a DeniedResponse (redirect) as a non-nil error carrier by design
		if err := i.handleOpenIDResponse(ctx, request, requestUrl, cfg, file); err != nil {
			return err
		}
	} else {
		if err := i.handleOpenIDAuthentication(ctx, request, current, cfg, file); err != nil {
			return err
		}

		// Authenticated
		if current.Authenticated() {
			return nil
		}
	}

	if file.IsDisabledPath(requestUrl.Path) {
		// Skip Authentication
		return nil
	}

	return i.initOpenIDFlow(request, cfg, file)
}

// parseRequestPath parses the path of the request. The error of the parser is not returned: it repeats the path with
// its query, which carries the authorization code of the login.
func parseRequestPath(request *pbEnvoyAuthV3.CheckRequest) (*url.URL, error) {
	requestUrl, err := url.ParseRequestURI(request.GetAttributes().GetRequest().GetHttp().GetPath())
	if err != nil {
		return nil, errors.Errorf("Unable to parse request path")
	}

	return requestUrl, nil
}

func (i *impl) initOpenIDFlow(request *pbEnvoyAuthV3.CheckRequest, cfg oauth2.Config, ocfg platformAuthenticationApi.OpenID) error {
	secure := operatorHTTP.CookieSecure(request.GetAttributes().GetRequest().GetHttp().GetScheme())

	var state string
	if ocfg.Features.GetStateMaxAge() > 0 {
		stateBytes := make([]byte, 32)
		if _, err := rand.Read(stateBytes); err != nil {
			return err
		}
		state = base64.RawURLEncoding.EncodeToString(stateBytes)
	}

	var headers = []*pbEnvoyCoreV3.HeaderValueOption{
		{
			Header: &pbEnvoyCoreV3.HeaderValue{
				Key:   "Location",
				Value: cfg.AuthCodeURL(state),
			},
		},
		{
			Header: &pbEnvoyCoreV3.HeaderValue{
				Key:   "Access-Control-Allow-Origin",
				Value: request.GetAttributes().GetRequest().GetHttp().GetHeaders()["Origin"],
			},
		},
		{
			Header: &pbEnvoyCoreV3.HeaderValue{
				Key:   "Access-Control-Allow-Credentials",
				Value: "true",
			},
		},
	}

	headers = append(headers, &pbEnvoyCoreV3.HeaderValueOption{
		Header: &pbEnvoyCoreV3.HeaderValue{
			Key: "Set-Cookie",
			Value: (&goHttp.Cookie{
				Name:     platformAuthenticationApi.OpenIDJWTRedirect,
				Value:    request.GetAttributes().GetRequest().GetHttp().GetPath(),
				Secure:   secure,
				SameSite: goHttp.SameSiteLaxMode,
				HttpOnly: true,
				MaxAge:   60,
				Path:     "/",
			}).String(),
		},
	},
	)

	if ocfg.Features.GetStateMaxAge() > 0 {
		headers = append(headers, &pbEnvoyCoreV3.HeaderValueOption{
			Header: &pbEnvoyCoreV3.HeaderValue{
				Key: "Set-Cookie",
				Value: (&goHttp.Cookie{
					Name:     platformAuthenticationApi.OpenIDJWTState,
					Value:    state,
					Secure:   secure,
					SameSite: goHttp.SameSiteLaxMode,
					HttpOnly: true,
					MaxAge:   ocfg.Features.GetStateMaxAge(),
					Path:     "/",
				}).String(),
			},
		},
		)
	}

	// Cleanup old cookies
	for _, cookie := range pbImplEnvoyAuthV3Shared.ExtractRequestCookies(request).Filter(func(in *goHttp.Cookie) bool {
		return in.Name == platformAuthenticationApi.OpenIDJWTSessionID
	}).Get() {
		cookie.MaxAge = -1
		headers = append(headers, &pbEnvoyCoreV3.HeaderValueOption{
			Header: &pbEnvoyCoreV3.HeaderValue{
				Key:   "Set-Cookie",
				Value: cookie.String(),
			},
		},
		)
	}

	// Redirect
	return pbImplEnvoyAuthV3Shared.NewCustomStaticResponse(&pbEnvoyAuthV3.CheckResponse{
		Status: &status.Status{
			Code: goHttp.StatusUnauthorized,
		},

		HttpResponse: &pbEnvoyAuthV3.CheckResponse_DeniedResponse{
			DeniedResponse: &pbEnvoyAuthV3.DeniedHttpResponse{
				Status: &typev3.HttpStatus{
					Code: typev3.StatusCode_TemporaryRedirect,
				},
				Headers: headers,
			},
		},
	})
}

func logLoginFailed(request *pbEnvoyAuthV3.CheckRequest, err error) {
	pbImplEnvoyAuthV3Shared.WithRequest(fipsLogger.Authentication(), request).Str("type", "openid").Err(err).Warn("Gateway login failed")
	pbImplEnvoyAuthV3Shared.WithRequest(logger, request).Err(err).Warn("Login failed")
}

//nolint:staticcheck // always returns a DeniedResponse (redirect) as a non-nil error carrier by design
func (i *impl) handleOpenIDResponse(ctx context.Context, request *pbEnvoyAuthV3.CheckRequest, requestUrl *url.URL, cfg oauth2.Config, ocfg platformAuthenticationApi.OpenID) error {
	secure := operatorHTTP.CookieSecure(request.GetAttributes().GetRequest().GetHttp().GetScheme())

	// Validate state parameter against stored cookie for CSRF protection
	if ocfg.Features.GetStateMaxAge() > 0 {
		responseState := requestUrl.Query().Get("state")
		if responseState == "" {
			logLoginFailed(request, errors.Errorf("Missing state parameter"))
			logger.Error("Missing state parameter in OpenID callback")
			return pbImplEnvoyAuthV3Shared.DeniedResponse{
				Code: goHttp.StatusForbidden,
			}
		}

		var stateValid bool
		for _, cookie := range pbImplEnvoyAuthV3Shared.ExtractRequestCookies(request).Filter(func(in *goHttp.Cookie) bool {
			return in.Name == platformAuthenticationApi.OpenIDJWTState
		}).Get() {
			if cookie.Value == responseState {
				stateValid = true
				break
			}
		}

		if !stateValid {
			logLoginFailed(request, errors.Errorf("Invalid state parameter"))
			logger.Error("Invalid state parameter in OpenID callback")
			return pbImplEnvoyAuthV3Shared.DeniedResponse{
				Code: goHttp.StatusForbidden,
			}
		}
	}

	oauth2Token, err := cfg.Exchange(ctx, requestUrl.Query().Get("code"))
	if err != nil {
		// Only the fixed reason is logged, see tokenRequestError
		reason := tokenRequestError(err)

		logLoginFailed(request, reason)
		logger.Err(reason).Error("Request failure")
		return pbImplEnvoyAuthV3Shared.DeniedResponse{
			Code: goHttp.StatusForbidden,
		}
	}

	session, err := i.extractSessionFromToken(ctx, oauth2Token, ocfg)
	if err != nil {
		logLoginFailed(request, err)
		logger.Err(err).Error("Unable to extract token")
		return pbImplEnvoyAuthV3Shared.DeniedResponse{
			Code: goHttp.StatusForbidden,
		}
	}

	pbImplEnvoyAuthV3Shared.WithRequest(fipsLogger.Authentication(), request).Str("type", "openid").Str("user", session.Username).Info("Gateway login succeeded")
	logger.Info("Token Received, saving session")

	cookie := goHttp.Cookie{
		Name:     platformAuthenticationApi.OpenIDJWTSessionID,
		Secure:   secure,
		SameSite: goHttp.SameSiteLaxMode,
		HttpOnly: true,
		Expires:  session.Expires(),
		Path:     "/",
	}

	if key, err := i.session.Put(ctx, session.Expires(), session); err != nil {
		return err
	} else {
		fipsLogger.SessionManagement().Str("type", "openid").Str("user", session.Username).Time("expires", session.Expires()).Info("Session created")
		logger.Info("Token Received, saved session")

		cookie.Value = key
	}

	redirect := "/"

	for _, cookie := range pbImplEnvoyAuthV3Shared.ExtractRequestCookies(request).Filter(func(in *goHttp.Cookie) bool {
		return in.Name == platformAuthenticationApi.OpenIDJWTRedirect
	}).Get() {
		redirect = cookie.Value
	}

	// We are able to get the session, continue
	responseHeaders := []*pbEnvoyCoreV3.HeaderValueOption{
		{
			Header: &pbEnvoyCoreV3.HeaderValue{
				Key:   "Location",
				Value: redirect,
			},
		},
		{
			Header: &pbEnvoyCoreV3.HeaderValue{
				Key:   "Set-Cookie",
				Value: cookie.String(),
			},
		},
	}

	if ocfg.Features.GetStateMaxAge() > 0 {
		responseHeaders = append(responseHeaders, &pbEnvoyCoreV3.HeaderValueOption{
			Header: &pbEnvoyCoreV3.HeaderValue{
				Key: "Set-Cookie",
				Value: (&goHttp.Cookie{
					Name:     platformAuthenticationApi.OpenIDJWTState,
					MaxAge:   -1,
					Secure:   secure,
					SameSite: goHttp.SameSiteLaxMode,
					HttpOnly: true,
					Path:     "/",
				}).String(),
			},
		})
	}

	return pbImplEnvoyAuthV3Shared.NewCustomStaticResponse(&pbEnvoyAuthV3.CheckResponse{
		Status: &status.Status{
			Code: goHttp.StatusUnauthorized,
		},

		HttpResponse: &pbEnvoyAuthV3.CheckResponse_DeniedResponse{
			DeniedResponse: &pbEnvoyAuthV3.DeniedHttpResponse{
				Status: &typev3.HttpStatus{
					Code: typev3.StatusCode_TemporaryRedirect,
				},
				Headers: responseHeaders,
			},
		},
	})
}

func (i *impl) handleOpenIDAuthentication(ctx context.Context, request *pbEnvoyAuthV3.CheckRequest, current *pbImplEnvoyAuthV3Shared.Response, cfg oauth2.Config, ocfg platformAuthenticationApi.OpenID) error {
	secure := operatorHTTP.CookieSecure(request.GetAttributes().GetRequest().GetHttp().GetScheme())

	for _, cookie := range pbImplEnvoyAuthV3Shared.ExtractRequestCookies(request).Filter(func(in *goHttp.Cookie) bool {
		return in.Name == platformAuthenticationApi.OpenIDJWTSessionID
	}).Get() {
		session, ok, eol, err := i.session.Get(ctx, cookie.Value)
		if err != nil {
			return err
		}

		if !ok || eol <= 0 {
			continue
		}

		// Do not override authentication
		if current.Authenticated() {
			continue
		}

		if session.Token.Valid() {
			current.User = session.AsResponse()
		}
	}

	for _, cookie := range pbImplEnvoyAuthV3Shared.ExtractRequestCookies(request).Filter(func(in *goHttp.Cookie) bool {
		return in.Name == platformAuthenticationApi.OpenIDJWTSessionID
	}).Get() {
		session, ok, eol, err := i.session.Get(ctx, cookie.Value)
		if err != nil {
			return err
		}

		if !ok || eol <= 0 {
			pbImplEnvoyAuthV3Shared.WithRequest(fipsLogger.SessionManagement(), request).Str("type", "openid").Info("Session not found or ended")
			logger.Debug("Session not found or ended")

			// Override the cookie
			cookie.MaxAge = -1
			cookie.Path = "/"
			cookie.SameSite = goHttp.SameSiteLaxMode
			cookie.Secure = secure

			current.ResponseHeaders = append(current.ResponseHeaders, &pbEnvoyCoreV3.HeaderValueOption{
				Header: &pbEnvoyCoreV3.HeaderValue{
					Key:   "Set-Cookie",
					Value: cookie.String(),
				},
			})

			continue
		}

		if !session.Token.Valid() {
			pbImplEnvoyAuthV3Shared.WithRequest(fipsLogger.SessionManagement(), request).Str("type", "openid").Str("user", session.Username).Info("Session expired")
			logger.Str("user", session.Username).Debug("Session expired")

			// Override the cookie
			cookie.MaxAge = -1
			cookie.Path = "/"
			cookie.SameSite = goHttp.SameSiteLaxMode
			cookie.Secure = secure

			current.ResponseHeaders = append(current.ResponseHeaders, &pbEnvoyCoreV3.HeaderValueOption{
				Header: &pbEnvoyCoreV3.HeaderValue{
					Key:   "Set-Cookie",
					Value: cookie.String(),
				},
			})

			if !ocfg.Features.GetRefreshEnabled() {
				continue
			}

			// Do not refresh if authenticated
			if current.Authenticated() {
				continue
			}

			session, cookie, err := i.handleOpenIDRefresh(ctx, cfg, ocfg, session, secure)
			if err != nil {
				return err
			}

			current.User = session.AsResponse()

			if cookie != nil {
				current.ResponseHeaders = append(current.ResponseHeaders, &pbEnvoyCoreV3.HeaderValueOption{
					Header: &pbEnvoyCoreV3.HeaderValue{
						Key:   "Set-Cookie",
						Value: cookie.String(),
					},
				})
			}

			continue
		}
	}

	return nil
}

func (i *impl) handleOpenIDRefresh(ctx context.Context, cfg oauth2.Config, ocfg platformAuthenticationApi.OpenID, session *Session, secure bool) (*Session, *goHttp.Cookie, error) {
	// Check refresh
	token, err := cfg.TokenSource(ctx, &session.Token).Token()
	if err != nil {
		// Only the fixed reason is logged, see tokenRequestError
		reason := tokenRequestError(err)
		if session.Token.RefreshToken == "" {
			// Nothing was sent to the provider
			reason = errors.Errorf("Session without a refresh token")
		}

		fipsLogger.SessionManagement().Str("type", "openid").Str("user", session.Username).Err(reason).Warn("Session refresh failed")
		logger.Err(reason).Error("Unable to Refresh the token")
		return nil, nil, nil
	}

	cookie := goHttp.Cookie{
		Name:     platformAuthenticationApi.OpenIDJWTSessionID,
		Secure:   secure,
		SameSite: goHttp.SameSiteLaxMode,
		HttpOnly: true,
		Expires:  token.Expiry.Add(24 * time.Hour),
		Path:     "/",
	}

	user := session.Username

	session, err = i.extractSessionFromToken(ctx, token, ocfg)
	if err != nil {
		fipsLogger.SessionManagement().Str("type", "openid").Str("user", user).Err(err).Warn("Session refresh failed")
		logger.Err(err).Error("Unable to extract token")
		return nil, nil, nil
	}

	if key, err := i.session.Put(ctx, token.Expiry.Add(24*time.Hour), session); err != nil {
		return nil, nil, err
	} else {
		fipsLogger.SessionManagement().Str("type", "openid").Str("user", session.Username).Time("expires", cookie.Expires).Info("Session refreshed")
		logger.Info("Token Received, saved session")

		cookie.Value = key
	}

	return session, &cookie, nil
}

func (i *impl) extractSessionFromToken(ctx context.Context, oauth2Token *oauth2.Token, ocfg platformAuthenticationApi.OpenID) (*Session, error) {
	rawIDToken, ok := oauth2Token.Extra("id_token").(string)
	if !ok {
		logger.Error("Request `id_token` is not present")
		return nil, errors.Errorf("Invalid response format")
	}

	// Parse and verify ID Token payload.
	token, err := i.id.Get(ctx, rawIDToken)
	if err != nil {
		logger.Err(err).Error("Request `id_token` is not able to be verified")
		return nil, err
	}

	if err := token.VerifyAccessToken(oauth2Token.AccessToken); err != nil {
		logger.Err(err).Error("Unable to verify access token")
		return nil, err
	}

	resultToken, _, err := jwt.NewParser(jwt.WithIssuedAt(), jwt.WithIssuer(token.Issuer)).ParseUnverified(oauth2Token.AccessToken, jwt.MapClaims{})
	if err != nil {
		logger.Err(err).Error("Unable to parse token")
		return nil, err
	}

	claims, ok := resultToken.Claims.(jwt.MapClaims)
	if !ok {
		logger.Error("Unable to parse token")
		return nil, errors.Errorf("Unable to parse token")
	}

	u, ok := claims[ocfg.Claims.GetUsernameClaim()]
	if !ok {
		logger.Str("key", ocfg.Claims.GetUsernameClaim()).Error("Unable to find claim in the token")
		return nil, errors.Errorf("Unable to find claim in the token")
	}

	user, ok := u.(string)
	if !ok {
		logger.Error("Unable to parse token username")
		return nil, errors.Errorf("Unable to parse token username")
	}

	var session = Session{
		Token:     *oauth2Token,
		ExpiresAt: meta.NewTime(token.Expiry),
		Username:  user,
	}

	if oauth2Token.RefreshToken != "" && ocfg.Features.GetRefreshEnabled() {
		session.ExpiresAt = meta.NewTime(token.Expiry.Add(24 * time.Hour))
	} else {
		session.Token.RefreshToken = ""
	}

	return &session, nil
}
