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

package resources

import (
	"net/url"
	"path/filepath"
	"strconv"
	goStrings "strings"

	core "k8s.io/api/core/v1"

	pbImplStorageV2 "github.com/arangodb/kube-arangodb/integrations/storage/v2"
	platformApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1beta1"
	"github.com/arangodb/kube-arangodb/pkg/util/aws"
	azureHelper "github.com/arangodb/kube-arangodb/pkg/util/azure"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil"
	inspectorInterface "github.com/arangodb/kube-arangodb/pkg/util/k8sutil/inspector"
)

// storageS3EnvAuth reports whether the S3 backend of storage opts into AWS SDK default-chain credential
// resolution. The opt-in is a data key (SecretCredentialsS3EnvAuth / "AWS_ENV_AUTH") with a truthy value
// inside the referenced S3 credentials Secret, so it needs no ArangoPlatformStorage API field. A missing
// backend, missing Secret reference, uncached Secret, or absent/non-truthy key all mean static-key auth.
func storageS3EnvAuth(cachedStatus inspectorInterface.Inspector, storage *platformApi.ArangoPlatformStorage) bool {
	if storage == nil {
		return false
	}

	s3 := storage.Spec.GetBackend().GetS3()
	if s3 == nil {
		return false
	}

	secretObj := s3.GetCredentialsSecret()
	if secretObj.IsEmpty() {
		return false
	}

	secret, ok := cachedStatus.Secret().V1().GetSimple(secretObj.GetName())
	if !ok {
		return false
	}

	return storageS3EnvAuthEnabled(secret)
}

// storageS3EnvAuthEnabled reports whether secret carries a truthy SecretCredentialsS3EnvAuth
// ("AWS_ENV_AUTH") data entry. A nil Secret, an absent key, or a value that does not parse as a true
// boolean all yield false (static-key auth).
func storageS3EnvAuthEnabled(secret *core.Secret) bool {
	if secret == nil {
		return false
	}

	raw, ok := secret.Data[utilConstants.SecretCredentialsS3EnvAuth]
	if !ok {
		return false
	}

	enabled, err := strconv.ParseBool(goStrings.TrimSpace(string(raw)))
	if err != nil {
		return false
	}

	return enabled
}

const (
	internalSidecarStorageCredentialsMount = "sidecar-storage-credentials"
	internalSidecarStorageCAMount          = "sidecar-storage-ca"

	internalSidecarStorageCredentialsPath = "/secrets/storage/credentials"
	internalSidecarStorageCAPath          = "/secrets/storage/ca"
)

