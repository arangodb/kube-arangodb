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
	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	"github.com/arangodb/kube-arangodb/pkg/logging"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

// actionSecurityEvents returns the loggers of the security event categories the action belongs to. Actions which only
// wait or keep the status of the operator return none, known is false if the action is not assigned.
func actionSecurityEvents(action api.ActionType) (loggers []logging.Logger, known bool) {
	switch action {
	case api.ActionTypeAddMember,
		api.ActionTypeCleanMemberService,
		api.ActionTypeCleanOutMember,
		api.ActionTypeClusterMemberCleanup,
		api.ActionTypeDehibernateMember,
		api.ActionTypeDisableClusterScaling,
		api.ActionTypeDisableMaintenance,
		api.ActionTypeDisableMemberMaintenance,
		api.ActionTypeEnableClusterScaling,
		api.ActionTypeEnableMaintenance,
		api.ActionTypeEnableMemberMaintenance,
		api.ActionTypeEnforceResignLeadership,
		api.ActionTypeHibernateMember,
		api.ActionTypeKillMemberPod,
		api.ActionTypeMarkToRemoveMember,
		api.ActionTypeMigrateMember,
		api.ActionTypePVCResize,
		api.ActionTypeRebalancerGenerateV2,
		api.ActionTypeRebuildOutSyncedShards,
		api.ActionTypeRecreateMember,
		api.ActionTypeRemoveMember,
		api.ActionTypeRemoveMemberPVC,
		api.ActionTypeResignLeadership,
		api.ActionTypeRotateMember,
		api.ActionTypeRotateStartMember,
		api.ActionTypeRotateStopMember,
		api.ActionTypeShutdownMember,
		api.ActionTypeUpgradeMember:
		return []logging.Logger{fipsLogger.PrivilegedOperations()}, true

	case api.ActionTypeBackupRestore,
		api.ActionTypeCompactMember:
		return []logging.Logger{fipsLogger.PrivilegedOperations(), fipsLogger.DataAccess()}, true

	case api.ActionTypeEncryptionKeyAdd,
		api.ActionTypeEncryptionKeyRefresh,
		api.ActionTypeEncryptionKeyRemove,
		api.ActionTypeJWTAdd,
		api.ActionTypeJWTClean,
		api.ActionTypeJWTRefresh,
		api.ActionTypeJWTSetActive:
		return []logging.Logger{fipsLogger.PrivilegedOperations(), fipsLogger.AccountManagement()}, true

	case api.ActionTypeAppendTLSCACertificate,
		api.ActionTypeBootstrapSetPassword,
		api.ActionTypeCleanTLSCACertificate,
		api.ActionTypeCleanTLSKeyfileCertificate,
		api.ActionTypeRefreshTLSCA,
		api.ActionTypeRefreshTLSKeyfileCertificate,
		api.ActionTypeRenewTLSCACertificate,
		api.ActionTypeRenewTLSCertificate:
		return []logging.Logger{fipsLogger.AccountManagement()}, true

	case api.ActionTypeSyncRBACPermissions:
		return []logging.Logger{fipsLogger.AccessControl()}, true

	case api.ActionTypeArangoMemberUpdatePodSpec,
		api.ActionTypeGatewayConfigPush,
		api.ActionTypeLicenseClean,
		api.ActionTypeLicenseGenerate,
		api.ActionTypeLicenseSet,
		api.ActionTypeResourceSync,
		api.ActionTypeRuntimeContainerArgsLogLevelUpdate,
		api.ActionTypeRuntimeContainerImageUpdate,
		api.ActionTypeRuntimeContainerSyncTolerations,
		api.ActionTypeSetAnnotation,
		api.ActionTypeTimezoneSecretSet,
		api.ActionTypeTopologyDisable,
		api.ActionTypeTopologyEnable,
		api.ActionTypeTopologyMemberAssignment,
		api.ActionTypeTopologyZonesUpdate,
		api.ActionTypeUpdateTLSSNI:
		return []logging.Logger{fipsLogger.ConfigurationChanges()}, true

	case api.ActionTypeArangoMemberUpdatePodStatus,
		api.ActionTypeBackupRestoreClean,
		api.ActionTypeBootstrapUpdate,
		api.ActionTypeDelay,
		api.ActionTypeEncryptionKeyPropagated,
		api.ActionTypeEncryptionKeyStatusUpdate,
		api.ActionTypeIdle,
		api.ActionTypeJWTPropagated,
		api.ActionTypeJWTStatusUpdate,
		api.ActionTypeMemberPhaseUpdate,
		api.ActionTypeMemberRIDUpdate,
		api.ActionTypeMemberStatusSync,
		api.ActionTypePVCResized,
		api.ActionTypePlaceHolder,
		api.ActionTypeRebalancerCheckV2,
		api.ActionTypeRebalancerCleanV2,
		api.ActionTypeSetCondition,
		api.ActionTypeSetConditionV2,
		api.ActionTypeSetCurrentImage,
		api.ActionTypeSetCurrentMemberArch,
		api.ActionTypeSetMaintenanceCondition,
		api.ActionTypeSetMemberCondition,
		api.ActionTypeSetMemberConditionV2,
		api.ActionTypeSetMemberCurrentImage,
		api.ActionTypeTLSKeyStatusUpdate,
		api.ActionTypeTLSPropagated,
		api.ActionTypeUpToDateUpdate,
		api.ActionTypeWaitForMemberInSync,
		api.ActionTypeWaitForMemberReady,
		api.ActionTypeWaitForMemberUp:
		return nil, true

	default:
		return nil, false
	}
}

func withAction(l logging.Logger, deployment string, action api.Action) logging.Logger {
	return l.
		Str("deployment", deployment).
		Str("action", action.Type.String()).
		Str("action-id", action.ID).
		Str("group", action.Group.AsRole()).
		Str("member", action.MemberID).
		Str("reason", action.Reason)
}

// logActionResult logs the start and the result of an action. Nothing is logged while the action is in progress.
func logActionResult(log logging.Logger, deployment string, action api.Action, done, abort bool, err error) {
	loggers, _ := actionSecurityEvents(action.Type)

	switch {
	case err != nil:
		withAction(fipsLogger.SystemErrors(), deployment, action).Err(err).Error("Action failed")
		for _, l := range loggers {
			withAction(l, deployment, action).Err(err).Error("Operation failed")
		}
	case abort:
		withAction(fipsLogger.SystemErrors(), deployment, action).Error("Action aborted")
		for _, l := range loggers {
			withAction(l, deployment, action).Error("Operation aborted")
		}
	case done:
		for _, l := range loggers {
			withAction(l, deployment, action).Info("Operation completed")
		}
		if len(loggers) > 0 {
			withAction(log, deployment, action).Info("Action completed")
		}
	case !action.IsStarted():
		for _, l := range loggers {
			withAction(l, deployment, action).Info("Operation started")
		}
		if len(loggers) > 0 {
			withAction(log, deployment, action).Info("Action started")
		}
	}
}
