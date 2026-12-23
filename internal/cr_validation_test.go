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

package internal

import (
	"fmt"
	"go/token"
	"os"
	"path"
	"reflect"
	goStrings "strings"
	"testing"

	"github.com/stretchr/testify/require"
	apiextensions "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"sigs.k8s.io/yaml"

	backupv1 "github.com/arangodb/kube-arangodb/pkg/apis/backup/v1"
	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	deploymentv2alpha1 "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v2alpha1"
	networkingApi "github.com/arangodb/kube-arangodb/pkg/apis/networking/v1"
	networkingApiv1alpha1 "github.com/arangodb/kube-arangodb/pkg/apis/networking/v1alpha1"
	networkingApiv1beta1 "github.com/arangodb/kube-arangodb/pkg/apis/networking/v1beta1"
	permissionApi "github.com/arangodb/kube-arangodb/pkg/apis/permission/v1alpha1"
	platformApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1"
	platformApiv1alpha1 "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1alpha1"
	platformApiv1beta1 "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1beta1"
	schedulerApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1"
	schedulerApiv1alpha1 "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1alpha1"
	schedulerApiv1beta1 "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1"
	storagev1alpha "github.com/arangodb/kube-arangodb/pkg/apis/storage/v1alpha"
)

func (def DocDefinition) ApplyToSchema(s *apiextensions.JSONSchemaProps) {
	for _, e := range def.Enum {
		z := goStrings.Split(e, "|")
		s.Enum = append(s.Enum, apiextensions.JSON{
			Raw: []byte("\"" + z[0] + "\""),
		})
	}

	s.Description = goStrings.Join(def.Docs, "\n")
}

