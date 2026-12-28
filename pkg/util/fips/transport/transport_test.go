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

package transport

import (
	"context"
	"io"
	goHttp "net/http"
	"net/http/httptest"
	goStrings "strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

type roundTripperFunc func(req *goHttp.Request) (*goHttp.Response, error)

func (r roundTripperFunc) RoundTrip(req *goHttp.Request) (*goHttp.Response, error) { return r(req) }

const testSecret = "secret-value"

func events(t *testing.T, wrap func(goHttp.RoundTripper) goHttp.RoundTripper, method, url string, code int, result error, enabled bool) []string {
	expected := &goHttp.Response{StatusCode: code}
	if result != nil {
		expected = nil
	}

	out := fipsLogger.Capture(t, enabled)

	req, err := goHttp.NewRequestWithContext(t.Context(), method, url+"?token="+testSecret, goStrings.NewReader(testSecret))
	require.NoError(t, err)
	req.Header.Set("Authorization", "bearer "+testSecret)

	resp, err := wrap(roundTripperFunc(func(req *goHttp.Request) (*goHttp.Response, error) {
		// The request reaches the parent unchanged
		data, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		require.Equal(t, testSecret, string(data))

		return expected, result
	})).RoundTrip(req)
	require.Same(t, expected, resp)
	require.Equal(t, result, err)

	require.NotContains(t, out.String(), testSecret)

	return out.Events(t)
}

func Test_Kubernetes(t *testing.T) {
	const host = "https://kubernetes"

	for name, tc := range map[string]struct {
		method, path string
		code         int
		err          error
		events       []string
	}{
		"Read":            {goHttp.MethodGet, "/api/v1/namespaces/ns/pods/p", 200, nil, nil},
		"Read, not found": {goHttp.MethodGet, "/api/v1/namespaces/ns/pods/p", 404, nil, nil},
		"Read, forbidden": {goHttp.MethodGet, "/api/v1/namespaces/ns/pods/p", 403, nil,
			[]string{"api-calls: Request failed", "violations: Request rejected"}},
		"Create Secret": {goHttp.MethodPost, "/api/v1/namespaces/ns/secrets", 201, nil,
			[]string{"api-calls: Request succeeded", "account-management: Change applied"}},
		"Patch ConfigMap": {goHttp.MethodPatch, "/api/v1/namespaces/ns/configmaps/c", 200, nil,
			[]string{"api-calls: Request succeeded", "configuration-changes: Change applied"}},
		"Patch ConfigMap, conflict": {goHttp.MethodPatch, "/api/v1/namespaces/ns/configmaps/c", 409, nil,
			[]string{"api-calls: Request failed", "configuration-changes: Change failed"}},
		"Update CRD": {goHttp.MethodPut, "/apis/apiextensions.k8s.io/v1/customresourcedefinitions/c", 200, nil,
			[]string{"api-calls: Request succeeded", "configuration-changes: Change applied"}},
		"Update permission": {goHttp.MethodPut, "/apis/permission.arangodb.com/v1alpha1/namespaces/ns/arangopermissionroles/r", 200, nil,
			[]string{"api-calls: Request succeeded", "access-control: Change applied"}},
		"Delete Pod": {goHttp.MethodDelete, "/api/v1/namespaces/ns/pods/p", 200, nil,
			[]string{"api-calls: Request succeeded", "privileged-operations: Change applied"}},
		"Evict Pod": {goHttp.MethodPost, "/api/v1/namespaces/ns/pods/p/eviction", 201, nil,
			[]string{"api-calls: Request succeeded", "privileged-operations: Change applied"}},
		"Exec": {goHttp.MethodPost, "/api/v1/namespaces/ns/pods/p/exec", 101, nil,
			[]string{"api-calls: Request succeeded", "system-access: Change applied"}},
		"Access review": {goHttp.MethodPost, "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews", 201, nil,
			[]string{"api-calls: Request succeeded"}},
		"Renew Lease":   {goHttp.MethodPut, "/apis/coordination.k8s.io/v1/namespaces/ns/leases/l", 200, nil, nil},
		"Update status": {goHttp.MethodPut, "/apis/database.arangodb.com/v1/namespaces/ns/arangodeployments/d/status", 200, nil, nil},
		"Connection lost": {goHttp.MethodGet, "/api/v1/namespaces/ns/pods/p", 0, errors.Errorf("Refused"),
			[]string{"api-calls: Request failed", "system-errors: Connection failed"}},
		"Canceled": {goHttp.MethodGet, "/api/v1/namespaces/ns/pods/p", 0, context.Canceled, nil},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.events, events(t, Kubernetes, tc.method, host+tc.path, tc.code, tc.err, true))
			require.Empty(t, events(t, Kubernetes, tc.method, host+tc.path, tc.code, tc.err, false))
		})
	}
}

func Test_ArangoDB(t *testing.T) {
	const host = "https://arangodb:8529"

	for name, tc := range map[string]struct {
		method, path string
		code         int
		events       []string
	}{
		"Read":        {goHttp.MethodGet, "/_api/version", 200, nil},
		"Agency read": {goHttp.MethodPost, "/_api/agency/read", 200, nil},
		"Agency write": {goHttp.MethodPost, "/_api/agency/write", 200,
			[]string{"api-calls: Request succeeded", "data-access: Change applied"}},
		"Write":    {goHttp.MethodPut, "/_admin/cluster/maintenance", 200, []string{"api-calls: Request succeeded"}},
		"Rejected": {goHttp.MethodPost, "/_api/user", 401, []string{"api-calls: Request failed", "violations: Request rejected"}},
		"Broken":   {goHttp.MethodGet, "/_api/version", 503, []string{"api-calls: Request failed", "system-errors: Request failed on the server"}},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.events, events(t, ArangoDB, tc.method, host+tc.path, tc.code, nil, true))
		})
	}
}

func Test_parseKubernetesPath(t *testing.T) {
	for path, expected := range map[string]kubernetesObject{
		"/api/v1/namespaces/ns":                     {resource: "namespaces", name: "ns"},
		"/api/v1/namespaces/ns/status":              {resource: "namespaces", name: "ns", subresource: "status"},
		"/api/v1/namespaces/ns/pods":                {namespace: "ns", resource: "pods"},
		"/api/v1/nodes/n":                           {resource: "nodes", name: "n"},
		"/apis/apps/v1/namespaces/ns/deployments/d": {group: "apps", namespace: "ns", resource: "deployments", name: "d"},
		"/apis":    {},
		"/api":     {},
		"/":        {},
		"":         {},
		"/version": {},
	} {
		require.Equal(t, expected, parseKubernetesPath(path), path)
	}
}

func Test_Connections(t *testing.T) {
	server := httptest.NewServer(goHttp.HandlerFunc(func(goHttp.ResponseWriter, *goHttp.Request) {}))
	defer server.Close()

	out := fipsLogger.Capture(t, true)

	client := goHttp.Client{Transport: ArangoDB(&goHttp.Transport{})}
	defer client.CloseIdleConnections()

	for i := 0; i < 3; i++ {
		resp, err := client.Get(server.URL)
		require.NoError(t, err)
		_, err = io.Copy(io.Discard, resp.Body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
	}

	// The connection is reused
	require.Equal(t, []string{"system-access: Connection established"}, out.Events(t))
}
