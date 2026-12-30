//
// DISCLAIMER
//
// Copyright 2025-2026 ArangoDB GmbH, Cologne, Germany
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

package service

import (
	"context"
	"fmt"
	"slices"
	goStrings "strings"
	"time"

	"helm.sh/helm/v3/pkg/action"
	helmRelease "helm.sh/helm/v3/pkg/release"
	apiErrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/utils/ptr"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	platformApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1"
	"github.com/arangodb/kube-arangodb/pkg/apis/platform/v1/types"
	sharedApi "github.com/arangodb/kube-arangodb/pkg/apis/shared/v1"
	"github.com/arangodb/kube-arangodb/pkg/deployment/features"
	arangoClientSet "github.com/arangodb/kube-arangodb/pkg/generated/clientset/versioned"
	platform "github.com/arangodb/kube-arangodb/pkg/handlers/platform"
	"github.com/arangodb/kube-arangodb/pkg/logging"
	operator "github.com/arangodb/kube-arangodb/pkg/operatorV2"
	"github.com/arangodb/kube-arangodb/pkg/operatorV2/event"
	"github.com/arangodb/kube-arangodb/pkg/operatorV2/operation"
	"github.com/arangodb/kube-arangodb/pkg/platform/labels"
	"github.com/arangodb/kube-arangodb/pkg/util"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/helm"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/patcher"
)

var logger = logging.Global().RegisterAndGetLogger("platform-service-operator", logging.Info)

// retryInterval is the minimal interval between the attempts of a failed dry run, install or upgrade of the same chart
// and values
const retryInterval = 15 * time.Second

type handler struct {
	client     arangoClientSet.Interface
	kubeClient kubernetes.Interface

	eventRecorder event.RecorderInstance

	operator operator.Operator

	helm helm.Client

	platform.Cache
}

func (h *handler) Name() string {
	return Kind()
}

func (h *handler) Handle(ctx context.Context, item operation.Item) error {
	// Get Backup object. It also covers NotFound case
	object, err := util.WithKubernetesContextTimeoutP2A2(ctx, h.client.PlatformV1().ArangoPlatformServices(item.Namespace).Get, item.Name, meta.GetOptions{})
	if err != nil {
		if apiErrors.IsNotFound(err) {
			h.Services().Invalidate(item.ItemName)
			return nil
		}

		return err
	}

	// Refresh the shared cache with the current service on every reconcile iteration.
	h.Services().Set(item.ItemName, object)

	if object.GetDeletionTimestamp() != nil {
		// We are deleting the object
		finalizer, err := h.finalizer(ctx, object)
		if err != nil {
			return err
		}

		if finalizer != "" {
			if changed, err := patcher.EnsureFinalizersGone(ctx, h.client.PlatformV1().ArangoPlatformServices(item.Namespace), object, finalizer); err != nil {
				return err
			} else if changed {
				return operator.Reconcile("Finalizers updated")
			}
		}

		return operator.Reconcile("Finalizers pending removal")
	}

	if changed, err := patcher.EnsureFinalizersPresent(ctx, h.client.PlatformV1().ArangoPlatformServices(item.Namespace), object, platformApi.FinalizerArangoPlatformServiceRelease); err != nil {
		return err
	} else if changed {
		return operator.Reconcile("Finalizers updated")
	}

	status := object.Status.DeepCopy()

	changed, reconcileErr := operator.HandleP3WithStop(ctx, item, object, status, h.handle)
	if reconcileErr != nil && !operator.IsReconcile(reconcileErr) {
		logger.Err(reconcileErr).Warn("Fail for %s %s/%s",
			item.Kind,
			item.Namespace,
			item.Name)

		return reconcileErr
	}

	if !changed {
		return reconcileErr
	}

	logger.Debug("Updating %s %s/%s",
		item.Kind,
		item.Namespace,
		item.Name)

	updated, err := operator.WithArangoPlatformServiceUpdateStatusInterfaceRetry(ctx, h.client.PlatformV1().ArangoPlatformServices(object.GetNamespace()), object, *status, meta.UpdateOptions{})
	if err != nil {
		return err
	}

	// Refresh the shared cache with the updated service after the status update.
	h.Services().Set(item.ItemName, updated)

	return reconcileErr
}

