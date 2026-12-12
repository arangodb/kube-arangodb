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
	"encoding/json"
	"fmt"
	"io"
	goHttp "net/http"
	goStrings "strings"
	"sync"
	"time"
)

const (
	// defaultEnvoyAdminAddress is the loopback admin endpoint of the Envoy co-located with the sidecar in the
	// gateway pod. Envoy binds its admin interface to 127.0.0.1:9901 (see the operator's gateway bootstrap),
	// so only a process inside the gateway pod - this sidecar - can reach it.
	defaultEnvoyAdminAddress = "127.0.0.1:9901"

	// defaultActivityScrapeInterval is how often the collector samples the Envoy admin stats. It sets the
	// resolution of the activity signal; the operator samples the digested result at its own, coarser cadence.
	defaultActivityScrapeInterval = 10 * time.Second

	// activityScrapeTimeout bounds a single admin scrape so a stuck admin endpoint cannot wedge the loop.
	activityScrapeTimeout = 5 * time.Second

	// clusterStatPrefix is the Envoy per-cluster stat namespace. Each ArangoRoute becomes its own Envoy
	// cluster whose stats are emitted under the cluster's alt_stat_name (the route namespace/name).
	clusterStatPrefix = "cluster."

	// metricUpstreamRqTotal is Envoy's cumulative upstream request counter per cluster.
	metricUpstreamRqTotal = "upstream_rq_total"
	// metricUpstreamRqActive is Envoy's in-flight upstream request gauge per cluster.
	metricUpstreamRqActive = "upstream_rq_active"
)

// routeActivity is the collector's per-route accumulated state.
type routeActivity struct {
	// requests is the monotonic total of upstream requests across the sidecar's lifetime (reset-absorbing).
	requests uint64
	// active is the latest in-flight upstream request gauge.
	active uint64
	// lastRaw is the last raw upstream_rq_total read from Envoy, used to compute the delta and detect resets.
	lastRaw uint64
	// lastRequestAt is when requests last increased.
	lastRequestAt time.Time
}

// activityCollector scrapes the local Envoy admin stats and maintains per-route upstream activity keyed by
// the cluster alt_stat_name (route namespace/name). A single gateway Envoy serves every route, so one
// collector covers all routes on this member; the operator aggregates across members.
type activityCollector struct {
	adminAddress string
	interval     time.Duration
	client       *goHttp.Client
	now          func() time.Time

	lock   sync.Mutex
	routes map[string]*routeActivity
}

// newActivityCollector builds a collector against the given Envoy admin address (host:port). An empty
// address falls back to the loopback default.
func newActivityCollector(adminAddress string) *activityCollector {
	if adminAddress == "" {
		adminAddress = defaultEnvoyAdminAddress
	}
	return &activityCollector{
		adminAddress: adminAddress,
		interval:     defaultActivityScrapeInterval,
		client:       &goHttp.Client{Timeout: activityScrapeTimeout},
		now:          time.Now,
		routes:       map[string]*routeActivity{},
	}
}

// run scrapes on a ticker until the context is cancelled. Scrape errors are logged at debug and retried on
// the next tick: the gateway Envoy may not be up yet, and a transient admin failure must not kill the loop.
func (c *activityCollector) run(ctx context.Context) {
	t := time.NewTicker(c.interval)
	defer t.Stop()

	for {
		if err := c.collect(ctx); err != nil {
			logger.Err(err).Debug("Unable to scrape Envoy admin stats for route activity")
		}

		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// collect performs a single admin scrape and folds the result into the per-route state.
func (c *activityCollector) collect(ctx context.Context) error {
	stats, err := c.scrape(ctx)
	if err != nil {
		return err
	}

	c.apply(stats, c.now())
	return nil
}

// envoyAdminStats is the subset of Envoy's /stats?format=json payload we parse. Histogram entries carry no
// name/value and are ignored.
type envoyAdminStats struct {
	Stats []struct {
		Name  string      `json:"name"`
		Value json.Number `json:"value"`
	} `json:"stats"`
}

// scrape fetches the per-cluster counters from the Envoy admin endpoint and returns them as name->value. The
// server-side filter keeps the payload to cluster stats only; one Envoy emits thousands of stats otherwise.
func (c *activityCollector) scrape(ctx context.Context) (map[string]uint64, error) {
	url := fmt.Sprintf("http://%s/stats?format=json&filter=%s", c.adminAddress, "%5Ecluster%5C.")

	req, err := goHttp.NewRequestWithContext(ctx, goHttp.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != goHttp.StatusOK {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil, fmt.Errorf("unexpected status %d from Envoy admin stats", resp.StatusCode)
	}

	var payload envoyAdminStats
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}

	out := make(map[string]uint64, len(payload.Stats))
	for _, s := range payload.Stats {
		if s.Name == "" || s.Value == "" {
			continue
		}
		v, err := s.Value.Int64()
		if err != nil || v < 0 {
			continue
		}
		out[s.Name] = uint64(v)
	}
	return out, nil
}

// apply folds a scrape (cluster stat name -> value) into the per-route state at time now. The route key is
// the cluster alt_stat_name: for a stat "cluster.<ns>/<name>.<metric>" it is "<ns>/<name>". Only the two
// metrics we track are consumed; any other cluster stat is ignored.
func (c *activityCollector) apply(stats map[string]uint64, now time.Time) {
	c.lock.Lock()
	defer c.lock.Unlock()

	for name, value := range stats {
		key, metric, ok := parseClusterStat(name)
		if !ok {
			continue
		}

		switch metric {
		case metricUpstreamRqTotal:
			r := c.routes[key]
			if r == nil {
				r = &routeActivity{}
				c.routes[key] = r
			}

			// Compute the delta since the last scrape. A drop means Envoy restarted and reset the counter;
			// treat the new raw value as the requests seen since the reset so requests stays monotonic.
			var delta uint64
			if value >= r.lastRaw {
				delta = value - r.lastRaw
			} else {
				delta = value
			}
			r.lastRaw = value
			if delta > 0 {
				r.requests += delta
				r.lastRequestAt = now
			}
		case metricUpstreamRqActive:
			r := c.routes[key]
			if r == nil {
				r = &routeActivity{}
				c.routes[key] = r
			}
			r.active = value
		}
	}
}

// snapshot returns a copy of the current per-route activity, safe to hand to a caller.
func (c *activityCollector) snapshot() map[string]routeActivity {
	c.lock.Lock()
	defer c.lock.Unlock()

	out := make(map[string]routeActivity, len(c.routes))
	for k, r := range c.routes {
		out[k] = *r
	}
	return out
}

// parseClusterStat splits an Envoy per-cluster stat name "cluster.<key>.<metric>" into the cluster key (the
// alt_stat_name, i.e. the route namespace/name) and the trailing metric segment. It returns ok=false for a
// name that is not a per-cluster stat or that has no metric segment.
func parseClusterStat(name string) (key, metric string, ok bool) {
	if !goStrings.HasPrefix(name, clusterStatPrefix) {
		return "", "", false
	}

	rest := name[len(clusterStatPrefix):]

	// The route key (alt_stat_name) is a namespace/name and contains no '.'; the metric is the final
	// dot-delimited segment. Split on the last dot so keys that embed a '/' are preserved.
	i := goStrings.LastIndexByte(rest, '.')
	if i <= 0 || i == len(rest)-1 {
		return "", "", false
	}

	return rest[:i], rest[i+1:], true
}
