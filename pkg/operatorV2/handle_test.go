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

package operator

import (
	"testing"

	"github.com/stretchr/testify/require"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	"github.com/arangodb/kube-arangodb/pkg/util"
)

const testCondition api.ConditionType = "test"

func requireTestCondition(t *testing.T, conditions api.ConditionList, status bool, hash string, revision *int64) {
	require.Len(t, conditions, 1)
	c, ok := conditions.Get(testCondition)
	require.True(t, ok)
	require.Equal(t, status, c.IsTrue())
	require.Equal(t, hash, c.Hash)
	require.EqualValues(t, revision, c.Revision)
}

func Test_Hash(t *testing.T) {
	require.Empty(t, NewDefaultHash().Checksum())
	require.Equal(t, "hash", NewHash("hash").Checksum())
	require.Equal(t, "function", NewHashFunction(func() string { return "function" }).Checksum())
}

func Test_Revision(t *testing.T) {
	require.Nil(t, NewDefaultRevision().Revision())
	require.EqualValues(t, util.NewType[int64](1), NewRevision(1).Revision())
	require.EqualValues(t, util.NewType[int64](2), NewRevisionFunction(func() *int64 { return util.NewType[int64](2) }).Revision())
	require.EqualValues(t, util.NewType[int64](3), NewObjectRevision(&meta.ObjectMeta{Generation: 3}).Revision())
}

func Test_WithCondition(t *testing.T) {
	var conditions api.ConditionList

	t.Run("Created", func(t *testing.T) {
		changed, err := WithCondition(&conditions, testCondition, NewHash("hash"), NewRevision(1), false, nil)
		require.True(t, changed)
		require.True(t, IsReconcile(err))
		requireTestCondition(t, conditions, true, "hash", util.NewType[int64](1))
	})

	t.Run("Not changed", func(t *testing.T) {
		changed, err := WithCondition(&conditions, testCondition, NewHash("hash"), NewRevision(1), false, nil)
		require.False(t, changed)
		require.NoError(t, err)
	})

	t.Run("New revision", func(t *testing.T) {
		changed, err := WithCondition(&conditions, testCondition, NewHash("hash"), NewRevision(2), false, nil)
		require.True(t, changed)
		require.True(t, IsReconcile(err))
		requireTestCondition(t, conditions, true, "hash", util.NewType[int64](2))
	})

	t.Run("Not ready", func(t *testing.T) {
		changed, err := WithCondition(&conditions, testCondition, NewHash("hash"), NewRevision(3), false, Stop("stop"))
		require.True(t, changed)
		require.True(t, IsReconcile(err))
		requireTestCondition(t, conditions, false, "hash", util.NewType[int64](3))

		changed, err = WithCondition(&conditions, testCondition, NewHash("hash"), NewRevision(3), false, Stop("stop"))
		require.False(t, changed)
		require.True(t, IsStop(err))
	})

	t.Run("Defaults", func(t *testing.T) {
		changed, _ := WithCondition(&conditions, testCondition, NewDefaultHash(), NewDefaultRevision(), false, nil)
		require.True(t, changed)
		requireTestCondition(t, conditions, true, "", nil)

		changed, err := WithCondition(&conditions, testCondition, NewDefaultHash(), NewDefaultRevision(), false, nil)
		require.False(t, changed)
		require.NoError(t, err)
	})
}

func Test_WithConditionChange(t *testing.T) {
	var conditions api.ConditionList

	t.Run("Hash of the condition is used if the hash is empty", func(t *testing.T) {
		changed, err := WithConditionChange(&conditions, testCondition, &Condition{Status: true, Hash: "condition"}, NewDefaultHash(), NewRevision(1), false, nil)
		require.True(t, changed)
		require.True(t, IsReconcile(err))
		requireTestCondition(t, conditions, true, "condition", util.NewType[int64](1))
	})

	t.Run("Not changed", func(t *testing.T) {
		changed, err := WithConditionChange(&conditions, testCondition, &Condition{Status: true, Hash: "condition"}, NewDefaultHash(), NewRevision(1), false, nil)
		require.False(t, changed)
		require.NoError(t, err)
	})

	t.Run("Hash is preferred over the hash of the condition", func(t *testing.T) {
		changed, _ := WithConditionChange(&conditions, testCondition, &Condition{Status: true, Hash: "condition"}, NewHash("hash"), NewRevision(2), false, nil)
		require.True(t, changed)
		requireTestCondition(t, conditions, true, "hash", util.NewType[int64](2))
	})

	t.Run("Removed", func(t *testing.T) {
		changed, _ := WithConditionChange(&conditions, testCondition, nil, NewHash("hash"), NewRevision(2), false, nil)
		require.True(t, changed)
		require.Empty(t, conditions)
	})
}
