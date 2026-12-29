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

package kconfig

import (
	"encoding/json"
	goHttp "net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	apiMeta "k8s.io/apimachinery/pkg/api/meta"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/rest"
)

// discoveryServer serves the list of the API types and counts how many times it was read
type discoveryServer struct {
	reads atomic.Int64
	crd   atomic.Bool
}

func (d *discoveryServer) ServeHTTP(w goHttp.ResponseWriter, r *goHttp.Request) {
	version := meta.GroupVersionForDiscovery{GroupVersion: "example.com/v1", Version: "v1"}

	var out any

	switch r.URL.Path {
	case "/api":
		d.reads.Add(1)
		out = meta.APIVersions{Versions: []string{"v1"}}
	case "/apis":
		var groups meta.APIGroupList
		if d.crd.Load() {
			groups.Groups = append(groups.Groups, meta.APIGroup{Name: "example.com", Versions: []meta.GroupVersionForDiscovery{version}, PreferredVersion: version})
		}
		out = groups
	case "/api/v1":
		out = meta.APIResourceList{GroupVersion: "v1", APIResources: []meta.APIResource{{Name: "configmaps", Kind: "ConfigMap", Namespaced: true}}}
	case "/apis/example.com/v1":
		out = meta.APIResourceList{GroupVersion: "example.com/v1", APIResources: []meta.APIResource{{Name: "examples", Kind: "Example", Namespaced: true}}}
	default:
		w.WriteHeader(goHttp.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func newDiscoveryServer(t *testing.T) (*discoveryServer, *rest.Config) {
	var d discoveryServer

	s := httptest.NewServer(&d)
	t.Cleanup(s.Close)

	return &d, &rest.Config{Host: s.URL, QPS: -1}
}

func mapKind(t *testing.T, getter *RESTClientGetter, gk schema.GroupKind) error {
	mapper, err := getter.ToRESTMapper()
	require.NoError(t, err)

	_, err = mapper.RESTMapping(gk)
	return err
}

var (
	configMapKind = schema.GroupKind{Kind: "ConfigMap"}
	exampleKind   = schema.GroupKind{Group: "example.com", Kind: "Example"}
)

func Test_CachedDiscovery_SharedByConfig(t *testing.T) {
	server, config := newDiscoveryServer(t)

	var wg sync.WaitGroup
	var failures atomic.Int64

	for i := 0; i < 16; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			mapper, err := NewRESTClientGetter("ns", nil, config).ToRESTMapper()
			if err != nil {
				failures.Add(1)
				return
			}

			if _, err := mapper.RESTMapping(configMapKind); err != nil {
				failures.Add(1)
			}
		}()
	}

	wg.Wait()

	require.Zero(t, failures.Load())
	require.EqualValues(t, 1, server.reads.Load(), "the API types should be read once for all the getters")

	client, err := GetCachedDiscovery(config)
	require.NoError(t, err)
	_, err = client.ServerResourcesForGroupVersion("v1")
	require.NoError(t, err)
	require.EqualValues(t, 1, server.reads.Load())

	// Another config, like one with different credentials, does not use the same cache
	require.NoError(t, mapKind(t, NewRESTClientGetter("ns", nil, rest.CopyConfig(config)), configMapKind))
	require.EqualValues(t, 2, server.reads.Load())
}

func Test_CachedDiscovery_OwnCacheWithOptions(t *testing.T) {
	server, config := newDiscoveryServer(t)

	getter := NewRESTClientGetter("ns", nil, config, func(config *rest.Config) {
		config.UserAgent = "custom"
	})

	require.NoError(t, mapKind(t, getter, configMapKind))
	require.NoError(t, mapKind(t, getter, configMapKind))
	require.EqualValues(t, 1, server.reads.Load())

	require.NoError(t, mapKind(t, NewRESTClientGetter("ns", nil, config), configMapKind))
	require.EqualValues(t, 2, server.reads.Load())
}

func Test_CachedDiscovery_FindsTypeInstalledLater(t *testing.T) {
	server, config := newDiscoveryServer(t)

	getter := NewRESTClientGetter("ns", nil, config)

	require.NoError(t, mapKind(t, getter, configMapKind))
	require.EqualValues(t, 1, server.reads.Load())

	// Type which does not exist causes exactly one refresh, then the error is returned
	require.True(t, apiMeta.IsNoMatchError(mapKind(t, getter, exampleKind)))
	require.EqualValues(t, 2, server.reads.Load())

	server.crd.Store(true)

	require.NoError(t, mapKind(t, getter, exampleKind))
	require.EqualValues(t, 3, server.reads.Load())

	// And it is cached from now on
	require.NoError(t, mapKind(t, getter, exampleKind))
	require.NoError(t, mapKind(t, getter, configMapKind))
	require.EqualValues(t, 3, server.reads.Load())
}

func Test_CachedDiscovery_Expires(t *testing.T) {
	server, config := newDiscoveryServer(t)

	client, err := newCachedDiscovery(rest.CopyConfig(config), time.Hour)
	require.NoError(t, err)

	read := func() {
		_, err := client.ServerResourcesForGroupVersion("v1")
		require.NoError(t, err)
	}

	read()
	read()
	require.EqualValues(t, 1, server.reads.Load())

	client.lock.Lock()
	client.invalidated = time.Now().Add(-2 * time.Hour)
	client.lock.Unlock()

	read()
	read()
	require.EqualValues(t, 2, server.reads.Load())

	client.Invalidate()

	read()
	read()
	require.EqualValues(t, 3, server.reads.Load())
}
