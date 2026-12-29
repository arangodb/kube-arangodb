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
	goHttp "net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	adbDriverV2 "github.com/arangodb/go-driver/v2/arangodb"

	"github.com/arangodb/kube-arangodb/pkg/util/arangod/client"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/svc"
)

// Test_DatabaseHealth verifies that the health of the sidecar follows the server availability of ArangoDB
func Test_DatabaseHealth(t *testing.T) {
	var code atomic.Int32
	var paths atomic.Value

	code.Store(goHttp.StatusOK)

	server := httptest.NewServer(goHttp.HandlerFunc(func(w goHttp.ResponseWriter, r *goHttp.Request) {
		paths.Store(r.URL.Path)

		w.WriteHeader(int(code.Load()))
	}))
	defer server.Close()

	c, err := client.NewFactory(client.DisabledAuth(), client.HTTPClientFactory()).Client(context.Background(), server.URL)
	require.NoError(t, err)

	h := newDatabaseHealth(cache.Static(c))

	require.Equal(t, "arangodb", h.Name())

	t.Run("Available", func(t *testing.T) {
		code.Store(goHttp.StatusOK)

		require.Equal(t, svc.Healthy, h.Health(context.Background()))
		require.Equal(t, "/_admin/server/availability", paths.Load())
	})

	t.Run("Not available", func(t *testing.T) {
		code.Store(goHttp.StatusServiceUnavailable)

		require.Equal(t, svc.Unhealthy, h.Health(context.Background()))
	})

	t.Run("Unexpected answer", func(t *testing.T) {
		for _, c := range []int{goHttp.StatusInternalServerError, goHttp.StatusUnauthorized, goHttp.StatusNotFound} {
			code.Store(int32(c))

			require.Equal(t, svc.Unhealthy, h.Health(context.Background()), "code %d", c)
		}
	})

	t.Run("Available again", func(t *testing.T) {
		code.Store(goHttp.StatusOK)

		require.Equal(t, svc.Healthy, h.Health(context.Background()))
	})

	t.Run("No client", func(t *testing.T) {
		broken := newDatabaseHealth(cache.NewObject(func(ctx context.Context) (adbDriverV2.Client, time.Duration, error) {
			return nil, 0, errors.Errorf("no credentials")
		}))

		require.Equal(t, svc.Unhealthy, broken.Health(context.Background()))
	})

	t.Run("Down", func(t *testing.T) {
		server.Close()

		require.Equal(t, svc.Unhealthy, h.Health(context.Background()))
	})
}
