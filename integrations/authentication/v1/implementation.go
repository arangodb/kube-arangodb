//
// DISCLAIMER
//
// Copyright 2024-2026 ArangoDB GmbH, Cologne, Germany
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

package v1

import (
	"context"
	goHttp "net/http"
	goStrings "strings"
	"time"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"

	adbDriverV2 "github.com/arangodb/go-driver/v2/arangodb"

	pbAuthenticationV1 "github.com/arangodb/kube-arangodb/integrations/authentication/v1/definition"
	"github.com/arangodb/kube-arangodb/integrations/envoy/auth/v3/impl/auth_cookie"
	pbSharedV1 "github.com/arangodb/kube-arangodb/integrations/shared/v1/definition"
	platformAuthenticationApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1/authentication"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	utilConstantsContext "github.com/arangodb/kube-arangodb/pkg/util/constants/context"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
	operatorHTTP "github.com/arangodb/kube-arangodb/pkg/util/http"
	"github.com/arangodb/kube-arangodb/pkg/util/svc"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
	utilToken "github.com/arangodb/kube-arangodb/pkg/util/token"
	utilTokenLoader "github.com/arangodb/kube-arangodb/pkg/util/token/loader"
)

func New(ctx context.Context, cfg Configuration) (Interface, error) {
	return newInternal(ctx, cfg)
}

func newInternal(ctx context.Context, cfg Configuration) (*implementation, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	client, ok := utilConstantsContext.ArangoDBClientCache.Get(ctx)
	if !ok {
		return nil, errors.Errorf("Unable to get arangodb client")
	}

	obj := &implementation{
		cfg: cfg,
		ctx: ctx,

		cache: cache.NewObject(utilTokenLoader.SecretCacheDirectory(cfg.Path, cfg.TTL)),

		userClient: client,
	}

	return obj, nil
}

var _ Interface = &implementation{}

type implementation struct {
	pbAuthenticationV1.UnimplementedAuthenticationV1Server

	ctx context.Context
	cfg Configuration

	userClient cache.Object[adbDriverV2.Client]
	cache      cache.Object[utilToken.Secret]
}

func (i *implementation) Name() string {
	return pbAuthenticationV1.Name
}

func (i *implementation) Health(ctx context.Context) svc.HealthState {
	return svc.Healthy
}

func (i *implementation) Register(registrar *grpc.Server) {
	pbAuthenticationV1.RegisterAuthenticationV1Server(registrar, i)
}

func (i *implementation) Gateway(ctx context.Context, mux *runtime.ServeMux, conn *grpc.ClientConn) error {
	return pbAuthenticationV1.RegisterAuthenticationV1HandlerServer(ctx, mux, i)
}

func (i *implementation) Validate(ctx context.Context, request *pbAuthenticationV1.ValidateRequest) (*pbAuthenticationV1.ValidateResponse, error) {
	if request == nil {
		return nil, errors.Errorf("Request is nil")
	}

	if !i.cfg.Enabled {
		return &pbAuthenticationV1.ValidateResponse{
			IsValid: true,
			Details: &pbAuthenticationV1.ValidateResponseDetails{
				Lifetime: durationpb.New(DefaultTokenMaxTTL),
			},
		}, nil
	}

	cache, err := i.cache.Get(ctx)
	if err != nil {
		return nil, err
	}

	user, roles, exp, err := i.extractTokenDetails(cache, request.GetToken())
	if err != nil {
		fipsLogger.Authentication().Err(err).Warn("Token validation failed")
		if !errors.Is(err, utilToken.ErrPathRestrictedToken) {
			// The path restricted tokens of the probes and metrics are valid, but are not an identity
			fipsLogger.Violations().Err(err).Warn("Invalid token")
		}
		logger.Err(err).Debug("Token is not valid")

		return &pbAuthenticationV1.ValidateResponse{
			IsValid: false,
			Message: err.Error(),
		}, nil
	}

	fipsLogger.Authentication().Str("user", util.TypeOrDefault(user)).Strs("groups", roles...).Info("Token validated")
	logger.Str("user", util.TypeOrDefault(user)).Debug("Token is valid")

	return &pbAuthenticationV1.ValidateResponse{
		IsValid: true,
		Details: &pbAuthenticationV1.ValidateResponseDetails{
			Lifetime: durationpb.New(exp),
			User:     user,
			Groups:   roles,
		},
	}, nil
}

