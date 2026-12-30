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
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	metaCache "github.com/arangodb/kube-arangodb/integrations/meta/v1/cache"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	pbLeader "github.com/arangodb/kube-arangodb/pkg/util/leader/definition"
)

// flowInstance is the instance of the election which runs in the background, as it does in the process which uses it
type flowInstance struct {
	id string

	lock sync.Mutex

	changes []change
	checked int

	cancel context.CancelFunc
	done   chan struct{}
}

// reported returns all changes which were reported by the instance
func (i *flowInstance) reported() []change {
	i.lock.Lock()
	defer i.lock.Unlock()

	return append([]change{}, i.changes...)
}

// unchecked returns the changes which were reported since the last call of the check
func (i *flowInstance) unchecked() []change {
	i.lock.Lock()
	defer i.lock.Unlock()

	return append([]change{}, i.changes[i.checked:]...)
}

// check marks all reported changes as checked
func (i *flowInstance) check() {
	i.lock.Lock()
	defer i.lock.Unlock()

	i.checked = len(i.changes)
}

// last returns the type of the last unchecked change
func (i *flowInstance) last() changeType {
	changes := i.unchecked()
	if len(changes) == 0 {
		return ""
	}

	return changes[len(changes)-1].Type
}

// stop stops the instance, as the process which is stopped does
func (i *flowInstance) stop() {
	i.cancel()

	<-i.done
}

// electionFlow runs the instances of the election with the same lock
type electionFlow struct {
	t *testing.T

	// newStore returns the store of one instance, as each process has its own cache
	newStore func() Store

	ttl time.Duration

	// wait is the time in which the lock of the leader which is gone is removed and acquired by another instance
	wait time.Duration

	reader Store

	lock sync.Mutex

	// leaders are the instances which see themselves as the leader
	leaders map[string]bool

	// violations are the cases where more than one instance was the leader
	violations []string
}

func newElectionFlow(t *testing.T, newStore func() Store, ttl, wait time.Duration) *electionFlow {
	f := &electionFlow{
		t:        t,
		newStore: newStore,
		ttl:      ttl,
		wait:     wait,
		reader:   newStore(),
		leaders:  map[string]bool{},
	}

	require.NoError(t, f.reader.Init(t.Context()))

	return f
}

// start starts the instance with its own store
func (f *electionFlow) start(id string) *flowInstance {
	return f.startWith(id, f.newStore())
}

func (f *electionFlow) startWith(id string, store Store) *flowInstance {
	f.t.Helper()

	cfg := Configuration{ID: id, Key: testKey, TTL: f.ttl}
	require.NoError(f.t, cfg.Validate())

	i := &flowInstance{id: id}

	e := newElection(store, cfg)
	e.hook = func(c change) {
		f.record(id, c)

		i.lock.Lock()
		defer i.lock.Unlock()

		i.changes = append(i.changes, c)
	}

	ctx, cancel := context.WithCancel(f.t.Context())

	i.cancel = cancel
	i.done = make(chan struct{})

	go func() {
		defer close(i.done)

		e.Run(ctx)
	}()

	f.t.Cleanup(i.stop)

	return i
}

// record keeps the instances which see themselves as the leader
func (f *electionFlow) record(id string, c change) {
	f.lock.Lock()
	defer f.lock.Unlock()

	switch c.Type {
	case changeAcquired:
		for other := range f.leaders {
			f.violations = append(f.violations, fmt.Sprintf("%s is the leader while %s is the leader", id, other))
		}

		f.leaders[id] = true
	case changeLost, changeDropped:
		delete(f.leaders, id)
	}
}

// requireSingleLeader checks that there was never more than one leader
func (f *electionFlow) requireSingleLeader() {
	f.t.Helper()

	f.lock.Lock()
	defer f.lock.Unlock()

	require.Empty(f.t, f.violations)
}

// read returns the saved lock and the revision of its object
func (f *electionFlow) read() (*pbLeader.Lock, string, bool) {
	f.t.Helper()

	f.reader.Invalidate(f.t.Context(), testKey)

	obj, exists, err := f.reader.Get(f.t.Context(), testKey)
	require.NoError(f.t, err)

	if !exists {
		return nil, "", false
	}

	var lock pbLeader.Lock
	require.NoError(f.t, obj.Object.Object.UnmarshalTo(&lock))

	return &lock, obj.GetRev(), true
}

