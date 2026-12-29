//
// DISCLAIMER
//
// Copyright 2016-2026 ArangoDB GmbH, Cologne, Germany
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
	"context"
	"time"

	core "k8s.io/api/core/v1"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	platformApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1"
	"github.com/arangodb/kube-arangodb/pkg/deployment/actions"
	sharedReconcile "github.com/arangodb/kube-arangodb/pkg/deployment/reconcile/shared"
	"github.com/arangodb/kube-arangodb/pkg/deployment/rotation"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/compare"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil"
)

// createHighPlan considers the given specification & status and creates a plan to get the status in line with the specification.
// If a plan already exists, the given plan is returned with false.
// Otherwise, the new plan is returned with a boolean true.
func (r *Reconciler) createHighPlan(ctx context.Context, apiObject k8sutil.APIObject,
	currentPlan api.Plan, spec api.DeploymentSpec,
	status api.DeploymentStatus,
	builderCtx PlanBuilderContext) (api.Plan, api.BackOff, bool) {
	if !currentPlan.IsEmpty() {
		// Plan already exists, complete that first
		return currentPlan, nil, false
	}

	q := recoverPlanAppender(r.log, newPlanAppender(NewWithPlanBuilder(ctx, apiObject, spec, status, builderCtx), status.BackOff, currentPlan).
		ApplyIfEmpty(r.deploymentStartupInit).
		ApplyIfEmpty(r.deploymentUpdate).
		ApplyIfEmpty(r.updateMemberPodTemplateSpec).
		ApplyIfEmpty(r.updateMemberPhasePlan).
		ApplyIfEmpty(r.createCleanOutPlan).
		ApplyIfEmpty(r.syncMemberStatus).
		ApplyIfEmpty(r.createSyncPlan).
		ApplyIfEmpty(r.updateMemberUpdateConditionsPlan).
		ApplyIfEmpty(r.updateMemberRotationConditionsPlan).
		ApplyIfEmpty(r.createMemberAllowUpgradeConditionPlan).
		ApplyIfEmpty(r.createMemberGatewayConfigConditionPlan).
		ApplyIfEmpty(r.createGatewaySidecarEnablementPlan).
		ApplyIfEmpty(r.createGatewayConfigConditionPlan).
		ApplyIfEmpty(r.createMemberRecreationConditionsPlan).
		ApplyIfEmpty(r.createMemberPodSchedulingFailurePlan).
		ApplyIfEmpty(r.createRotateServerStoragePVCPendingResizeConditionPlan).
		ApplyIfEmpty(r.createChangeMemberArchPlan).
		ApplyIfEmpty(r.createRotateServerStorageResizePlanRuntime).
		ApplyIfEmpty(r.createTopologyMemberUpdatePlan).
		ApplyWithBackOff(LicenseCheck, 30*time.Second, r.updateClusterLicense).
		ApplyIfEmpty(r.createTopologyMemberConditionPlan).
		ApplyIfEmpty(r.updateMemberConditionTypeMemberVolumeUnschedulableCondition).
		ApplyIfEmpty(r.createRebalancerCheckPlanCore).
		ApplyIfEmpty(r.createMemberFailedRestoreHighPlan).
		ApplyIfEmpty(r.volumeMemberReplacement).
		ApplyWithBackOff(BackOffCheck, time.Minute, r.emptyPlanBuilder)).
		ApplyIfEmptyWithBackOff(TimezoneCheck, time.Minute, r.createTimezoneUpdatePlan).
		ApplyIfEmptyWithBackOff(SyncRBACPermissionsCheck, 30*time.Second, r.createSyncRBACPermissionsPlan).
		ApplyIfEmptyWithBackOff(SyncRBACPermissionsResyncCheck, time.Hour, r.createSyncRBACPermissionsResyncPlan).
		ApplyIfEmptyWithBackOff(GatewayConfigPushCheck, 30*time.Second, r.createGatewayConfigPushPlan).
		Apply(r.createBackupInProgressConditionPlan).
		Apply(r.createMaintenanceConditionPlan).
		Apply(r.cleanupConditions).
		Apply(r.createHighMemberMaintenanceDisablePlan)

	return q.Plan(), q.BackOff(), true
}

