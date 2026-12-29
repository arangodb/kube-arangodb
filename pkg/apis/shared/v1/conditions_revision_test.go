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

package v1

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/arangodb/kube-arangodb/pkg/util"
)

func Test_ConditionList_Revision(t *testing.T) {
	const condition ConditionType = "test"

	newList := func(t *testing.T) ConditionList {
		var l ConditionList
		require.True(t, l.UpdateWithHashAndRevision(condition, true, "reason", "message", "hash", util.NewType[int64](1)))
		return l
	}

	get := func(t *testing.T, l ConditionList) Condition {
		require.Len(t, l, 1)
		c, ok := l.Get(condition)
		require.True(t, ok)
		return c
	}

	t.Run("Set on create", func(t *testing.T) {
		c := get(t, newList(t))
		require.True(t, c.IsTrue())
		require.Equal(t, "hash", c.Hash)
		require.EqualValues(t, util.NewType[int64](1), c.Revision)
	})

	t.Run("Same value is not a change", func(t *testing.T) {
		l := newList(t)
		require.False(t, l.UpdateWithHashAndRevision(condition, true, "reason", "message", "hash", util.NewType[int64](1)))
	})

	t.Run("New revision is a change", func(t *testing.T) {
		l := newList(t)
		require.True(t, l.UpdateWithHashAndRevision(condition, true, "reason", "message", "hash", util.NewType[int64](2)))

		c := get(t, l)
		require.Equal(t, "hash", c.Hash)
		require.EqualValues(t, util.NewType[int64](2), c.Revision)
	})

	t.Run("UpdateWithRevision clears the hash", func(t *testing.T) {
		l := newList(t)
		require.True(t, l.UpdateWithRevision(condition, true, "reason", "message", util.NewType[int64](1)))
		require.False(t, l.UpdateWithRevision(condition, true, "reason", "message", util.NewType[int64](1)))

		c := get(t, l)
		require.Empty(t, c.Hash)
		require.EqualValues(t, util.NewType[int64](1), c.Revision)
	})

	t.Run("UpdateWithHash clears the revision", func(t *testing.T) {
		l := newList(t)
		require.True(t, l.UpdateWithHash(condition, true, "reason", "message", "hash"))
		require.False(t, l.UpdateWithHash(condition, true, "reason", "message", "hash"))

		c := get(t, l)
		require.Equal(t, "hash", c.Hash)
		require.Nil(t, c.Revision)
	})

	t.Run("Update clears the hash and the revision", func(t *testing.T) {
		l := newList(t)
		require.True(t, l.Update(condition, true, "reason", "message"))
		require.False(t, l.Update(condition, true, "reason", "message"))

		c := get(t, l)
		require.Empty(t, c.Hash)
		require.Nil(t, c.Revision)
	})

	t.Run("Equal compares the revision", func(t *testing.T) {
		a, b := newList(t), newList(t)
		require.True(t, a.Equal(b))
		require.True(t, get(t, a).Equal(get(t, b)))

		require.True(t, b.UpdateWithHashAndRevision(condition, true, "reason", "message", "hash", util.NewType[int64](2)))
		require.False(t, get(t, a).Equal(get(t, b)))
	})
}