func (i *implementation) CreateToken(ctx context.Context, request *pbAuthenticationV1.CreateTokenRequest) (*pbAuthenticationV1.CreateTokenResponse, error) {
	if request == nil {
		return nil, errors.Errorf("Request is nil")
	}

	if !i.cfg.Enabled {
		// Authentication is not enabled, pass with empty token

		return &pbAuthenticationV1.CreateTokenResponse{
			Lifetime: durationpb.New(DefaultTokenMaxTTL),
			Token:    "",
		}, nil
	}

	cache, err := i.cache.Get(ctx)
	if err != nil {
		return nil, err
	}

	user := util.TypeOrDefault(request.User, i.cfg.Create.DefaultUser)
	duration := i.cfg.Create.DefaultTTL
	if v := request.Lifetime; v != nil {
		duration = v.AsDuration()
	}

	if v := i.cfg.Create.MaxTTL; duration > v {
		duration = v
	}

	if v := i.cfg.Create.MinTTL; duration < v {
		duration = v
	}

	signedToken, err := utilToken.NewClaims().With(
		utilToken.WithDefaultClaims(),
		utilToken.WithCurrentIAT(),
		utilToken.WithDuration(duration),
		utilToken.WithUsername(user),
		utilToken.WithGroups(request.GetGroups()...)).Sign(cache)
	if err != nil {
		fipsLogger.Authentication().Str("user", user).Err(err).Error("Token creation failed")
		return nil, err
	}

	newUser, roles, _, err := i.extractTokenDetails(cache, signedToken)
	if err != nil {
		return nil, err
	}

	fipsLogger.Authentication().
		Str("caller", authenticator.GetIdentity(ctx).GetUser()).
		Str("user", user).
		Strs("groups", request.GetGroups()...).
		Dur("lifetime", duration).
		Info("Token created")
	logger.Str("user", user).Dur("lifetime", duration).Debug("Token created")

	return &pbAuthenticationV1.CreateTokenResponse{
		Lifetime: durationpb.New(duration),
		User:     newUser,
		Token:    signedToken,
		Groups:   roles,
	}, nil
}

func (i *implementation) Identity(ctx context.Context, _ *pbSharedV1.Empty) (*pbAuthenticationV1.IdentityResponse, error) {
	if !i.cfg.Enabled {
		// Auth is disabled, return static response
		return &pbAuthenticationV1.IdentityResponse{User: "root"}, nil
	}

	if auth := authenticator.GetIdentity(ctx); auth != nil {
		return &pbAuthenticationV1.IdentityResponse{User: util.OptionalType(auth.User, DefaultAdminUser)}, nil
	}

	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "Unauthenticated")
	}

	auth, ok := md["authorization"]
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "Unauthenticated")
	}

	if len(auth) != 1 {
		return nil, status.Error(codes.Unauthenticated, "Unauthenticated")
	}

	for _, a := range auth {
		if !goStrings.HasPrefix(a, "bearer ") {
			continue
		}

		a = goStrings.TrimSpace(goStrings.TrimPrefix(a, "bearer "))

		resp, err := i.Validate(ctx, &pbAuthenticationV1.ValidateRequest{
			Token: a,
		})
		if err != nil {
			logger.Err(err).Warn("Error during identity fetch")
			continue
		}

		if !resp.GetIsValid() {
			continue
		}

		return &pbAuthenticationV1.IdentityResponse{User: resp.GetDetails().GetUser()}, nil
	}

	return nil, status.Error(codes.Unauthenticated, "Unauthenticated")
}