func internalSidecarStorageV2Args(storage *platformApi.ArangoPlatformStorage, envAuth bool) k8sutil.OptionPairs {
	options := k8sutil.CreateOptionPairs(16)

	if s3 := storage.Spec.GetBackend().GetS3(); s3 != nil {
		endpointURL, _ := url.Parse(s3.GetEndpoint())
		disableSSL := endpointURL != nil && endpointURL.Scheme == "http"

		options.Add("--storage.v2.type", string(pbImplStorageV2.ConfigurationTypeS3))
		options.Add("--storage.v2.s3.endpoint", s3.GetEndpoint())
		options.Add("--storage.v2.s3.allow-insecure", strconv.FormatBool(s3.GetAllowInsecure()))
		options.Add("--storage.v2.s3.disable-ssl", strconv.FormatBool(disableSSL))
		options.Add("--storage.v2.s3.region", s3.GetRegion())
		options.Add("--storage.v2.s3.bucket.name", s3.GetBucketName())
		options.Add("--storage.v2.s3.bucket.prefix", s3.GetBucketPrefix())
		if envAuth {
			// Resolve credentials via the AWS SDK default chain (Pod Identity / IRSA / env / instance role);
			// the credentials secret (which carries only the AWS_ENV_AUTH marker) is not mounted.
			options.Add("--storage.v2.s3.provider.type", string(aws.ProviderTypeDefault))
		} else {
			options.Add("--storage.v2.s3.provider.type", string(aws.ProviderTypeFile))
			options.Add("--storage.v2.s3.provider.file.access-key", filepath.Join(internalSidecarStorageCredentialsPath, utilConstants.SecretCredentialsAccessKey))
			options.Add("--storage.v2.s3.provider.file.secret-key", filepath.Join(internalSidecarStorageCredentialsPath, utilConstants.SecretCredentialsSecretKey))
		}

		if !s3.GetCASecret().IsEmpty() {
			options.Add("--storage.v2.s3.ca", filepath.Join(internalSidecarStorageCAPath, utilConstants.SecretCACertificate))
		}
	} else if gcs := storage.Spec.GetBackend().GetGCS(); gcs != nil {
		options.Add("--storage.v2.type", string(pbImplStorageV2.ConfigurationTypeGCS))
		options.Add("--storage.v2.gcs.project-id", gcs.GetProjectID())
		options.Add("--storage.v2.gcs.bucket.name", gcs.GetBucketName())
		options.Add("--storage.v2.gcs.bucket.prefix", gcs.GetBucketPrefix())
		options.Add("--storage.v2.gcs.provider.sa.file", filepath.Join(internalSidecarStorageCredentialsPath, utilConstants.SecretCredentialsServiceAccount))
	} else if abs := storage.Spec.GetBackend().GetAzureBlobStorage(); abs != nil {
		options.Add("--storage.v2.type", string(pbImplStorageV2.ConfigurationTypeAzure))
		options.Add("--storage.v2.azure-blob-storage.client.tenant-id", abs.GetTenantID())
		options.Add("--storage.v2.azure-blob-storage.account-name", abs.GetAccountName())
		options.Add("--storage.v2.azure-blob-storage.endpoint", abs.GetEndpoint())
		options.Add("--storage.v2.azure-blob-storage.bucket.name", abs.GetBucketName())
		options.Add("--storage.v2.azure-blob-storage.bucket.prefix", abs.GetBucketPrefix())
		// The credentials Secret is mounted at internalSidecarStorageCredentialsPath (see the volume
		// builder below). The spec guarantees exactly one of the two credential sources.
		clientIDFile := filepath.Join(internalSidecarStorageCredentialsPath, utilConstants.SecretCredentialsAzureBlobStorageClientID)
		if abs.ClientCertificateSecret != nil {
			// Client-certificate auth from a native kubernetes.io/tls Secret (tls.crt/tls.key) plus clientId.
			options.Add("--storage.v2.azure-blob-storage.client.type", string(azureHelper.ProviderTypeCertificate))
			options.Add("--storage.v2.azure-blob-storage.client.certificate.client-id-file", clientIDFile)
			options.Add("--storage.v2.azure-blob-storage.client.certificate.certificate-file", filepath.Join(internalSidecarStorageCredentialsPath, core.TLSCertKey))
			options.Add("--storage.v2.azure-blob-storage.client.certificate.key-file", filepath.Join(internalSidecarStorageCredentialsPath, core.TLSPrivateKeyKey))
		} else {
			// Service-principal (client secret) auth.
			options.Add("--storage.v2.azure-blob-storage.client.type", string(azureHelper.ProviderTypeSecret))
			options.Add("--storage.v2.azure-blob-storage.client.secret.client-id-file", clientIDFile)
			options.Add("--storage.v2.azure-blob-storage.client.secret.client-secret-file", filepath.Join(internalSidecarStorageCredentialsPath, utilConstants.SecretCredentialsAzureBlobStorageClientSecret))
		}
	}

	return options
}

func internalSidecarStorageV2Volumes(storage *platformApi.ArangoPlatformStorage, envAuth bool) ([]core.Volume, []core.VolumeMount) {
	var volumes []core.Volume
	var volumeMounts []core.VolumeMount

	if s3 := storage.Spec.GetBackend().GetS3(); s3 != nil {
		if !envAuth {
			secretObj := s3.GetCredentialsSecret()
			volumes = append(volumes, k8sutil.CreateVolumeWithSecret(internalSidecarStorageCredentialsMount, secretObj.GetName()))
			volumeMounts = append(volumeMounts, core.VolumeMount{
				Name:      internalSidecarStorageCredentialsMount,
				MountPath: internalSidecarStorageCredentialsPath,
			})
		}

		if caSecret := s3.GetCASecret(); !caSecret.IsEmpty() {
			volumes = append(volumes, k8sutil.CreateVolumeWithSecret(internalSidecarStorageCAMount, caSecret.GetName()))
			volumeMounts = append(volumeMounts, core.VolumeMount{
				Name:      internalSidecarStorageCAMount,
				MountPath: internalSidecarStorageCAPath,
			})
		}
	} else if gcs := storage.Spec.GetBackend().GetGCS(); gcs != nil {
		secretObj := gcs.GetCredentialsSecret()
		volumes = append(volumes, k8sutil.CreateVolumeWithSecret(internalSidecarStorageCredentialsMount, secretObj.GetName()))
		volumeMounts = append(volumeMounts, core.VolumeMount{
			Name:      internalSidecarStorageCredentialsMount,
			MountPath: internalSidecarStorageCredentialsPath,
		})
	} else if abs := storage.Spec.GetBackend().GetAzureBlobStorage(); abs != nil {
		secretObj := abs.GetCredentialsSecret()
		if abs.ClientCertificateSecret != nil {
			secretObj = abs.GetClientCertificateSecret()
		}
		volumes = append(volumes, k8sutil.CreateVolumeWithSecret(internalSidecarStorageCredentialsMount, secretObj.GetName()))
		volumeMounts = append(volumeMounts, core.VolumeMount{
			Name:      internalSidecarStorageCredentialsMount,
			MountPath: internalSidecarStorageCredentialsPath,
		})
	}

	return volumes, volumeMounts
}
