//
// DISCLAIMER
//
// Copyright 2023-2026 ArangoDB GmbH, Cologne, Germany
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

	schedulerApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1"
	schedulerApiv1beta1 "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1"
	"github.com/arangodb/kube-arangodb/pkg/debug_package/shared"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/list"
	"github.com/arangodb/kube-arangodb/pkg/util/kclient"
)

func Scheduler(f shared.FactoryGen) {
	f.AddSection("scheduler").
		Register("profile", true, shared.WithKubernetesItems[*schedulerApi.ArangoProfile](arangoSchedulerV1Beta1ArangoProfileList, shared.WithDefinitions[*schedulerApi.ArangoProfile])).
		Register("batchjob", true, shared.WithKubernetesItems[*schedulerApiv1beta1.ArangoSchedulerBatchJob](arangoSchedulerV1Beta1ArangoSchedulerBatchJobList, shared.WithDefinitions[*schedulerApiv1beta1.ArangoSchedulerBatchJob])).
		Register("cronjob", true, shared.WithKubernetesItems[*schedulerApiv1beta1.ArangoSchedulerCronJob](arangoSchedulerV1Beta1ArangoSchedulerCronJobList, shared.WithDefinitions[*schedulerApiv1beta1.ArangoSchedulerCronJob])).
		Register("deployment", true, shared.WithKubernetesItems[*schedulerApiv1beta1.ArangoSchedulerDeployment](arangoSchedulerV1Beta1ArangoSchedulerDeploymentList, shared.WithDefinitions[*schedulerApiv1beta1.ArangoSchedulerDeployment])).
		Register("pod", true, shared.WithKubernetesItems[*schedulerApiv1beta1.ArangoSchedulerPod](arangoSchedulerV1Beta1ArangoSchedulerPodList, shared.WithDefinitions[*schedulerApiv1beta1.ArangoSchedulerPod]))
}

func arangoSchedulerV1Beta1ArangoProfileList(ctx context.Context, client kclient.Client, namespace string) ([]*schedulerApi.ArangoProfile, error) {
	return list.ListObjects[*schedulerApi.ArangoProfileList, *schedulerApi.ArangoProfile](ctx, client.Arango().SchedulerV1().ArangoProfiles(namespace), func(result *schedulerApi.ArangoProfileList) []*schedulerApi.ArangoProfile {
		q := make([]*schedulerApi.ArangoProfile, len(result.Items))

		for id, e := range result.Items {
			q[id] = e.DeepCopy()
		}

		return q
	})
}

func arangoSchedulerV1Beta1ArangoSchedulerBatchJobList(ctx context.Context, client kclient.Client, namespace string) ([]*schedulerApiv1beta1.ArangoSchedulerBatchJob, error) {
	return list.ListObjects[*schedulerApiv1beta1.ArangoSchedulerBatchJobList, *schedulerApiv1beta1.ArangoSchedulerBatchJob](ctx, client.Arango().SchedulerV1beta1().ArangoSchedulerBatchJobs(namespace), func(result *schedulerApiv1beta1.ArangoSchedulerBatchJobList) []*schedulerApiv1beta1.ArangoSchedulerBatchJob {
		q := make([]*schedulerApiv1beta1.ArangoSchedulerBatchJob, len(result.Items))

		for id, e := range result.Items {
			q[id] = e.DeepCopy()
		}

		return q
	})
}

func arangoSchedulerV1Beta1ArangoSchedulerCronJobList(ctx context.Context, client kclient.Client, namespace string) ([]*schedulerApiv1beta1.ArangoSchedulerCronJob, error) {
	return list.ListObjects[*schedulerApiv1beta1.ArangoSchedulerCronJobList, *schedulerApiv1beta1.ArangoSchedulerCronJob](ctx, client.Arango().SchedulerV1beta1().ArangoSchedulerCronJobs(namespace), func(result *schedulerApiv1beta1.ArangoSchedulerCronJobList) []*schedulerApiv1beta1.ArangoSchedulerCronJob {
		q := make([]*schedulerApiv1beta1.ArangoSchedulerCronJob, len(result.Items))

		for id, e := range result.Items {
			q[id] = e.DeepCopy()
		}

		return q
	})
}

func arangoSchedulerV1Beta1ArangoSchedulerDeploymentList(ctx context.Context, client kclient.Client, namespace string) ([]*schedulerApiv1beta1.ArangoSchedulerDeployment, error) {
	return list.ListObjects[*schedulerApiv1beta1.ArangoSchedulerDeploymentList, *schedulerApiv1beta1.ArangoSchedulerDeployment](ctx, client.Arango().SchedulerV1beta1().ArangoSchedulerDeployments(namespace), func(result *schedulerApiv1beta1.ArangoSchedulerDeploymentList) []*schedulerApiv1beta1.ArangoSchedulerDeployment {
		q := make([]*schedulerApiv1beta1.ArangoSchedulerDeployment, len(result.Items))

		for id, e := range result.Items {
			q[id] = e.DeepCopy()
		}

		return q
	})
}

func arangoSchedulerV1Beta1ArangoSchedulerPodList(ctx context.Context, client kclient.Client, namespace string) ([]*schedulerApiv1beta1.ArangoSchedulerPod, error) {
	return list.ListObjects[*schedulerApiv1beta1.ArangoSchedulerPodList, *schedulerApiv1beta1.ArangoSchedulerPod](ctx, client.Arango().SchedulerV1beta1().ArangoSchedulerPods(namespace), func(result *schedulerApiv1beta1.ArangoSchedulerPodList) []*schedulerApiv1beta1.ArangoSchedulerPod {
		q := make([]*schedulerApiv1beta1.ArangoSchedulerPod, len(result.Items))

		for id, e := range result.Items {
			q[id] = e.DeepCopy()
		}

		return q
	})
}
