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

package authenticator

import (
	"context"
	"time"

	"google.golang.org/grpc/status"

	"github.com/arangodb/kube-arangodb/pkg/logging"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

// LogDataAccess logs the access of the caller to the data of a service. It is meant to be deferred, and the returned
// function takes the pointer to the named error result.
func LogDataAccess(ctx context.Context, service, operation, resource string) func(err *error) {
	start := time.Now()

	return func(err *error) {
		identity := GetIdentity(ctx)

		fields := func(l logging.Logger) logging.Logger {
			return l.
				Str("service", service).
				Str("operation", operation).
				Str("resource", resource).
				Str("user", identity.GetUser()).
				Bool("superuser", identity != nil && identity.User == nil).
				SinceStart("duration", start)
		}

		if *err != nil {
			fields(fipsLogger.DataAccess()).Str("code", status.Code(*err).String()).Err(*err).Warn("Data access failed")
			fields(logger).Str("code", status.Code(*err).String()).Err(*err).Debug("Data access failed")
			return
		}

		fields(fipsLogger.DataAccess()).Info("Data access succeeded")
		fields(logger).Debug("Data access succeeded")
	}
}