func (h *handler) finalizer(ctx context.Context, extension *platformApi.ArangoPlatformService) (string, error) {
	for _, finalizer := range extension.GetFinalizers() {
		switch finalizer {
		case platformApi.FinalizerArangoPlatformServiceRelease:
			// Remove Release. A release which is not managed by the platform was never taken over by the service, or
			// replaced the one of the service, and is left in place.
			release, err := h.helm.Status(ctx, extension.GetName(), helm.WithoutResources)
			if err != nil {
				return "", err
			}

			if release != nil && !labels.IsPlatformManaged(release) {
				h.eventRecorder.Warning(extension, "Release Not Uninstalled", "Release %s is not managed by the platform, it is left in place", extension.GetName())
				logger.Str("namespace", extension.GetNamespace()).Str("name", extension.GetName()).Warn("Release is not managed by the platform, it is left in place")
			} else if release != nil {
				if _, err := h.helm.Uninstall(ctx, extension.GetName(), func(in *action.Uninstall) {
					in.IgnoreNotFound = true
					in.Wait = true
					in.Timeout = 20 * time.Minute
				}); err != nil {
					return "", err
				}
			}

			return platformApi.FinalizerArangoPlatformServiceRelease, nil
		}
	}

	return "", nil
}

func (h *handler) Timeout() time.Duration {
	return 30 * time.Minute // Timeout of the Helm Install Command
}

func (h *handler) handle(ctx context.Context, item operation.Item, extension *platformApi.ArangoPlatformService, status *platformApi.ArangoPlatformServiceStatus) (bool, error) {
	changed, err := operator.HandleP3WithCondition(ctx, &status.Conditions, platformApi.ReadyCondition, operator.NewDefaultHash(), operator.NewObjectRevision(extension), item, extension, status, h.HandleSpecValidity, h.HandleDeployment)

	// Reflect the hibernation state: Hibernating tracks the request, while Hibernated tracks the
	// effective state, which honors the chart-requirement dependency order - the service does not
	// hibernate while something still depends on it, and does not wake while something it requires is
	// still hibernated. The Hibernated condition is what gates passing the hibernated flag to the chart.
	// The request is the service's own spec.hibernate OR the parent deployment's spec.hibernate, so a
	// deployment-level hibernate pulls its services down (in dependency order) and wakes them back up.
	hibernate := extension.Spec.IsHibernated() || h.deploymentHibernate(ctx, extension)

	if updateHibernatingCondition(&status.Conditions, hibernate) {
		changed = true
	}

	if updateHibernatedCondition(&status.Conditions, h.evaluateHibernated(item, extension, status, hibernate)) {
		changed = true
	}

	return changed, err
}

// deploymentHibernate reports whether the parent ArangoDeployment requests hibernation. A
// deployment-level spec.hibernate forces the service to hibernate regardless of its own spec.hibernate.
// Any lookup failure (missing reference, not found) is treated as "not hibernating".
func (h *handler) deploymentHibernate(ctx context.Context, extension *platformApi.ArangoPlatformService) bool {
	if !features.Hibernate().Enabled() {
		return false
	}

	if extension.Spec.Deployment == nil {
		return false
	}

	depl, err := h.client.DatabaseV1().ArangoDeployments(extension.GetNamespace()).Get(ctx, extension.Spec.Deployment.GetName(), meta.GetOptions{})
	if err != nil {
		return false
	}

	return depl.Spec.IsHibernate()
}

// updateHibernatingCondition reflects the requested hibernation state on the Hibernating status condition.
func updateHibernatingCondition(conditions *api.ConditionList, hibernating bool) bool {
	reason, message := "Running", "Hibernation not requested"
	if hibernating {
		reason, message = "Hibernating", "Hibernation requested"
	}

	return conditions.Update(platformApi.HibernatingCondition, hibernating, reason, message)
}

// updateHibernatedCondition reflects whether the service has settled into its effective hibernated state on
// the Hibernated status condition.
func updateHibernatedCondition(conditions *api.ConditionList, hibernated bool) bool {
	reason, message := "Running", "Not hibernated"
	if hibernated {
		reason, message = "Hibernated", "Hibernated"
	}

	return conditions.Update(platformApi.HibernatedCondition, hibernated, reason, message)
}

// evaluateHibernated returns the effective Hibernated state for the service, honoring the chart-requirement
// dependency order across the services and workflows sharing the cache.
func (h *handler) evaluateHibernated(item operation.Item, extension *platformApi.ArangoPlatformService, status *platformApi.ArangoPlatformServiceStatus, hibernate bool) bool {
	var requirements platformApi.ChartDetailsPlatformRequirements
	if info := status.ChartInfo; info != nil {
		requirements = info.Details.GetPlatform().GetRequirements()
	}

	return platform.EvaluateHibernated(h.Cache, platform.HibernationSubject{
		Kind:       item.Kind,
		Namespace:  item.Namespace,
		Name:       item.Name,
		Chart:      extension.Spec.Chart.GetName(),
		Requires:   platform.CustomRequirementCharts(requirements),
		Hibernate:  hibernate,
		Hibernated: status.Conditions.IsTrue(platformApi.HibernatedCondition),
	})
}