// Test_GenerateCRValidationSchemas generates validation schema JSONs for each CRD referenced in `input` (see impl)
func Test_GenerateCRValidationSchemas(t *testing.T) {
	root := os.Getenv("ROOT")
	require.NotEmpty(t, root)

	type genSpec struct {
		objects map[string]interface{}
		shared  []string
	}

	defaultSharedPaths := []string{
		fmt.Sprintf("%s/pkg/apis/shared/v1", root),
	}

	fset := token.NewFileSet()

	// CR file prefix -> packages to parse -> versions -> obj
	input := map[string]map[string]map[string]genSpec{
		"backups-backup": {
			fmt.Sprintf("%s/pkg/apis/backup", root): {
				"v1": {
					objects: map[string]interface{}{
						"spec": backupv1.ArangoBackup{}.Spec,
					},
				},
			},
		},
		"backups-backuppolicy": {
			fmt.Sprintf("%s/pkg/apis/backup", root): {
				"v1": {
					objects: map[string]interface{}{
						"spec": backupv1.ArangoBackupPolicy{}.Spec,
					},
				},
			},
		},
		"database-deployment": {
			fmt.Sprintf("%s/pkg/apis/deployment", root): {
				"v1": {
					objects: map[string]interface{}{
						"spec": api.ArangoDeployment{}.Spec,
					},
				},
				"v2alpha1": {
					objects: map[string]interface{}{
						"spec": deploymentv2alpha1.ArangoDeployment{}.Spec,
					},
				},
			},
		},
		"database-member": {
			fmt.Sprintf("%s/pkg/apis/deployment", root): {
				"v1": {
					objects: map[string]interface{}{
						"spec": api.ArangoMember{}.Spec,
					},
				},
				"v2alpha1": {
					objects: map[string]interface{}{
						"spec": deploymentv2alpha1.ArangoMember{}.Spec,
					},
				},
			},
		},
		"database-clustersynchronization": {
			fmt.Sprintf("%s/pkg/apis/deployment", root): {
				"v1": {
					objects: map[string]interface{}{
						"spec": api.ArangoClusterSynchronization{}.Spec,
					},
				},
				"v2alpha1": {
					objects: map[string]interface{}{
						"spec": deploymentv2alpha1.ArangoClusterSynchronization{}.Spec,
					},
				},
			},
		},
		"database-task": {
			fmt.Sprintf("%s/pkg/apis/deployment", root): {
				"v1": {
					objects: map[string]interface{}{
						"spec": api.ArangoTask{}.Spec,
					},
				},
				"v2alpha1": {
					objects: map[string]interface{}{
						"spec": deploymentv2alpha1.ArangoTask{}.Spec,
					},
				},
			},
		},
		"storage-localstorage": {
			fmt.Sprintf("%s/pkg/apis/storage", root): {
				"v1alpha": {
					objects: map[string]interface{}{
						"spec": storagev1alpha.ArangoLocalStorage{}.Spec,
					},
				},
			},
		},
		"scheduler-profile": {
			fmt.Sprintf("%s/pkg/apis/scheduler", root): {
				"v1alpha1": {
					objects: map[string]interface{}{
						"spec": schedulerApiv1alpha1.ArangoProfile{}.Spec,
					},
					shared: []string{
						fmt.Sprintf("%s/pkg/apis/scheduler/v1alpha1/container", root),
						fmt.Sprintf("%s/pkg/apis/scheduler/v1alpha1/container/resources", root),
						fmt.Sprintf("%s/pkg/apis/scheduler/v1alpha1/pod", root),
						fmt.Sprintf("%s/pkg/apis/scheduler/v1alpha1/pod/resources", root),
					},
				},
				"v1beta1": {
					objects: map[string]interface{}{
						"spec": schedulerApiv1beta1.ArangoProfile{}.Spec,
					},
					shared: []string{
						fmt.Sprintf("%s/pkg/apis/scheduler/v1beta1/container", root),
						fmt.Sprintf("%s/pkg/apis/scheduler/v1beta1/container/resources", root),
						fmt.Sprintf("%s/pkg/apis/scheduler/v1beta1/integration", root),
						fmt.Sprintf("%s/pkg/apis/scheduler/v1beta1/pod", root),
						fmt.Sprintf("%s/pkg/apis/scheduler/v1beta1/pod/resources", root),
						fmt.Sprintf("%s/pkg/apis/scheduler/v1beta1/policy", root),
					},
				},
				"v1": {
					objects: map[string]interface{}{
						"spec": schedulerApi.ArangoProfile{}.Spec,
					},
					shared: []string{
						fmt.Sprintf("%s/pkg/apis/scheduler/v1/container", root),
						fmt.Sprintf("%s/pkg/apis/scheduler/v1/container/resources", root),
						fmt.Sprintf("%s/pkg/apis/scheduler/v1/integration", root),
						fmt.Sprintf("%s/pkg/apis/scheduler/v1/pod", root),
						fmt.Sprintf("%s/pkg/apis/scheduler/v1/pod/resources", root),
						fmt.Sprintf("%s/pkg/apis/scheduler/v1/policy", root),
					},
				},
			},
		},
		"scheduler-pod": {
			fmt.Sprintf("%s/pkg/apis/scheduler", root): {
				"v1beta1": {
					objects: map[string]interface{}{
						"spec": schedulerApiv1beta1.ArangoSchedulerPod{}.Spec,
					},
				},
			},
		},
		"scheduler-deployment": {
			fmt.Sprintf("%s/pkg/apis/scheduler", root): {
				"v1beta1": {
					objects: map[string]interface{}{
						"spec": schedulerApiv1beta1.ArangoSchedulerDeployment{}.Spec,
					},
				},
			},
		},
		"scheduler-batchjob": {
			fmt.Sprintf("%s/pkg/apis/scheduler", root): {
				"v1beta1": {
					objects: map[string]interface{}{
						"spec": schedulerApiv1beta1.ArangoSchedulerBatchJob{}.Spec,
					},
				},
			},
		},
		"scheduler-cronjob": {
			fmt.Sprintf("%s/pkg/apis/scheduler", root): {
				"v1beta1": {
					objects: map[string]interface{}{
						"spec": schedulerApiv1beta1.ArangoSchedulerCronJob{}.Spec,
					},
				},
			},
		},
		"networking-route": {
			fmt.Sprintf("%s/pkg/apis/networking", root): {
				"v1alpha1": {
					objects: map[string]interface{}{
						"spec": networkingApiv1alpha1.ArangoRoute{}.Spec,
					},
				},
				"v1beta1": {
					objects: map[string]interface{}{
						"spec": networkingApiv1beta1.ArangoRoute{}.Spec,
					},
				},
				"v1": {
					objects: map[string]interface{}{
						"spec": networkingApi.ArangoRoute{}.Spec,
					},
				},
			},
		},
		"platform-storage": {
			fmt.Sprintf("%s/pkg/apis/platform", root): {
				"v1alpha1": {
					objects: map[string]interface{}{
						"spec": platformApiv1alpha1.ArangoPlatformStorage{}.Spec,
					},
				},
				"v1beta1": {
					objects: map[string]interface{}{
						"spec": platformApiv1beta1.ArangoPlatformStorage{}.Spec,
					},
				},
				"v1": {
					objects: map[string]interface{}{
						"spec": platformApi.ArangoPlatformStorage{}.Spec,
					},
				},
			},
		},
		"platform-chart": {
			fmt.Sprintf("%s/pkg/apis/platform", root): {
				"v1alpha1": {
					objects: map[string]interface{}{
						"spec": platformApiv1alpha1.ArangoPlatformChart{}.Spec,
					},
				},
				"v1beta1": {
					objects: map[string]interface{}{
						"spec": platformApiv1beta1.ArangoPlatformChart{}.Spec,
					},
				},
				"v1": {
					objects: map[string]interface{}{
						"spec": platformApi.ArangoPlatformChart{}.Spec,
					},
				},
			},
		},
		"platform-service": {
			fmt.Sprintf("%s/pkg/apis/platform", root): {
				"v1alpha1": {
					objects: map[string]interface{}{
						"spec": platformApiv1alpha1.ArangoPlatformService{}.Spec,
					},
				},
				"v1beta1": {
					objects: map[string]interface{}{
						"spec": platformApiv1beta1.ArangoPlatformService{}.Spec,
					},
				},
				"v1": {
					objects: map[string]interface{}{
						"spec": platformApi.ArangoPlatformService{}.Spec,
					},
				},
			},
		},
		"platform-link": {
			fmt.Sprintf("%s/pkg/apis/platform", root): {
				"v1beta1": {
					objects: map[string]interface{}{
						"spec": platformApiv1beta1.ArangoPlatformLink{}.Spec,
					},
				},
				"v1": {
					objects: map[string]interface{}{
						"spec": platformApi.ArangoPlatformLink{}.Spec,
					},
				},
			},
		},
		"platform-workflow": {
			fmt.Sprintf("%s/pkg/apis/platform", root): {
				"v1beta1": {
					objects: map[string]interface{}{
						"spec": platformApiv1beta1.ArangoPlatformWorkflow{}.Spec,
					},
				},
				"v1": {
					objects: map[string]interface{}{
						"spec": platformApi.ArangoPlatformWorkflow{}.Spec,
					},
				},
			},
		},
		"permission-token": {
			fmt.Sprintf("%s/pkg/apis/permission", root): {
				"v1alpha1": {
					objects: map[string]interface{}{
						"spec": permissionApi.ArangoPermissionToken{}.Spec,
					},
					shared: []string{
						fmt.Sprintf("%s/pkg/apis/permission/v1alpha1/policy", root),
					},
				},
			},
		},
		"permission-role": {
			fmt.Sprintf("%s/pkg/apis/permission", root): {
				"v1alpha1": {
					objects: map[string]interface{}{
						"spec": permissionApi.ArangoPermissionRole{}.Spec,
					},
					shared: []string{
						fmt.Sprintf("%s/pkg/apis/permission/v1alpha1/policy", root),
					},
				},
			},
		},
		"permission-policy": {
			fmt.Sprintf("%s/pkg/apis/permission", root): {
				"v1alpha1": {
					objects: map[string]interface{}{
						"spec": permissionApi.ArangoPermissionPolicy{}.Spec,
					},
					shared: []string{
						fmt.Sprintf("%s/pkg/apis/permission/v1alpha1/policy", root),
					},
				},
			},
		},
		"permission-policy-role-binding": {
			fmt.Sprintf("%s/pkg/apis/permission", root): {
				"v1alpha1": {
					objects: map[string]interface{}{
						"spec": permissionApi.ArangoPermissionPolicyRoleBinding{}.Spec,
					},
				},
			},
		},
		"permission-role-user-binding": {
			fmt.Sprintf("%s/pkg/apis/permission", root): {
				"v1alpha1": {
					objects: map[string]interface{}{
						"spec": permissionApi.ArangoPermissionRoleUserBinding{}.Spec,
					},
					shared: []string{
						fmt.Sprintf("%s/pkg/apis/permission/v1alpha1/policy", root),
					},
				},
			},
		},
		"permission-role-group-binding": {
			fmt.Sprintf("%s/pkg/apis/permission", root): {
				"v1alpha1": {
					objects: map[string]interface{}{
						"spec": permissionApi.ArangoPermissionRoleGroupBinding{}.Spec,
					},
					shared: []string{
						fmt.Sprintf("%s/pkg/apis/permission/v1alpha1/policy", root),
					},
				},
			},
		},
	}

	for filePrefix, packagesToVersion := range input {
		t.Run(filePrefix, func(t *testing.T) {
			// Preload Definition
			data, err := os.ReadFile(fmt.Sprintf("%s/pkg/crd/crds/%s.yaml", root, filePrefix))
			require.NoError(t, err)

			var crd apiextensions.CustomResourceDefinition

			require.NoError(t, yaml.Unmarshal(data, &crd))

			validationPerVersion := make(map[string]apiextensions.CustomResourceValidation, len(packagesToVersion))
			for apiDir, versionMap := range packagesToVersion {
				for version, generationSpec := range versionMap {
					fields := parseSourceFiles(t, root, fset, path.Join(apiDir, version))

					for _, p := range defaultSharedPaths {
						sharedFields := parseSourceFiles(t, root, fset, p)

						for n, f := range sharedFields {
							require.NotContains(t, fields, n)
							fields[n] = f
						}
					}

					for _, p := range generationSpec.shared {
						sharedFields := parseSourceFiles(t, root, fset, p)

						for n, f := range sharedFields {
							require.NotContains(t, fields, n)
							fields[n] = f
						}
					}

					crdVersion := findCRDVersion(t, crd, version)

					t.Log(crdVersion.Schema)

					if _, ok := generationSpec.objects["status"]; !ok {
						generationSpec.objects["status"] = allowAnyType{}
					}

					sb := newSchemaBuilder(root, fields, fset)

					objects := map[string]apiextensions.JSONSchemaProps{}

					for k, obj := range generationSpec.objects {
						s := sb.TypeToSchema(t, reflect.TypeOf(obj), nil, fmt.Sprintf(".%s", k))
						require.NotNil(t, s, version)

						objects[k] = *s
					}

					validationPerVersion[version] = apiextensions.CustomResourceValidation{
						OpenAPIV3Schema: &apiextensions.JSONSchemaProps{
							Type:       "object",
							Properties: objects,
						},
					}
				}
			}

			yamlRaw, err := yaml.Marshal(validationPerVersion)
			require.NoError(t, err)

			outPath := path.Join(root, "pkg/crd/crds", fmt.Sprintf("%s.schema.generated.yaml", filePrefix))
			err = os.WriteFile(outPath, yamlRaw, 0644)
			require.NoError(t, err)
		})
	}
}

func findCRDVersion(t *testing.T, crd apiextensions.CustomResourceDefinition, version string) apiextensions.CustomResourceDefinitionVersion {
	for _, v := range crd.Spec.Versions {
		if v.Name == version {
			return v
		}
	}

	require.FailNowf(t, "Unable to find version", "Trying to find %s/%s", crd.GetName(), version)
	return apiextensions.CustomResourceDefinitionVersion{}
}
