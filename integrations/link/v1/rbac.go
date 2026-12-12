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

	"google.golang.org/grpc"

	pbAuthorizationV1 "github.com/arangodb/kube-arangodb/integrations/authorization/v1/definition"
	pbImplAuthorizationV1Shared "github.com/arangodb/kube-arangodb/integrations/authorization/v1/shared"
	pbLinkV1 "github.com/arangodb/kube-arangodb/integrations/link/v1/definition"
	pbSharedV1 "github.com/arangodb/kube-arangodb/integrations/shared/v1/definition"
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

// rbac wraps a parent LinkV1 integration and enforces RBAC on the external (AI-tool facing) API using the
// authorization evaluator. The parent Interface is embedded, so internal methods and the svc lifecycle are
// promoted unchanged; rbac overrides only the external methods that need an authorization check.
type rbac struct {
	Interface

	authz    pbImplAuthorizationV1Shared.Evaluator
	resource string
}

var _ Interface = &rbac{}

// WithRBAC wraps the given LinkV1 integration so its external API authorizes every call against the link
// resource. resource identifies the link (its connector id) that permissions are granted on.
func WithRBAC(authz pbImplAuthorizationV1Shared.Evaluator, resource string, in Interface) Interface {
	return &rbac{
		Interface: in,
		authz:     authz,
		resource:  resource,
	}
}

// Register registers the RBAC wrapper (not the wrapped parent) as both gRPC servers, so external calls
// dispatch to the authorization-checked overrides while internal calls fall through to the parent.
func (r *rbac) Register(registrar *grpc.Server) {
	pbLinkV1.RegisterLinkV1InternalServer(registrar, r)
	pbLinkV1.RegisterLinkV1ExternalServer(registrar, r)
}

// evaluate authorizes the current caller for the given action on the link resource. When no identity is
// present the request is unauthenticated: under enforced RBAC the gateway requires authentication, so an
// identity is always set there; without RBAC the route is anonymous and the call is allowed, matching the
// pre-RBAC behaviour.
func (r *rbac) evaluate(ctx context.Context, action string) error {
	id := authenticator.GetIdentity(ctx)
	if id == nil {
		return nil
	}

	return id.EvaluatePermission(ctx, r.authz, action, r.resource)
}

func (r *rbac) CreateJob(ctx context.Context, req *pbLinkV1.CreateJobRequest) (*pbLinkV1.CreateJobResponse, error) {
	if err := r.evaluate(ctx, ActionCreateJob); err != nil {
		return nil, err
	}

	return r.Interface.CreateJob(ctx, req)
}

func (r *rbac) GetJob(ctx context.Context, req *pbLinkV1.GetJobRequest) (*pbLinkV1.Job, error) {
	if err := r.evaluate(ctx, ActionGetJob); err != nil {
		return nil, err
	}

	return r.Interface.GetJob(ctx, req)
}

func (r *rbac) ListJobs(ctx context.Context, req *pbLinkV1.ListJobsRequest) (*pbLinkV1.ListJobsResponse, error) {
	if err := r.evaluate(ctx, ActionListJobs); err != nil {
		return nil, err
	}

	return r.Interface.ListJobs(ctx, req)
}

func (r *rbac) CancelJob(ctx context.Context, req *pbLinkV1.CancelJobRequest) (*pbLinkV1.CancelJobResponse, error) {
	if err := r.evaluate(ctx, ActionCancelJob); err != nil {
		return nil, err
	}

	return r.Interface.CancelJob(ctx, req)
}

func (r *rbac) GetInfo(ctx context.Context, req *pbSharedV1.Empty) (*pbLinkV1.GetInfoResponse, error) {
	if err := r.evaluate(ctx, ActionGetInfo); err != nil {
		return nil, err
	}

	return r.Interface.GetInfo(ctx, req)
}