func (h *handler) HandleSpecValidity(ctx context.Context, item operation.Item, extension *platformApi.ArangoPlatformService, status *platformApi.ArangoPlatformServiceStatus) (bool, error) {
	if err := extension.Spec.Validate(); err != nil {
		// We have received an error in the spec!

		logger.Err(err).Warn("Invalid Spec on %s", item.String())

		if status.Conditions.Update(platformApi.SpecValidCondition, false, "Spec is invalid", "Spec is invalid") {
			return true, operator.Stop("Invalid spec")
		}
		return false, operator.Stop("Invalid spec")
	}

	if status.Conditions.Update(platformApi.SpecValidCondition, true, "Spec is valid", "Spec is valid") {
		logger.WrapObj(item).Debug("Spec is valid")
		return true, nil
	}

	return false, nil
}

func (h *handler) HandleDeployment(ctx context.Context, item operation.Item, extension *platformApi.ArangoPlatformService, status *platformApi.ArangoPlatformServiceStatus) (bool, error) {
	logger := logger.WrapObj(item).Str("deployment", extension.Spec.Deployment.GetName())

	if status.Deployment == nil {
		depl, err := h.client.DatabaseV1().ArangoDeployments(extension.GetNamespace()).Get(ctx, extension.Spec.Deployment.GetName(), meta.GetOptions{})
		if err != nil {
			if !apiErrors.IsNotFound(err) {
				return false, err
			}

			if status.Conditions.Update(platformApi.DeploymentFoundCondition, false, "Deployment not found", "Deployment not found") {
				logger.Warn("Deployment Not Found")
				return true, operator.Reconcile("Conditions updated")
			}

			return false, operator.Stop("Missing deployment")
		}

		status.Deployment = util.NewType(sharedApi.NewObject(depl))

		logger.Info("Deployment Accepted")

		return true, operator.Reconcile("Deployment Accepted")
	}

	depl, err := h.client.DatabaseV1().ArangoDeployments(extension.GetNamespace()).Get(ctx, extension.Status.Deployment.GetName(), meta.GetOptions{})
	if err != nil {
		if !apiErrors.IsNotFound(err) {
			return false, err
		}

		if status.Conditions.Update(platformApi.DeploymentFoundCondition, false, "Deployment not found", "Deployment not found") {
			logger.Warn("Deployment Not Found")
			return true, nil
		}

		return false, operator.Stop("Missing deployment, recreate object")
	}

	if !extension.Status.Deployment.Equals(depl) {
		if status.Conditions.Update(platformApi.DeploymentFoundCondition, false, "Deployment changed", "Deployment changed") {
			logger.Warn("Deployment Changed")
			return true, operator.Reconcile("Conditions updated")
		}

		return false, operator.Stop("Invalid deployment, recreate object")
	}

	if status.Conditions.Update(platformApi.DeploymentFoundCondition, true, "Deployment found", "Deployment found") {
		logger.Debug("Deployment Found")
		return true, nil
	}

	return operator.HandleP4(ctx, item, extension, status, depl, h.HandleChart)
}

func (h *handler) HandleChart(ctx context.Context, item operation.Item, extension *platformApi.ArangoPlatformService, status *platformApi.ArangoPlatformServiceStatus, depl *api.ArangoDeployment) (bool, error) {
	logger := logger.WrapObj(item).Str("chart", extension.Spec.Chart.GetName())

	if status.Chart == nil {
		// Find the chart
		chart, err := h.client.PlatformV1().ArangoPlatformCharts(extension.GetNamespace()).Get(ctx, extension.Spec.Chart.GetName(), meta.GetOptions{})
		if err != nil {
			if !apiErrors.IsNotFound(err) {
				return false, err
			}

			if status.Conditions.Update(platformApi.ChartFoundCondition, false, "Chart not found", "Chart not found") {
				logger.Warn("Chart Not Found")
				return true, operator.Reconcile("Condition Changed")
			}
		} else {
			status.Chart = util.NewType(sharedApi.NewObject(chart))
			logger.Info("Chart Accepted")
			return true, operator.Reconcile("Chart Accepted")
		}

		return false, operator.Stop("Chart Not Accepted")
	}

	chart, err := h.client.PlatformV1().ArangoPlatformCharts(extension.GetNamespace()).Get(ctx, extension.Spec.Chart.GetName(), meta.GetOptions{})
	if err != nil {
		if !apiErrors.IsNotFound(err) {
			return false, err
		}

		status.Chart = nil

		if status.Conditions.Update(platformApi.ChartFoundCondition, false, "Chart not found", "Chart not found") {
			logger.Warn("Chart Gone")
			return true, operator.Reconcile("Condition Changed")
		}

		return true, operator.Reconcile("Chart Gone")
	}

	if !status.Chart.Equals(chart) {

		status.Chart = nil

		if status.Conditions.Update(platformApi.ChartFoundCondition, false, "Chart Changed", "Chart Changed") {
			logger.Warn("Chart Changed")
			return true, operator.Reconcile("Condition Changed")
		}

		return true, operator.Reconcile("Chart Changed")
	}

	if status.Conditions.UpdateWithHash(platformApi.ChartFoundCondition, true, "Chart found", "Chart found", chart.Status.Info.GetChecksum()) {
		return true, operator.Reconcile("Condition Changed")
	}

	// Ensure chart is ready
	if !chart.Ready() {
		logger.Warn("Chart is not ready")
		return false, operator.Stop("Chart Not Ready")
	}

	return operator.HandleP5WithCondition(ctx, &status.Conditions, platformApi.ReleaseReadyCondition, operator.NewDefaultHash(), operator.NewObjectRevision(extension), item, extension, status, depl, chart, h.HandleChartInfo, h.HandleRequirements, h.HandleValues, h.HandleConfiguration, h.HandleRelease)
}

