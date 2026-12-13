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
	"net"
	goHttp "net/http"
	"net/http/httptest"
	"testing"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	pbAuthorizationV1 "github.com/arangodb/kube-arangodb/integrations/authorization/v1/definition"
	pbLinkV1 "github.com/arangodb/kube-arangodb/integrations/link/v1/definition"
	pbSharedV1 "github.com/arangodb/kube-arangodb/integrations/shared/v1/definition"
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

// stubLink is a minimal parent Interface that records which calls reached it.
type stubLink struct {
	pbLinkV1.UnimplementedLinkV1InternalServer
	pbLinkV1.UnimplementedLinkV1ExternalServer

	createCalled bool
	pickUpCalled bool
}

var _ Interface = &stubLink{}

func (s *stubLink) Name() string                               { return "stub" }
func (s *stubLink) Health(ctx context.Context) svc.HealthState { return svc.Healthy }
func (s *stubLink) Background(ctx context.Context)             {}

// Register and Gateway mirror the real implementation: the full integration serves both APIs.
func (s *stubLink) Register(registrar *grpc.Server) {
	pbLinkV1.RegisterLinkV1InternalServer(registrar, s)
	pbLinkV1.RegisterLinkV1ExternalServer(registrar, s)
}

func (s *stubLink) Gateway(ctx context.Context, mux *runtime.ServeMux, conn *grpc.ClientConn) error {
	if err := pbLinkV1.RegisterLinkV1InternalHandler(ctx, mux, conn); err != nil {
		return err
	}
	return pbLinkV1.RegisterLinkV1ExternalHandler(ctx, mux, conn)
}

func (s *stubLink) CreateJob(ctx context.Context, req *pbLinkV1.CreateJobRequest) (*pbLinkV1.CreateJobResponse, error) {
	s.createCalled = true
	return &pbLinkV1.CreateJobResponse{Id: "job"}, nil
}

// GetJob is declared on both the internal and external servers, so it must be defined explicitly to
// disambiguate the two embedded Unimplemented servers (mirroring the real implementation).
func (s *stubLink) GetJob(ctx context.Context, req *pbLinkV1.GetJobRequest) (*pbLinkV1.Job, error) {
	return &pbLinkV1.Job{}, nil
}

func (s *stubLink) GetInfo(ctx context.Context, _ *pbSharedV1.Empty) (*pbLinkV1.GetInfoResponse, error) {
	return &pbLinkV1.GetInfoResponse{}, nil
}

func (s *stubLink) PickUpJob(ctx context.Context, _ *pbSharedV1.Empty) (*pbLinkV1.PickUpJobResponse, error) {
	s.pickUpCalled = true
	return &pbLinkV1.PickUpJobResponse{}, nil
}

func Test_External_RBAC(t *testing.T) {
	idCtx := authenticator.WithIdentity(context.Background(), &authenticator.Identity{User: util.NewType("alice")})

	t.Run("allowed caller reaches the link and is evaluated against the link resource", func(t *testing.T) {
		parent := &stubLink{}
		eval := &fakeEvaluator{effect: sidecarSvcAuthzTypes.Effect_Allow}

		_, err := External(parent, eval, "link-123").(*external).CreateJob(idCtx, &pbLinkV1.CreateJobRequest{})
		require.NoError(t, err)
		require.True(t, parent.createCalled)
		require.Equal(t, []string{ActionCreateJob + "|link-123"}, eval.calls)
	})

	t.Run("denied caller is rejected before reaching the link", func(t *testing.T) {
		parent := &stubLink{}
		eval := &fakeEvaluator{effect: sidecarSvcAuthzTypes.Effect_Deny}

		_, err := External(parent, eval, "link-123").(*external).CreateJob(idCtx, &pbLinkV1.CreateJobRequest{})
		require.Error(t, err)
		require.Equal(t, codes.PermissionDenied, status.Code(err))
		require.False(t, parent.createCalled)
	})

	t.Run("a call without an identity fails closed", func(t *testing.T) {
		parent := &stubLink{}
		eval := &fakeEvaluator{effect: sidecarSvcAuthzTypes.Effect_Allow}

		_, err := External(parent, eval, "link-123").(*external).CreateJob(context.Background(), &pbLinkV1.CreateJobRequest{})
		require.Error(t, err)
		require.Equal(t, codes.Unauthenticated, status.Code(err))
		require.False(t, parent.createCalled)
		require.Empty(t, eval.calls)
	})

	t.Run("without an evaluator no authorization check is made", func(t *testing.T) {
		parent := &stubLink{}

		_, err := External(parent, nil, "link-123").(*external).CreateJob(context.Background(), &pbLinkV1.CreateJobRequest{})
		require.NoError(t, err)
		require.True(t, parent.createCalled)
	})
}

