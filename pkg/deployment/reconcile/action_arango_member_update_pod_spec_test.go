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

package reconcile

import (
	"testing"

	"github.com/stretchr/testify/require"
	core "k8s.io/api/core/v1"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
)

func Test_ArangoMemberUpdatePodSpec_TemplateChecksum(t *testing.T) {
	pod := &core.PodTemplateSpec{Spec: core.PodSpec{Containers: []core.Container{{Name: "server"}}}}

	rendered, err := api.GetArangoMemberPodTemplate(pod, "new")
	require.NoError(t, err)

	t.Run("Pod spec checksum change replaces the spec template", func(t *testing.T) {
		stored, err := api.GetArangoMemberPodTemplate(pod, "old")
		require.NoError(t, err)

		require.True(t, memberSpecTemplateChanged(stored, rendered))
		require.False(t, memberSpecTemplateChanged(rendered.DeepCopy(), rendered))
	})

	t.Run("Unchanged pod stores the new checksum in the status template", func(t *testing.T) {
		status, err := api.GetArangoMemberPodTemplate(pod, "old")
		require.NoError(t, err)

		syncMemberStatusTemplateChecksum(status, rendered)

		require.Equal(t, "new", status.PodSpecChecksum)
		require.False(t, status.RotationNeeded(rendered))
	})

	t.Run("Changed pod keeps the status template", func(t *testing.T) {
		changed := pod.DeepCopy()
		changed.Spec.InitContainers = []core.Container{{Name: "integration"}}

		status, err := api.GetArangoMemberPodTemplate(changed, "old")
		require.NoError(t, err)

		syncMemberStatusTemplateChecksum(status, rendered)

		require.Equal(t, "old", status.PodSpecChecksum)
		require.True(t, status.RotationNeeded(rendered))
	})

	t.Run("Missing status template", func(t *testing.T) {
		syncMemberStatusTemplateChecksum(nil, rendered)
	})
}