// requireLock checks that the lock of the instance is saved, and returns the revision of its object
func (f *electionFlow) requireLock(i *flowInstance) string {
	f.t.Helper()

	lock, rev, exists := f.read()
	require.True(f.t, exists)
	require.Equal(f.t, i.id, lock.GetId())
	require.Equal(f.t, f.ttl, lock.GetTtl().AsDuration())

	return rev
}

// requireNoChanges checks that the instances did not report any change since the last check
func (f *electionFlow) requireNoChanges(instances ...*flowInstance) {
	f.t.Helper()

	for _, i := range instances {
		require.Empty(f.t, i.unchecked(), "Instance %s", i.id)
	}
}

// requireElected waits until one of the instances is the leader and the other ones see it. It returns the leader and
// the other instances, with the changes they reported since the last check still unchecked.
func (f *electionFlow) requireElected(instances ...*flowInstance) (*flowInstance, []*flowInstance) {
	f.t.Helper()

	var leader *flowInstance
	var followers []*flowInstance

	require.Eventually(f.t, func() bool {
		leader, followers = nil, nil

		for _, i := range instances {
			switch i.last() {
			case changeAcquired:
				if leader != nil {
					return false
				}

				leader = i
			case changeChanged:
				followers = append(followers, i)
			default:
				return false
			}
		}

		if leader == nil {
			return false
		}

		for _, i := range followers {
			changes := i.unchecked()

			if changes[len(changes)-1].Leader != leader.id {
				return false
			}
		}

		return true
	}, f.wait, 20*time.Millisecond)

	return leader, followers
}

// requireTakeover checks the changes which are reported by the instance once the leader is replaced by the new one.
// The instance can see that the lock is gone before it is acquired by the new leader.
func (f *electionFlow) requireTakeover(i *flowInstance, previous, leader *flowInstance) {
	f.t.Helper()

	t := changeChanged
	if i == leader {
		t = changeAcquired
	}

	changes := i.unchecked()

	if len(changes) == 2 {
		require.Equal(f.t, []change{
			{Type: changeGone, Previous: previous.id},
			{Type: t, Leader: leader.id},
		}, changes, "Instance %s", i.id)
	} else {
		require.Equal(f.t, []change{
			{Type: t, Leader: leader.id, Previous: previous.id},
		}, changes, "Instance %s", i.id)
	}

	i.check()
}

// runElectionFlow runs the instances of the election as the processes which are started, restarted and stopped
func runElectionFlow(t *testing.T, newStore func() Store, ttl, wait time.Duration) {
	f := newElectionFlow(t, newStore, ttl, wait)

	// All instances are started at once, and only one of them is the leader
	leader, followers := f.requireElected(f.start("a"), f.start("b"), f.start("c"))
	require.Len(t, followers, 2)

	require.Equal(t, []change{{Type: changeAcquired, Leader: leader.id}}, leader.reported())
	leader.check()

	for _, i := range followers {
		require.Equal(t, []change{{Type: changeChanged, Leader: leader.id}}, i.reported(), "Instance %s", i.id)
		i.check()
	}

	rev := f.requireLock(leader)

	// The lock is renewed by the leader, so nothing changes for the time of a few TTLs
	time.Sleep(2 * ttl)

	f.requireNoChanges(leader, followers[0], followers[1])
	require.NotEqual(t, rev, f.requireLock(leader))

	// The instance which is not the leader is restarted, so it has the new ID. The leader is not changed.
	restarted, follower := followers[0], followers[1]

	restarted.stop()
	f.requireNoChanges(restarted)

	started := f.start("d")

	require.Eventually(t, func() bool {
		return len(started.reported()) > 0
	}, wait, 20*time.Millisecond)

	require.Equal(t, []change{{Type: changeChanged, Leader: leader.id}}, started.reported())
	started.check()

	f.requireNoChanges(leader, follower)
	f.requireLock(leader)

	// The leader is stopped. Its lock is not removed, so it is kept until its TTL.
	previous := leader

	previous.stop()

	require.Equal(t, []change{
		{Type: changeDropped, Previous: previous.id, Reason: "the instance is stopped"},
	}, previous.unchecked())
	previous.check()

	f.requireLock(previous)
	f.requireNoChanges(follower, started)

	// One of the other instances is the leader once the lock is removed
	leader, followers = f.requireElected(follower, started)
	require.Len(t, followers, 1)

	f.requireTakeover(leader, previous, leader)
	f.requireTakeover(followers[0], previous, leader)

	f.requireLock(leader)

	// The instance which was the leader before is started again, with the new ID. The leader is not changed.
	returned := f.start("e")

	require.Eventually(t, func() bool {
		return len(returned.reported()) > 0
	}, wait, 20*time.Millisecond)

	require.Equal(t, []change{{Type: changeChanged, Leader: leader.id}}, returned.reported())
	returned.check()

	time.Sleep(ttl)

	f.requireNoChanges(leader, followers[0], returned)
	f.requireLock(leader)

	// All instances are stopped, so there is no leader once the lock is removed
	followers[0].stop()
	returned.stop()
	leader.stop()

	f.requireNoChanges(followers[0], returned)
	require.Equal(t, []change{
		{Type: changeDropped, Previous: leader.id, Reason: "the instance is stopped"},
	}, leader.unchecked())

	require.Eventually(t, func() bool {
		_, _, exists := f.read()

		return !exists
	}, wait, 50*time.Millisecond)

	f.requireSingleLeader()
}