// deploymentUpdate creates plan to update deployment condition
func (r *Reconciler) deploymentUpdate(ctx context.Context, apiObject k8sutil.APIObject,
	spec api.DeploymentSpec, status api.DeploymentStatus,
	context PlanBuilderContext) api.Plan {
	var plan api.Plan

	isStorageReady := func() *bool {
		if v, err := context.ACS().CurrentClusterCache().ArangoPlatformStorage().V1(); err == nil {
			if p, ok := v.GetSimple(context.GetAPIObject().GetName()); ok {
				return util.NewType(p.Status.Conditions.IsTrue(platformApi.ReadyCondition))
			}
		}

		return nil
	}

	if v := isStorageReady(); v != nil {
		if *v != status.Conditions.IsTrue(api.ConditionTypeStorageReady) {
			if *v {
				plan = append(plan, sharedReconcile.UpdateConditionActionV2("Storage Ready", api.ConditionTypeStorageReady, true, "Storage Ready", "Storage Ready", ""))
			} else {
				plan = append(plan, sharedReconcile.UpdateConditionActionV2("Storage Not Ready", api.ConditionTypeStorageReady, false, "Storage Not Ready", "Storage Not Ready", ""))
			}
		}
	} else {
		if _, ok := status.Conditions.Get(api.ConditionTypeStorageReady); ok {
			plan = append(plan, sharedReconcile.RemoveConditionActionV2("Storage Condition Removed", api.ConditionTypeStorageReady))
		}
	}

	return plan
}

// updateMemberPodTemplateSpec creates plan to update member Spec
func (r *Reconciler) deploymentStartupInit(ctx context.Context, apiObject k8sutil.APIObject,
	spec api.DeploymentSpec, status api.DeploymentStatus,
	context PlanBuilderContext) api.Plan {
	var plan api.Plan

	if status.CurrentImage == nil {
		plan = plan.Before(actions.NewClusterAction(api.ActionTypeSetCurrentImage, "Init the image section").SetImage(spec.GetImage()))
	}

	return plan
}

// updateMemberPodTemplateSpec creates plan to update member Spec
func (r *Reconciler) updateMemberPodTemplateSpec(ctx context.Context, apiObject k8sutil.APIObject,
	spec api.DeploymentSpec, status api.DeploymentStatus,
	context PlanBuilderContext) api.Plan {
	var plan api.Plan

	// Update member specs
	for _, e := range status.Members.AsList() {
		if e.Member.Phase != api.MemberPhaseNone {
			if reason, changed := r.arangoMemberPodTemplateNeedsUpdate(ctx, apiObject, spec, e.Group, status, e.Member, context); changed {
				plan = append(plan, actions.NewAction(api.ActionTypeArangoMemberUpdatePodSpec, e.Group, e.Member, reason))
			}
		}
	}

	return plan
}

// syncMemberStatus creates plan to sync member status
func (r *Reconciler) syncMemberStatus(ctx context.Context, apiObject k8sutil.APIObject,
	spec api.DeploymentSpec, status api.DeploymentStatus,
	context PlanBuilderContext) api.Plan {
	var plan api.Plan

	for _, e := range status.Members.AsList() {
		cache, ok := context.ACS().ClusterCache(e.Member.ClusterID)
		if !ok {
			r.log.Error("Unable to get cache")
			continue
		}

		name := e.Member.ArangoMemberName(context.GetName(), e.Group)

		amember, ok := cache.ArangoMember().V1().GetSimple(name)
		if !ok {
			r.log.Error("Unable to get member")
			continue
		}

		if !amember.Status.InSync(e.Member) {
			plan = append(plan, actions.NewAction(api.ActionTypeMemberStatusSync, e.Group, e.Member, "Sync Status of ArangoMember"))
		}
	}

	return plan
}

// updateMemberPhasePlan creates plan to update member phase
func (r *Reconciler) updateMemberPhasePlan(ctx context.Context, apiObject k8sutil.APIObject,
	spec api.DeploymentSpec, status api.DeploymentStatus,
	context PlanBuilderContext) api.Plan {
	var plan api.Plan

	for _, e := range status.Members.AsList() {
		if e.Member.Phase == api.MemberPhaseNone {
			var p api.Plan
			p = append(p,
				actions.NewAction(api.ActionTypeArangoMemberUpdatePodSpec, e.Group, e.Member, "Propagating spec of pod"),
				actions.NewAction(api.ActionTypeArangoMemberUpdatePodStatus, e.Group, e.Member, "Propagating status of pod"),
				actions.NewAction(api.ActionTypeMemberPhaseUpdate, e.Group, e.Member,
					"Move to Pending phase").AddParam(actionTypeMemberPhaseUpdatePhaseKey, api.MemberPhasePending.String()),
			)
			plan = append(plan, p...)
		}

		if e.Member.Phase == api.MemberPhaseCreationFailed {
			var p api.Plan
			p = append(p,
				actions.NewAction(api.ActionTypeMemberPhaseUpdate, e.Group, e.Member,
					"Move to None phase due to Creation Error").AddParam(actionTypeMemberPhaseUpdatePhaseKey, api.MemberPhaseNone.String()),
			)
			plan = append(plan, p...)
		}
	}

	return plan
}

