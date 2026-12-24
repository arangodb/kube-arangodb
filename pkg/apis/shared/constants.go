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

package shared

const (
	// Arango constants
	ArangoPort           = 8529
	ArangoSyncMasterPort = 8629
	ArangoSyncWorkerPort = 8729
	ArangoExporterPort   = 9101

	ArangoExporterStatusEndpoint        = "/_api/version"
	ArangoExporterClusterHealthEndpoint = "/_admin/cluster/health"
	ArangoExporterInternalEndpoint      = "/_admin/metrics"
	ArangoExporterInternalEndpointV2    = "/_admin/metrics/v2"
	ArangoExporterUsageEndpoint         = "/_admin/usage-metrics"
	ArangoExporterDefaultEndpoint       = "/metrics"

	ArangoSyncStatusEndpoint = "/_api/version"

	// K8s constants
	ClusterIPNone       = "None"
	TopologyKeyHostname = "kubernetes.io/hostname"

	NodeArchAffinityLabel     = "kubernetes.io/arch"
	NodeArchAffinityLabelBeta = "beta.kubernetes.io/arch"

	// Pod constants
	ServerContainerName                  = "server"
	ExporterContainerName                = "exporter"
	IntegrationContainerName             = "integration"
	MetaKeysVolumeName                   = "meta-encryption"
	MetaKeysVolumeMountDir               = "/secrets/meta-encryption"
	InternalSidecarContainerPortGRPCName = "isidecar-grpc"
	InternalSidecarContainerPortGRPC     = 8109
	InternalSidecarContainerPortHTTPName = "isidecar-http"
	InternalSidecarContainerPortHTTP     = 8108
	// InternalSidecarContainerPortHTTPExternal is the sidecar's external HTTP endpoint. It carries the
	// same gateway mux as the internal HTTP port but is bound to a routable address (and served over TLS
	// on a secure deployment), so the platform gateway can reach the management API cross-Pod. The
	// internal HTTP port stays loopback-only for in-Pod consumers (e.g. arangod --server.external-rbac-service).
	InternalSidecarContainerPortHTTPExternalName = "isidecar-httpx"
	InternalSidecarContainerPortHTTPExternal     = 8106
	InternalSidecarContainerPortHealthName       = "isidecar-health"
	InternalSidecarContainerPortHealth           = 8107
	OperatorContainerName                        = "operator"
	ArangodVolumeName                            = "arangod-data"
	TlsKeyfileVolumeName                         = "tls-keyfile"
	ClientAuthCAVolumeName                       = "client-auth-ca"
	ClusterJWTSecretVolumeName                   = "cluster-jwt"
	MasterJWTSecretVolumeName                    = "master-jwt"
	LifecycleVolumeName                          = "lifecycle"
	FoxxAppEphemeralVolumeName                   = "ephemeral-apps"
	TMPEphemeralVolumeName                       = "ephemeral-tmp"
	ArangoDTimezoneVolumeName                    = "arangod-timezone"
	RocksdbEncryptionVolumeName                  = "rocksdb-encryption"
	ExporterJWTVolumeName                        = "exporter-jwt"
	ArangodVolumeMountDir                        = "/data"
	RocksDBEncryptionVolumeMountDir              = "/secrets/rocksdb/encryption"
	TLSKeyfileVolumeMountDir                     = "/secrets/tls"
	TLSSNIKeyfileVolumeMountDir                  = "/secrets/sni"
	ClientAuthCAVolumeMountDir                   = "/secrets/client-auth/ca"
	ClusterJWTSecretVolumeMountDir               = "/secrets/cluster/jwt"
	ExporterJWTVolumeMountDir                    = "/secrets/exporter/jwt"
	MasterJWTSecretVolumeMountDir                = "/secrets/master/jwt"

	// Security constants
	DefaultRunAsUser  = 1000
	DefaultRunAsGroup = 2000
	DefaultFSGroup    = 3000

	ServerPortName   = "server"
	ExporterPortName = "exporter"
)