// Test_Election_Flow checks the election of the instances which are started, restarted and stopped, with the lock which
// is removed in the background once it is expired
func Test_Election_Flow(t *testing.T) {
	t.Parallel()

	store := newTestStore(newRealClock())
	store.keep = time.Second

	runElectionFlow(t, func() Store {
		return &cachedStore{testStore: store}
	}, 2*time.Second, 15*time.Second)
}

// partitionStore is the store of the instance which can lose the connection to it
type partitionStore struct {
	Store

	lock sync.Mutex

	err error
}

func (p *partitionStore) set(err error) {
	p.lock.Lock()
	defer p.lock.Unlock()

	p.err = err
}

func (p *partitionStore) get() error {
	p.lock.Lock()
	defer p.lock.Unlock()

	return p.err
}

func (p *partitionStore) Init(ctx context.Context) error {
	if err := p.get(); err != nil {
		return err
	}

	return p.Store.Init(ctx)
}

func (p *partitionStore) Create(ctx context.Context, key string, obj *metaCache.Object) (bool, error) {
	if err := p.get(); err != nil {
		return false, err
	}

	return p.Store.Create(ctx, key, obj)
}

func (p *partitionStore) Put(ctx context.Context, key string, obj *metaCache.Object) error {
	if err := p.get(); err != nil {
		return err
	}

	return p.Store.Put(ctx, key, obj)
}

func (p *partitionStore) Get(ctx context.Context, key string) (*metaCache.Object, bool, error) {
	if err := p.get(); err != nil {
		return nil, false, err
	}

	return p.Store.Get(ctx, key)
}

// Test_Election_Flow_Partition checks the leader which cannot reach the store, while the other instances can
func Test_Election_Flow_Partition(t *testing.T) {
	t.Parallel()

	const ttl = 2 * time.Second

	store := newTestStore(newRealClock())
	store.keep = ttl

	f := newElectionFlow(t, func() Store {
		return &cachedStore{testStore: store}
	}, ttl, 15*time.Second)

	partition := &partitionStore{Store: f.newStore()}

	a := f.startWith("a", partition)

	leader, followers := f.requireElected(a)
	require.Equal(t, a, leader)
	require.Empty(t, followers)
	a.check()

	b := f.start("b")

	require.Eventually(t, func() bool {
		return len(b.reported()) > 0
	}, f.wait, 20*time.Millisecond)

	require.Equal(t, []change{{Type: changeChanged, Leader: "a"}}, b.reported())
	b.check()

	// The leader cannot reach the store. It is the leader until the TTL of the lock it saved, and the other instance is
	// the leader once the lock is removed.
	partition.set(errors.Errorf("unavailable"))

	require.Eventually(t, func() bool {
		return a.last() == changeDropped
	}, f.wait, 20*time.Millisecond)

	require.Equal(t, []change{
		{Type: changeDropped, Previous: "a", Reason: "the lock is not renewed within its TTL"},
	}, a.unchecked())
	a.check()

	leader, followers = f.requireElected(b)
	require.Equal(t, b, leader)
	require.Empty(t, followers)

	f.requireTakeover(b, a, b)
	f.requireLock(b)

	// The instance cannot see the new leader until it can reach the store again
	f.requireNoChanges(a)

	partition.set(nil)

	require.Eventually(t, func() bool {
		return a.last() == changeChanged
	}, f.wait, 20*time.Millisecond)

	require.Equal(t, []change{{Type: changeChanged, Leader: "b"}}, a.unchecked())
	a.check()

	time.Sleep(ttl)

	f.requireNoChanges(a, b)
	f.requireLock(b)

	f.requireSingleLeader()
}
