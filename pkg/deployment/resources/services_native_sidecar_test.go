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

package resources

import (
	"testing"

	"github.com/stretchr/testify/require"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/kclient"
	"github.com/arangodb/kube-arangodb/pkg/util/tests"
)

func Test_CreateServerServicePortsWithSidecars_NativeSidecar(t *testing.T) {
	port := func(name string, p int32) core.ContainerPort {
		return core.ContainerPort{Name: name, ContainerPort: p}
	}

	am := &api.ArangoMember{
		ObjectMeta: meta.ObjectMeta{
			Name:      "member",
			Namespace: tests.FakeNamespace,
		},
		Status: api.ArangoMemberStatus{
			Template: &api.ArangoMemberPodTemplate{
				PodSpec: &core.PodTemplateSpec{
					Spec: core.PodSpec{
						InitContainers: []core.Container{
							{Name: "init", Ports: []core.ContainerPort{port("init", 9000)}},
							{Name: "integration", RestartPolicy: util.NewType(core.ContainerRestartPolicyAlways), Ports: []core.ContainerPort{port(shared.InternalSidecarContainerPortHTTPExternalName, shared.InternalSidecarContainerPortHTTPExternal)}},
						},
						Containers: []core.Container{
							{Name: api.ServerGroupReservedContainerNameServer, Ports: []core.ContainerPort{port(shared.ServerPortName, shared.ArangoPort)}},
							{Name: "exporter", Ports: []core.ContainerPort{port("exporter", 9101)}},
						},
					},
				},
			},
		},
	}

	i := tests.NewInspector(t, kclient.NewFakeClientBuilder().Add(am).Client())

	var names []string
	for _, p := range CreateServerServicePortsWithSidecars(i.ArangoMember().V1(), "member") {
		names = append(names, p.Name)
	}

	// The server port once, the regular sidecar port, and the native sidecar port; the plain init container is skipped.
	require.Equal(t, []string{shared.ServerPortName, "exporter", shared.InternalSidecarContainerPortHTTPExternalName}, names)
}