// HandleRequirements evaluates the chart's platform requirements - the reserved ArangoDB and Operator
// constraints and any custom requirements referencing other charts (resolved through the shared chart
// cache) - and reflects the outcome in the RequirementsFulfilled condition, gating the install/upgrade
// while any requirement is unmet.
func (h *handler) HandleRequirements(ctx context.Context, item operation.Item, extension *platformApi.ArangoPlatformService, status *platformApi.ArangoPlatformServiceStatus, depl *api.ArangoDeployment, chart *platformApi.ArangoPlatformChart) (bool, error) {
	var requirements platformApi.ChartDetailsPlatformRequirements
	if info := chart.Status.Info; info != nil {
		requirements = info.Details.GetPlatform().GetRequirements()
	}

	failures := platform.EvaluateRequirements(h.Charts(), item.Namespace, requirements, depl)

	if len(failures) > 0 {
		message := fmt.Sprintf("Requirements not fulfilled: %s", goStrings.Join(failures, "; "))

		// Gate the install/upgrade: stop before HandleValues/HandleRelease so an incompatible chart is
		// never rendered or released against this deployment.
		if status.Conditions.Update(platformApi.RequirementsFulfilledCondition, false, message, message) {
			return true, operator.Stop("Requirements not fulfilled")
		}

		return false, operator.Stop("Requirements not fulfilled")
	}

	if status.Conditions.Update(platformApi.RequirementsFulfilledCondition, true, "Requirements fulfilled", "Requirements fulfilled") {
		return true, operator.Reconcile("Condition Changed")
	}

	return false, nil
}

func (h *handler) HandleChartInfo(ctx context.Context, item operation.Item, extension *platformApi.ArangoPlatformService, status *platformApi.ArangoPlatformServiceStatus, depl *api.ArangoDeployment, chart *platformApi.ArangoPlatformChart) (bool, error) {
	if chart.Status.Info == nil {
		return false, operator.Stop("Chart Not Ready")
	}

	if status.ChartInfo == nil {
		status.ChartInfo = chart.Status.Info.DeepCopy()

		logger.WrapObj(item).Str("checksum", status.ChartInfo.Checksum).Info("Chart Accepted")

		return true, operator.Reconcile("Chart Changed")
	}

	if status.ChartInfo.Checksum != chart.Status.Info.Checksum {
		status.ChartInfo = nil

		logger.WrapObj(item).Debug("Chart Changed")

		return true, operator.Reconcile("Chart Changed")
	}

	return false, nil
}

// HandleValues sets the requested values in the status until the service has a release. The status keeps the values of the
// release then, so values which are refused, or which are not deployed yet, are not reported as the ones of the release.
func (h *handler) HandleValues(ctx context.Context, item operation.Item, extension *platformApi.ArangoPlatformService, status *platformApi.ArangoPlatformServiceStatus, depl *api.ArangoDeployment, chart *platformApi.ArangoPlatformChart) (bool, error) {
	if status.Release != nil {
		return false, nil
	}

	values, err := requestedValues(extension, status, depl)
	if err != nil {
		return false, err
	}

	if !status.Values.Equals(values) {
		status.Values = values

		logger.WrapObj(item).Str("checksum", status.Values.SHA256()).Info("Values Changed")
		return true, operator.Reconcile("Values Changed")
	}

	return false, nil
}