func pendingRestartMemberConditionAction(group api.ServerGroup, memberID string, reason string) api.Action {
	return sharedReconcile.UpdateMemberConditionActionV2(reason, api.ConditionTypePendingRestart, group, memberID, true, reason, "", "")
}

func restartMemberConditionAction(group api.ServerGroup, memberID string, reason string) api.Plan {
	return api.Plan{
		pendingRestartMemberConditionAction(group, memberID, reason),
		sharedReconcile.UpdateMemberConditionActionV2(reason, api.ConditionTypeRestart, group, memberID, true, reason, "", ""),
	}
}

func tlsRotateConditionAction(group api.ServerGroup, memberID string, reason string) api.Action {
	return sharedReconcile.UpdateMemberConditionActionV2(reason, api.ConditionTypePendingTLSRotation, group, memberID, true, reason, "", "")
}

func (r *Reconciler) updateMemberUpdateConditionsPlan(ctx context.Context, apiObject k8sutil.APIObject,
	spec api.DeploymentSpec, status api.DeploymentStatus,
	context PlanBuilderContext) api.Plan {
	var plan api.Plan

	for _, e := range status.Members.AsList() {
		if e.Member.Conditions.IsTrue(api.ConditionTypeUpdating) {
			// We are in updating phase
			if status.Plan.IsEmpty() {
				// If plan is empty then something went wrong
				plan = append(plan, sharedReconcile.RemoveMemberConditionActionV2("Clean update actions after failure", api.ConditionTypePendingUpdate, e.Group, e.Member.ID),
					sharedReconcile.RemoveMemberConditionActionV2("Clean update actions after failure", api.ConditionTypeUpdating, e.Group, e.Member.ID),
					sharedReconcile.UpdateMemberConditionActionV2("Clean update actions after failure", api.ConditionTypeUpdateFailed, e.Group, e.Member.ID, true, "Clean update actions after failure", "", ""),
					sharedReconcile.UpdateMemberConditionActionV2("Clean update actions after failure", api.ConditionTypePendingRestart, e.Group, e.Member.ID, true, "Clean update actions after failure", "", ""))

			}
		}
	}

	return plan
}

func (r *Reconciler) updateMemberRotationConditionsPlan(ctx context.Context, apiObject k8sutil.APIObject,
	spec api.DeploymentSpec, status api.DeploymentStatus,
	context PlanBuilderContext) api.Plan {
	var plan api.Plan

	for _, e := range status.Members.AsList() {
		cache, ok := context.ACS().ClusterCache(e.Member.ClusterID)
		if !ok {
			continue
		}

		p, ok := cache.Pod().V1().GetSimple(e.Member.Pod.GetName())
		if !ok {
			p = nil
		}

		if p, err := r.updateMemberRotationConditions(apiObject, spec, e.Member, e.Group, p, context); err != nil {
			r.log.Err(err).Error("Error while generating rotation plan")
			return nil
		} else if len(p) > 0 {
			plan = append(plan, p...)
		}
	}

	return plan
}

