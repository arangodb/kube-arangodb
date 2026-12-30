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

package v2

import (
	"context"
	goStrings "strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
	authorizationApi "k8s.io/api/authorization/v1"
	apiErrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/selection"
	"k8s.io/client-go/util/retry"

	pbSchedulerV2 "github.com/arangodb/kube-arangodb/integrations/scheduler/v2/definition"
	"github.com/arangodb/kube-arangodb/pkg/apis/platform"
	platformApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1"
	sharedApi "github.com/arangodb/kube-arangodb/pkg/apis/shared/v1"
	"github.com/arangodb/kube-arangodb/pkg/deployment/features"
	platformv1 "github.com/arangodb/kube-arangodb/pkg/generated/clientset/versioned/typed/platform/v1"
	"github.com/arangodb/kube-arangodb/pkg/util"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/helm"
)

// defaultWorkflowMaxHistory is the Helm release history kept for workflow-managed releases when the
// sidecar has no configured/explicit MaxHistory. It matches the ArangoPlatformWorkflow CRD default and
// must be >= 1 (the CRD rejects 0).
const defaultWorkflowMaxHistory = 10

// workflowWaitInterval is the interval in which the workflow is read while a call waits for its release.
const workflowWaitInterval = time.Second

// workflowRequiredVerbs are the verbs the sidecar performs on ArangoPlatformWorkflow resources when the
// scheduler-v2-workflow feature is enabled (Install/Upgrade Get+Create+Update, Uninstall Get+Delete, List List).
var workflowRequiredVerbs = []string{"get", "list", "create", "update", "delete"}

// workflowEnabled reports whether the SchedulerV2 Integration should manage
// ArangoPlatformWorkflow resources instead of calling Helm directly.
func (i *implementation) workflowEnabled() bool {
	return features.SchedulerV2Workflow().Enabled()
}

// checkWorkflowPermissions verifies via SelfSubjectAccessReview that the sidecar's ServiceAccount may
// perform every verb it needs on ArangoPlatformWorkflow resources in its namespace. It returns an error
// listing the missing verbs so a misconfigured RBAC is reported up front instead of failing on the first
// Install/Upgrade/Uninstall with a raw "forbidden".
func (i *implementation) checkWorkflowPermissions(ctx context.Context) error {
	missing := make([]string, 0, len(workflowRequiredVerbs))

	for _, verb := range workflowRequiredVerbs {
		review, err := i.kclient.Kubernetes().AuthorizationV1().SelfSubjectAccessReviews().Create(ctx, &authorizationApi.SelfSubjectAccessReview{
			Spec: authorizationApi.SelfSubjectAccessReviewSpec{
				ResourceAttributes: &authorizationApi.ResourceAttributes{
					Namespace: i.cfg.Namespace,
					Verb:      verb,
					Group:     platform.ArangoPlatformGroupName,
					Resource:  platform.ArangoPlatformWorkflowResourcePlural,
				},
			},
		}, meta.CreateOptions{})
		if err != nil {
			return errors.Wrapf(err, "unable to run SelfSubjectAccessReview for verb %s on %s", verb, platform.ArangoPlatformWorkflowResourcePlural)
		}

		if !review.Status.Allowed {
			missing = append(missing, verb)
		}
	}

	if len(missing) > 0 {
		return errors.Errorf("ServiceAccount is not allowed to [%s] %s in namespace %s", goStrings.Join(missing, ", "), platform.ArangoPlatformWorkflowResourcePlural, i.cfg.Namespace)
	}

	return nil
}

func (i *implementation) workflows() platformv1.ArangoPlatformWorkflowInterface {
	return i.kclient.Arango().PlatformV1().ArangoPlatformWorkflows(i.cfg.Namespace)
}

