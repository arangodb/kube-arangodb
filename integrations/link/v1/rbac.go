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

package v1

import (
	"context"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"

	pbAuthorizationV1 "github.com/arangodb/kube-arangodb/integrations/authorization/v1/definition"
	pbImplAuthorizationV1Shared "github.com/arangodb/kube-arangodb/integrations/authorization/v1/shared"
	pbLinkV1 "github.com/arangodb/kube-arangodb/integrations/link/v1/definition"
	pbSharedV1 "github.com/arangodb/kube-arangodb/integrations/shared/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util/svc"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
)

const (
	// ActionCreateJob is the IAM action evaluated before submitting a job to a link.
	ActionCreateJob = "link:CreateJob"
	// ActionGetJob is the IAM action evaluated before reading a job.
	ActionGetJob = "link:GetJob"
	// ActionListJobs is the IAM action evaluated before listing a link's jobs.
	ActionListJobs = "link:ListJobs"
	// ActionCancelJob is the IAM action evaluated before cancelling a job.
	ActionCancelJob = "link:CancelJob"
	// ActionGetInfo is the IAM action evaluated before reading a link's info.
	ActionGetInfo = "link:GetInfo"
)

// clientEvaluator adapts an AuthorizationV1 gRPC client to the authorization Evaluator interface.
type clientEvaluator struct {
	client pbAuthorizationV1.AuthorizationV1Client
}

func (e clientEvaluator) Evaluate(ctx context.Context, req *pbAuthorizationV1.AuthorizationV1PermissionRequest) (*pbAuthorizationV1.AuthorizationV1PermissionResponse, error) {
	return e.client.Evaluate(ctx, req)
}

// NewEvaluator builds an authorization Evaluator backed by the AuthorizationV1 service reachable over the
// given connection (the central-services integration endpoint).
func NewEvaluator(conn grpc.ClientConnInterface) pbImplAuthorizationV1Shared.Evaluator {
	return clientEvaluator{client: pbAuthorizationV1.NewAuthorizationV1Client(conn)}
}

// external is the handler served on the external (network) listener. It exposes ONLY the LinkV1External
// (AI-tool facing) API of the wrapped integration: the LinkV1Internal API - job pickup, status updates,
// file upload, link info - is the connector's own channel and stays on the loopback listener, so a caller
// on the network cannot reach it no matter which token it holds.
//
// When an authorization evaluator is set, every external call is additionally authorized as link:<Action>
// against the link resource before it reaches the integration.
type external struct {
	pbLinkV1.UnimplementedLinkV1ExternalServer

	parent Interface

	authz    pbImplAuthorizationV1Shared.Evaluator
	resource string
}

var _ svc.HandlerGateway = &external{}
var _ pbLinkV1.LinkV1ExternalServer = &external{}

// External returns the handler to serve on the external (network) listener for the given LinkV1
// integration: the external API only. resource identifies the link (its connector id) that permissions are
// granted on. A nil authz disables the authorization check (no RBAC), leaving authentication to the
// listener.
func External(in Interface, authz pbImplAuthorizationV1Shared.Evaluator, resource string) svc.Handler {
	return &external{
		parent:   in,
		authz:    authz,
		resource: resource,
	}
}

func (e *external) Name() string {
	return e.parent.Name()
}

func (e *external) Health(ctx context.Context) svc.HealthState {
	return e.parent.Health(ctx)
}

// Register registers only the external gRPC server.
func (e *external) Register(registrar *grpc.Server) {
	pbLinkV1.RegisterLinkV1ExternalServer(registrar, e)
}

// Gateway registers only the external HTTP routes.
func (e *external) Gateway(ctx context.Context, mux *runtime.ServeMux, conn *grpc.ClientConn) error {
	return pbLinkV1.RegisterLinkV1ExternalHandler(ctx, mux, conn)
}

// evaluate authorizes the current caller for the given action on the link resource. It fails closed: with
// RBAC on, a call without an identity is rejected as Unauthenticated instead of being let through.
func (e *external) evaluate(ctx context.Context, action string) error {
	if e.authz == nil {
		return nil
	}

	return authenticator.GetIdentity(ctx).EvaluatePermission(ctx, e.authz, action, e.resource)
}

func (e *external) CreateJob(ctx context.Context, req *pbLinkV1.CreateJobRequest) (*pbLinkV1.CreateJobResponse, error) {
	if err := e.evaluate(ctx, ActionCreateJob); err != nil {
		return nil, err
	}

	return e.parent.CreateJob(ctx, req)
}

func (e *external) GetJob(ctx context.Context, req *pbLinkV1.GetJobRequest) (*pbLinkV1.Job, error) {
	if err := e.evaluate(ctx, ActionGetJob); err != nil {
		return nil, err
	}

	return e.parent.GetJob(ctx, req)
}

func (e *external) ListJobs(ctx context.Context, req *pbLinkV1.ListJobsRequest) (*pbLinkV1.ListJobsResponse, error) {
	if err := e.evaluate(ctx, ActionListJobs); err != nil {
		return nil, err
	}

	return e.parent.ListJobs(ctx, req)
}

func (e *external) CancelJob(ctx context.Context, req *pbLinkV1.CancelJobRequest) (*pbLinkV1.CancelJobResponse, error) {
	if err := e.evaluate(ctx, ActionCancelJob); err != nil {
		return nil, err
	}

	return e.parent.CancelJob(ctx, req)
}

func (e *external) GetInfo(ctx context.Context, req *pbSharedV1.Empty) (*pbLinkV1.GetInfoResponse, error) {
	if err := e.evaluate(ctx, ActionGetInfo); err != nil {
		return nil, err
	}

	return e.parent.GetInfo(ctx, req)
}