func (r *Reconciler) updateMemberRotationConditions(apiObject k8sutil.APIObject, spec api.DeploymentSpec, member api.MemberStatus, group api.ServerGroup, p *core.Pod, context PlanBuilderContext) (api.Plan, error) {
	if member.Conditions.IsTrue(api.ConditionTypeRestart) {
		return nil, nil
	}

	arangoMember, ok := context.ACS().CurrentClusterCache().ArangoMember().V1().GetSimple(member.ArangoMemberName(apiObject.GetName(), group))
	if !ok {
		return nil, nil
	}

	if m, plan, checksum, reason, err := rotation.IsRotationRequired(context.ACS(), spec, member, group, p, arangoMember.Spec.Template, arangoMember.Status.Template); err != nil {
		r.log.Err(err).Error("Error while getting rotation details")
		return nil, err
	} else {
		switch m {
		case compare.EnforcedRotation:
			if reason != "" {
				r.log.Bool("enforced", true).Info("%s", reason)
			} else {
				r.log.Bool("enforced", true).Info("Unknown reason")
			}
			// We need to do enforced rotation
			return restartMemberConditionAction(group, member.ID, reason), nil
		case compare.InPlaceRotation:
			if member.Conditions.IsTrue(api.ConditionTypeUpdateFailed) {
				if !(member.Conditions.IsTrue(api.ConditionTypePendingRestart) || member.Conditions.IsTrue(api.ConditionTypeRestart)) {
					return api.Plan{pendingRestartMemberConditionAction(group, member.ID, reason)}, nil
				}
				return nil, nil
			} else if member.Conditions.IsTrue(api.ConditionTypeUpdating) || member.Conditions.IsTrue(api.ConditionTypePendingUpdate) {
				return nil, nil
			}
			return api.Plan{sharedReconcile.UpdateMemberConditionActionV2(reason, api.ConditionTypePendingUpdate, group, member.ID, true, reason, "", "")}, nil
		case compare.SilentRotation:
			// Propagate changes without restart, but apply plan if required
			plan = append(plan, actions.NewAction(api.ActionTypeArangoMemberUpdatePodStatus, group, member, "Propagating status of pod").AddParam(ActionTypeArangoMemberUpdatePodStatusChecksum, checksum))
			return plan, nil
		case compare.GracefulRotation:
			if reason != "" {
				r.log.Bool("enforced", false).Info("%s", reason)
			} else {
				r.log.Bool("enforced", false).Info("Unknown reason")
			}
			// We need to do graceful rotation
			if member.Conditions.IsTrue(api.ConditionTypePendingRestart) {
				return restartMemberConditionAction(group, member.ID, reason), nil
			}

			switch a := spec.MemberPropagationMode.Get(); a {
			case api.DeploymentMemberPropagationModeOnRestart:
				return api.Plan{pendingRestartMemberConditionAction(group, member.ID, reason)}, nil
			case api.DeploymentMemberPropagationModeAlways:
				return restartMemberConditionAction(group, member.ID, reason), nil
			default:
				r.log.Str("mode", a.String()).Warn("Unknown DeploymentMemberPropagationMode, fallback to Default")
				return restartMemberConditionAction(group, member.ID, reason), nil
			}
		default:
			return nil, nil
		}
	}
}

// createSyncRBACPermissionsPlan proposes the SyncRBACPermissions action once the deployment
// bootstrap has completed (the root user has been created) and the authorization sidecar is
// enabled. The action ensures the operator-managed root RBAC objects (Allow-all policy, role
// and root user binding) exist in the sidecar so the root user retains full access. It is
// planned only while the desired objects differ from the last synced checksum.
func (r *Reconciler) createSyncRBACPermissionsPlan(ctx context.Context, apiObject k8sutil.APIObject,
	spec api.DeploymentSpec, status api.DeploymentStatus,
	context PlanBuilderContext) api.Plan {
	if !syncRBACPermissionsEnabled(spec, status) {
		return nil
	}

	if c, ok := status.Conditions.Get(api.ConditionTypeRBACBootstrapped); ok && c.IsTrue() && c.Hash != "" {
		arango := context.ACS().CurrentClusterCache().Client().Arango()

		checksum, err := rbacPermissionsChecksum(func(roleName string) ([]string, error) {
			return collectBoundPolicies(ctx, arango, apiObject.GetNamespace(), roleName)
		})
		if err != nil {
			r.log.Err(err).Debug("Unable to calculate the RBAC permissions checksum")
		} else if checksum == c.Hash {
			return nil
		}
	}

	return syncRBACPermissionsPlan()
}

// createSyncRBACPermissionsResyncPlan rarely re-runs the sync to repair managed RBAC objects deleted or changed in the sidecar
func (r *Reconciler) createSyncRBACPermissionsResyncPlan(ctx context.Context, apiObject k8sutil.APIObject,
	spec api.DeploymentSpec, status api.DeploymentStatus,
	context PlanBuilderContext) api.Plan {
	if !syncRBACPermissionsEnabled(spec, status) {
		return nil
	}

	return syncRBACPermissionsPlan()
}

func syncRBACPermissionsEnabled(spec api.DeploymentSpec, status api.DeploymentStatus) bool {
	// RBAC does not apply to an unauthenticated deployment (no identity, no JWT secret to reach the sidecar).
	if !spec.Authentication.IsAuthenticated() {
		return false
	}

	return status.Conditions.IsTrue(api.ConditionTypeBootstrapCompleted) && status.Conditions.IsTrue(api.ConditionTypeGatewaySidecarEnabled)
}

func syncRBACPermissionsPlan() api.Plan {
	return api.Plan{
		actions.NewClusterAction(api.ActionTypeSyncRBACPermissions, "Sync operator managed root RBAC objects"),
	}
}
