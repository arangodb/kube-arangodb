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
	"strconv"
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
		"Read":             {goHttp.MethodGet, "/_api/version", 200, nil},
		"Agency read":      {goHttp.MethodPost, "/_api/agency/read", 200, nil},
		"Backup list":      {goHttp.MethodPost, "/_admin/backup/list", 200, nil},
		"Rebalance plan":   {goHttp.MethodPost, "/_admin/cluster/rebalance", 200, nil},
		"Rebalance":        {goHttp.MethodPost, "/_admin/cluster/rebalance/execute", 200, []string{"api-calls: Request succeeded"}},
		"Async job result": {goHttp.MethodPut, "/_api/job/123", 204, nil},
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

// Test_Kubernetes_StatusPatch checks that the status which is written with a patch of the object itself, as it is
// without the status subresource, is as quiet as the one written through the subresource.
func Test_Kubernetes_StatusPatch(t *testing.T) {
	const (
		url = "https://kubernetes/apis/database.arangodb.com/v1/namespaces/ns/arangodeployments/d"

		jsonPatch  = "application/json-patch+json"
		mergePatch = "application/merge-patch+json"
	)

	changed := []string{"api-calls: Request succeeded", "configuration-changes: Change applied"}

	for name, tc := range map[string]struct {
		method, contentType, body string
		code                      int
		events                    []string
	}{
		"Status": {goHttp.MethodPatch, jsonPatch, `[{"op":"replace","path":"/status","value":{"phase":"Running"}}]`, 200, nil},
		"Status field": {goHttp.MethodPatch, jsonPatch,
			`[{"op":"add","path":"/status/conditions/0","value":{}},{"op":"remove","path":"/status/plan"}]`, 200, nil},
		"Status with charset": {goHttp.MethodPatch, jsonPatch + "; charset=utf-8", `[{"op":"replace","path":"/status","value":{}}]`, 200, nil},
		"Status, failed": {goHttp.MethodPatch, jsonPatch, `[{"op":"replace","path":"/status","value":{}}]`, 409,
			[]string{"api-calls: Request failed"}},
		"Spec": {goHttp.MethodPatch, jsonPatch, `[{"op":"replace","path":"/spec","value":{}}]`, 200, changed},
		"Status and spec": {goHttp.MethodPatch, jsonPatch,
			`[{"op":"replace","path":"/status","value":{}},{"op":"replace","path":"/spec/mode","value":"Single"}]`, 200, changed},
		"Finalizers":         {goHttp.MethodPatch, jsonPatch, `[{"op":"replace","path":"/metadata/finalizers","value":[]}]`, 200, changed},
		"Not the status":     {goHttp.MethodPatch, jsonPatch, `[{"op":"replace","path":"/statuses","value":{}}]`, 200, changed},
		"Empty patch":        {goHttp.MethodPatch, jsonPatch, `[]`, 200, changed},
		"Invalid patch":      {goHttp.MethodPatch, jsonPatch, `{"status":`, 200, changed},
		"Merge patch":        {goHttp.MethodPatch, mergePatch, `{"status":{"phase":"Running"}}`, 200, changed},
		"Update with status": {goHttp.MethodPut, jsonPatch, `[{"op":"replace","path":"/status","value":{}}]`, 200, changed},
	} {
		t.Run(name, func(t *testing.T) {
			out := fipsLogger.Capture(t, true)

			req, err := goHttp.NewRequestWithContext(t.Context(), tc.method, url, goStrings.NewReader(tc.body))
			require.NoError(t, err)
			req.Header.Set("Content-Type", tc.contentType)

			_, err = Kubernetes(roundTripperFunc(func(req *goHttp.Request) (*goHttp.Response, error) {
				// The request reaches the parent with its body
				data, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				require.Equal(t, tc.body, string(data))

				return &goHttp.Response{StatusCode: tc.code}, nil
			})).RoundTrip(req)
			require.NoError(t, err)

			require.Equal(t, tc.events, out.Events(t))
		})
	}

	t.Run("Body which can not be read again", func(t *testing.T) {
		out := fipsLogger.Capture(t, true)

		req, err := goHttp.NewRequestWithContext(t.Context(), goHttp.MethodPatch, url, io.NopCloser(goStrings.NewReader(`[{"op":"replace","path":"/status","value":{}}]`)))
		require.NoError(t, err)
		require.Nil(t, req.GetBody)
		req.Header.Set("Content-Type", jsonPatch)

		_, err = Kubernetes(roundTripperFunc(func(req *goHttp.Request) (*goHttp.Response, error) {
			return &goHttp.Response{StatusCode: 200}, nil
		})).RoundTrip(req)
		require.NoError(t, err)

		require.Equal(t, changed, out.Events(t))
	})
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

// Test_Connections_NotKept checks that a client which connects again for each request, like the one of the operator
// to ArangoDB, is recorded once and not with each connection.
func Test_Connections_NotKept(t *testing.T) {
	server := httptest.NewServer(goHttp.HandlerFunc(func(goHttp.ResponseWriter, *goHttp.Request) {}))
	defer server.Close()

	out := fipsLogger.Capture(t, true)

	client := goHttp.Client{Transport: ArangoDB(&goHttp.Transport{DisableKeepAlives: true})}

	for i := 0; i < 5; i++ {
		resp, err := client.Get(server.URL)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
	}

	records := out.Events(t)
	require.Equal(t, []string{"system-access: Connection established"}, records)
}

func Test_Connections_State(t *testing.T) {
	var c connections

	require.True(t, c.established("host:8529", "10.0.0.1:8529"))
	require.False(t, c.established("host:8529", "10.0.0.1:8529"))

	// The host moved to another address, like a Pod which got replaced
	require.True(t, c.established("host:8529", "10.0.0.2:8529"))
	require.True(t, c.established("other:8529", "10.0.0.1:8529"))
	require.False(t, c.established("other:8529", "10.0.0.1:8529"))

	// After a failure the next connection of the host is recorded again, the other host is not affected
	c.failed("host:8529")

	require.True(t, c.established("host:8529", "10.0.0.1:8529"))
	require.True(t, c.established("host:8529", "10.0.0.2:8529"))
	require.False(t, c.established("other:8529", "10.0.0.1:8529"))

	c.failed("unknown:8529")

	// The state does not grow without a limit
	for i := 0; i < 2*connectionsMaxAddresses; i++ {
		require.True(t, c.established("host:8529", strconv.Itoa(i)))
		require.LessOrEqual(t, len(c.known), connectionsMaxAddresses)
	}
}

// Test_Connections_Failed checks that the connection is recorded again after the host failed
func Test_Connections_Failed(t *testing.T) {
	server := httptest.NewServer(goHttp.HandlerFunc(func(goHttp.ResponseWriter, *goHttp.Request) {}))
	defer server.Close()

	out := fipsLogger.Capture(t, true)

	fail := false

	parent := &goHttp.Transport{DisableKeepAlives: true}

	client := goHttp.Client{Transport: ArangoDB(roundTripperFunc(func(req *goHttp.Request) (*goHttp.Response, error) {
		if fail {
			return nil, errors.Errorf("Refused")
		}

		return parent.RoundTrip(req)
	}))}

	get := func() {
		resp, err := client.Get(server.URL)
		if err == nil {
			require.NoError(t, resp.Body.Close())
		}
	}

	get()
	get()

	fail = true
	get()

	fail = false
	get()
	get()

	require.Equal(t, []string{
		"system-access: Connection established",
		"api-calls: Request failed",
		"system-errors: Connection failed",
		"system-access: Connection established",
		"api-calls: Requests succeed again",
	}, out.Events(t))
}

// Test_Failures checks that a host which is polled while it is down is recorded once per change of its state
func Test_Failures(t *testing.T) {
	const url = "https://arangodb:8529/_api/version"

	out := fipsLogger.Capture(t, true)

	results := []struct {
		code int
		err  error
	}{
		{code: 200},
		{err: errors.Errorf("Refused")},
		{err: errors.Errorf("Refused again")},
		{code: 503},
		{code: 503},
		{code: 200},
		{code: 200},
		{code: 503},
	}

	id := 0
	transport := ArangoDB(roundTripperFunc(func(*goHttp.Request) (*goHttp.Response, error) {
		defer func() { id++ }()

		if err := results[id].err; err != nil {
			return nil, err
		}

		return &goHttp.Response{StatusCode: results[id].code}, nil
	}))

	for range results {
		req, err := goHttp.NewRequestWithContext(t.Context(), goHttp.MethodGet, url, nil)
		require.NoError(t, err)

		_, _ = transport.RoundTrip(req)
	}

	require.Equal(t, []string{
		"api-calls: Request failed", "system-errors: Connection failed",
		"api-calls: Request failed", "system-errors: Request failed on the server",
		"api-calls: Requests succeed again",
		"api-calls: Request failed", "system-errors: Request failed on the server",
	}, out.Events(t))
}

// Test_Failures_Keys checks that a failing resource does not hide or repeat the failures of another one
func Test_Failures_Keys(t *testing.T) {
	out := fipsLogger.Capture(t, true)

	transport := Kubernetes(roundTripperFunc(func(req *goHttp.Request) (*goHttp.Response, error) {
		if goStrings.Contains(req.URL.Path, "servicemonitors") {
			return &goHttp.Response{StatusCode: goHttp.StatusForbidden}, nil
		}

		return &goHttp.Response{StatusCode: goHttp.StatusOK}, nil
	}))

	for i := 0; i < 3; i++ {
		for _, path := range []string{"/apis/monitoring.coreos.com/v1/namespaces/ns/servicemonitors", "/api/v1/namespaces/ns/pods"} {
			req, err := goHttp.NewRequestWithContext(t.Context(), goHttp.MethodGet, "https://kubernetes"+path, nil)
			require.NoError(t, err)

			_, _ = transport.RoundTrip(req)
		}
	}

	require.Equal(t, []string{"api-calls: Request failed", "violations: Request rejected"}, out.Events(t))
}

// Test_Failures_Names checks that the denied read of an object does not hide the denial of another one, and that a
// read of a third object which succeeds is not reported as a recovery
func Test_Failures_Names(t *testing.T) {
	out := fipsLogger.Capture(t, true)

	transport := Kubernetes(roundTripperFunc(func(req *goHttp.Request) (*goHttp.Response, error) {
		if goStrings.HasSuffix(req.URL.Path, "/allowed") {
			return &goHttp.Response{StatusCode: goHttp.StatusOK}, nil
		}

		return &goHttp.Response{StatusCode: goHttp.StatusForbidden}, nil
	}))

	read := func(name string) {
		req, err := goHttp.NewRequestWithContext(t.Context(), goHttp.MethodGet, "https://kubernetes/api/v1/namespaces/ns/secrets/"+name, nil)
		require.NoError(t, err)

		_, _ = transport.RoundTrip(req)
	}

	for i := 0; i < 3; i++ {
		read("first")
		read("second")
		read("allowed")
	}

	require.Equal(t, []string{
		"api-calls: Request failed", "violations: Request rejected",
		"api-calls: Request failed", "violations: Request rejected",
	}, out.Events(t))

	var names []any
	for _, record := range out.EventRecords(t) {
		names = append(names, record["name"])
	}

	require.Equal(t, []any{"first", "first", "second", "second"}, names)
}

func Test_Failures_Limit(t *testing.T) {
	var f failures

	for i := 0; i < 3*failuresMaxHosts; i++ {
		_, changed := f.changed(strconv.Itoa(i), "error")
		require.True(t, changed)
		require.LessOrEqual(t, len(f.hosts), failuresMaxHosts)
	}
}

// Test_Standard checks the records of the standard logger, which do not depend on the FIPS mode
func Test_Standard(t *testing.T) {
	out := fipsLogger.Capture(t, false)

	codes := []int{503, 503, 200, 200}

	id := 0
	transport := ArangoDB(roundTripperFunc(func(*goHttp.Request) (*goHttp.Response, error) {
		defer func() { id++ }()

		return &goHttp.Response{StatusCode: codes[id]}, nil
	}))

	for _, method := range []string{goHttp.MethodGet, goHttp.MethodGet, goHttp.MethodGet, goHttp.MethodPut} {
		req, err := goHttp.NewRequestWithContext(t.Context(), method, "https://arangodb:8529/_admin/cluster/maintenance", nil)
		require.NoError(t, err)

		_, _ = transport.RoundTrip(req)
	}

	require.Empty(t, out.Events(t))

	var messages []string
	for _, record := range out.Records(t) {
		require.Equal(t, "arangodb", record["target"])

		messages = append(messages, record["level"].(string)+": "+record["message"].(string))
	}

	require.Equal(t, []string{"warn: Requests fail", "info: Requests succeed again", "debug: Request succeeded"}, messages)
}
