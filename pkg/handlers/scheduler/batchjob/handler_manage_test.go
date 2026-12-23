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

package batchjob

import (
	"testing"

	"github.com/stretchr/testify/require"
	batch "k8s.io/api/batch/v1"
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
	extension := tests.NewMetaObject[*schedulerApiv1beta1.ArangoSchedulerBatchJob](t, tests.FakeNamespace, "test",
		func(t *testing.T, obj *schedulerApiv1beta1.ArangoSchedulerBatchJob) {})

	refresh := tests.CreateObjects(t, handler.kubeClient, handler.client, &extension)

	// Test
	require.NoError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)))

	// Refresh
	refresh(t)

	// Validate
	require.NotNil(t, extension.Status.Object)
	require.Equal(t, extension.GetName(), extension.Status.Object.GetName())
	require.Equal(t, "5d02b29d4173a12691f045b0b8966954b03ae398f10927d9ecb092c1ed059fe1", extension.Status.Object.GetChecksum())
}

func Test_Handler_Update(t *testing.T) {
	handler := newFakeHandler()

	// Arrange
	extension := tests.NewMetaObject[*schedulerApiv1beta1.ArangoSchedulerBatchJob](t, tests.FakeNamespace, "test",
		func(t *testing.T, obj *schedulerApiv1beta1.ArangoSchedulerBatchJob) {})

	refresh := tests.CreateObjects(t, handler.kubeClient, handler.client, &extension)

	// Test
	require.NoError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)))

	// Refresh
	refresh(t)

	// Validate
	require.NotNil(t, extension.Status.Object)
	require.Equal(t, extension.GetName(), extension.Status.Object.GetName())
	require.Equal(t, "5d02b29d4173a12691f045b0b8966954b03ae398f10927d9ecb092c1ed059fe1", extension.Status.Object.GetChecksum())

	// Update
	tests.Apply(t, extension, func(t *testing.T, obj *schedulerApiv1beta1.ArangoSchedulerBatchJob) {
		obj.Spec.Completions = util.NewType[int32](2)
	})
	tests.UpdateObjects(t, handler.kubeClient, handler.client, &extension)

	// Test
	require.NoError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)))

	// Refresh
	refresh(t)

	// Validate
	require.NotNil(t, extension.Status.Object)
	require.Equal(t, extension.GetName(), extension.Status.Object.GetName())
	require.Equal(t, "5f2fe4c9be5f3fe6fb02eb465c0e2f9ce6c2f3268c4ea45da61c2adf9bb3cd52", extension.Status.Object.GetChecksum())
}

func Test_Handler_Recreate(t *testing.T) {
	handler := newFakeHandler()

	// Arrange
	extension := tests.NewMetaObject[*schedulerApiv1beta1.ArangoSchedulerBatchJob](t, tests.FakeNamespace, "test",
		func(t *testing.T, obj *schedulerApiv1beta1.ArangoSchedulerBatchJob) {})

	refresh := tests.CreateObjects(t, handler.kubeClient, handler.client, &extension)

	// Test
	require.NoError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)))

	// Refresh
	refresh(t)

	// Validate
	require.NotNil(t, extension.Status.Object)
	require.Equal(t, extension.GetName(), extension.Status.Object.GetName())
	require.Equal(t, "5d02b29d4173a12691f045b0b8966954b03ae398f10927d9ecb092c1ed059fe1", extension.Status.Object.GetChecksum())

	// Update
	tests.Apply(t, extension, func(t *testing.T, obj *schedulerApiv1beta1.ArangoSchedulerBatchJob) {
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
	require.Equal(t, "5d02b29d4173a12691f045b0b8966954b03ae398f10927d9ecb092c1ed059fe1", extension.Status.Object.GetChecksum())
}

func Test_Handler_Parent(t *testing.T) {
	handler := newFakeHandler()

	// Arrange
	extension := tests.NewMetaObject[*schedulerApiv1beta1.ArangoSchedulerBatchJob](t, tests.FakeNamespace, "test", func(t *testing.T, obj *schedulerApiv1beta1.ArangoSchedulerBatchJob) {})
	batchJob := tests.NewMetaObject[*batch.Job](t, tests.FakeNamespace, "test")

	refresh := tests.CreateObjects(t, handler.kubeClient, handler.client, &extension)

	// Test
	require.NoError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)))

	// Refresh
	refresh(t)

	// Validate
	require.NotNil(t, extension.Status.Object)
	tests.RefreshObjects(t, handler.kubeClient, handler.client, &batchJob)

	require.Len(t, batchJob.OwnerReferences, 1)
}

