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

package authorization

import (
	"context"
	"time"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbImplAuthorizationV1 "github.com/arangodb/kube-arangodb/integrations/authorization/v1"
	pbImplAuthorizationV1Shared "github.com/arangodb/kube-arangodb/integrations/authorization/v1/shared"
	sidecarSvcAuthzDefinition "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/definition"
	"github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/pool"
	sidecarSvcAuthzTypes "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/types"
	"github.com/arangodb/kube-arangodb/pkg/util/arangod/db"
	"github.com/arangodb/kube-arangodb/pkg/util/shutdown"
	"github.com/arangodb/kube-arangodb/pkg/util/svc"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
)

type Authorizer interface {
	Plugin() pbImplAuthorizationV1Shared.Plugin

	// StrictPlugin is the evaluator for security-critical decisions; it is never permissive.
	StrictPlugin() pbImplAuthorizationV1Shared.Plugin

	svc.Handler
}

func NewAuthorizer(client db.Database, authType pbImplAuthorizationV1.ConfigurationType, deletedTTL time.Duration) Authorizer {
	return &implementation{
		policies: pool.NewPooler[*sidecarSvcAuthzTypes.Policy](client.
			CreateCollection("_policies", db.SourceCollectionProps("_users")).
			WithUniqueIndex("policies_unique_sequence_index", "sequence").
			WithTTLIndex("policies_deleted_index", deletedTTL, "deleted").
			Get(), pool.DefaultPoolerTimeout),
		roles: pool.NewPooler[*sidecarSvcAuthzTypes.Role](client.
			CreateCollection("_roles", db.SourceCollectionProps("_users")).
			WithUniqueIndex("roles_unique_sequence_index", "sequence").
			WithTTLIndex("roles_deleted_index", deletedTTL, "deleted").
			Get(), pool.DefaultPoolerTimeout),
		userRoleBindings: pool.NewPooler[*sidecarSvcAuthzTypes.UserRoleBinding](client.
			CreateCollection("_user_role_bindings", db.SourceCollectionProps("_users")).
			WithUniqueIndex("user_role_bindings_unique_sequence_index", "sequence").
			WithTTLIndex("user_role_bindings_deleted_index", deletedTTL, "deleted").
			Get(), pool.DefaultPoolerTimeout),
		groupRoleBindings: pool.NewPooler[*sidecarSvcAuthzTypes.UserRoleBinding](client.
			CreateCollection("_group_role_bindings", db.SourceCollectionProps("_users")).
			WithUniqueIndex("group_role_bindings_unique_sequence_index", "sequence").
			WithTTLIndex("group_role_bindings_deleted_index", deletedTTL, "deleted").
			Get(), pool.DefaultPoolerTimeout),
		authType: authType,
	}
}

var _ sidecarSvcAuthzDefinition.AuthorizationPoolServiceServer = &implementation{}
var _ sidecarSvcAuthzDefinition.AuthorizationAPIServer = &implementation{}

type implementation struct {
	sidecarSvcAuthzDefinition.UnimplementedAuthorizationPoolServiceServer
	sidecarSvcAuthzDefinition.UnimplementedAuthorizationAPIServer

	policies          pool.Pooler[*sidecarSvcAuthzTypes.Policy]
	roles             pool.Pooler[*sidecarSvcAuthzTypes.Role]
	userRoleBindings  pool.Pooler[*sidecarSvcAuthzTypes.UserRoleBinding]
	groupRoleBindings pool.Pooler[*sidecarSvcAuthzTypes.UserRoleBinding]

	authType pbImplAuthorizationV1.ConfigurationType
}

func (a *implementation) Name() string {
	return "authorization"
}

func (a *implementation) Plugin() pbImplAuthorizationV1Shared.Plugin {
	switch a.authType {
	case pbImplAuthorizationV1.ConfigurationTypeCentral:
		return a
	case pbImplAuthorizationV1.ConfigurationTypeCentralPermissive:
		return pbImplAuthorizationV1Shared.Permissive(a, logger)
	case pbImplAuthorizationV1.ConfigurationTypeAlways:
		return pbImplAuthorizationV1Shared.Permissive(pbImplAuthorizationV1Shared.NewAlwaysPlugin(), logger)
	default:
		return pbImplAuthorizationV1Shared.NewNeverPlugin()
	}
}

// StrictPlugin returns the evaluator for security-critical decisions: minting tokens, managing RBAC itself
// and Meta calls that carry a secret. Unlike Plugin it is never permissive - in permissive mode an
// unauthorized (or anonymous) caller is still denied here. Being allowed the first two would let it become
// any user (a token for root) or rewrite the rules that are about to be enforced.
func (a *implementation) StrictPlugin() pbImplAuthorizationV1Shared.Plugin {
	switch a.authType {
	case pbImplAuthorizationV1.ConfigurationTypeCentral, pbImplAuthorizationV1.ConfigurationTypeCentralPermissive:
		return a
	default:
		return a.Plugin()
	}
}

