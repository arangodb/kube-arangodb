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

package client

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	sidecarSvcAuthzDefinition "github.com/arangodb/kube-arangodb/pkg/sidecar/services/authorization/definition"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

// failingPoolClient has no connection to the pool service, and records what is reported to it
type failingPoolClient struct {
	err error

	failed chan error
}

func (f failingPoolClient) Init(ctx context.Context) error {
	return f.err
}

func (f failingPoolClient) Get(ctx context.Context) (sidecarSvcAuthzDefinition.AuthorizationPoolServiceClient, error) {
	return nil, f.err
}

func (f failingPoolClient) GetWithTTL(ctx context.Context) (sidecarSvcAuthzDefinition.AuthorizationPoolServiceClient, time.Duration, error) {
	return nil, 0, f.err
}

func (f failingPoolClient) Failed(ctx context.Context, err error) bool {
	select {
	case f.failed <- err:
	default:
	}

	return true
}

// Test_Client_ReportsFailure verifies that the pool client reports the failed streams to its connection, so it can
// be replaced, each time the streams are started again.
func Test_Client_ReportsFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	f := failingPoolClient{err: errors.Errorf("pool service is down"), failed: make(chan error, 1)}

	c := NewClient(ctx, f)

	for i := 0; i < 2; i++ {
		select {
		case err := <-f.failed:
			require.EqualError(t, err, "pool service is down")
		case <-time.After(10 * time.Second):
			require.Fail(t, "the failure was not reported")
		}
	}

	cancel()

	require.False(t, c.Wait(context.Background()))
}