// requestedValues returns the values the release should have: the ones of the platform, the chart and the service
func requestedValues(extension *platformApi.ArangoPlatformService, status *platformApi.ArangoPlatformServiceStatus, depl *api.ArangoDeployment) (sharedApi.Any, error) {
	vs, err := types.Service{
		Platform: types.ServicePlatform{
			Deployment: types.ServicePlatformDeployment{
				Name: depl.GetName(),
			},
			// The effective hibernated state, condition-gated and honoring chart-requirement ordering.
			// The parent deployment's hibernate is already folded into that condition (see handle).
			Hibernated: status.Conditions.IsTrue(platformApi.HibernatedCondition),
		},
	}.Values()
	if err != nil {
		return nil, err
	}

	values, err := helm.NewMergeRawValues(helm.MergeMaps, vs, helm.Values(status.ChartInfo.Overrides), helm.Values(extension.Spec.Values))
	if err != nil {
		return nil, err
	}

	return sharedApi.Any(values), nil
}

// errReleaseExists is returned if the name of the service is used by a release which is not managed by the platform. As the
// install of Helm, the service does not take over such a release.
func errReleaseExists(name string) error {
	return errors.Errorf("cannot re-use a name that is still in use: release %s already exists and is not managed by the platform", name)
}

// HandleConfiguration runs the dry run of the release with the accepted chart and the merged values, and reflects
// the outcome in the ConfigurationValid condition. The release is not installed or upgraded while the configuration is
// invalid. The valid configuration is checked again only if the chart or the values changed, the invalid one also once
// retryInterval passed. The revision tells for which specification of the service the condition was evaluated.
func (h *handler) HandleConfiguration(ctx context.Context, item operation.Item, extension *platformApi.ArangoPlatformService, status *platformApi.ArangoPlatformServiceStatus, depl *api.ArangoDeployment, chart *platformApi.ArangoPlatformChart) (bool, error) {
	values, err := requestedValues(extension, status, depl)
	if err != nil {
		return false, err
	}

	checksum := util.SHA256FromStringArray(status.ChartInfo.Checksum, values.SHA256())
	revision := operator.NewObjectRevision(extension).Revision()

	current, _ := status.Conditions.Get(platformApi.ConfigurationValidCondition)

	if current.IsTrue() && current.Hash == checksum {
		if status.Conditions.UpdateWithHashAndRevision(platformApi.ConfigurationValidCondition, true, current.Reason, current.Message, checksum, revision) {
			return true, operator.Reconcile("Condition Changed")
		}

		return false, nil
	}

	if waitForRetry(status.Conditions, platformApi.ConfigurationValidCondition, checksum, revision) {
		return false, operator.Stop("Configuration is invalid")
	}

	release, err := h.helm.Status(ctx, extension.GetName(), helm.WithoutResources)
	if err != nil {
		return false, err
	}

	if release != nil && !labels.IsPlatformManaged(release) {
		err := errReleaseExists(extension.GetName())

		logger.WrapObj(item).Err(err).Warn("Release already exists")

		updateFailedCondition(&status.Conditions, platformApi.ConfigurationValidCondition, "Release already exists", err, checksum, revision)

		return true, operator.Reconcile("Condition Changed")
	}

	if _, err := h.helm.Install(ctx, helm.Chart(status.ChartInfo.Definition), helm.Values(values), func(in *action.Install) {
		in.ReleaseName = extension.GetName()
		in.Namespace = extension.GetNamespace()

		in.DryRun = true
		// Allow the lookup function in the templates, same as during the install
		in.DryRunOption = "server"
		// Render an existing release as an upgrade. The upgrade action refuses the dry run of a pending release
		in.IsUpgrade = release != nil
	}); err != nil {
		logger.WrapObj(item).Err(err).Warn("Configuration is invalid")

		updateFailedCondition(&status.Conditions, platformApi.ConfigurationValidCondition, "Configuration is invalid", err, checksum, revision)

		return true, operator.Reconcile("Condition Changed")
	}

	status.Conditions.UpdateWithHashAndRevision(platformApi.ConfigurationValidCondition, true, "Configuration is valid", "Configuration is valid", checksum, revision)

	return true, operator.Reconcile("Condition Changed")
}

// waitForRetry tells if the condition failed for the same checksum and revision within the retryInterval
func waitForRetry(conditions sharedApi.ConditionList, condition sharedApi.ConditionType, checksum string, revision *int64) bool {
	c, ok := conditions.Get(condition)

	return ok && !c.IsTrue() && c.Hash == checksum && ptr.Equal(c.Revision, revision) && time.Since(c.LastUpdateTime.Time) < retryInterval
}

