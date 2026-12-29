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

package kubernetes

import (
	core "k8s.io/api/core/v1"

	"github.com/arangodb/kube-arangodb/pkg/debug_package/cli"
	"github.com/arangodb/kube-arangodb/pkg/util"
)

func kubernetesCoreSecretModHideSensitiveData(in *core.Secret) *core.Secret {
	if cli.GetInput().HideSensitiveData {
		for k := range in.Data {
			in.Data[k] = []byte(util.SHA256(in.Data[k]))
		}
		for k := range in.StringData {
			in.StringData[k] = util.SHA256FromString(in.StringData[k])
		}
		// kubectl apply keeps the whole object, data included, in this annotation
		if v, ok := in.Annotations[core.LastAppliedConfigAnnotation]; ok {
			in.Annotations[core.LastAppliedConfigAnnotation] = util.SHA256FromString(v)
		}
	}
	return in
}
