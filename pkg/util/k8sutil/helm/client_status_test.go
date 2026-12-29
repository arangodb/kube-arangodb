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

package helm

import (
	"context"
	"encoding/json"
	goHttp "net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"helm.sh/helm/v3/pkg/chart"
	helmRelease "helm.sh/helm/v3/pkg/release"
	"helm.sh/helm/v3/pkg/storage"
	"helm.sh/helm/v3/pkg/storage/driver"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/version"
	"k8s.io/client-go/rest"

	"github.com/arangodb/kube-arangodb/pkg/util"
)

func Test_Client_Status_WithoutResources(t *testing.T) {
	var reads atomic.Int64

	server := httptest.NewServer(goHttp.HandlerFunc(func(w goHttp.ResponseWriter, r *goHttp.Request) {
		var out any

		switch r.URL.Path {
		case "/version":
			out = version.Info{Major: "1", Minor: "36", GitVersion: "v1.36.0"}
		case "/api":
			out = meta.APIVersions{Versions: []string{"v1"}}
		case "/apis":
			out = meta.APIGroupList{}
		case "/api/v1":
			out = meta.APIResourceList{GroupVersion: "v1", APIResources: []meta.APIResource{{Name: "configmaps", Kind: "ConfigMap", Namespaced: true, Verbs: meta.Verbs{"get"}}}}
		case "/api/v1/namespaces/ns/configmaps/example":
			reads.Add(1)
			out = core.ConfigMap{TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"}, ObjectMeta: meta.ObjectMeta{Name: "example", Namespace: "ns"}}
		default:
			w.WriteHeader(goHttp.StatusNotFound)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer server.Close()

	c, err := NewClient(Configuration{
		Namespace: "ns",
		Config:    &rest.Config{Host: server.URL, QPS: -1},
		Driver:    util.NewType(ConfigurationDriverSecret),
	})
	require.NoError(t, err)

	releases := driver.NewMemory()
	releases.SetNamespace("ns")
	require.NoError(t, releases.Create("example", &helmRelease.Release{
		Name:      "example",
		Namespace: "ns",
		Version:   3,
		Labels:    map[string]string{"key": "value"},
		Info:      &helmRelease.Info{Status: helmRelease.StatusDeployed},
		Chart:     &chart.Chart{Metadata: &chart.Metadata{Name: "example", Version: "1.0.0"}},
		Manifest:  "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: example\n",
	}))
	c.(*client).helm.Releases = storage.Init(releases)

	record, err := c.Status(context.Background(), "example", WithoutResources)
	require.NoError(t, err)
	require.Empty(t, record.Info.Resources)
	require.Zero(t, reads.Load(), "the resources should not be read")
	require.Equal(t, 3, record.Version)
	require.Equal(t, map[string]string{"key": "value"}, record.Labels)
	require.Equal(t, helmRelease.StatusDeployed, record.Info.Status)

	// By default the resources are read, the rest of the release is the same
	full, err := c.Status(context.Background(), "example")
	require.NoError(t, err)
	require.NotEmpty(t, full.Info.Resources)
	require.NotZero(t, reads.Load())

	full.Info.Resources = record.Info.Resources
	require.Equal(t, full, record)

	missing, err := c.Status(context.Background(), "missing", WithoutResources)
	require.NoError(t, err)
	require.Nil(t, missing)
}
