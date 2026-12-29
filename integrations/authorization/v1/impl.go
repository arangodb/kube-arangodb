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

package v1

import (
	"context"
	"fmt"
	goStrings "strings"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	pbImplAuthenticationV1 "github.com/arangodb/kube-arangodb/integrations/authentication/v1"
	pbAuthenticationV1 "github.com/arangodb/kube-arangodb/integrations/authentication/v1/definition"
	pbAuthorizationV1 "github.com/arangodb/kube-arangodb/integrations/authorization/v1/definition"
	pbImplAuthorizationV1Shared "github.com/arangodb/kube-arangodb/integrations/authorization/v1/shared"
	pbSharedV1 "github.com/arangodb/kube-arangodb/integrations/shared/v1/definition"
	sidecarSvcAuthzTypes "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/types"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	"github.com/arangodb/kube-arangodb/pkg/util/svc"
)

func New(ctx context.Context, cfg Configuration) (Interface, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	plugin, err := cfg.Plugin(ctx)
	if err != nil {
		return nil, err
	}

	return newInternal(cfg, plugin), nil
}

func newInternal(cfg Configuration, plugin pbImplAuthorizationV1Shared.Plugin) *implementation {
	obj := &implementation{
		cfg:    cfg,
		plugin: plugin,
	}

	return obj
}

var _ Interface = &implementation{}

type implementation struct {
	pbAuthorizationV1.UnimplementedAuthorizationV1Server

	cfg Configuration

	plugin pbImplAuthorizationV1Shared.Plugin

	auth cache.Object[pbAuthenticationV1.AuthenticationV1Client]
}

func (i *implementation) InitService(svc svc.Service) error {
	i.auth = pbImplAuthenticationV1.ServiceClient(svc)

	return nil
}

func (i *implementation) Name() string {
	return pbAuthorizationV1.Name
}

func (i *implementation) Health(ctx context.Context) svc.HealthState {
	if err := i.plugin.Ready(ctx); err != nil {
		return svc.Degraded
	}
	return svc.Healthy
}

func (i *implementation) Register(registrar *grpc.Server) {
	pbAuthorizationV1.RegisterAuthorizationV1Server(registrar, i)
}

func (i *implementation) Gateway(ctx context.Context, mux *runtime.ServeMux, conn *grpc.ClientConn) error {
	return pbAuthorizationV1.RegisterAuthorizationV1Handler(ctx, mux, conn)
}

func (i *implementation) Evaluate(ctx context.Context, request *pbAuthorizationV1.AuthorizationV1PermissionRequest) (*pbAuthorizationV1.AuthorizationV1PermissionResponse, error) {
	if err := i.Health(ctx).Require(); err != nil {
		return nil, err
	}

	if err := i.refreshIfRequested(ctx); err != nil {
		return nil, err
	}

	resp, err := i.plugin.Evaluate(ctx, request)

	pbImplAuthorizationV1Shared.LogDecision("Access evaluation", request, resp, err)
	l := logger.
		Str("user", request.GetUser()).
		Str("action", request.GetAction()).
		Str("resource", request.GetResource())
	if err == nil {
		// A failed evaluation has no response, and the effect of a missing response reads as a denial
		l = l.Str("effect", resp.GetEffect().String())
	}

	l.Err(err).Debug("Access evaluated")
	if err == nil && resp.GetEffect() != sidecarSvcAuthzTypes.Effect_Allow {
		pbImplAuthorizationV1Shared.LogViolation(request, resp)
	}

	return resp, err
}

// refreshIfRequested re-pulls the authorization pools from the store before evaluating when the caller
// set the definition.RefreshHeader request metadata to "true". It gives a caller that just changed RBAC
// state read-your-writes consistency even when the evaluation is served by a different (still-streaming)
// sidecar. All Evaluate* entry points funnel through Evaluate, so hooking it here covers them. A refresh
// error is surfaced so the caller retries rather than silently evaluating against a stale cache.
func (i *implementation) refreshIfRequested(ctx context.Context) error {
	if !authorizationRefreshRequested(ctx) {
		return nil
	}

	if err := i.plugin.Refresh(ctx); err != nil {
		return status.Error(codes.Internal, err.Error())
	}

	return nil
}

