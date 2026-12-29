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

package sidecar

import (
	"context"
	"time"

	"google.golang.org/grpc"

	adbDriverV2 "github.com/arangodb/go-driver/v2/arangodb"

	"github.com/arangodb/kube-arangodb/pkg/util/arangod"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	"github.com/arangodb/kube-arangodb/pkg/util/svc"
)

const databaseHealthTimeout = 3 * time.Second

// newDatabaseHealth returns the handler which reports the service as unhealthy while ArangoDB is not available.
//
// The services of the sidecar keep their state in ArangoDB. Without it they can only fail, so the sidecar reports
// itself as not serving: the Pod leaves the Service, and the clients which are already connected, and therefore
// not routed by the Service anymore, see it in the health check and connect again.
func newDatabaseHealth(client cache.Object[adbDriverV2.Client]) svc.Handler {
	return databaseHealth{client: client}
}

type databaseHealth struct {
	client cache.Object[adbDriverV2.Client]
}

func (d databaseHealth) Name() string {
	return "arangodb"
}

// Health asks ArangoDB for the server availability (/_admin/server/availability)
func (d databaseHealth) Health(ctx context.Context) svc.HealthState {
	ctx, cancel := context.WithTimeout(ctx, databaseHealthTimeout)
	defer cancel()

	client, err := d.client.Get(ctx)
	if err != nil {
		logger.Err(err).Debug("ArangoDB health check failed: no client")
		return svc.Unhealthy
	}

	available, err := arangod.IsServerAvailable(ctx, client)
	if err != nil {
		logger.Err(err).Debug("ArangoDB health check failed")
		return svc.Unhealthy
	}

	if !available {
		logger.Debug("ArangoDB health check: server is not available")
		return svc.Unhealthy
	}

	return svc.Healthy
}

func (d databaseHealth) Register(_ *grpc.Server) {}
