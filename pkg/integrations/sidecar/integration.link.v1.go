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

package sidecar

import (
	core "k8s.io/api/core/v1"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
)

// IntegrationLinkV1 enables the Link V1 integration on the sidecar.
// The connector ID is provided at runtime via env var set by the link chart's ArangoProfile.
// The internal address uses the standard INTEGRATION_SERVICE_ADDRESS.
type IntegrationLinkV1 struct {
	Core *Core

	Spec api.DeploymentSpec
}

func NewIntegrationLinkV1(spec api.DeploymentSpec) IntegrationLinkV1 {
	t := true
	return IntegrationLinkV1{
		Core: &Core{
			Internal: &t,
			External: &t,
		},
		Spec: spec,
	}
}

func (i IntegrationLinkV1) Name() []string {
	return []string{"LINK", "V1"}
}

func (i IntegrationLinkV1) Validate() error {
	return nil
}

func (i IntegrationLinkV1) Envs() ([]core.EnvVar, error) {
	var envs = []core.EnvVar{
		{
			Name:  "INTEGRATION_LINK_V1",
			Value: "true",
		},
		{
			// Enable the external gRPC listener for LinkV1External.
			Name:  "SERVICES_EXTERNAL_ENABLED",
			Value: "true",
		},
		{
			// Enable the external HTTP gateway so the ArangoRoute (HTTP) can reach the link API.
			Name:  "SERVICES_EXTERNAL_GATEWAY_ENABLED",
			Value: "true",
		},
	}

	// Authenticate the external listener with the cluster JWT. The link authorization layer deliberately
	// allows anonymous callers (it defers authentication to the caller-facing boundary), and the external
	// listener binds 0.0.0.0, so without this any in-namespace caller could reach the link API directly,
	// bypassing the gateway. Requiring a cluster JWT rejects unauthenticated direct callers, while the gateway
	// keeps forwarding the caller's token. The secret is mounted by the always-present authentication
	// integration; when the deployment is not authenticated there is no secret (and no identity boundary),
	// so the listener is left open.
	if i.Spec.IsAuthenticated() {
		envs = append(envs,
			core.EnvVar{
				Name:  "SERVICES_EXTERNAL_AUTH_TYPE",
				Value: "jwt",
			},
			core.EnvVar{
				Name:  "SERVICES_EXTERNAL_AUTH_SECRET",
				Value: shared.ClusterJWTSecretVolumeMountDir,
			},
		)
	}

	return i.Core.Envs(i, envs...), nil
}

func (i IntegrationLinkV1) GlobalEnvs() ([]core.EnvVar, error) {
	return nil, nil
}

func (i IntegrationLinkV1) Volumes() ([]core.Volume, []core.VolumeMount, error) {
	return nil, nil, nil
}