func (i *implementation) Login(ctx context.Context, login *pbAuthenticationV1.LoginRequest) (*pbAuthenticationV1.LoginResponse, error) {
	client, err := i.userClient.Get(ctx)
	if err != nil {
		return nil, err
	}

	if login.Credentials == nil {
		return nil, status.Errorf(codes.InvalidArgument, "missing credentials")
	}

	var req authRequest
	req.Username = login.Credentials.Username
	req.Password = login.Credentials.Password
	var resp authResponse

	response, err := client.Post(ctx, &resp, &req, "_open", "auth")
	if err != nil {
		fipsLogger.Authentication().Str("user", req.Username).Err(err).Error("Login failed")
		logger.Err(err).Warn("Unable to Login via /_open/auth")
		return nil, status.Errorf(codes.Internal, "Internal error while authenticating")
	}

	switch response.Code() {
	case goHttp.StatusUnauthorized:
		fipsLogger.Authentication().Str("user", req.Username).Warn("Login failed, invalid credentials")
		fipsLogger.Violations().Str("user", req.Username).Warn("Login rejected")
		logger.Str("user", req.Username).Warn("Login rejected, invalid credentials")

		return nil, status.Errorf(codes.Unauthenticated, "Invalid credentials")
	case goHttp.StatusOK:
		fipsLogger.Authentication().Str("user", req.Username).Info("Login succeeded")
		logger.Str("user", req.Username).Debug("Login succeeded")

		if login.Options != nil {
			if login.Options.GetCookies() {
				// Set the cookie for response. The platform may be served without TLS, so only mark
				// the cookie Secure when the originating request used https (forwarded by the gateway).
				var scheme string
				if md, ok := metadata.FromIncomingContext(ctx); ok {
					if v := md.Get("x-forwarded-proto"); len(v) > 0 {
						scheme = v[0]
					}
				}
				cookie := goHttp.Cookie{
					Name:     auth_cookie.JWTAuthorizationCookieName,
					Value:    resp.Token,
					Path:     "/",
					MaxAge:   3600,
					Secure:   operatorHTTP.CookieSecure(scheme),
					HttpOnly: true,
					SameSite: goHttp.SameSiteStrictMode,
				}
				if err := grpc.SetHeader(ctx, metadata.Pairs("Set-Cookie", cookie.String())); err != nil {
					logger.Err(err).Warn("Unable to set the cookie")
				} else {
					fipsLogger.SessionManagement().Str("type", "cookie").Str("user", req.Username).Info("Session created")
				}
			}
		}

		return &pbAuthenticationV1.LoginResponse{
			Token: resp.Token,
		}, nil
	}

	fipsLogger.Authentication().Str("user", req.Username).Int("code", response.Code()).Error("Login failed")
	logger.Str("user", req.Username).Int("code", response.Code()).Warn("Login failed, unexpected response")

	return nil, status.Errorf(codes.Internal, "Authentication failed")
}

func (i *implementation) Logout(ctx context.Context, req *pbAuthenticationV1.LogoutRequest) (*pbSharedV1.Empty, error) {
	in, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return nil, status.Errorf(codes.InvalidArgument, "incoming context not passed")
	}

	for _, value := range in.Get("grpcgateway-cookie") {
		lines, err := goHttp.ParseCookie(value)
		if err != nil {
			continue
		}

		for _, l := range lines {
			switch l.Name {
			case auth_cookie.JWTAuthorizationCookieName, platformAuthenticationApi.OpenIDJWTSessionID, platformAuthenticationApi.OpenIDJWTRedirect:
				l.MaxAge = -1
				if err := grpc.SetHeader(ctx, metadata.Pairs("Set-Cookie", l.String())); err != nil {
					logger.Err(err).Warn("Unable to set the cookie")
				} else {
					fipsLogger.SessionManagement().Str("cookie", l.Name).Info("Session ended by the logout")
					logger.Str("cookie", l.Name).Debug("Session ended by the logout")
				}
			default:
				continue
			}
		}
	}

	if req.Location != nil {
		if err := grpc.SetHeader(ctx, metadata.Pairs("Location", req.GetLocation())); err != nil {
			logger.Err(err).Warn("Unable to set the cookie")
		}
	}

	return &pbSharedV1.Empty{}, nil
}

func (i *implementation) extractTokenDetails(cache utilToken.Secret, t string) (*string, []string, time.Duration, error) {
	// Let's check if token is signed properly
	p, err := cache.Validate(t)
	if err != nil {
		return nil, nil, 0, err
	}

	// A path-restricted token (allowed_paths: the metrics exporter token, the probe tokens in the Pod spec)
	// is valid only for those ArangoDB endpoints. It carries no username, so reporting it as a valid
	// identity would let its holder act as a superuser on everything that authenticates through here.
	if utilToken.IsPathRestricted(p.Claims()) {
		return nil, nil, 0, utilToken.ErrPathRestrictedToken
	}

	var user *string
	if v, ok := p.Claims()[utilToken.ClaimPreferredUsername]; ok {
		if s, ok := v.(string); ok {
			user = &s
		}
	}

	duration := DefaultTokenMaxTTL

	claims := p.Claims()

	if v, ok := claims[utilToken.ClaimEXP]; ok {
		switch o := v.(type) {
		case int64:
			duration = time.Until(time.Unix(o, 0))
		case float64:
			duration = time.Until(time.Unix(int64(o), 0))
		}
	}

	var roles []string

	if v, ok := claims[utilToken.ClaimGroups]; ok {
		switch o := v.(type) {
		case []string:
			roles = o
		case []interface{}:
			for _, v := range o {
				if z, ok := v.(string); ok {
					roles = append(roles, z)
				}
			}
		}
	}

	return user, roles, duration, nil
}
