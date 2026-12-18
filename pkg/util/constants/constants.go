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

package constants

import "github.com/arangodb/kube-arangodb/pkg/util"

const (
	EnvOperatorNodeName       = "MY_NODE_NAME"
	EnvOperatorNodeNameArango = "NODE_NAME"
	EnvOperatorPodName        = "MY_POD_NAME"
	EnvOperatorPodNamespace   = "MY_POD_NAMESPACE"
	EnvOperatorPodUID         = "MY_POD_UID"
	EnvOperatorCoreContainer  = "MY_POD_CORE_CONTAINER"
	EnvOperatorPodIP          = "MY_POD_IP"

	EnvOperatorCPURequests    = "MY_CPU_REQUESTS"    // Container CPU request in millicores (downward API)
	EnvOperatorCPULimits      = "MY_CPU_LIMITS"      // Container CPU limit in millicores (downward API)
	EnvOperatorMemoryRequests = "MY_MEMORY_REQUESTS" // Container memory request in MiB (downward API)
	EnvOperatorMemoryLimits   = "MY_MEMORY_LIMITS"   // Container memory limit in MiB (downward API)

	// EnvArangoDBOverrideMemberID carries the arangod member id (== the cluster server id) into the
	// ArangoDB container so the collector can tag its startup events without a connection.
	EnvArangoDBOverrideMemberID = "ARANGODB_OVERRIDE_MEMBER_ID"

	EnvOperatorNodeNameEnv       util.EnvironmentVariable = EnvOperatorNodeName
	EnvOperatorNodeNameArangoEnv util.EnvironmentVariable = EnvOperatorNodeNameArango
	EnvOperatorPodNameEnv        util.EnvironmentVariable = EnvOperatorPodName
	EnvOperatorPodNamespaceEnv   util.EnvironmentVariable = EnvOperatorPodNamespace
	EnvOperatorCoreContainerEnv  util.EnvironmentVariable = EnvOperatorCoreContainer
	EnvOperatorPodIPEnv          util.EnvironmentVariable = EnvOperatorPodIP

	PathMountServiceAccount          = "/var/run/secrets/kubernetes.io/serviceaccount"
	PathMountServiceAccountNamespace = PathMountServiceAccount + "/namespace"

	// SafeToEvictAnnotation is the cluster-autoscaler convention annotation; a pod carrying it with the
	// value "false" opts out of voluntary eviction.
	SafeToEvictAnnotation      = "cluster-autoscaler.kubernetes.io/safe-to-evict"
	SafeToEvictAnnotationFalse = "false"

	// KarpenterDoNotDisruptAnnotation is Karpenter's current opt-out annotation and
	// KarpenterDoNotEvictAnnotation its deprecated predecessor; a pod carrying either with the value
	// "true" opts out of voluntary disruption/eviction.
	KarpenterDoNotDisruptAnnotation = "karpenter.sh/do-not-disrupt"
	KarpenterDoNotEvictAnnotation   = "karpenter.sh/do-not-evict"
	DoNotEvictAnnotationTrue        = "true"

	EnvArangoLicenseKey          = "ARANGO_LICENSE_KEY"          // Contains the License Key for the Docker Image
	EnvArangoSyncMonitoringToken = "ARANGOSYNC_MONITORING_TOKEN" // Constains monitoring token for ArangoSync servers

	SecretEncryptionKey          = "key"                   // Key in a Secret.Data used to store an 32-byte encryption key
	SecretKeyToken               = "token"                 // Key inside a Secret used to hold a JWT or monitoring token
	SecretKeyV2Token             = "token-v2"              // Key inside a Secret used to hold a License in V2 Format
	SecretKeyV2License           = "license-v2"            // Key inside a Secret used to hold a License in V2 Format
	SecretKeyLicenseClientID     = "license-client-id"     // Key inside a Secret used to hold a License Credentials in API Format
	SecretKeyLicenseClientSecret = "license-client-secret" // Key inside a Secret used to hold a License Credentials in API Format

	SecretCACertificate = "ca.crt" // Key in Secret.data used to store a PEM encoded CA certificate (public key)
	SecretCAKey         = "ca.key" // Key in Secret.data used to store a PEM encoded CA private key

	SecretTLSKeyfile = "tls.keyfile" // Key in Secret.data used to store a PEM encoded TLS certificate in the format used by ArangoDB (`--ssl.keyfile`)

	SecretUsername = "username" // Key in Secret.data used to store a username used for basic authentication
	SecretPassword = "password" // Key in Secret.data used to store a password used for basic authentication

	SecretCredentialsAccessKey = "accessKey" // Key in Secret used to store an S3 API access key
	SecretCredentialsSecretKey = "secretKey" // Key in Secret used to store an S3 API secret key
	// SecretCredentialsS3EnvAuth, when present in the S3 credentials Secret with a truthy value, makes the
	// platform storage S3 backend resolve credentials through the AWS SDK default chain (environment
	// variables, EKS Pod Identity, IRSA web identity, instance role) instead of the accessKey/secretKey
	// pair. It is a Secret-data flag, so enabling it requires no ArangoPlatformStorage API change.
	SecretCredentialsS3EnvAuth = "AWS_ENV_AUTH"

	SecretCredentialsServiceAccount = "serviceAccount" // Key in Secret used to store an GCS ServiceAccount File

	SecretCredentialsAzureBlobStorageClientID     = "clientId"     // Key in Secret used to store an AzureBlobStorage ClientID
	SecretCredentialsAzureBlobStorageClientSecret = "clientSecret" // Key in Secret used to store an AzureBlobStorage ClientSecret

	SecretAccessPackageYaml = "accessPackage.yaml" // Key in Secret.data used to store a YAML encoded access package

	FinalizerDeplRemoveChildFinalizers = "database.arangodb.com/remove-child-finalizers" // Finalizer added to ArangoDeployment, indicating the need to remove finalizers from all children
	FinalizerPodAgencyServing          = "agent.database.arangodb.com/agency-serving"    // Finalizer added to Agents, indicating the need for keeping enough agents alive
	FinalizerPodDrainDBServer          = "dbserver.database.arangodb.com/drain"          // Finalizer added to DBServers, indicating the need for draining that dbserver
	FinalizerPodGracefulShutdown       = "database.arangodb.com/graceful-shutdown"       // Finalizer added to All members, indicating the need for graceful shutdown
	FinalizerPVCMemberExists           = "pvc.database.arangodb.com/member-exists"       // Finalizer added to PVCs, indicating the need to keep is as long as its member exists
	FinalizerDelayPodTermination       = "pod.database.arangodb.com/delay"               // Finalizer added to Pod, delays termination
	FinalizerPodGatewayTLSKeyfile      = "gateway.database.arangodb.com/tls-keyfile"     // Finalizer added to Gateway Pods, ensures the member TLS keyfile secret is removed when the member is removed

	AnnotationShutdownManagedContainer      = "shutdown.arangodb.com/managed"
	AnnotationShutdownContainer             = "container.shutdown.arangodb.com"
	AnnotationShutdownCoreContainer         = "core.shutdown.arangodb.com"
	AnnotationShutdownCoreContainerModeWait = "wait"

	AnnotationEnforceAntiAffinity = "database.arangodb.com/enforce-anti-affinity" // Key of annotation added to PVC. Value is a boolean "true" or "false"

	AnnotationMetricsScrapeLabel = "platform.arangodb.com/scrape"
	AnnotationMetricsScrapePort  = "platform.arangodb.com/port"

	BackupLabelRole      = "backup/role"
	NetworkingLabelRole  = "networking/role"
	PlatformLabelRole    = "platform/role"
	SchedulerLabelRole   = "scheduler/role"
	ClusterSyncLabelRole = "clustersync/role"
	LabelRole            = "role"
	LabelRoleLeader      = "leader"
)

const (
	MyContainerNameEnv util.EnvironmentVariable = "MY_CONTAINER_NAME"
)

func ManagedFinalizers() []string {
	return []string{
		FinalizerDeplRemoveChildFinalizers,
		FinalizerPodAgencyServing,
		FinalizerPodDrainDBServer,
		FinalizerPodGracefulShutdown,
		FinalizerPVCMemberExists,
		FinalizerDelayPodTermination,
		FinalizerPodGatewayTLSKeyfile,
	}
}