// installV2Workflow ensures the desired ArangoPlatformWorkflow. The Helm release is reconciled asynchronously by the
// operator: the call waits until the operator checked the configuration, see waitForConfiguration. Without the wait
// option it returns then and callers observe convergence via Status, with it the call waits for a workflow which has no
// release yet, see waitForWorkflow. A failed call does not leave the workflow it created.
func (i *implementation) installV2Workflow(ctx context.Context, in *pbSchedulerV2.SchedulerV2InstallV2Request) (*pbSchedulerV2.SchedulerV2InstallV2Response, error) {
	// As in the direct Helm call, a chart which can not be installed fails the call
	if _, err := i.GetChart(ctx, &pbSchedulerV2.SchedulerV2GetChartRequest{Name: in.GetChart()}); err != nil {
		return nil, err
	}

	spec, err := i.workflowSpec(in.GetChart(), in.GetValues(), nil)
	if err != nil {
		logger.Err(err).Warn("Unable to render values: InstallV2")
		return nil, status.Errorf(codes.Internal, "Unable to render values: InstallV2: %s", err.Error())
	}

	wf, before, err := i.ensureWorkflow(ctx, in.GetName(), spec, in.GetOptions().GetLabels())
	if err != nil {
		logger.Err(err).Warn("Unable to apply workflow: InstallV2")
		return nil, workflowError(err, "Unable to apply workflow: InstallV2")
	}

	wf, err = i.waitForRelease(ctx, wf, before, in.GetOptions().GetWait(), "InstallV2")
	if err != nil {
		logger.Err(err).Warn("Unable to wait for workflow: InstallV2")
		return nil, err
	}

	return &pbSchedulerV2.SchedulerV2InstallV2Response{
		Release: newChartReleaseFromWorkflow(wf),
	}, nil
}

// upgradeV2Workflow ensures the desired ArangoPlatformWorkflow, and waits until the operator checked the configuration,
// see waitForConfiguration. With the wait option the call waits as well for a workflow which has no release yet, see
// waitForWorkflow.
func (i *implementation) upgradeV2Workflow(ctx context.Context, in *pbSchedulerV2.SchedulerV2UpgradeV2Request) (*pbSchedulerV2.SchedulerV2UpgradeV2Response, error) {
	// As in the direct Helm call, a chart which can not be installed fails the call
	if _, err := i.GetChart(ctx, &pbSchedulerV2.SchedulerV2GetChartRequest{Name: in.GetChart()}); err != nil {
		return nil, err
	}

	maxHistory := i.cfg.MaxHistory
	if in.GetOptions() != nil && in.GetOptions().MaxHistory != nil {
		maxHistory = int(in.GetOptions().GetMaxHistory())
	}
	// The CRD requires MaxHistory >= 1, but the sidecar's configured MaxHistory may be unset (0).
	// Default to defaultWorkflowMaxHistory so the workflow spec is always valid.
	if maxHistory < 1 {
		maxHistory = defaultWorkflowMaxHistory
	}
	upgrade := &platformApi.ArangoPlatformWorkflowSpecUpgrade{
		MaxHistory: util.NewType(maxHistory),
	}

	spec, err := i.workflowSpec(in.GetChart(), in.GetValues(), upgrade)
	if err != nil {
		logger.Err(err).Warn("Unable to render values: UpgradeV2")
		return nil, status.Errorf(codes.Internal, "Unable to render values: UpgradeV2: %s", err.Error())
	}

	// Without a workflow before the call there is no release to report as the one before
	wf, before, err := i.ensureWorkflow(ctx, in.GetName(), spec, in.GetOptions().GetLabels())
	if err != nil {
		logger.Err(err).Warn("Unable to apply workflow: UpgradeV2")
		return nil, workflowError(err, "Unable to apply workflow: UpgradeV2")
	}

	wf, err = i.waitForRelease(ctx, wf, before, in.GetOptions().GetWait(), "UpgradeV2")
	if err != nil {
		logger.Err(err).Warn("Unable to wait for workflow: UpgradeV2")
		return nil, err
	}

	var r pbSchedulerV2.SchedulerV2UpgradeV2Response

	if before != nil {
		r.Before = newChartReleaseFromWorkflow(before)
	}
	r.After = newChartReleaseFromWorkflow(wf)

	return &r, nil
}

