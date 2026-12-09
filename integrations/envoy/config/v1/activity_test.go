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
	goHttp "net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	pbSharedV1 "github.com/arangodb/kube-arangodb/integrations/shared/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util/tests/tgrpc"
)

func Test_Activity_ParseClusterStat(t *testing.T) {
	type tc struct {
		name   string
		input  string
		key    string
		metric string
		ok     bool
	}

	for _, c := range []tc{
		{name: "route total", input: "cluster.my-ns/my-route.upstream_rq_total", key: "my-ns/my-route", metric: "upstream_rq_total", ok: true},
		{name: "route active", input: "cluster.my-ns/my-route.upstream_rq_active", key: "my-ns/my-route", metric: "upstream_rq_active", ok: true},
		{name: "default cluster", input: "cluster.default.upstream_rq_total", key: "default", metric: "upstream_rq_total", ok: true},
		{name: "nested metric last-dot", input: "cluster.my-ns/my-route.health_check.attempt", key: "my-ns/my-route.health_check", metric: "attempt", ok: true},
		{name: "not a cluster stat", input: "listener.0.0.0.0_8080.downstream_cx_total", ok: false},
		{name: "no metric segment", input: "cluster.onlykey", ok: false},
		{name: "trailing dot", input: "cluster.my-ns/my-route.", ok: false},
		{name: "empty", input: "", ok: false},
	} {
		t.Run(c.name, func(t *testing.T) {
			key, metric, ok := parseClusterStat(c.input)
			require.Equal(t, c.ok, ok)
			if c.ok {
				require.Equal(t, c.key, key)
				require.Equal(t, c.metric, metric)
			}
		})
	}
}

func Test_Activity_Collector_Apply(t *testing.T) {
	c := newActivityCollector("")

	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	// First scrape establishes the baseline and counts the initial total as observed requests.
	c.apply(map[string]uint64{
		"cluster.ns/a.upstream_rq_total":  5,
		"cluster.ns/a.upstream_rq_active": 2,
		"cluster.ns/b.upstream_rq_total":  0,
	}, t0)

	s := c.snapshot()
	require.Equal(t, uint64(5), s["ns/a"].requests)
	require.Equal(t, uint64(2), s["ns/a"].active)
	require.Equal(t, t0, s["ns/a"].lastRequestAt)
	// Route b has seen no requests: present only via active=0 default, zero requests, no timestamp.
	require.Equal(t, uint64(0), s["ns/b"].requests)
	require.True(t, s["ns/b"].lastRequestAt.IsZero())

	// Second scrape: a grows by 3, active drops to 0; its timestamp advances, b stays idle.
	t1 := t0.Add(time.Minute)
	c.apply(map[string]uint64{
		"cluster.ns/a.upstream_rq_total":  8,
		"cluster.ns/a.upstream_rq_active": 0,
		"cluster.ns/b.upstream_rq_total":  0,
	}, t1)

	s = c.snapshot()
	require.Equal(t, uint64(8), s["ns/a"].requests)
	require.Equal(t, uint64(0), s["ns/a"].active)
	require.Equal(t, t1, s["ns/a"].lastRequestAt)
	require.True(t, s["ns/b"].lastRequestAt.IsZero())

	// Third scrape with no change must not advance the timestamp (idle detection depends on this).
	t2 := t1.Add(time.Minute)
	c.apply(map[string]uint64{
		"cluster.ns/a.upstream_rq_total": 8,
	}, t2)

	s = c.snapshot()
	require.Equal(t, uint64(8), s["ns/a"].requests)
	require.Equal(t, t1, s["ns/a"].lastRequestAt, "unchanged total must not bump lastRequestAt")
}

func Test_Activity_Collector_Apply_CounterReset(t *testing.T) {
	c := newActivityCollector("")

	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c.apply(map[string]uint64{"cluster.ns/a.upstream_rq_total": 100}, t0)
	require.Equal(t, uint64(100), c.snapshot()["ns/a"].requests)

	// Envoy restarted: the raw counter drops to 7. requests must stay monotonic and absorb the 7 new
	// requests seen since the reset, not go backwards.
	t1 := t0.Add(time.Minute)
	c.apply(map[string]uint64{"cluster.ns/a.upstream_rq_total": 7}, t1)

	s := c.snapshot()
	require.Equal(t, uint64(107), s["ns/a"].requests)
	require.Equal(t, t1, s["ns/a"].lastRequestAt)

	// Continue from the post-reset baseline: a growth to 9 adds 2.
	t2 := t1.Add(time.Minute)
	c.apply(map[string]uint64{"cluster.ns/a.upstream_rq_total": 9}, t2)
	require.Equal(t, uint64(109), c.snapshot()["ns/a"].requests)
}

func Test_Activity_Collector_Scrape(t *testing.T) {
	srv := httptest.NewServer(goHttp.HandlerFunc(func(w goHttp.ResponseWriter, r *goHttp.Request) {
		require.Equal(t, "/stats", r.URL.Path)
		require.Equal(t, "json", r.URL.Query().Get("format"))
		require.Equal(t, `^cluster\.`, r.URL.Query().Get("filter"))
		w.Header().Set("Content-Type", "application/json")
		// Mixed payload: counters, a gauge, and a histogram entry that must be ignored.
		_, _ = w.Write([]byte(`{"stats":[
			{"name":"cluster.ns/a.upstream_rq_total","value":42},
			{"name":"cluster.ns/a.upstream_rq_active","value":3},
			{"histograms":{"supported_quantiles":[0,50,100]}}
		]}`))
	}))
	defer srv.Close()

	c := newActivityCollector(goHost(srv))

	require.NoError(t, c.collect(context.Background()))

	s := c.snapshot()
	require.Equal(t, uint64(42), s["ns/a"].requests)
	require.Equal(t, uint64(3), s["ns/a"].active)
}

func Test_Activity_Collector_Scrape_Error(t *testing.T) {
	srv := httptest.NewServer(goHttp.HandlerFunc(func(w goHttp.ResponseWriter, r *goHttp.Request) {
		w.WriteHeader(goHttp.StatusServiceUnavailable)
	}))
	defer srv.Close()

	c := newActivityCollector(goHost(srv))
	require.Error(t, c.collect(context.Background()))
	require.Empty(t, c.snapshot())
}

func Test_Activity_RPC(t *testing.T) {
	i := newTestImpl(t)

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	i.activity.apply(map[string]uint64{
		"cluster.ns/a.upstream_rq_total":  10,
		"cluster.ns/a.upstream_rq_active": 1,
	}, now)

	t.Run("requires superuser", func(t *testing.T) {
		_, err := i.Activity(context.Background(), &pbSharedV1.Empty{})
		tgrpc.AsGRPCError(t, err).Code(t, codes.Unauthenticated)
	})

	t.Run("returns per-route activity", func(t *testing.T) {
		resp, err := i.Activity(superuserContext(), &pbSharedV1.Empty{})
		require.NoError(t, err)

		a := resp.GetRoutes()["ns/a"]
		require.NotNil(t, a)
		require.Equal(t, uint64(10), a.GetRequests())
		require.Equal(t, uint64(1), a.GetActive())
		require.NotNil(t, a.GetLastRequest())
		require.Equal(t, now.Unix(), a.GetLastRequest().GetSeconds())
	})
}

// goHost returns the host:port of a test server (stripping the http:// scheme), as the collector expects.
func goHost(srv *httptest.Server) string {
	return srv.Listener.Addr().String()
}
