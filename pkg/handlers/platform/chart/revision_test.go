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

package chart

import (
	"testing"

	"github.com/stretchr/testify/require"

	platformApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1"
	"github.com/arangodb/kube-arangodb/pkg/operatorV2/operation"
	"github.com/arangodb/kube-arangodb/pkg/util/tests"
	"github.com/arangodb/kube-arangodb/pkg/util/tests/suite"
)

func Test_ChartReconcile_Revision(t *testing.T) {
	handler := newFakeHandler()

	extension := tests.NewMetaObject[*platformApi.ArangoPlatformChart](t, tests.FakeNamespace, "example")

	refresh := tests.CreateObjects(t, handler.kubeClient, handler.client, &extension)

	// The fake client does not change the generation, so each step sets it like the API server does
	reconcile := func(t *testing.T, generation int64, definition []byte, ready bool) {
		tests.Apply(t, extension, func(t *testing.T, obj *platformApi.ArangoPlatformChart) {
			obj.Generation = generation
			obj.Spec.Definition = definition
		})
		tests.UpdateObjects(t, handler.kubeClient, handler.client, &extension)

		require.NoError(t, tests.Handle(handler, tests.NewItem(t, operation.Update, extension)))

		refresh(t)

		c, ok := extension.Status.Conditions.Get(platformApi.ReadyCondition)
		require.True(t, ok)
		require.Equal(t, ready, c.IsTrue())
		require.NotNil(t, c.Revision)
		require.EqualValues(t, generation, *c.Revision)
	}

	t.Run("Created", func(t *testing.T) {
		reconcile(t, 1, suite.GetChart(t, "example", "1.0.0"), true)
	})

	t.Run("Changed", func(t *testing.T) {
		reconcile(t, 2, suite.GetChart(t, "example", "1.0.1"), true)
	})

	t.Run("Changed without an effect on the status", func(t *testing.T) {
		reconcile(t, 3, suite.GetChart(t, "example", "1.0.1"), true)
	})

	t.Run("Invalid", func(t *testing.T) {
		reconcile(t, 4, []byte("1234"), false)
	})
}