// Test_External_ServesOnlyTheExternalAPI asserts the handler served on the network listener exposes only
// LinkV1External over gRPC and HTTP: the connector-facing LinkV1Internal API (job pickup, status, uploads,
// link info) must not be reachable there, whatever identity the caller has.
func Test_External_ServesOnlyTheExternalAPI(t *testing.T) {
	parent := &stubLink{}

	h := External(parent, nil, "link-123")

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	// The always-superuser authenticator: even the most privileged identity cannot reach the internal API.
	srv := grpc.NewServer(authenticator.NewInterceptorOptions(nil)...)
	h.Register(srv)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	t.Run("gRPC external API is served", func(t *testing.T) {
		_, err := pbLinkV1.NewLinkV1ExternalClient(conn).GetInfo(t.Context(), &pbSharedV1.Empty{})
		require.NoError(t, err)
	})

	t.Run("gRPC internal API is not served", func(t *testing.T) {
		_, err := pbLinkV1.NewLinkV1InternalClient(conn).PickUpJob(t.Context(), &pbSharedV1.Empty{})
		require.Error(t, err)
		require.Equal(t, codes.Unimplemented, status.Code(err))
		require.False(t, parent.pickUpCalled)
	})

	gw, ok := h.(svc.HandlerGateway)
	require.True(t, ok, "the external handler must serve the HTTP API")

	mux := runtime.NewServeMux()
	require.NoError(t, gw.Gateway(t.Context(), mux, conn))

	t.Run("HTTP external API is served", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(goHttp.MethodGet, "/_integration/connector/v1/info", nil))
		require.Equal(t, goHttp.StatusOK, rec.Code)
	})

	t.Run("HTTP internal API is not served", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(goHttp.MethodPost, "/_internal/connector/v1/job/pickup", nil))
		require.Equal(t, goHttp.StatusNotFound, rec.Code)
		require.False(t, parent.pickUpCalled)
	})
}

// Test_JobFilePath asserts an uploaded file always lands inside its own job directory: a job id or file
// name that would escape it is rejected.
func Test_JobFilePath(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		p, err := jobFilePath("link", "job-1", "result.json")
		require.NoError(t, err)
		require.Equal(t, "/links/link/job-1/result.json", p)

		p, err = jobFilePath("link", "job-1", "nested/part-1.json")
		require.NoError(t, err)
		require.Equal(t, "/links/link/job-1/nested/part-1.json", p)
	})

	for name, c := range map[string]struct{ jobID, file string }{
		"empty job id":            {"", "a"},
		"empty name":              {"job-1", ""},
		"job id traversal":        {"..", "a"},
		"job id with a separator": {"../other-link/job", "a"},
		"job id is the directory": {".", "a"},
		"name escapes the job":    {"job-1", "../job-2/a"},
		"name escapes the link":   {"job-1", "../../../escaped/pwned.txt"},
		"name is the directory":   {"job-1", "."},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := jobFilePath("link", c.jobID, c.file)
			require.Error(t, err)
			require.Equal(t, codes.InvalidArgument, status.Code(err))
		})
	}
}