func Test_Handler_Propagate(t *testing.T) {
	handler := newFakeHandler()

	// Arrange
	extension := tests.NewMetaObject[*schedulerApiv1beta1.ArangoSchedulerBatchJob](t, tests.FakeNamespace, "test",
		func(t *testing.T, obj *schedulerApiv1beta1.ArangoSchedulerBatchJob) {})
	batchJob := tests.NewMetaObject[*batch.Job](t, tests.FakeNamespace, "test")

	refresh := tests.CreateObjects(t, handler.kubeClient, handler.client, &extension)

	// Test
	require.NoError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)))

	// Refresh
	refresh(t)
	tests.RefreshObjects(t, handler.kubeClient, handler.client, &batchJob)

	// Validate
	require.NotNil(t, extension.Status.Object)
	require.Equal(t, extension.GetName(), extension.Status.Object.GetName())
	require.Equal(t, "5d02b29d4173a12691f045b0b8966954b03ae398f10927d9ecb092c1ed059fe1", extension.Status.Object.GetChecksum())
	require.Nil(t, batchJob.Spec.Completions)
	require.EqualValues(t, 0, extension.Status.Active)

	// Update
	tests.Apply(t, extension, func(t *testing.T, obj *schedulerApiv1beta1.ArangoSchedulerBatchJob) {
		obj.Spec.Completions = util.NewType[int32](2)
	})
	tests.Apply(t, batchJob, func(t *testing.T, obj *batch.Job) {
		obj.Status.Active = 1
	})
	tests.UpdateObjects(t, handler.kubeClient, handler.client, &extension, &batchJob)

	// Test
	require.NoError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)))

	// Refresh
	refresh(t)
	tests.RefreshObjects(t, handler.kubeClient, handler.client, &batchJob)

	// Validate
	require.NotNil(t, extension.Status.Object)
	require.Equal(t, extension.GetName(), extension.Status.Object.GetName())
	require.Equal(t, "5f2fe4c9be5f3fe6fb02eb465c0e2f9ce6c2f3268c4ea45da61c2adf9bb3cd52", extension.Status.Object.GetChecksum())
	require.NotNil(t, batchJob.Spec.Completions)
	require.EqualValues(t, 2, *batchJob.Spec.Completions)
	require.EqualValues(t, 1, extension.Status.Active)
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
	extension := tests.NewMetaObject[*schedulerApiv1beta1.ArangoSchedulerBatchJob](t, tests.FakeNamespace, "test",
		func(t *testing.T, obj *schedulerApiv1beta1.ArangoSchedulerBatchJob) {
			obj.Spec.Profiles = []string{profile.GetName()}
		})
	batchJob := tests.NewMetaObject[*batch.Job](t, tests.FakeNamespace, "test")

	refresh := tests.CreateObjects(t, handler.kubeClient, handler.client, &extension)

	// Test
	require.EqualError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)), "Profile with name `test` is missing")

	tests.CreateObjects(t, handler.kubeClient, handler.client, &profile)
	require.NoError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)))

	// Refresh
	refresh(t)
	tests.RefreshObjects(t, handler.kubeClient, handler.client, &batchJob)
	require.NotNil(t, batchJob)

	require.Len(t, extension.Status.Profiles, 1)
	require.Equal(t, profile.GetName(), extension.Status.Profiles[0])

	require.Len(t, extension.Status.Profiles, 1)
	require.Equal(t, profile.GetName(), extension.Status.Profiles[0])
	require.Len(t, batchJob.Spec.Template.Spec.Volumes, 1)
	require.EqualValues(t, "test", batchJob.Spec.Template.Spec.Volumes[0].Name)
}