// waitForRelease waits until the operator checked the configuration of the workflow, and with the wait option until it
// installed the release. If the operator refuses it, the call is undone, as the direct Helm call does not leave a release
// whose chart did not render: the workflow is removed if the call created it, otherwise it gets the spec and the labels it
// had before. The workflow stays as it is if the call ended while it was waiting, or if the workflow could not be read:
// the operator may still install the release. The wait option is ignored for a workflow which had a release before the
// call.
func (i *implementation) waitForRelease(ctx context.Context, wf, before *platformApi.ArangoPlatformWorkflow, wait bool, call string) (*platformApi.ArangoPlatformWorkflow, error) {
	// The operator can install the release while the call waits for the configuration, so check it before
	wait = wait && wf.Status.Release == nil

	current, refused, err := i.waitForConfiguration(ctx, wf, call)
	if err == nil && wait {
		current, refused, err = i.waitForWorkflow(ctx, current, call)
	}

	if err == nil {
		return current, nil
	}

	if !refused || ctx.Err() != nil {
		return nil, err
	}

	if before == nil {
		if err := i.removeWorkflow(ctx, wf); err != nil {
			logger.Err(err).Str("name", wf.GetName()).Warn("Unable to remove the workflow of the failed call: %s", call)
		}
	} else if err := i.restoreWorkflow(ctx, wf, before); err != nil {
		logger.Err(err).Str("name", wf.GetName()).Warn("Unable to restore the workflow of the failed call: %s", call)
	}

	return nil, err
}

// removeWorkflow removes the workflow of the call and waits until it is gone, so its name can be used again. The workflow
// is not removed if it was changed since the call saved it: the refusal is the one of a later call then, and the release
// can be a working one, which the removal would uninstall. The delete has the resource version of this check as its
// precondition, so a change in between is not missed, and is repeated if only the status changed.
func (i *implementation) removeWorkflow(ctx context.Context, wf *platformApi.ArangoPlatformWorkflow) error {
	client := i.workflows()

	changed := false

	if err := retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		current, err := client.Get(ctx, wf.GetName(), meta.GetOptions{})
		if err != nil {
			return err
		}

		if current.GetUID() != wf.GetUID() || current.GetGeneration() != wf.GetGeneration() {
			changed = true
			return nil
		}

		return client.Delete(ctx, wf.GetName(), meta.DeleteOptions{
			Preconditions: &meta.Preconditions{
				UID:             util.NewType(current.GetUID()),
				ResourceVersion: util.NewType(current.GetResourceVersion()),
			},
		})
	}); err != nil {
		if apiErrors.IsNotFound(err) {
			return nil
		}

		return err
	}

	if changed {
		logger.Str("name", wf.GetName()).Info("Workflow was changed by another call, it is not removed")
		return nil
	}

	_, _, err := i.pollWorkflow(ctx, wf, "is not removed", func(current *platformApi.ArangoPlatformWorkflow) (bool, error) {
		return current.GetUID() != wf.GetUID(), nil
	})
	if status.Code(err) == codes.NotFound {
		return nil
	}

	return err
}

// waitForConfiguration waits until the operator checked if the chart renders with the values of the workflow. As in the
// direct Helm call, the error of the chart fails the call. The operator does not check the configuration until the
// requirements of the chart are fulfilled, so the workflow is returned as it is in such a case. It also tells if the error
// is the one of the operator, which refused the workflow.
func (i *implementation) waitForConfiguration(ctx context.Context, wf *platformApi.ArangoPlatformWorkflow, call string) (*platformApi.ArangoPlatformWorkflow, bool, error) {
	generation := wf.GetGeneration()

	return i.pollWorkflow(ctx, wf, "is not validated", func(wf *platformApi.ArangoPlatformWorkflow) (bool, error) {
		if c, ok := workflowCondition(wf, platformApi.ConfigurationValidCondition, generation); ok {
			if !c.IsTrue() {
				return false, status.Errorf(codes.Internal, "Unable to run action: %s: %s", call, c.Message)
			}

			return true, nil
		}

		c, ok := workflowCondition(wf, platformApi.RequirementsFulfilledCondition, generation)

		return ok && !c.IsTrue(), nil
	})
}

// workflowCondition returns the condition if it was evaluated for the given generation of the workflow, or a later one.
func workflowCondition(wf *platformApi.ArangoPlatformWorkflow, condition sharedApi.ConditionType, generation int64) (sharedApi.Condition, bool) {
	c, ok := wf.Status.Conditions.Get(condition)
	if !ok || c.Revision == nil || *c.Revision < generation {
		return sharedApi.Condition{}, false
	}

	return c, true
}

