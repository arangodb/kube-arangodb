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

package webhook

import (
	"testing"

	"github.com/stretchr/testify/require"
	admission "k8s.io/api/admission/v1"
	authentication "k8s.io/api/authentication/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

func Test_Admission_Events(t *testing.T) {
	handler := NewAdmissionHandler[*core.Pod]("test", "", "v1", "Pod", "pods").(admissionImpl[*core.Pod])

	request := func(kind string) *admission.AdmissionRequest {
		return &admission.AdmissionRequest{
			Kind:      meta.GroupVersionKind{Version: "v1", Kind: kind},
			Namespace: "namespace",
			Name:      "name",
			Operation: admission.Create,
			UserInfo:  authentication.UserInfo{Username: "alice"},
		}
	}

	t.Run("Allowed", func(t *testing.T) {
		out := fipsLogger.Capture(t, true)

		require.True(t, handler.admissionHandle(t.Context(), logger, AdmissionRequestValidate, request("Pod")).Allowed)
		require.Empty(t, out.Events(t))
	})

	t.Run("Rejected", func(t *testing.T) {
		out := fipsLogger.Capture(t, true)

		require.False(t, handler.admissionHandle(t.Context(), logger, AdmissionRequestValidate, request("Secret")).Allowed)
		require.Equal(t, []string{"configuration-changes: Change rejected by the admission webhook"}, out.Events(t))

		for _, record := range out.EventRecords(t) {
			require.Equal(t, "alice", record["user"])
			require.Equal(t, "Secret", record["kind"])
			require.Equal(t, "name", record["name"])
		}
	})
}
