//
// DISCLAIMER
//
// Copyright 2024-2026 ArangoDB GmbH, Cologne, Germany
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

package pod

import (
	"testing"

	"github.com/stretchr/testify/require"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"

	schedulerApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1"
	schedulerPodApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1/pod"
	schedulerPodResourcesApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1/pod/resources"
	schedulerApiv1beta1 "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1"
	"github.com/arangodb/kube-arangodb/pkg/operatorV2/operation"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/tests"
)

func Test_Handler_Create(t *testing.T) {
	handler := newFakeHandler()

	// Arrange
	extension := tests.NewMetaObject[*schedulerApiv1beta1.ArangoSchedulerPod](t, tests.FakeNamespace, "test",
		func(t *testing.T, obj *schedulerApiv1beta1.ArangoSchedulerPod) {})

	refresh := tests.CreateObjects(t, handler.kubeClient, handler.client, &extension)

	// Test
	require.NoError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)))

	// Refresh
	refresh(t)

	// Validate
	require.NotNil(t, extension.Status.Object)
	require.Equal(t, extension.GetName(), extension.Status.Object.GetName())
	require.Equal(t, "38090bdb3c3bdb78f1eade3a81814ec99e99088ef85dce057dbe2fe447c211ff", extension.Status.Object.GetChecksum())
}

func Test_Handler_Update(t *testing.T) {
	handler := newFakeHandler()

	// Arrange
	extension := tests.NewMetaObject[*schedulerApiv1beta1.ArangoSchedulerPod](t, tests.FakeNamespace, "test",
		func(t *testing.T, obj *schedulerApiv1beta1.ArangoSchedulerPod) {})

	refresh := tests.CreateObjects(t, handler.kubeClient, handler.client, &extension)

	// Test
	require.NoError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)))

	// Refresh
	refresh(t)

	// Validate
	require.NotNil(t, extension.Status.Object)
	require.Equal(t, extension.GetName(), extension.Status.Object.GetName())
	require.Equal(t, "38090bdb3c3bdb78f1eade3a81814ec99e99088ef85dce057dbe2fe447c211ff", extension.Status.Object.GetChecksum())

	// Update
	tests.Apply(t, extension, func(t *testing.T, obj *schedulerApiv1beta1.ArangoSchedulerPod) {
		obj.Spec.HostNetwork = true
	})
	tests.UpdateObjects(t, handler.kubeClient, handler.client, &extension)

	// Test
	require.NoError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)))

	// Refresh
	refresh(t)

	// Validate
	require.NotNil(t, extension.Status.Object)
	require.Equal(t, extension.GetName(), extension.Status.Object.GetName())
	require.Equal(t, "1f3cebdddb65a68a7518dfc2696abace9cc14ec76084d383d5707a87e7f00e14", extension.Status.Object.GetChecksum())
}

func Test_Handler_Recreate(t *testing.T) {
	handler := newFakeHandler()

	// Arrange
	extension := tests.NewMetaObject[*schedulerApiv1beta1.ArangoSchedulerPod](t, tests.FakeNamespace, "test",
		func(t *testing.T, obj *schedulerApiv1beta1.ArangoSchedulerPod) {})

	refresh := tests.CreateObjects(t, handler.kubeClient, handler.client, &extension)

	// Test
	require.NoError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)))

	// Refresh
	refresh(t)

	// Validate
	require.NotNil(t, extension.Status.Object)
	require.Equal(t, extension.GetName(), extension.Status.Object.GetName())
	require.Equal(t, "38090bdb3c3bdb78f1eade3a81814ec99e99088ef85dce057dbe2fe447c211ff", extension.Status.Object.GetChecksum())

	// Update
	tests.Apply(t, extension, func(t *testing.T, obj *schedulerApiv1beta1.ArangoSchedulerPod) {
		obj.Status.Object.UID = util.NewType[types.UID]("TEST")
	})
	tests.UpdateObjects(t, handler.kubeClient, handler.client, &extension)

	// Test
	require.NoError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)))

	// Refresh
	refresh(t)

	// Validate
	require.NotNil(t, extension.Status.Object)
	require.Equal(t, extension.GetName(), extension.Status.Object.GetName())
	require.Equal(t, "38090bdb3c3bdb78f1eade3a81814ec99e99088ef85dce057dbe2fe447c211ff", extension.Status.Object.GetChecksum())
}