// waitForWorkflow reads the workflow until the operator reports it as ready, or the call ends. As in the direct Helm
// call, the error of a failed install fails the call. It also tells if the error is the one of the operator.
func (i *implementation) waitForWorkflow(ctx context.Context, wf *platformApi.ArangoPlatformWorkflow, call string) (*platformApi.ArangoPlatformWorkflow, bool, error) {
	generation := wf.GetGeneration()

	return i.pollWorkflow(ctx, wf, "is not ready", func(wf *platformApi.ArangoPlatformWorkflow) (bool, error) {
		if c, ok := workflowCondition(wf, platformApi.InstalledCondition, generation); ok && !c.IsTrue() {
			return false, status.Errorf(codes.Internal, "Unable to run action: %s: %s", call, c.Message)
		}

		return wf.Status.Conditions.IsTrue(platformApi.ReadyCondition), nil
	})
}

// pollWorkflow reads the workflow until it is done, or the call ends. The state describes the release in the error of
// the ended call. It tells if the error is the one of the done function, and not the one of the poll. The workflow is read
// again if the read fails, unless the read is not allowed: the workflow is not known then, and a single failed read must
// not fail a call whose release is being installed.
func (i *implementation) pollWorkflow(ctx context.Context, wf *platformApi.ArangoPlatformWorkflow, state string, done func(wf *platformApi.ArangoPlatformWorkflow) (bool, error)) (*platformApi.ArangoPlatformWorkflow, bool, error) {
	name := wf.GetName()

	ticker := time.NewTicker(workflowWaitInterval)
	defer ticker.Stop()

	for {
		if ok, err := done(wf); err != nil {
			return nil, true, err
		} else if ok {
			return wf, false, nil
		}

		select {
		case <-ctx.Done():
			return nil, false, status.Errorf(status.FromContextError(ctx.Err()).Code(), "Release `%s` %s: %s", name, state, ctx.Err().Error())
		case <-ticker.C:
		}

		current, err := i.workflows().Get(ctx, name, meta.GetOptions{})
		if err != nil {
			if apiErrors.IsNotFound(err) {
				return nil, false, status.Errorf(codes.NotFound, "Release `%s` not found", name)
			}

			if apiErrors.IsForbidden(err) || apiErrors.IsUnauthorized(err) {
				return nil, false, workflowError(err, "Unable to read workflow")
			}

			if ctx.Err() == nil {
				logger.Err(err).Str("name", name).Warn("Unable to read workflow, it is read again")
			}

			// The end of the call is reported above
			continue
		}

		wf = current
	}
}

// listWorkflows lists the ArangoPlatformWorkflows of the deployment that match the label selectors of the request.
// The labels of a request are stored on the workflow, so they can be selected here. Workflows that are being
// deleted are left out, as Helm leaves out releases that are being uninstalled.
func (i *implementation) listWorkflows(ctx context.Context, in *pbSchedulerV2.SchedulerV2ListRequest) (*pbSchedulerV2.SchedulerV2ListResponse, error) {
	s := labels.NewSelector()

	for k, v := range in.GetOptions().GetSelectors() {
		// Invalid selectors are skipped, as in the direct Helm call.
		if r, err := labels.NewRequirement(k, selection.DoubleEquals, []string{v}); err == nil && r != nil {
			s = s.Add(*r)
		}
	}

	if r, err := labels.NewRequirement(utilConstants.LabelArangoDBDeploymentName, selection.DoubleEquals, []string{i.cfg.Deployment}); err != nil {
		logger.Err(err).Warn("Unable to render selector")
	} else if r != nil {
		s = s.Add(*r)
	}

	releases := map[string]*pbSchedulerV2.SchedulerV2Release{}

	opts := meta.ListOptions{LabelSelector: s.String()}

	for {
		resp, err := i.workflows().List(ctx, opts)
		if err != nil {
			logger.Err(err).Warn("Unable to list workflows: List")
			return nil, workflowError(err, "Unable to list workflows: List")
		}

		for id := range resp.Items {
			wf := &resp.Items[id]

			if wf.GetDeletionTimestamp() != nil {
				continue
			}

			releases[wf.GetName()] = newChartReleaseFromWorkflow(wf)
		}

		if resp.Continue == "" {
			break
		}

		opts.Continue = resp.Continue
	}

	return &pbSchedulerV2.SchedulerV2ListResponse{
		Releases: releases,
	}, nil
}

