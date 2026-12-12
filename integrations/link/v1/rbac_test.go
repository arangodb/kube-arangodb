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
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbAuthorizationV1 "github.com/arangodb/kube-arangodb/integrations/authorization/v1/definition"
	pbLinkV1 "github.com/arangodb/kube-arangodb/integrations/link/v1/definition"
	sidecarSvcAuthzTypes "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/types"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/svc"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
)

// fakeEvaluator records evaluations and returns a fixed effect.
type fakeEvaluator struct {
	effect sidecarSvcAuthzTypes.Effect
	calls  []string
}

func (f *fakeEvaluator) Evaluate(ctx context.Context, req *pbAuthorizationV1.AuthorizationV1PermissionRequest) (*pbAuthorizationV1.AuthorizationV1PermissionResponse, error) {
	f.calls = append(f.calls, req.GetAction()+"|"+req.GetResource())
	return &pbAuthorizationV1.AuthorizationV1PermissionResponse{Effect: f.effect}, nil
}

// stubLink is a minimal parent Interface that records whether CreateJob reached it.
type stubLink struct {
	pbLinkV1.UnimplementedLinkV1InternalServer
	pbLinkV1.UnimplementedLinkV1ExternalServer

	createCalled bool
}

var _ Interface = &stubLink{}

func (s *stubLink) Name() string                               { return "stub" }
func (s *stubLink) Health(ctx context.Context) svc.HealthState { return svc.Healthy }
func (s *stubLink) Register(registrar *grpc.Server)            {}

func (s *stubLink) CreateJob(ctx context.Context, req *pbLinkV1.CreateJobRequest) (*pbLinkV1.CreateJobResponse, error) {
	s.createCalled = true
	return &pbLinkV1.CreateJobResponse{Id: "job"}, nil
}

// GetJob is declared on both the internal and external servers, so it must be defined explicitly to
// disambiguate the two embedded Unimplemented servers (mirroring the real implementation).
func (s *stubLink) GetJob(ctx context.Context, req *pbLinkV1.GetJobRequest) (*pbLinkV1.Job, error) {
	return &pbLinkV1.Job{}, nil
}

func Test_RBAC_External(t *testing.T) {
	idCtx := authenticator.WithIdentity(context.Background(), &authenticator.Identity{User: util.NewType("alice")})

	t.Run("allowed caller reaches the link and is evaluated against the link resource", func(t *testing.T) {
		parent := &stubLink{}
		eval := &fakeEvaluator{effect: sidecarSvcAuthzTypes.Effect_Allow}

		_, err := WithRBAC(eval, "link-123", parent).CreateJob(idCtx, &pbLinkV1.CreateJobRequest{})
		require.NoError(t, err)
		require.True(t, parent.createCalled)
		require.Equal(t, []string{ActionCreateJob + "|link-123"}, eval.calls)
	})

	t.Run("denied caller is rejected before reaching the link", func(t *testing.T) {
		parent := &stubLink{}
		eval := &fakeEvaluator{effect: sidecarSvcAuthzTypes.Effect_Deny}

		_, err := WithRBAC(eval, "link-123", parent).CreateJob(idCtx, &pbLinkV1.CreateJobRequest{})
		require.Error(t, err)
		require.Equal(t, codes.PermissionDenied, status.Code(err))
		require.False(t, parent.createCalled)
	})

	t.Run("anonymous request passes through without consulting the evaluator", func(t *testing.T) {
		parent := &stubLink{}
		eval := &fakeEvaluator{effect: sidecarSvcAuthzTypes.Effect_Deny}

		_, err := WithRBAC(eval, "link-123", parent).CreateJob(context.Background(), &pbLinkV1.CreateJobRequest{})
		require.NoError(t, err)
		require.True(t, parent.createCalled)
		require.Empty(t, eval.calls)
	})
}
