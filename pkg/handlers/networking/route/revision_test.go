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

package route

import (
	"testing"

	"github.com/stretchr/testify/require"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	networkingApi "github.com/arangodb/kube-arangodb/pkg/apis/networking/v1"
	sharedApi "github.com/arangodb/kube-arangodb/pkg/apis/shared/v1"
	"github.com/arangodb/kube-arangodb/pkg/operatorV2/operation"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/tests"
)

func Test_Handler_Revision(t *testing.T) {
	handler := newFakeHandler()

	extension := tests.NewMetaObject[*networkingApi.ArangoRoute](t, tests.FakeNamespace, "test",
		func(t *testing.T, obj *networkingApi.ArangoRoute) {
			obj.Spec.Deployment = util.NewType("deployment")
			obj.Spec.Destination = &networkingApi.ArangoRouteSpecDestination{
				Redirect: &networkingApi.ArangoRouteSpecDestinationRedirect{},
			}
		})
	deployment := tests.NewMetaObject[*api.ArangoDeployment](t, tests.FakeNamespace, "deployment")

	refresh := tests.CreateObjects(t, handler.kubeClient, handler.client, &deployment, &extension)

	// The fake client does not change the generation, so each step sets it like the API server does
	for generation, path := range []string{"/ui/", "/_api/version"} {
		generation := int64(generation + 1)

		t.Run(path, func(t *testing.T) {
			tests.Apply(t, extension, func(t *testing.T, obj *networkingApi.ArangoRoute) {
				obj.Generation = generation
				obj.Spec.Destination.Path = util.NewType(path)
			})
			tests.UpdateObjects(t, handler.kubeClient, handler.client, &extension)

			require.NoError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)))

			refresh(t)

			for _, condition := range []sharedApi.ConditionType{networkingApi.ReadyCondition, networkingApi.DestinationValidCondition} {
				c, ok := extension.Status.Conditions.Get(condition)
				require.True(t, ok)
				require.True(t, c.IsTrue())
				require.NotNil(t, c.Revision)
				require.EqualValues(t, generation, *c.Revision)
			}

			// The hash of the destination is kept
			c, ok := extension.Status.Conditions.Get(networkingApi.DestinationValidCondition)
			require.True(t, ok)
			require.NotEmpty(t, c.Hash)
			require.Equal(t, extension.Status.Target.Hash(), c.Hash)
		})
	}
}