// statusWorkflow returns the release as the ArangoPlatformWorkflow describes it, so the labels of the request are
// returned, as List returns them.
func (i *implementation) statusWorkflow(ctx context.Context, in *pbSchedulerV2.SchedulerV2StatusRequest) (*pbSchedulerV2.SchedulerV2StatusResponse, error) {
	wf, err := i.deploymentWorkflow(ctx, in.GetName(), "Status")
	if err != nil {
		return nil, err
	}

	release := newChartReleaseFromWorkflow(wf)

	if t := wf.GetDeletionTimestamp(); t != nil {
		// The operator uninstalls the release before the workflow is gone
		setChartReleaseUninstall(release, false, t.Time)
	}

	return &pbSchedulerV2.SchedulerV2StatusResponse{
		Release: release,
	}, nil
}

// deploymentWorkflow returns the ArangoPlatformWorkflow of the release. A missing workflow, or one of another
// deployment, which is not managed by this integration, is NotFound.
func (i *implementation) deploymentWorkflow(ctx context.Context, name, call string) (*platformApi.ArangoPlatformWorkflow, error) {
	wf, err := i.workflows().Get(ctx, name, meta.GetOptions{})
	if err != nil {
		if apiErrors.IsNotFound(err) {
			return nil, status.Errorf(codes.NotFound, "Release `%s` not found", name)
		}

		logger.Err(err).Warn("Unable to read workflow: %s", call)
		return nil, workflowError(err, "Unable to read workflow: "+call)
	}

	if wf.GetLabels()[utilConstants.LabelArangoDBDeploymentName] != i.cfg.Deployment {
		return nil, status.Errorf(codes.NotFound, "Release `%s` not found", name)
	}

	return wf, nil
}

// uninstallWorkflow removes the ArangoPlatformWorkflow of the deployment. The finalizer of the operator uninstalls
// the Helm release, also the one a workflow without a chart discovered, and the workflow is gone once that is done. As the direct Helm call does, the call waits for it
// unless the wait option is set to false, and returns the release as it was, with the state of its removal.
func (i *implementation) uninstallWorkflow(ctx context.Context, in *pbSchedulerV2.SchedulerV2UninstallRequest) (*pbSchedulerV2.SchedulerV2UninstallResponse, error) {
	name := in.GetName()

	wf, err := i.deploymentWorkflow(ctx, name, "Uninstall")
	if err != nil {
		return nil, err
	}

	if err := i.workflows().Delete(ctx, name, meta.DeleteOptions{}); err != nil {
		if apiErrors.IsNotFound(err) {
			return nil, status.Errorf(codes.NotFound, "Release `%s` not found", name)
		}

		logger.Err(err).Warn("Unable to apply workflow: Uninstall")
		return nil, workflowError(err, "Unable to apply workflow: Uninstall")
	}

	release := newChartReleaseFromWorkflow(wf)

	wait := true
	if o := in.GetOptions(); o != nil && o.Wait != nil {
		wait = o.GetWait()
	}

	deleted := time.Now()

	ticker := time.NewTicker(workflowWaitInterval)
	defer ticker.Stop()

	for {
		current, err := i.workflows().Get(ctx, name, meta.GetOptions{})
		if err != nil {
			if apiErrors.IsNotFound(err) {
				break
			}

			if ctx.Err() == nil {
				logger.Err(err).Warn("Unable to read workflow: Uninstall")
				return nil, workflowError(err, "Unable to read workflow: Uninstall")
			}
		} else if current.GetUID() != wf.GetUID() {
			// Another workflow of this name, the removed one is gone
			break
		} else if t := current.GetDeletionTimestamp(); t != nil {
			deleted = t.Time
		}

		if !wait {
			setChartReleaseUninstall(release, false, deleted)

			return &pbSchedulerV2.SchedulerV2UninstallResponse{
				Info:    "Release deletion scheduled",
				Release: release,
			}, nil
		}

		select {
		case <-ctx.Done():
			return nil, status.Errorf(status.FromContextError(ctx.Err()).Code(), "Release `%s` is not uninstalled: %s", name, ctx.Err().Error())
		case <-ticker.C:
		}
	}

	setChartReleaseUninstall(release, true, deleted)

	return &pbSchedulerV2.SchedulerV2UninstallResponse{
		Release: release,
	}, nil
}