// authorize authorizes the caller for an RBAC management action with the strict evaluator. A caller without
// a real identity - none at all, or the anonymous one permissive mode admits - is rejected as
// Unauthenticated: managing RBAC always requires an authenticated identity.
func (a *implementation) authorize(ctx context.Context, action, resource string) error {
	id := authenticator.GetIdentity(ctx)
	if id.IsAnonymous() {
		return status.Error(codes.Unauthenticated, "Unauthenticated")
	}

	return id.EvaluatePermission(ctx, a.StrictPlugin(), action, resource)
}

// authorizePool authorizes the caller for a stream of the pool service. The snapshot of one kind of RBAC
// object and the stream of its changes hand out the same objects, so both need the rbac:Pool<Kind> action
// of that kind. It follows the configured mode (Plugin): permissive mode logs a denial instead of enforcing
// it, as for every action but minting tokens, managing RBAC and Meta calls that carry a secret.
func (a *implementation) authorizePool(ctx context.Context, action string) error {
	return authenticator.GetIdentity(ctx).EvaluatePermission(ctx, a.Plugin(), action, "")
}

func (a *implementation) Health(ctx context.Context) svc.HealthState {
	if !a.roles.Ready() || !a.policies.Ready() || !a.userRoleBindings.Ready() || !a.groupRoleBindings.Ready() {
		return svc.Unhealthy
	}
	return svc.Healthy
}

func (a *implementation) Register(registrar *grpc.Server) {
	sidecarSvcAuthzDefinition.RegisterAuthorizationPoolServiceServer(registrar, a)
	sidecarSvcAuthzDefinition.RegisterAuthorizationAPIServer(registrar, a)
}

// InitService schedules a one-time migration of role-binding storage keys from the legacy
// "<subject>:<role>" format to the current length-prefixed format. Bindings written through the API before
// the upgrade keep the old key, which the length-prefixed lookup no longer matches, so without this they
// would silently stop granting their role. It runs in the background once the binding pools have loaded and
// is idempotent (keys already in the current format are untouched).
func (a *implementation) InitService(_ svc.Service) error {
	go a.migrateLegacyBindingKeys(shutdown.Context())
	return nil
}

func (a *implementation) migrateLegacyBindingKeys(ctx context.Context) {
	for !(a.userRoleBindings.Ready() && a.groupRoleBindings.Ready()) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}

	a.rekeyLegacyBindings(ctx, a.userRoleBindings)
	a.rekeyLegacyBindings(ctx, a.groupRoleBindings)
}

func (a *implementation) rekeyLegacyBindings(ctx context.Context, p pool.Pooler[*sidecarSvcAuthzTypes.UserRoleBinding]) {
	for key, binding := range p.Copy() {
		if ctx.Err() != nil {
			return
		}

		if binding == nil {
			continue
		}

		newKey, ok := sidecarSvcAuthzTypes.LegacyRoleBindingKey(key, binding.GetRole())
		if !ok {
			continue
		}

		if _, _, err := p.Create(ctx, newKey, binding); err != nil && !pool.IsPoolAlreadyExistsError(err) {
			logger.Err(err).Str("from", key).Str("to", newKey).Warn("Unable to migrate legacy role binding key")
			continue
		}

		if _, err := p.Delete(ctx, key); err != nil && !pool.IsPoolNotFound(err) {
			logger.Err(err).Str("key", key).Warn("Unable to remove legacy role binding key after migration")
			continue
		}

		logger.Str("from", key).Str("to", newKey).Info("Migrated legacy role binding key to the length-prefixed format")
	}
}

func (a *implementation) Gateway(ctx context.Context, mux *runtime.ServeMux, conn *grpc.ClientConn) error {
	return sidecarSvcAuthzDefinition.RegisterAuthorizationAPIHandler(ctx, mux, conn)
}

func (a *implementation) APIRefresh(ctx context.Context, _ *sidecarSvcAuthzDefinition.AuthorizationAPIRefreshRequest) (*sidecarSvcAuthzDefinition.AuthorizationAPIRefreshResponse, error) {
	if err := a.Health(ctx).Require(); err != nil {
		return nil, err
	}

	if err := a.authorize(ctx, "rbac:Refresh", ""); err != nil {
		return nil, err
	}

	if err := a.Refresh(ctx); err != nil {
		return nil, err
	}
	return &sidecarSvcAuthzDefinition.AuthorizationAPIRefreshResponse{}, nil
}

func (a *implementation) Refresh(ctx context.Context) error {
	if err := a.policies.Refresh(ctx); err != nil {
		return err
	}
	if err := a.roles.Refresh(ctx); err != nil {
		return err
	}
	if err := a.userRoleBindings.Refresh(ctx); err != nil {
		return err
	}
	if err := a.groupRoleBindings.Refresh(ctx); err != nil {
		return err
	}

	return nil
}
