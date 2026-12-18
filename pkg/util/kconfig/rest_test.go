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
	"runtime"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/rest"
)

func Test_RESTClientGetter_ToRESTConfig_ReturnsCopy(t *testing.T) {
	shared := &rest.Config{Host: "http://127.0.0.1:1", APIPath: "/shared", Burst: 7}

	getter := NewRESTClientGetter("ns", nil, shared)

	a, err := getter.ToRESTConfig()
	require.NoError(t, err)
	b, err := getter.ToRESTConfig()
	require.NoError(t, err)

	require.NotSame(t, shared, a)
	require.NotSame(t, shared, b)
	require.NotSame(t, a, b)
	require.Equal(t, shared.Host, a.Host)

	// Callers (helm through kubectl's ClientForMapping) write the target API into
	// the returned config, that must never reach the config the getter was given.
	a.APIPath = "/apis"
	a.GroupVersion = &schema.GroupVersion{Group: "apps", Version: "v1"}
	a.Burst = 100

	require.Equal(t, "/shared", shared.APIPath)
	require.Nil(t, shared.GroupVersion)
	require.Equal(t, 7, shared.Burst)
	require.Equal(t, "/shared", b.APIPath)
	require.Nil(t, b.GroupVersion)
}

func Test_RESTClientGetter_ToDiscoveryClient_KeepsSharedConfig(t *testing.T) {
	shared := &rest.Config{Host: "http://127.0.0.1:1", Burst: 7}

	getter := NewRESTClientGetter("ns", nil, shared, func(config *rest.Config) {
		config.QPS = 123
	})

	_, err := getter.ToDiscoveryClient()
	require.NoError(t, err)

	require.Equal(t, 7, shared.Burst)
	require.Zero(t, shared.QPS)
}

// Test_RESTClientGetter_ToRESTConfig_Concurrent repeats what parallel helm actions
// do with getters created from one rest.Config: each resource takes the config,
// sets its API path and group version on it and builds a client from the result.
func Test_RESTClientGetter_ToRESTConfig_Concurrent(t *testing.T) {
	shared := &rest.Config{Host: "http://127.0.0.1:1"}

	type target struct {
		path string
		gv   schema.GroupVersion
	}

	targets := []target{
		{path: "/api", gv: schema.GroupVersion{Version: "v1"}},
		{path: "/apis", gv: schema.GroupVersion{Group: "apps", Version: "v1"}},
		{path: "/apis", gv: schema.GroupVersion{Group: "rbac.authorization.k8s.io", Version: "v1"}},
		{path: "/apis", gv: schema.GroupVersion{Group: "cert-manager.io", Version: "v1"}},
	}

	var mismatches atomic.Int64

	var wg sync.WaitGroup

	for worker := 0; worker < 24; worker++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			getter := NewRESTClientGetter("ns", nil, shared)

			for i := 0; i < 500; i++ {
				want := targets[i%len(targets)]

				cfg, err := getter.ToRESTConfig()
				if err != nil {
					mismatches.Add(1)
					continue
				}

				gv := want.gv
				cfg.APIPath = want.path
				cfg.GroupVersion = &gv

				runtime.Gosched()

				if cfg.APIPath != want.path || cfg.GroupVersion == nil || *cfg.GroupVersion != want.gv {
					mismatches.Add(1)
				}
			}
		}()
	}

	wg.Wait()

	require.Zero(t, mismatches.Load(), "a config returned by ToRESTConfig was changed by another caller")
	require.Empty(t, shared.APIPath)
	require.Nil(t, shared.GroupVersion)
}