// authorizationRefreshRequested reports whether the incoming gRPC metadata carries
// definition.RefreshHeader set to "true".
func authorizationRefreshRequested(ctx context.Context) bool {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return false
	}

	for _, v := range md.Get(pbAuthorizationV1.RefreshHeader) {
		if goStrings.EqualFold(goStrings.TrimSpace(v), "true") {
			return true
		}
	}

	return false
}

// Refresh forces the authorization cache to re-pull its state from the pool service so a
// just-written policy/role/binding is visible immediately. Plugins without a backing cache no-op.
func (i *implementation) Refresh(ctx context.Context, _ *pbSharedV1.Empty) (*pbSharedV1.Empty, error) {
	if err := i.Health(ctx).Require(); err != nil {
		return nil, err
	}

	if err := i.plugin.Refresh(ctx); err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	return &pbSharedV1.Empty{}, nil
}

func (i *implementation) EvaluateMany(ctx context.Context, request *pbAuthorizationV1.AuthorizationV1PermissionManyRequest) (*pbAuthorizationV1.AuthorizationV1PermissionManyResponse, error) {
	if err := i.Health(ctx).Require(); err != nil {
		return nil, err
	}

	if len(request.Items) == 0 {
		return &pbAuthorizationV1.AuthorizationV1PermissionManyResponse{
			Message: "Missing permission evaluation items",
			Effect:  sidecarSvcAuthzTypes.Effect_Deny,
		}, nil
	}

	var r = make([]*pbAuthorizationV1.AuthorizationV1PermissionResponse, len(request.Items))

	for id, v := range request.Items {
		resp, err := i.Evaluate(ctx, &pbAuthorizationV1.AuthorizationV1PermissionRequest{
			User:     request.User,
			Roles:    request.GetRoles(),
			Action:   v.GetAction(),
			Resource: v.GetResource(),
			Context:  v.GetContext(),
		})
		if err != nil {
			return nil, err
		}

		r[id] = resp

		// Debug tracing: the exact evaluation input (user/roles + action/resource as sent by the caller,
		// e.g. arangod external RBAC) and the resulting effect, to pin down authorization mismatches.
		logger.
			Str("user", request.GetUser()).
			Strs("roles", request.GetRoles()...).
			Str("action", v.GetAction()).
			Str("resource", v.GetResource()).
			Str("effect", resp.GetEffect().String()).
			Str("message", resp.GetMessage()).
			Debug("AUTHZ-EVAL-DIAG evaluate item")
	}

	for _, v := range r {
		if v.GetEffect() == sidecarSvcAuthzTypes.Effect_Deny {
			return &pbAuthorizationV1.AuthorizationV1PermissionManyResponse{
				Message: "One of the requests has been denied",
				Effect:  sidecarSvcAuthzTypes.Effect_Deny,
				Items:   r,
			}, nil
		}
	}

	return &pbAuthorizationV1.AuthorizationV1PermissionManyResponse{
		Message: "Access Granted",
		Effect:  sidecarSvcAuthzTypes.Effect_Allow,
		Items:   r,
	}, nil
}

