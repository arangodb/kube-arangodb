//
// DISCLAIMER
//
// Copyright 2026-2027 ArangoDB GmbH, Cologne, Germany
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

package leader

import (
	"context"

	"google.golang.org/grpc"

	utilLeader "github.com/arangodb/kube-arangodb/pkg/util/leader"
	"github.com/arangodb/kube-arangodb/pkg/util/svc"
)

const (
	// Key is the key of the leader lock of the sidecars in the Meta Store
	Key = "kube-arangodb.sidecar.leader"
)

// New returns the handler of the leader election of the sidecar. The election is started in the background, as the
// sidecar does not run the background jobs of its handlers, and runs until the context is done.
// New starts the election in the background. It runs until the context is done, or the process is stopped
func New(ctx context.Context, election utilLeader.Election) svc.Handler {
	election.Start(ctx)

	return handler{}
}

type handler struct{}

func (handler) Name() string {
	return "leader"
}

func (handler) Health(_ context.Context) svc.HealthState {
	return svc.Healthy
}

func (handler) Register(_ *grpc.Server) {}