func Test_Handler_Parent(t *testing.T) {
	handler := newFakeHandler()

	// Arrange
	extension := tests.NewMetaObject[*schedulerApiv1beta1.ArangoSchedulerPod](t, tests.FakeNamespace, "test", func(t *testing.T, obj *schedulerApiv1beta1.ArangoSchedulerPod) {})
	pod := tests.NewMetaObject[*core.Pod](t, tests.FakeNamespace, "test", func(t *testing.T, obj *core.Pod) {})

	refresh := tests.CreateObjects(t, handler.kubeClient, handler.client, &extension)

	// Test
	require.NoError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)))

	// Refresh
	refresh(t)

	// Validate
	require.NotNil(t, extension.Status.Object)
	tests.RefreshObjects(t, handler.kubeClient, handler.client, &pod)

	require.Len(t, pod.OwnerReferences, 1)
}

func Test_Handler_Propagate(t *testing.T) {
	handler := newFakeHandler()

	// Arrange
	extension := tests.NewMetaObject[*schedulerApiv1beta1.ArangoSchedulerPod](t, tests.FakeNamespace, "test",
		func(t *testing.T, obj *schedulerApiv1beta1.ArangoSchedulerPod) {})
	pod := tests.NewMetaObject[*core.Pod](t, tests.FakeNamespace, "test", func(t *testing.T, obj *core.Pod) {})

	refresh := tests.CreateObjects(t, handler.kubeClient, handler.client, &extension)

	// Test
	require.NoError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)))

	// Refresh
	refresh(t)
	tests.RefreshObjects(t, handler.kubeClient, handler.client, &pod)

	// Validate
	require.NotNil(t, extension.Status.Object)
	require.Equal(t, extension.GetName(), extension.Status.Object.GetName())
	require.Equal(t, "38090bdb3c3bdb78f1eade3a81814ec99e99088ef85dce057dbe2fe447c211ff", extension.Status.Object.GetChecksum())
	require.Equal(t, "", pod.Status.Message)

	// Update
	tests.Apply(t, extension, func(t *testing.T, obj *schedulerApiv1beta1.ArangoSchedulerPod) {
		obj.Spec.HostNetwork = true
	})
	tests.Apply(t, pod, func(t *testing.T, obj *core.Pod) {
		obj.Status.Message = "RANDOM"
	})
	tests.UpdateObjects(t, handler.kubeClient, handler.client, &extension, &pod)

	// Test
	require.NoError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)))

	// Refresh
	refresh(t)
	tests.RefreshObjects(t, handler.kubeClient, handler.client, &pod)

	// Validate
	require.NotNil(t, extension.Status.Object)
	require.Equal(t, extension.GetName(), extension.Status.Object.GetName())
	require.Equal(t, "1f3cebdddb65a68a7518dfc2696abace9cc14ec76084d383d5707a87e7f00e14", extension.Status.Object.GetChecksum())
	require.Equal(t, "RANDOM", pod.Status.Message)
}

func Test_Handler_Profile(t *testing.T) {
	handler := newFakeHandler()

	// Arrange
	profile := tests.NewMetaObject[*schedulerApi.ArangoProfile](t, tests.FakeNamespace, "test", func(t *testing.T, obj *schedulerApi.ArangoProfile) {
		obj.Spec.Template = &schedulerApi.ProfileTemplate{
			Pod: &schedulerPodApi.Pod{
				Volumes: &schedulerPodResourcesApi.Volumes{
					Volumes: []core.Volume{
						{
							Name:         "test",
							VolumeSource: core.VolumeSource{},
						},
					},
				},
			},
		}
	}, tests.MarkArangoProfileAsReady)
	extension := tests.NewMetaObject[*schedulerApiv1beta1.ArangoSchedulerPod](t, tests.FakeNamespace, "test",
		func(t *testing.T, obj *schedulerApiv1beta1.ArangoSchedulerPod) {
			obj.Spec.Profiles = []string{profile.GetName()}
		})
	pod := tests.NewMetaObject[*core.Pod](t, tests.FakeNamespace, "test")

	refresh := tests.CreateObjects(t, handler.kubeClient, handler.client, &extension)

	// Test
	require.EqualError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)), "Profile with name `test` is missing")

	tests.CreateObjects(t, handler.kubeClient, handler.client, &profile)
	require.NoError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)))

	// Refresh
	refresh(t)
	tests.RefreshObjects(t, handler.kubeClient, handler.client, &pod)
	require.NotNil(t, pod)

	require.Len(t, extension.Status.Profiles, 1)
	require.Equal(t, profile.GetName(), extension.Status.Profiles[0])

	require.Len(t, extension.Status.Profiles, 1)
	require.Equal(t, profile.GetName(), extension.Status.Profiles[0])
	require.Len(t, pod.Spec.Volumes, 1)
	require.EqualValues(t, "test", pod.Spec.Volumes[0].Name)
}
