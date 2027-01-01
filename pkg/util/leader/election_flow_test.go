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
	done   <-chan struct{}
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

	// timeout is the time in which the handlers need to return
	timeout time.Duration

	// wait is the time in which the lock of the leader which is gone is removed and acquired by another instance
	wait time.Duration

	reader Store

	lock sync.Mutex

	// active are the instances with the handler which works
	active map[string]bool

	// violations are the cases where the handlers of more than one instance worked at the same time
	violations []string
}

func newElectionFlow(t *testing.T, newStore func() Store, ttl, timeout, wait time.Duration) *electionFlow {
	f := &electionFlow{
		t:        t,
		newStore: newStore,
		ttl:      ttl,
		timeout:  timeout,
		wait:     wait,
		reader:   newStore(),
		active:   map[string]bool{},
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

	cfg := Configuration{ID: id, Key: testKey, TTL: f.ttl, Timeout: f.timeout}
	require.NoError(f.t, cfg.Validate())

	i := &flowInstance{id: id}

	e := newElection(store, cfg)

	// The handler works for the whole time in which the instance is the leader
	require.NoError(f.t, e.Register("flow", testInterval, func(ctx context.Context) error {
		f.enter(id)
		defer f.leave(id)

		<-ctx.Done()

		return ctx.Err()
	}))

	e.hook = func(c change) {
		i.lock.Lock()
		defer i.lock.Unlock()

		i.changes = append(i.changes, c)
	}

	ctx, cancel := context.WithCancel(f.t.Context())

	i.cancel = cancel
	i.done = e.Done()

	e.Start(ctx)

	f.t.Cleanup(i.stop)

	return i
}

// enter is called by the handler of the instance which starts to work
func (f *electionFlow) enter(id string) {
	f.lock.Lock()
	defer f.lock.Unlock()

	for other := range f.active {
		f.violations = append(f.violations, fmt.Sprintf("the handler of %s works while the handler of %s works", id, other))
	}

	f.active[id] = true
}

// leave is called by the handler of the instance which returns
func (f *electionFlow) leave(id string) {
	f.lock.Lock()
	defer f.lock.Unlock()

	delete(f.active, id)
}

// working returns the instances with the handler which works
func (f *electionFlow) working() []string {
	f.lock.Lock()
	defer f.lock.Unlock()

	ids := make([]string, 0, len(f.active))

	for id := range f.active {
		ids = append(ids, id)
	}

	return ids
}

// requireWorking checks that only the handler of the provided instances works
func (f *electionFlow) requireWorking(instances ...*flowInstance) {
	f.t.Helper()

	ids := make([]string, 0, len(instances))

	for _, i := range instances {
		ids = append(ids, i.id)
	}

	require.Equal(f.t, ids, f.working())
}

// requireSingleLeader checks that the handlers of more than one instance never worked at the same time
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

// expires returns the time at which the saved lock expires
func (f *electionFlow) expires() time.Time {
	f.t.Helper()

	f.reader.Invalidate(f.t.Context(), testKey)

	obj, exists, err := f.reader.Get(f.t.Context(), testKey)
	require.NoError(f.t, err)
	require.True(f.t, exists)
	require.NotNil(f.t, obj.TTL)

	return obj.TTL.Time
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

		// The handler of the leader works
		working := f.working()

		return len(working) == 1 && working[0] == leader.id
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
func runElectionFlow(t *testing.T, newStore func() Store, ttl, timeout, wait time.Duration) {
	f := newElectionFlow(t, newStore, ttl, timeout, wait)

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

	// The lock is renewed by the leader, so nothing changes for more time than its TTL
	time.Sleep(ttl + ttl/2)

	f.requireNoChanges(leader, followers[0], followers[1])
	require.NotEqual(t, rev, f.requireLock(leader))
	f.requireWorking(leader)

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
	f.requireWorking(leader)

	// The leader is stopped, so its handler returned. Its lock is not removed, so it is kept until its TTL.
	previous := leader

	previous.stop()

	f.requireWorking()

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

	time.Sleep(ttl / 2)

	f.requireNoChanges(leader, followers[0], returned)
	f.requireLock(leader)
	f.requireWorking(leader)

	// All instances are stopped, so there is no leader once the lock is removed
	followers[0].stop()
	returned.stop()
	leader.stop()

	f.requireWorking()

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
	}, 3*time.Second, 300*time.Millisecond, 20*time.Second)
}

