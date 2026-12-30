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

package v2

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	apiErrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/kerrors"
)

func asGRPCError(err error) error {
	if err == nil {
		return nil
	}

	if kerrors.IsForbiddenC(err) {
		return status.Errorf(codes.PermissionDenied, "Permission Denied: %s", err.Error())
	}

	if kerrors.IsNotFound(err) {
		return status.Errorf(codes.NotFound, "NotFound: %s", err.Error())
	}

	return status.Errorf(codes.Internal, "Unable to run action: %s", err.Error())
}

// workflowError returns the error of a call to the ArangoPlatformWorkflows with the gRPC code which tells its reason, so
// the caller can tell e.g. missing permissions from an invalid request. An error which already has a gRPC code is
// returned as it is.
func workflowError(err error, message string) error {
	if err == nil {
		return nil
	}

	if _, ok := status.FromError(err); ok {
		return err
	}

	code := codes.Internal

	switch {
	case errors.Is(err, context.DeadlineExceeded):
		code = codes.DeadlineExceeded
	case errors.Is(err, context.Canceled):
		code = codes.Canceled
	case apiErrors.IsForbidden(err), apiErrors.IsUnauthorized(err):
		code = codes.PermissionDenied
	case apiErrors.IsNotFound(err):
		code = codes.NotFound
	case apiErrors.IsAlreadyExists(err):
		code = codes.AlreadyExists
	case apiErrors.IsConflict(err):
		code = codes.Aborted
	case apiErrors.IsInvalid(err), apiErrors.IsBadRequest(err), apiErrors.IsRequestEntityTooLargeError(err):
		code = codes.InvalidArgument
	}

	return status.Errorf(code, "%s: %s", message, err.Error())
}
