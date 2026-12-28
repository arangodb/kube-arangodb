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
	"encoding/json"
	"io"
	goHttp "net/http"
	goStrings "strings"

	"github.com/arangodb/kube-arangodb/pkg/logging"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

// Kubernetes logs the changes sent to the Kubernetes API, and the failed requests
func Kubernetes(parent goHttp.RoundTripper) goHttp.RoundTripper {
	return roundTripper{parent: parent, target: "kubernetes", classify: classifyKubernetes, failures: &failures{}, connections: &connections{}}
}

// kubernetesObject is the object addressed by the URL of a request
type kubernetesObject struct {
	group, namespace, resource, name, subresource string
}

// parseKubernetesPath parses /api/<version>/... and /apis/<group>/<version>/...
func parseKubernetesPath(path string) kubernetesObject {
	var o kubernetesObject

	parts := goStrings.Split(goStrings.Trim(path, "/"), "/")

	switch parts[0] {
	case "api":
		parts = parts[min(2, len(parts)):]
	case "apis":
		if len(parts) > 1 {
			o.group = parts[1]
		}
		parts = parts[min(3, len(parts)):]
	default:
		return o
	}

	if len(parts) > 2 && parts[0] == "namespaces" && parts[2] != "status" && parts[2] != "finalize" {
		o.namespace = parts[1]
		parts = parts[2:]
	}

	for id, v := range []*string{&o.resource, &o.name, &o.subresource} {
		if id < len(parts) {
			*v = parts[id]
		}
	}

	return o
}

func classifyKubernetes(req *goHttp.Request) request {
	o := parseKubernetesPath(req.URL.Path)

	r := request{
		write: isWrite(req),
		// With the name: a read of an object which is denied must not hide the denial of the next one, nor be
		// reported as recovered by a read of another object which succeeds
		key: goStrings.Join([]string{o.group, o.namespace, o.resource, o.name, o.subresource}, "/"),
		fields: func(l logging.Logger) logging.Logger {
			return l.
				Str("group", o.group).
				Str("namespace", o.namespace).
				Str("resource", o.resource).
				Str("name", o.name).
				Str("subresource", o.subresource)
		},
	}

	switch {
	case o.resource == "leases", o.resource == "events", o.subresource == "status", isStatusPatch(req):
		r.quiet = true
	case goStrings.HasSuffix(o.group, "authorization.k8s.io") && goStrings.HasSuffix(o.resource, "reviews"),
		o.resource == "tokenreviews",
		req.URL.Query().Has("dryRun"):
		// Does not change anything
	case o.subresource == "exec", o.subresource == "attach", o.subresource == "portforward":
		r.events = []logging.Logger{fipsLogger.SystemAccess()}
	case o.resource == "secrets":
		r.events = []logging.Logger{fipsLogger.AccountManagement()}
	case o.group == "permission.arangodb.com", o.group == "rbac.authorization.k8s.io":
		r.events = []logging.Logger{fipsLogger.AccessControl()}
	case o.subresource == "eviction",
		req.Method == goHttp.MethodDelete && (o.resource == "pods" || o.resource == "persistentvolumeclaims"):
		r.events = []logging.Logger{fipsLogger.PrivilegedOperations()}
	default:
		r.events = []logging.Logger{fipsLogger.ConfigurationChanges()}
	}

	return r
}

const (
	jsonPatchContentType = "application/json-patch+json"

	// statusPatchMaxSize limits how much of a patch is read to tell if it is a status update
	statusPatchMaxSize = 4 << 20
)

// isStatusPatch returns true for a JSON patch which only changes the status of the object. Without the status
// subresource the status is written with a patch of the object itself, as often as with the subresource.
func isStatusPatch(req *goHttp.Request) bool {
	if req.Method != goHttp.MethodPatch || req.GetBody == nil ||
		!goStrings.HasPrefix(req.Header.Get("Content-Type"), jsonPatchContentType) {
		return false
	}

	body, err := req.GetBody()
	if err != nil {
		return false
	}

	defer body.Close()

	var items []struct {
		Path string `json:"path"`
	}

	if err := json.NewDecoder(io.LimitReader(body, statusPatchMaxSize)).Decode(&items); err != nil {
		return false
	}

	for _, item := range items {
		if item.Path != "/status" && !goStrings.HasPrefix(item.Path, "/status/") {
			return false
		}
	}

	return len(items) > 0
}
