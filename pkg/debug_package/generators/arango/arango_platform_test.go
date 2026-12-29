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

package arango

import (
	"context"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	platformApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1"
	sharedApi "github.com/arangodb/kube-arangodb/pkg/apis/shared/v1"
	"github.com/arangodb/kube-arangodb/pkg/debug_package/cli"
	"github.com/arangodb/kube-arangodb/pkg/debug_package/shared"
	"github.com/arangodb/kube-arangodb/pkg/util/kclient"
)

func Test_Platform_RegistersWorkflow(t *testing.T) {
	f := shared.NewFactoryGen()
	Platform(f)

	var names []string
	for _, factory := range f.Get() {
		names = append(names, factory.Name())
	}

	require.Contains(t, names, "platform-workflow")
	// The pre-existing platform collectors must remain registered.
	require.Contains(t, names, "platform-service")
	require.Contains(t, names, "platform-chart")
	require.Contains(t, names, "platform-storage")
}

func Test_Platform_WorkflowList(t *testing.T) {
	ctx := context.Background()
	client := kclient.NewFakeClient()
	ns := "test"

	_, err := client.Arango().PlatformV1().ArangoPlatformWorkflows(ns).Create(ctx, &platformApi.ArangoPlatformWorkflow{
		ObjectMeta: meta.ObjectMeta{
			Name:      "wf1",
			Namespace: ns,
		},
	}, meta.CreateOptions{})
	require.NoError(t, err)

	items, err := arangoPlatformV1beta1ArangoPlatformWorkflowList(ctx, client, ns)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, "wf1", items[0].GetName())
}

func Test_Platform_ServiceAndWorkflowList_HideValues(t *testing.T) {
	cmd := &cobra.Command{}
	cli.Register(cmd)

	ctx := context.Background()
	client := kclient.NewFakeClient()
	ns := "test"
	values := sharedApi.Any(`{"secret":"plain-value"}`)

	_, err := client.Arango().PlatformV1().ArangoPlatformServices(ns).Create(ctx, &platformApi.ArangoPlatformService{
		ObjectMeta: meta.ObjectMeta{Name: "svc1", Namespace: ns},
		Spec:       platformApi.ArangoPlatformServiceSpec{Values: values},
		Status:     platformApi.ArangoPlatformServiceStatus{Values: values},
	}, meta.CreateOptions{})
	require.NoError(t, err)

	_, err = client.Arango().PlatformV1().ArangoPlatformWorkflows(ns).Create(ctx, &platformApi.ArangoPlatformWorkflow{
		ObjectMeta: meta.ObjectMeta{Name: "wf1", Namespace: ns},
		Spec:       platformApi.ArangoPlatformWorkflowSpec{Values: values},
		Status:     platformApi.ArangoPlatformWorkflowStatus{Values: values},
	}, meta.CreateOptions{})
	require.NoError(t, err)

	services, err := arangoPlatformV1beta1ArangoPlatformServiceList(ctx, client, ns)
	require.NoError(t, err)
	require.Len(t, services, 1)
	require.NotContains(t, string(services[0].Spec.Values), "plain-value")
	require.NotContains(t, string(services[0].Status.Values), "plain-value")
	require.Contains(t, string(services[0].Spec.Values), `"secret"`)

	workflows, err := arangoPlatformV1beta1ArangoPlatformWorkflowList(ctx, client, ns)
	require.NoError(t, err)
	require.Len(t, workflows, 1)
	require.NotContains(t, string(workflows[0].Spec.Values), "plain-value")
	require.NotContains(t, string(workflows[0].Status.Values), "plain-value")
}