// runElectionFlowRestart runs the leader which is restarted at once, while its lock is still saved. It is the new
// instance, as the ID is the one of the run, so it does not get the lock of its previous run: the lock is not changed
// until it expires, and only then one of the instances is elected.
func runElectionFlowRestart(t *testing.T, newStore func() Store, ttl, timeout, wait time.Duration, ids ...string) {
	f := newElectionFlow(t, newStore, ttl, timeout, wait)

	instances := make([]*flowInstance, 0, len(ids))

	for _, id := range ids {
		instances = append(instances, f.start(id))
	}

	previous, others := f.requireElected(instances...)

	for _, i := range instances {
		i.check()
	}

	previous.stop()

	restarted := f.start(previous.id + "-restarted")

	require.Equal(t, []change{
		{Type: changeDropped, Previous: previous.id, Reason: "the instance is stopped"},
	}, previous.unchecked())
	previous.check()

	rev := f.requireLock(previous)
	expires := f.expires()

	// The restarted instance sees its previous run as any other leader
	require.Eventually(t, func() bool {
		return len(restarted.reported()) > 0
	}, wait, 20*time.Millisecond)

	require.Equal(t, []change{{Type: changeChanged, Leader: previous.id}}, restarted.reported())
	restarted.check()

	// It had the time to get the lock
	require.Greater(t, time.Until(expires), ttl/3)

	for time.Until(expires) > 200*time.Millisecond {
		require.Equal(t, rev, f.requireLock(previous), "The lock of the previous run is changed")
		f.requireWorking()
		f.requireNoChanges(restarted)
		f.requireNoChanges(others...)

		time.Sleep(50 * time.Millisecond)
	}

	running := append([]*flowInstance{restarted}, others...)

	leader, followers := f.requireElected(running...)
	require.Len(t, followers, len(others))

	for _, i := range running {
		f.requireTakeover(i, previous, leader)
	}

	f.requireLock(leader)
	f.requireNoChanges(previous)

	for _, i := range running {
		i.stop()
	}

	require.Eventually(t, func() bool {
		_, _, exists := f.read()

		return !exists
	}, wait, 50*time.Millisecond)

	f.requireSingleLeader()
}

// Test_Election_Flow_Restart checks the leader which is restarted before its lock expires
func Test_Election_Flow_Restart(t *testing.T) {
	t.Parallel()

	for name, ids := range map[string][]string{
		"The only instance":    {"a"},
		"With other instances": {"a", "b", "c"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			store := newTestStore(newRealClock())
			store.keep = time.Second

			runElectionFlowRestart(t, func() Store {
				return &cachedStore{testStore: store}
			}, 3*time.Second, 300*time.Millisecond, 20*time.Second, ids...)
		})
	}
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

	const (
		ttl     = 3 * time.Second
		timeout = 300 * time.Millisecond
	)

	store := newTestStore(newRealClock())
	store.keep = ttl

	f := newElectionFlow(t, func() Store {
		return &cachedStore{testStore: store}
	}, ttl, timeout, 20*time.Second)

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

	// The leader cannot reach the store. Its handler works until the timeout before the lock it saved expires, and the
	// other instance is the leader once the lock is removed.
	f.requireWorking(a)

	partition.set(errors.Errorf("unavailable"))

	unavailable := time.Now()

	require.Eventually(t, func() bool {
		return len(f.working()) == 0
	}, f.wait, 5*time.Millisecond)

	// The lock was renewed within the last interval of the election
	require.Less(t, time.Since(unavailable), ttl-timeout+500*time.Millisecond)
	require.GreaterOrEqual(t, time.Since(unavailable), ttl-timeout-ttl/3-500*time.Millisecond)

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

	time.Sleep(ttl / 2)

	f.requireNoChanges(a, b)
	f.requireLock(b)
	f.requireWorking(b)

	f.requireSingleLeader()
}