// setChartReleaseUninstall marks the release as uninstalled, or as being uninstalled, with the statuses and the
// descriptions Helm uses.
func setChartReleaseUninstall(in *pbSchedulerV2.SchedulerV2Release, done bool, deleted time.Time) {
	if in.Info == nil {
		in.Info = &pbSchedulerV2.SchedulerV2ReleaseInfo{}
	}

	in.Info.Deleted = timestamppb.New(deleted)

	if done {
		in.Info.Status = pbSchedulerV2.SchedulerV2ReleaseInfoStatus_SCHEDULER_V2_RELEASE_INFO_STATUS_UNINSTALLED
		in.Info.Description = "Uninstallation complete"
	} else {
		in.Info.Status = pbSchedulerV2.SchedulerV2ReleaseInfoStatus_SCHEDULER_V2_RELEASE_INFO_STATUS_UNINSTALLING
		in.Info.Description = "Deletion in progress"
	}
}

// ensureWorkflow creates or updates the ArangoPlatformWorkflow with the desired spec. It returns the workflow, and the
// one which was there before the call, if any. A workflow of another deployment, or one which is being removed, is not
// changed. The update is repeated if the operator changed the workflow meanwhile.
func (i *implementation) ensureWorkflow(ctx context.Context, name string, spec platformApi.ArangoPlatformWorkflowSpec, extraLabels map[string]string) (*platformApi.ArangoPlatformWorkflow, *platformApi.ArangoPlatformWorkflow, error) {
	if name == "" {
		return nil, nil, status.Errorf(codes.InvalidArgument, "Name cannot be empty")
	}

	wfLabels := make(map[string]string, len(extraLabels)+1)
	for k, v := range extraLabels {
		wfLabels[k] = v
	}
	// Set as the last one, so the labels of the request do not assign the workflow to another deployment
	wfLabels[utilConstants.LabelArangoDBDeploymentName] = i.cfg.Deployment

	client := i.workflows()

	var wf, before *platformApi.ArangoPlatformWorkflow

	err := retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		existing, err := client.Get(ctx, name, meta.GetOptions{})
		if err != nil {
			if !apiErrors.IsNotFound(err) {
				return err
			}

			before = nil

			wf, err = client.Create(ctx, &platformApi.ArangoPlatformWorkflow{
				ObjectMeta: meta.ObjectMeta{
					Name:      name,
					Namespace: i.cfg.Namespace,
					Labels:    wfLabels,
				},
				Spec: spec,
			}, meta.CreateOptions{})
			if apiErrors.IsAlreadyExists(err) {
				// Created by another call meanwhile, it is updated with the next attempt
				return apiErrors.NewConflict(platformApi.SchemeGroupVersion.WithResource(platform.ArangoPlatformWorkflowResourcePlural).GroupResource(), name, err)
			}

			return err
		}

		if existing.GetLabels()[utilConstants.LabelArangoDBDeploymentName] != i.cfg.Deployment {
			return status.Errorf(codes.AlreadyExists, "Release `%s` is not managed by this deployment", name)
		}

		if existing.GetDeletionTimestamp() != nil {
			return status.Errorf(codes.FailedPrecondition, "Release `%s` is being uninstalled", name)
		}

		before = existing.DeepCopy()

		existing.Spec = spec
		if existing.Labels == nil {
			existing.Labels = map[string]string{}
		}
		for k, v := range wfLabels {
			existing.Labels[k] = v
		}

		wf, err = client.Update(ctx, existing, meta.UpdateOptions{})

		return err
	})
	if err != nil {
		return nil, nil, err
	}

	return wf, before, nil
}