// updateFailedCondition sets the condition to false with the error as the message, and starts the next retryInterval
func updateFailedCondition(conditions *sharedApi.ConditionList, condition sharedApi.ConditionType, reason string, err error, checksum string, revision *int64) {
	message := err.Error()

	// The order of the schema validation errors is random, keep the message if only the order differs
	if c, ok := conditions.Get(condition); ok && equalLines(c.Message, message) {
		message = c.Message
	}

	if !conditions.UpdateWithHashAndRevision(condition, false, reason, message, checksum, revision) {
		conditions.Touch(condition)
	}
}

// equalLines checks if both messages have the same lines, in any order
func equalLines(a, b string) bool {
	al, bl := goStrings.Split(a, "\n"), goStrings.Split(b, "\n")

	slices.Sort(al)
	slices.Sort(bl)

	return slices.Equal(al, bl)
}

// releaseLabels are the labels of the release of the service
func releaseLabels(status *platformApi.ArangoPlatformServiceStatus) map[string]string {
	return labels.GetLabels(status.Deployment.GetName(), status.Chart.GetName(), labels.WithManagedBy(utilConstants.HelmManagedByServices))
}

// HandleRelease installs and upgrades the release, and reflects the outcome in the Installed condition. A failed
// install or upgrade is repeated once retryInterval passed, or if the service, the chart or the values changed. A failed
// install is uninstalled and a failed upgrade is rolled back, so they do not leave a part of their resources. The atomic
// option of Helm is not used for this, as it also waits for the resources to become ready. A release of the name which
// is managed by the platform is taken over as it is.
func (h *handler) HandleRelease(ctx context.Context, item operation.Item, extension *platformApi.ArangoPlatformService, status *platformApi.ArangoPlatformServiceStatus, depl *api.ArangoDeployment, chart *platformApi.ArangoPlatformChart) (bool, error) {
	values, err := requestedValues(extension, status, depl)
	if err != nil {
		return false, err
	}

	expectedChecksum := util.SHA256FromStringArray(status.ChartInfo.Checksum, values.SHA256())
	revision := operator.NewObjectRevision(extension).Revision()

	if waitForRetry(status.Conditions, platformApi.InstalledCondition, expectedChecksum, revision) {
		return false, operator.Stop("Release is not installed")
	}

	release, err := h.helm.Status(ctx, extension.Name, helm.WithoutResources)
	if err != nil {
		return false, err
	}

	if release == nil {
		// Install
		logger.WrapObj(item).Info("Install Helm Release")
		release, err = h.helm.Install(ctx, helm.Chart(status.ChartInfo.Definition), helm.Values(values), func(in *action.Install) {
			in.ReleaseName = extension.GetName()
			in.Namespace = extension.GetNamespace()

			in.Labels = releaseLabels(status)
		}, withInstallActionOverrides(extension.Spec.Install))
		if err != nil {
			h.eventRecorder.Warning(extension, "Release Install Failed", "Release Install failed: %s", err.Error())
			logger.WrapObj(item).Err(err).Warn("Release Install failed")

			status.Release, status.Values = h.cleanupInstall(ctx, item, extension), values

			updateFailedCondition(&status.Conditions, platformApi.InstalledCondition, "Release install failed", err, expectedChecksum, revision)

			return true, operator.Reconcile("Release Install Failed")
		}

		status.Release, status.Values = extractReleaseStatus(release, expectedChecksum), values

		h.eventRecorder.Normal(extension, "Release Installed", "Release installed with version %d on chart %s (%s)", status.Release.Version, status.ChartInfo.Details.Name, status.ChartInfo.Details.Version)

		return true, operator.Reconcile("Release Installed")
	} else if !labels.IsPlatformManaged(release) {
		return false, operator.Stop("Release already installed")
	}

	// Recover from a release left in a pending state by an interrupted install/upgrade/rollback
	// (e.g. an operator restart mid-operation). Helm refuses any further operation on it
	// ("another operation (install/upgrade/rollback) is in progress") until the pending state is
	// cleared, so the reconcile would otherwise retry the upgrade forever.
	switch release.Info.Status {
	case helmRelease.StatusPendingInstall, helmRelease.StatusUninstalling, helmRelease.StatusUninstalled:
		// The initial install never completed and has no previous revision to roll back to - remove it
		// so it can be re-installed on the next reconcile. The same applies to an uninstall which did not complete, e.g.
		// the one of a failed install: Helm refuses to upgrade such a release.
		logger.WrapObj(item).Warn("Release stuck in %s, uninstalling to recover", release.Info.Status)
		if _, err := h.helm.Uninstall(ctx, extension.GetName(), func(in *action.Uninstall) {
			in.IgnoreNotFound = true
		}); err != nil {
			h.eventRecorder.Warning(extension, "Release Recovery Failed", "Failed to recover release stuck in %s: %s", release.Info.Status, err.Error())
			return false, err
		}

		h.eventRecorder.Normal(extension, "Release Recovered", "Uninstalled release stuck in %s", release.Info.Status)
		return true, operator.Reconcile("Recovered pending release")
	case helmRelease.StatusPendingUpgrade, helmRelease.StatusPendingRollback:
		// Roll back to the last deployed revision to clear the pending state; the next reconcile will
		// re-run the upgrade if it is still needed.
		logger.WrapObj(item).Warn("Release stuck in %s, rolling back to recover", release.Info.Status)

		// Without the version, Helm rolls back to the revision before the pending one. This is the failed upgrade if its
		// rollback was interrupted.
		deployed, err := h.helm.Deployed(ctx, extension.GetName())
		if err != nil {
			h.eventRecorder.Warning(extension, "Release Recovery Failed", "Failed to recover release stuck in %s: %s", release.Info.Status, err.Error())
			return false, err
		}

		if err := h.helm.Rollback(ctx, extension.GetName(), func(in *action.Rollback) {
			if deployed != nil {
				in.Version = deployed.Version
			}
			in.Timeout = extension.Spec.Upgrade.GetTimeout()
			in.MaxHistory = extension.Spec.Upgrade.GetMaxHistory()
		}); err != nil {
			h.eventRecorder.Warning(extension, "Release Recovery Failed", "Failed to recover release stuck in %s: %s", release.Info.Status, err.Error())
			return false, err
		}

		h.eventRecorder.Normal(extension, "Release Recovered", "Rolled back release stuck in %s", release.Info.Status)
		return true, operator.Reconcile("Recovered pending release")
	}

	if status.Release == nil {
		// A release which is managed by the platform is taken over as it is
		logger.WrapObj(item).Info("Fetch Helm Release Info")

		status.Release = extractReleaseStatus(release, expectedChecksum)

		return true, operator.Reconcile("Release Fetched")
	}

	if status.Release.Version != release.Version {
		logger.WrapObj(item).Info("Fetch Helm Release Info")

		// Keep the hash of the configuration which was applied the last time: a new version of the release does not
		// mean that the current one is applied, as Helm creates a version also when it rolls a failed upgrade back.
		status.Release = extractReleaseStatus(release, status.Release.Hash)

		return true, operator.Reconcile("Release Fetched")
	}

	if status.Release.Hash != expectedChecksum {
		// We need to run an upgrade
		return h.upgradeRelease(ctx, item, extension, status, release, values, expectedChecksum, revision)
	}

	if s := extractReleaseStatus(release, expectedChecksum); !s.Compare(status.Release) || !status.Values.Equals(values) {
		logger.WrapObj(item).Info("Release Update")
		status.Release, status.Values = s, values
		return true, operator.Reconcile("Release Updated")
	}

	switch status.Release.Info.Status {
	case helmRelease.StatusDeployed:
		if status.Conditions.UpdateWithHashAndRevision(platformApi.InstalledCondition, true, "Release is installed", "Release is installed", expectedChecksum, revision) {
			return true, operator.Reconcile("Condition Changed")
		}

		return false, nil

	case helmRelease.StatusUnknown:
		return false, operator.Stop("Invalid release status: %s", status.Release.Info.Status)

	default:
		// Try to upgrade
		return h.upgradeRelease(ctx, item, extension, status, release, values, expectedChecksum, revision)
	}
}