func (i *implementation) EvaluateToken(ctx context.Context, request *pbAuthorizationV1.AuthorizationV1PermissionTokenRequest) (*pbAuthorizationV1.AuthorizationV1PermissionResponse, error) {
	if err := i.Health(ctx).Require(); err != nil {
		return nil, err
	}

	auth, err := i.auth.Get(ctx)
	if err != nil {
		return nil, status.Errorf(codes.FailedPrecondition, "Authentication V1 Plugin not enabled: %v", err)
	}

	resp, err := auth.Validate(ctx, &pbAuthenticationV1.ValidateRequest{Token: request.GetToken()})
	if err != nil {
		return nil, status.Errorf(codes.FailedPrecondition, "Unable to validate the token: %v", err)
	}

	if !resp.GetIsValid() {
		return nil, status.Errorf(codes.FailedPrecondition, "JWT Token is invalid")
	}

	return i.Evaluate(ctx, &pbAuthorizationV1.AuthorizationV1PermissionRequest{
		User:     util.BoolSwitch(resp.GetDetails() == nil, nil, resp.GetDetails().User),
		Roles:    resp.GetDetails().GetGroups(),
		Action:   request.GetAction(),
		Resource: request.GetResource(),
		Context:  request.GetContext(),
	})
}

func (i *implementation) EvaluateTokenMany(ctx context.Context, request *pbAuthorizationV1.AuthorizationV1PermissionTokenManyRequest) (*pbAuthorizationV1.AuthorizationV1PermissionManyResponse, error) {
	if err := i.Health(ctx).Require(); err != nil {
		return nil, err
	}

	// Debug tracing: the token-validation path of EvaluateTokenMany. arangod's external RBAC fail-closes
	// any error here into "API version forbidden", so a validation failure looks identical to an
	// authorization denial - these traces distinguish the two.
	logger.Int("token_len", len(request.GetToken())).Int("items", len(request.GetItems())).Debug("AUTHZ-EVAL-DIAG EvaluateTokenMany entry")

	auth, err := i.auth.Get(ctx)
	if err != nil {
		logger.Err(err).Debug("AUTHZ-EVAL-DIAG auth plugin not available")
		return nil, status.Errorf(codes.FailedPrecondition, "Authentication V1 Plugin not enabled: %v", err)
	}

	resp, err := auth.Validate(ctx, &pbAuthenticationV1.ValidateRequest{Token: request.GetToken()})
	if err != nil {
		logger.Err(err).Debug("AUTHZ-EVAL-DIAG token Validate returned error")
		return nil, status.Errorf(codes.FailedPrecondition, "Unable to validate the token: %v", err)
	}

	if !resp.GetIsValid() {
		logger.Str("message", resp.GetMessage()).Debug("AUTHZ-EVAL-DIAG token reported invalid")
		return nil, status.Errorf(codes.FailedPrecondition, "JWT Token is invalid")
	}

	user := util.BoolSwitch(resp.GetDetails() == nil, nil, resp.GetDetails().User)
	roles := resp.GetDetails().GetGroups()

	// Debug tracing: the whole request (resolved identity + every action/resource item arangod asks
	// about) so we can see exactly what is being evaluated.
	for id, it := range request.GetItems() {
		logger.
			Str("user", util.TypeOrDefault(user)).
			Strs("roles", roles...).
			Int("item", id).
			Str("action", it.GetAction()).
			Str("resource", it.GetResource()).
			Interface("context", it.GetContext()).
			Debug("AUTHZ-EVAL-DIAG request item")
	}

	out, err := i.EvaluateMany(ctx, &pbAuthorizationV1.AuthorizationV1PermissionManyRequest{
		User:  user,
		Roles: roles,
		Items: request.GetItems(),
	})
	if err != nil {
		logger.Err(err).Debug("AUTHZ-EVAL-DIAG EvaluateMany returned error")
		return out, err
	}

	// Debug tracing: the whole response (overall effect + per-item effect/message).
	l := logger.Str("user", util.TypeOrDefault(user)).Str("effect", out.GetEffect().String()).Str("message", out.GetMessage())
	for id, it := range out.GetItems() {
		l = l.Str(fmt.Sprintf("item_%d_effect", id), it.GetEffect().String()).Str(fmt.Sprintf("item_%d_message", id), it.GetMessage())
	}
	l.Debug("AUTHZ-EVAL-DIAG response")

	return out, nil
}