// restoreWorkflow sets the spec and the labels the workflow had before the call, unless it was changed meanwhile
func (i *implementation) restoreWorkflow(ctx context.Context, wf, before *platformApi.ArangoPlatformWorkflow) error {
	client := i.workflows()

	err := retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		current, err := client.Get(ctx, wf.GetName(), meta.GetOptions{})
		if err != nil {
			return err
		}

		if current.GetUID() != wf.GetUID() || current.GetGeneration() != wf.GetGeneration() || current.GetDeletionTimestamp() != nil {
			return nil
		}

		current.Spec = *before.Spec.DeepCopy()
		current.Labels = before.GetLabels()

		_, err = client.Update(ctx, current, meta.UpdateOptions{})

		return err
	})
	if apiErrors.IsNotFound(err) {
		return nil
	}

	return err
}

// workflowSpec renders the workflow spec from the request. Chart Overrides are
// merged by the operator handler, so only the request values are stored here.
func (i *implementation) workflowSpec(chart string, rawValues [][]byte, upgrade *platformApi.ArangoPlatformWorkflowSpecUpgrade) (platformApi.ArangoPlatformWorkflowSpec, error) {
	spec := platformApi.ArangoPlatformWorkflowSpec{
		Deployment: &sharedApi.Object{Name: i.cfg.Deployment},
		Chart:      &sharedApi.Object{Name: chart},
		Upgrade:    upgrade,
	}

	values, err := mergeWorkflowValues(rawValues)
	if err != nil {
		return platformApi.ArangoPlatformWorkflowSpec{}, err
	}
	if len(values) > 0 {
		spec.Values = values
	}

	return spec, nil
}

func mergeWorkflowValues(in [][]byte) (sharedApi.Any, error) {
	rawValues := make([]helm.Values, 0, len(in))
	for _, v := range in {
		if len(v) > 0 {
			rawValues = append(rawValues, v)
		}
	}

	if len(rawValues) == 0 {
		return nil, nil
	}

	values, err := helm.NewMergeRawValues(helm.MergeMaps, rawValues...)
	if err != nil {
		return nil, err
	}

	return sharedApi.Any(values), nil
}

// workflowPendingDescription is the description of the release until the operator describes it
const workflowPendingDescription = "Waiting for the operator"

func newChartReleaseFromWorkflow(in *platformApi.ArangoPlatformWorkflow) *pbSchedulerV2.SchedulerV2Release {
	if in == nil {
		return nil
	}

	var rel pbSchedulerV2.SchedulerV2Release

	rel.Name = in.GetName()
	rel.Namespace = in.GetNamespace()
	rel.Labels = in.GetLabels()

	if len(in.Status.Values) > 0 {
		rel.Values = in.Status.Values
	} else if in.Status.Release == nil && len(in.Spec.Values) > 0 {
		// The operator did not render the values yet, the requested ones are returned
		rel.Values = in.Spec.Values
	}

	if r := in.Status.Release; r != nil {
		rel.Version = int64(r.Version)
		rel.Info = newChartReleaseInfoFromWorkflow(r)
	} else {
		// The operator did not describe a release yet
		rel.Info = &pbSchedulerV2.SchedulerV2ReleaseInfo{
			Status:      pbSchedulerV2.SchedulerV2ReleaseInfoStatus_SCHEDULER_V2_RELEASE_INFO_STATUS_PENDINGINSTALL,
			Description: workflowPendingDescription,
		}
	}

	return &rel
}

func newChartReleaseInfoFromWorkflow(in *platformApi.ArangoPlatformWorkflowStatusRelease) *pbSchedulerV2.SchedulerV2ReleaseInfo {
	if in == nil {
		return nil
	}

	var info pbSchedulerV2.SchedulerV2ReleaseInfo

	info.Description = in.Info.Description
	info.Status = pbSchedulerV2.FromHelmStatus(in.Info.Status)

	if t := in.Info.FirstDeployed; t != nil {
		info.FirstDeployed = timestamppb.New(t.Time)
	}
	if t := in.Info.LastDeployed; t != nil {
		info.LastDeployed = timestamppb.New(t.Time)
	}

	return &info
}
