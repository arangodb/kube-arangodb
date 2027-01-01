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
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	utilLeader "github.com/arangodb/kube-arangodb/pkg/util/leader"
	"github.com/arangodb/kube-arangodb/pkg/util/svc"
)

type testElection struct {
	utilLeader.Election

	started chan struct{}
	stopped chan struct{}
}

func (e *testElection) Start(ctx context.Context) {
	close(e.started)

	go func() {
		<-ctx.Done()

		close(e.stopped)
	}()
}

// Test_Handler checks that the election is started with the handler, and stopped with its context
func Test_Handler(t *testing.T) {
	e := &testElection{
		started: make(chan struct{}),
		stopped: make(chan struct{}),
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	h := New(ctx, e)

	require.Equal(t, "leader", h.Name())
	require.Equal(t, svc.Healthy, h.Health(t.Context()))

	select {
	case <-e.started:
	case <-time.After(5 * time.Second):
		require.Fail(t, "The election is not started")
	}

	select {
	case <-e.stopped:
		require.Fail(t, "The election is stopped")
	case <-time.After(100 * time.Millisecond):
	}

	cancel()

	select {
	case <-e.stopped:
	case <-time.After(5 * time.Second):
		require.Fail(t, "The election is not stopped")
	}
}
