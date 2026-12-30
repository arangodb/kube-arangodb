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

package leader

import (
	"context"
	"fmt"
	goStrings "strings"
	"sync"
	"testing"
	"time"

	"github.com/dchest/uniuri"
	"github.com/stretchr/testify/require"

	adbDriverV2 "github.com/arangodb/go-driver/v2/arangodb"

	metaCache "github.com/arangodb/kube-arangodb/integrations/meta/v1/cache"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/arangod/db"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	"github.com/arangodb/kube-arangodb/pkg/util/tests"
)

// collectionInstance is the instance of the election which runs in the background with the collection of ArangoDB
type collectionInstance struct {
	lock sync.Mutex

	changes []change

	cancel context.CancelFunc
	done   chan struct{}
}

func (c *collectionInstance) reported() []change {
	c.lock.Lock()
	defer c.lock.Unlock()

	return append([]change{}, c.changes...)
}

func (c *collectionInstance) stop() {
	c.cancel()

	<-c.done
}

func runCollectionInstance(t *testing.T, collection cache.Object[adbDriverV2.Collection], id string, ttl time.Duration) *collectionInstance {
	// Each instance has its own cache, as each process has
	var c collectionInstance

	e := newElection(cache.NewRemoteCacheWithTTL[*metaCache.Object](collection, 0), Configuration{ID: id, Key: testKey, TTL: ttl})
	e.hook = func(n change) {
		c.lock.Lock()
		defer c.lock.Unlock()

		c.changes = append(c.changes, n)
	}

	ctx, cancel := context.WithCancel(t.Context())

	c.cancel = cancel
	c.done = make(chan struct{})

	go func() {
		defer close(c.done)

		e.Run(ctx)
	}()

	t.Cleanup(c.stop)

	return &c
}

// Test_Election_Collection checks the election with the collection of ArangoDB, where the lock of the leader which is
// gone is removed by the TTL index.
func Test_Election_Collection(t *testing.T) {
	collection := db.NewClient(cache.NewObject(tests.TestArangoDBConfig(t).ClientCache())).
		CreateDatabase(fmt.Sprintf("db-%s", goStrings.ToLower(uniuri.NewLen(6))), &adbDriverV2.CreateDatabaseOptions{}).
		CreateCollection("_meta_store", db.StaticProps(adbDriverV2.CreateCollectionPropertiesV2{
			IsSystem: util.NewType(true),
		})).
		WithTTLIndex("system_meta_store_object_ttl", 0, "ttl").
		Get()

	const ttl = 3 * time.Second

	a := runCollectionInstance(t, collection, "a", ttl)

	require.Eventually(t, func() bool {
		return len(a.reported()) == 1
	}, 30*time.Second, 50*time.Millisecond)

	require.Equal(t, []change{{Type: changeAcquired, Leader: "a"}}, a.reported())

	b := runCollectionInstance(t, collection, "b", ttl)
	c := runCollectionInstance(t, collection, "c", ttl)

	for _, i := range []*collectionInstance{b, c} {
		require.Eventually(t, func() bool {
			return len(i.reported()) == 1
		}, 30*time.Second, 50*time.Millisecond)

		require.Equal(t, []change{{Type: changeChanged, Leader: "a"}}, i.reported())
	}

	// The lock is renewed by the leader, so nothing changes for the time of a few TTLs
	time.Sleep(3 * ttl)

	require.Len(t, a.reported(), 1)
	require.Len(t, b.reported(), 1)
	require.Len(t, c.reported(), 1)

	// The leader is gone. Its lock is removed by the TTL index, which is done in the background of ArangoDB (every 30
	// seconds by default), and one of the other instances is the leader then.
	a.stop()

	require.Equal(t, changeDropped, a.reported()[1].Type)

	var leader, follower *collectionInstance

	require.Eventually(t, func() bool {
		for _, i := range []*collectionInstance{b, c} {
			if changes := i.reported(); len(changes) > 1 && changes[len(changes)-1].Type == changeAcquired {
				leader = i
				return true
			}
		}

		return false
	}, 2*time.Minute, 100*time.Millisecond)

	id := "b"
	follower = c

	if leader == c {
		id = "c"
		follower = b
	}

	require.Equal(t, change{Type: changeAcquired, Leader: id, Previous: "a"}, leader.reported()[1])

	require.Eventually(t, func() bool {
		return len(follower.reported()) > 1
	}, 30*time.Second, 50*time.Millisecond)

	// The other instance can see that the lock is gone before it is acquired
	changes := follower.reported()
	require.Equal(t, changeChanged, changes[len(changes)-1].Type)
	require.Equal(t, id, changes[len(changes)-1].Leader)

	time.Sleep(2 * ttl)

	require.Len(t, leader.reported(), 2)
	require.Len(t, follower.reported(), len(changes))
}
