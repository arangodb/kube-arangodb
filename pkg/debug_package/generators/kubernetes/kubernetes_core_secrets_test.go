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

package kubernetes

import (
	"context"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/arangodb/kube-arangodb/pkg/debug_package/cli"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/kclient"
)

func Test_SecretList_HidesSensitiveData(t *testing.T) {
	cmd := &cobra.Command{}
	cli.Register(cmd)

	ctx := context.Background()
	client := kclient.NewFakeClient()
	ns := "test"

	_, err := client.Kubernetes().CoreV1().Secrets(ns).Create(ctx, &core.Secret{
		ObjectMeta: meta.ObjectMeta{
			Name:      "s1",
			Namespace: ns,
			Annotations: map[string]string{
				core.LastAppliedConfigAnnotation: `{"data":{"token":"c2VjcmV0"}}`,
				"other":                          "visible",
			},
		},
		Data:       map[string][]byte{"token": []byte("secret")},
		StringData: map[string]string{"password": "plain"},
	}, meta.CreateOptions{})
	require.NoError(t, err)

	items, err := kubernetesCoreSecretList(ctx, client, ns)
	require.NoError(t, err)
	require.Len(t, items, 1)

	s := items[0]
	require.Equal(t, util.SHA256([]byte("secret")), string(s.Data["token"]))
	require.Equal(t, util.SHA256FromString("plain"), s.StringData["password"])
	require.Equal(t, util.SHA256FromString(`{"data":{"token":"c2VjcmV0"}}`), s.Annotations[core.LastAppliedConfigAnnotation])
	require.Equal(t, "visible", s.Annotations["other"])
}
