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

	"google.golang.org/protobuf/types/known/timestamppb"

	pbLinkV1 "github.com/arangodb/kube-arangodb/integrations/link/v1/definition"
	pbSharedV1 "github.com/arangodb/kube-arangodb/integrations/shared/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
)

func (i *implementation) CreateJob(ctx context.Context, req *pbLinkV1.CreateJobRequest) (_ *pbLinkV1.CreateJobResponse, err error) {
	defer authenticator.LogDataAccess(ctx, "link", "CreateJob", i.linkID)(&err)

	now := timestamppb.Now()
	id := newJobID(now)

	job := &pbLinkV1.Job{
		Id:       id,
		LinkId:   i.linkID,
		Input:    req.GetInput(),
		Timeout:  req.Timeout,
		Priority: req.GetPriority(),
		Statuses: []*pbLinkV1.JobStatus{
			{
				State:       pbLinkV1.JobState_JOB_STATE_TODO,
				Description: "Job created",
				Updated:     now,
			},
		},
		Created: now,
	}

	if err := i.store.Create(ctx, job); err != nil {
		return nil, err
	}

	return &pbLinkV1.CreateJobResponse{Id: id}, nil
}

func (i *implementation) ListJobs(ctx context.Context, req *pbLinkV1.ListJobsRequest) (_ *pbLinkV1.ListJobsResponse, err error) {
	defer authenticator.LogDataAccess(ctx, "link", "ListJobs", i.linkID)(&err)

	jobs, err := i.store.ListJobs(ctx, req.State)
	if err != nil {
		return nil, err
	}

	return &pbLinkV1.ListJobsResponse{Jobs: jobs}, nil
}

func (i *implementation) CancelJob(ctx context.Context, req *pbLinkV1.CancelJobRequest) (_ *pbLinkV1.CancelJobResponse, err error) {
	defer authenticator.LogDataAccess(ctx, "link", "CancelJob", req.GetId())(&err)

	job, err := i.store.Cancel(ctx, req.GetId())
	if err != nil {
		return nil, err
	}

	return &pbLinkV1.CancelJobResponse{Job: job}, nil
}

func (i *implementation) GetInfo(ctx context.Context, req *pbSharedV1.Empty) (*pbLinkV1.GetInfoResponse, error) {
	return &pbLinkV1.GetInfoResponse{Info: i.info}, nil
}
