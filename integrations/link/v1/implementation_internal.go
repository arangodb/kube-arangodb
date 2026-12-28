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
	"fmt"
	"io"
	"path"
	goStrings "strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbLinkV1 "github.com/arangodb/kube-arangodb/integrations/link/v1/definition"
	pbSharedV1 "github.com/arangodb/kube-arangodb/integrations/shared/v1/definition"
	pbStorageV2 "github.com/arangodb/kube-arangodb/integrations/storage/v2/definition"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
)

func (i *implementation) PickUpJob(ctx context.Context, _ *pbSharedV1.Empty) (_ *pbLinkV1.PickUpJobResponse, err error) {
	job, err := i.store.PickUp(ctx)
	if err != nil {
		authenticator.LogDataAccess(ctx, "link", "PickUpJob", i.linkID)(&err)

		return nil, err
	}

	if job == nil {
		// The handlers poll for jobs, nothing is accessed without one
		return &pbLinkV1.PickUpJobResponse{}, nil
	}

	authenticator.LogDataAccess(ctx, "link", "PickUpJob", job.Id)(&err)

	return &pbLinkV1.PickUpJobResponse{
		Id: util.NewType(job.Id),
	}, nil
}

func (i *implementation) GetJob(ctx context.Context, req *pbLinkV1.GetJobRequest) (_ *pbLinkV1.Job, err error) {
	defer authenticator.LogDataAccess(ctx, "link", "GetJob", req.GetId())(&err)

	job, _, err := i.store.Get(ctx, req.GetId())
	if err != nil {
		return nil, err
	}

	return job, nil
}

func (i *implementation) UpdateJobStatus(ctx context.Context, req *pbLinkV1.UpdateJobStatusRequest) (_ *pbLinkV1.UpdateJobStatusResponse, err error) {
	defer authenticator.LogDataAccess(ctx, "link", "UpdateJobStatus", req.GetId())(&err)

	job, err := i.store.UpdateStatus(ctx, req.GetId(), req.GetStatus())
	if err != nil {
		return nil, err
	}

	return &pbLinkV1.UpdateJobStatusResponse{
		Job: job,
	}, nil
}

func (i *implementation) UploadFile(ctx context.Context, req *pbLinkV1.UploadFileRequest) (_ *pbLinkV1.UploadFileResponse, err error) {
	defer authenticator.LogDataAccess(ctx, "link", "UploadFile", fmt.Sprintf("%s/%s", req.GetJobId(), req.GetName()))(&err)

	filePath, err := jobFilePath(i.linkID, req.GetJobId(), req.GetName())
	if err != nil {
		return nil, err
	}

	writer, err := i.storage.WriteObject(ctx)
	if err != nil {
		return nil, err
	}

	if err := writer.Send(&pbStorageV2.StorageV2WriteObjectRequest{
		Path:  &pbStorageV2.StorageV2Path{Path: filePath},
		Chunk: req.GetData(),
	}); err != nil {
		return nil, err
	}

	resp, err := writer.CloseAndRecv()
	if err != nil {
		return nil, err
	}

	return &pbLinkV1.UploadFileResponse{
		Bytes:    resp.GetBytes(),
		Checksum: resp.GetChecksum(),
	}, nil
}

func (i *implementation) BatchUploadFiles(stream pbLinkV1.LinkV1Internal_BatchUploadFilesServer) (err error) {
	defer authenticator.LogDataAccess(stream.Context(), "link", "BatchUploadFiles", i.linkID)(&err)

	var results []*pbLinkV1.UploadFileResponse
	var currentWriter pbStorageV2.StorageV2_WriteObjectClient
	var currentName string

	finishCurrent := func() error {
		if currentWriter == nil {
			return nil
		}

		resp, err := currentWriter.CloseAndRecv()
		if err != nil {
			return err
		}

		results = append(results, &pbLinkV1.UploadFileResponse{
			Bytes:    resp.GetBytes(),
			Checksum: resp.GetChecksum(),
		})
		currentWriter = nil
		currentName = ""
		return nil
	}

	for {
		req, recvErr := stream.Recv()
		if recvErr == io.EOF {
			break
		}
		if recvErr != nil {
			return recvErr
		}

		if name := req.GetName(); name != "" && name != currentName {
			if err := finishCurrent(); err != nil {
				return err
			}

			filePath, err := jobFilePath(i.linkID, req.GetJobId(), name)
			if err != nil {
				return err
			}

			currentWriter, err = i.storage.WriteObject(stream.Context())
			if err != nil {
				return err
			}
			currentName = name

			if err := currentWriter.Send(&pbStorageV2.StorageV2WriteObjectRequest{
				Path:  &pbStorageV2.StorageV2Path{Path: filePath},
				Chunk: req.GetChunk(),
			}); err != nil {
				return err
			}
			continue
		}

		if currentWriter == nil {
			return fmt.Errorf("name must be set on the first chunk")
		}

		if err := currentWriter.Send(&pbStorageV2.StorageV2WriteObjectRequest{
			Chunk: req.GetChunk(),
		}); err != nil {
			return err
		}
	}

	if err := finishCurrent(); err != nil {
		return err
	}

	return stream.SendAndClose(&pbLinkV1.BatchUploadFilesResponse{
		Files: results,
	})
}

func (i *implementation) UpdateInfo(ctx context.Context, info *pbLinkV1.LinkInfo) (*pbSharedV1.Empty, error) {
	i.info = info
	return &pbSharedV1.Empty{}, nil
}

// jobFilePath returns the storage path of a file uploaded for a job. The job id and the file name come
// from the caller, so both are checked to keep the result inside the job's own directory
// (/links/<linkID>/<jobID>/): the job id must be a single path element and the cleaned path must not
// escape that directory (e.g. through ".."), otherwise an upload could overwrite objects of another job,
// another link or anything else in the storage bucket.
func jobFilePath(linkID, jobID, name string) (string, error) {
	if jobID == "" || name == "" {
		return "", status.Error(codes.InvalidArgument, "job_id and name are required")
	}

	if jobID == "." || jobID == ".." || goStrings.ContainsAny(jobID, "/\\") {
		return "", status.Error(codes.InvalidArgument, "job_id is not a valid job id")
	}

	base := FileStorePath(linkID, jobID)

	filePath := path.Join(base, name)
	if !goStrings.HasPrefix(filePath, base) {
		return "", status.Error(codes.InvalidArgument, "name must stay within the job directory")
	}

	return filePath, nil
}