// upgradeRelease upgrades the release to the requested chart and values. A failed upgrade is rolled back, and repeated
// once retryInterval passed.
func (h *handler) upgradeRelease(ctx context.Context, item operation.Item, extension *platformApi.ArangoPlatformService, status *platformApi.ArangoPlatformServiceStatus, release *helm.Release, values sharedApi.Any, checksum string, revision *int64) (bool, error) {
	logger.WrapObj(item).Info("Upgrade Helm Release")

	upgrade, err := h.helm.Upgrade(ctx, extension.GetName(), helm.Chart(status.ChartInfo.Definition), helm.Values(values), func(in *action.Upgrade) {
		in.Namespace = extension.GetNamespace()

		in.Labels = releaseLabels(status)
	}, withUpgradeActionOverrides(extension.Spec.Upgrade))
	if err != nil {
		h.eventRecorder.Warning(extension, "Release Upgrade Failed", "Release upgrade failed: %s", err.Error())
		logger.WrapObj(item).Err(err).Warn("Release upgrade failed")

		h.rollbackUpgrade(ctx, item, extension, release)

		// The release has the chart and the values of another revision now, or the ones of a failed one. The hash is
		// removed, so the upgrade is repeated also if the status said that the requested ones were applied already, as
		// the status of an older operator does, or the one of a release which was taken over.
		if status.Release != nil {
			status.Release.Hash = ""
		}

		updateFailedCondition(&status.Conditions, platformApi.InstalledCondition, "Release upgrade failed", err, checksum, revision)

		return true, operator.Reconcile("Release Upgrade Failed")
	}

	status.Release, status.Values = extractReleaseStatus(upgrade.After, checksum), values

	h.eventRecorder.Normal(extension, "Release Upgraded", "Release upgraded with version %d on chart %s (%s)", status.Release.Version, status.ChartInfo.Details.Name, status.ChartInfo.Details.Version)

	return true, operator.Reconcile("Release Upgraded")
}

