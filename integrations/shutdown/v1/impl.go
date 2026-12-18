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

package v1

import (
	"context"
	"time"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"

	pbSharedV1 "github.com/arangodb/kube-arangodb/integrations/shared/v1/definition"
	pbShutdownV1 "github.com/arangodb/kube-arangodb/integrations/shutdown/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util/closer"
	"github.com/arangodb/kube-arangodb/pkg/util/svc"
)

func New(c context.CancelFunc) Interface {
	var z = &impl{
		closer: c,
	}

	z.close = closer.CloseOnce(z)

	return z
}

var _ Interface = &impl{}

type impl struct {
	pbShutdownV1.UnimplementedShutdownV1Server

	close closer.Close

	closer context.CancelFunc
}

// Close triggers the process shutdown (cancels shutdown.Context() via the cancel func, which is
// shutdown.Stop by default). This is the ordered-shutdown signal: the operator-side shutdown handler calls
// the Shutdown RPC once the core (arangod) container has terminated, so the integration sidecar is torn down
// after it. Debug-output collection is handled independently by the debug-output integration, which observes
// the same shutdown.Context() cancellation.
func (i *impl) Close() error {
	// Brief delay so the Shutdown RPC response is flushed before the cancel func tears the process down.
	time.Sleep(50 * time.Millisecond)

	i.closer()
	return nil
}

func (i *impl) Name() string {
	return pbShutdownV1.Name
}

func (i *impl) Health(ctx context.Context) svc.HealthState {
	return svc.Healthy
}

func (i *impl) Register(registrar *grpc.Server) {
	pbShutdownV1.RegisterShutdownV1Server(registrar, i)
}

func (i *impl) Gateway(ctx context.Context, mux *runtime.ServeMux, conn *grpc.ClientConn) error {
	return pbShutdownV1.RegisterShutdownV1Handler(ctx, mux, conn)
}

func (i *impl) Shutdown(ctx context.Context, empty *pbSharedV1.Empty) (*pbSharedV1.Empty, error) {
	go func() {
		if err := i.close.Close(); err != nil {
			logger.Err(err).Warn("Shutting down failed")
		}
	}()

	logger.Info("Shutting down")

	return &pbSharedV1.Empty{}, nil
}
