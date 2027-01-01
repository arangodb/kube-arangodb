//
// DISCLAIMER
//
// Copyright 2026-2027 ArangoDB GmbH, Cologne, Germany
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
	"fmt"
	goStrings "strings"
	"testing"
	"time"

	"github.com/dchest/uniuri"

	adbDriverV2 "github.com/arangodb/go-driver/v2/arangodb"

	metaCache "github.com/arangodb/kube-arangodb/integrations/meta/v1/cache"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/arangod/db"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	"github.com/arangodb/kube-arangodb/pkg/util/tests"
)

// Test_Election_Collection checks the election with the collection of ArangoDB, where the lock of the leader which is
// gone is removed by the TTL index. It is done in the background of ArangoDB (every 30 seconds by default).
func Test_Election_Collection(t *testing.T) {
	collection := db.NewClient(cache.NewObject(tests.TestArangoDBConfig(t).ClientCache())).
		CreateDatabase(fmt.Sprintf("db-%s", goStrings.ToLower(uniuri.NewLen(6))), &adbDriverV2.CreateDatabaseOptions{}).
		CreateCollection("_meta_store", db.StaticProps(adbDriverV2.CreateCollectionPropertiesV2{
			IsSystem: util.NewType(true),
		})).
		WithTTLIndex("system_meta_store_object_ttl", 0, "ttl").
		Get()

	newStore := func() Store {
		// Each instance has its own cache, as each process has
		return cache.NewRemoteCacheWithTTL[*metaCache.Object](collection, 0)
	}

	t.Run("Flow", func(t *testing.T) {
		runElectionFlow(t, newStore, 3*time.Second, 300*time.Millisecond, 2*time.Minute)
	})

	// The expiration is saved in seconds, so the TTL is longer to have the time in which the lock is still saved
	t.Run("Restart of the only instance", func(t *testing.T) {
		runElectionFlowRestart(t, newStore, 6*time.Second, 300*time.Millisecond, 2*time.Minute, "a")
	})

	t.Run("Restart with other instances", func(t *testing.T) {
		runElectionFlowRestart(t, newStore, 6*time.Second, 300*time.Millisecond, 2*time.Minute, "a", "b", "c")
	})
}