// cleanupInstall uninstalls the release a failed install left. It returns the release if it is still there, so it stays in
// the status of the service. A release which is not failed was installed by someone else at the same time, and is left in
// place.
func (h *handler) cleanupInstall(ctx context.Context, item operation.Item, extension *platformApi.ArangoPlatformService) *platformApi.ArangoPlatformServiceStatusRelease {
	release, err := h.helm.Status(ctx, extension.GetName(), helm.WithoutResources)
	if err != nil {
		h.eventRecorder.Warning(extension, "Release Cleanup Failed", "Cleanup of the failed install failed: %s", err.Error())
		logger.WrapObj(item).Err(err).Warn("Cleanup of the failed install failed")
		return nil
	}

	if release == nil || release.Info.Status != helmRelease.StatusFailed || !labels.IsPlatformManaged(release) {
		return nil
	}

	if _, err := h.helm.Uninstall(ctx, extension.GetName(), func(in *action.Uninstall) {
		in.IgnoreNotFound = true
		// The next install must not find the resources which are still being removed
		in.Wait = true
		in.Timeout = extension.Spec.Install.GetTimeout()
	}); err != nil {
		h.eventRecorder.Warning(extension, "Release Cleanup Failed", "Cleanup of the failed install failed: %s", err.Error())
		logger.WrapObj(item).Err(err).Warn("Cleanup of the failed install failed")
		return extractReleaseStatus(release, "")
	}

	return nil
}

// rollbackUpgrade rolls a failed upgrade back to the last deployed revision of the release. This is not always the one
// before the upgrade, as an earlier failed upgrade may not have been rolled back. It is not rolled back if there is no
// deployed revision, or if the upgrade failed before it changed the release.
func (h *handler) rollbackUpgrade(ctx context.Context, item operation.Item, extension *platformApi.ArangoPlatformService, before *helm.Release) {
	release, err := h.helm.Status(ctx, extension.GetName(), helm.WithoutResources)
	if err == nil {
		if release == nil || release.Version == before.Version || release.Info.Status != helmRelease.StatusFailed {
			return
		}

		var deployed *helm.Release

		deployed, err = h.helm.Deployed(ctx, extension.GetName())
		if err == nil {
			if deployed == nil {
				return
			}

			err = h.helm.Rollback(ctx, extension.GetName(), func(in *action.Rollback) {
				in.Version = deployed.Version
				in.Timeout = extension.Spec.Upgrade.GetTimeout()
				in.MaxHistory = extension.Spec.Upgrade.GetMaxHistory()
			})
		}
	}

	if err != nil {
		h.eventRecorder.Warning(extension, "Release Rollback Failed", "Rollback of the failed upgrade failed: %s", err.Error())
		logger.WrapObj(item).Err(err).Warn("Rollback of the failed upgrade failed")
	}
}

func extractReleaseStatus(in *helm.Release, hash string) *platformApi.ArangoPlatformServiceStatusRelease {
	if in == nil {
		return nil
	}

	return &platformApi.ArangoPlatformServiceStatusRelease{
		Name:    in.Name,
		Version: in.Version,

		Hash: hash,

		Info: extractReleaseStatusInfo(in.Info),
	}
}

func extractReleaseStatusInfo(in helm.ReleaseInfo) platformApi.ArangoPlatformServiceStatusReleaseInfo {
	var i platformApi.ArangoPlatformServiceStatusReleaseInfo
	if !in.FirstDeployed.IsZero() {
		i.FirstDeployed = util.NewType(meta.NewTime(in.FirstDeployed))
	}
	if !in.LastDeployed.IsZero() {
		i.LastDeployed = util.NewType(meta.NewTime(in.LastDeployed))
	}
	i.Status = in.Status
	i.Description = in.Description
	return i
}

func (h *handler) CanBeHandled(item operation.Item) bool {
	return item.Group == Group() &&
		utilConstants.Version(Version()).IsCompatible(utilConstants.Version(item.Version)) &&
		item.Kind == Kind()
}
