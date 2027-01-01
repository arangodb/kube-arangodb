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
	goHttp "net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	adbDriverV2Shared "github.com/arangodb/go-driver/v2/arangodb/shared"

	metaCache "github.com/arangodb/kube-arangodb/integrations/meta/v1/cache"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	pbLeader "github.com/arangodb/kube-arangodb/pkg/util/leader/definition"
)

// testClock is the time of the test, which is moved by the test only
type testClock struct {
	lock sync.Mutex

	now time.Time

	// real is set if the clock returns the real time
	real bool
}

func newTestClock() *testClock {
	return &testClock{now: time.Unix(1000000, 0)}
}

// newRealClock returns the clock with the real time, for the tests where the elections run in the background
func newRealClock() *testClock {
	return &testClock{real: true}
}

func (c *testClock) Now() time.Time {
	c.lock.Lock()
	defer c.lock.Unlock()

	if c.real {
		return time.Now()
	}

	return c.now
}

func (c *testClock) Add(d time.Duration) {
	c.lock.Lock()
	defer c.lock.Unlock()

	c.now = c.now.Add(d)
}

// testStore is the store of one lock, which works as the collection of the Meta Store: the object has the revision
// which is changed by each save, and the object which is expired is removed.
type testStore struct {
	lock sync.Mutex

	clock *testClock

	object *metaCache.Object
	rev    int

	// keep is the time for which the expired object is kept, as it is removed in the background
	keep time.Duration

	// err is returned by all calls, if it is set
	err error

	// putErr is returned by the next Put, if it is set
	putErr error

	// beforePut is called by the next Put before the object is saved, with the lock
	beforePut func()

	puts    int
	inits   int
	creates int
}

func newTestStore(clock *testClock) *testStore {
	return &testStore{clock: clock}
}

func preconditionFailed() error {
	return adbDriverV2Shared.ArangoError{HasError: true, Code: goHttp.StatusPreconditionFailed, ErrorNum: adbDriverV2Shared.ErrArangoConflict, ErrorMessage: "conflict"}
}

func (s *testStore) setError(err error) {
	s.lock.Lock()
	defer s.lock.Unlock()

	s.err = err
}

// current returns the saved object, without the expired one. It is called with the lock.
func (s *testStore) current() *metaCache.Object {
	if s.object != nil && s.object.TTL != nil && !s.clock.Now().Before(s.object.TTL.Add(s.keep)) {
		s.object = nil
	}

	return s.object
}

// save saves the copy of the object with the new revision. It is called with the lock.
func (s *testStore) save(obj *metaCache.Object) {
	s.rev++

	n := *obj
	n.Rev = util.NewType(fmt.Sprintf("rev-%d", s.rev))

	s.object = &n
}

// replace saves the lock of another instance
func (s *testStore) replace(id string) {
	s.lock.Lock()
	defer s.lock.Unlock()

	s.replaceLocked(id)
}

func (s *testStore) replaceLocked(id string) {
	other := newElection(s, Configuration{ID: id, Key: testKey, TTL: testTTL})
	other.now = s.clock.Now

	s.save(other.object(s.clock.Now(), nil))
}

// remove removes the lock
func (s *testStore) remove() {
	s.lock.Lock()
	defer s.lock.Unlock()

	s.object = nil
}

func (s *testStore) Init(ctx context.Context) error {
	s.lock.Lock()
	defer s.lock.Unlock()

	s.inits++

	return s.err
}

func (s *testStore) Create(ctx context.Context, key string, obj *metaCache.Object) (bool, error) {
	s.lock.Lock()
	defer s.lock.Unlock()

	s.creates++

	if s.err != nil {
		return false, s.err
	}

	if s.current() != nil {
		return false, nil
	}

	s.save(obj)

	return true, nil
}

func (s *testStore) Put(ctx context.Context, key string, obj *metaCache.Object) error {
	s.lock.Lock()
	defer s.lock.Unlock()

	s.puts++

	if s.err != nil {
		return s.err
	}

	if err := s.putErr; err != nil {
		s.putErr = nil
		return err
	}

	if f := s.beforePut; f != nil {
		s.beforePut = nil
		f()
	}

	if current := s.current(); current != nil && obj.Rev != nil && *obj.Rev != current.GetRev() {
		return preconditionFailed()
	}

	s.save(obj)

	return nil
}

func (s *testStore) Get(ctx context.Context, key string) (*metaCache.Object, bool, error) {
	s.lock.Lock()
	defer s.lock.Unlock()

	if s.err != nil {
		return nil, false, s.err
	}

	current := s.current()
	if current == nil {
		return nil, false, nil
	}

	n := *current

	return &n, true, nil
}

func (s *testStore) Invalidate(ctx context.Context, key string) {}

// cachedStore keeps the object which was read until it is invalidated, as the cache of the Meta Store does for the
// objects with the TTL
type cachedStore struct {
	*testStore

	cached *metaCache.Object
}

func (c *cachedStore) Get(ctx context.Context, key string) (*metaCache.Object, bool, error) {
	if c.cached != nil {
		return c.cached, true, nil
	}

	obj, exists, err := c.testStore.Get(ctx, key)
	if err == nil && exists {
		c.cached = obj
	}

	return obj, exists, err
}

func (c *cachedStore) Invalidate(ctx context.Context, key string) {
	c.cached = nil
}

// testInstance is the instance of the election with the changes it reported
type testInstance struct {
	*election

	changes []change
}

func newTestInstance(t *testing.T, store *testStore, id string) *testInstance {
	cfg := Configuration{ID: id, Key: testKey, TTL: testTTL}
	require.NoError(t, cfg.Validate())

	i := &testInstance{election: newElection(&cachedStore{testStore: store}, cfg)}

	i.now = store.clock.Now
	i.hook = func(c change) {
		i.changes = append(i.changes, c)
	}

	return i
}

// requireChanges checks the changes which were reported since the last call
func (i *testInstance) requireChanges(t *testing.T, changes ...change) {
	t.Helper()

	require.Equal(t, changes, i.changes)

	i.changes = nil
}

func requireLock(t *testing.T, store *testStore, id string) *metaCache.Object {
	t.Helper()

	obj, exists, err := store.Get(t.Context(), testKey)
	require.NoError(t, err)
	require.True(t, exists)

	var lock pbLeader.Lock
	require.NoError(t, obj.Object.Object.UnmarshalTo(&lock))

	require.Equal(t, id, lock.GetId())
	require.Equal(t, testTTL, lock.GetTtl().AsDuration())

	// The lock expires after the TTL since it was saved
	require.NotNil(t, obj.TTL)
	require.NotNil(t, obj.Meta)
	require.NotNil(t, obj.Meta.Expires)
	require.Equal(t, obj.Meta.Updated.Add(testTTL), obj.TTL.Time)
	require.Equal(t, obj.TTL.Time, obj.Meta.Expires.Time)

	return obj
}

const (
	testKey = "test.leader"
	testTTL = 30 * time.Second
)

func Test_Election_Configuration(t *testing.T) {
	valid := Configuration{ID: "id", Key: testKey, TTL: DefaultTTL}

	require.NoError(t, valid.Validate())
	require.Equal(t, 10*time.Second, valid.Interval())
	require.Equal(t, DefaultTimeout, valid.GetTimeout())

	for name, mod := range map[string]func(c *Configuration){
		"Missing ID":       func(c *Configuration) { c.ID = "" },
		"Missing key":      func(c *Configuration) { c.Key = "" },
		"Missing TTL":      func(c *Configuration) { c.TTL = 0 },
		"Low TTL":          func(c *Configuration) { c.TTL = MinTTL - 1 },
		"Negative timeout": func(c *Configuration) { c.Timeout = -1 },
		"High timeout":     func(c *Configuration) { c.Timeout = c.TTL/3 + 1 },
	} {
		t.Run(name, func(t *testing.T) {
			c := valid
			mod(&c)

			require.Error(t, c.Validate())

			e, err := New(newTestStore(newTestClock()), c)
			require.Error(t, err)
			require.Nil(t, e)
		})
	}

	c := valid
	c.TTL = MinTTL
	require.NoError(t, c.Validate())

	// The timeout is not more than a third of the TTL
	require.Equal(t, MinTTL/3, c.GetTimeout())

	c.TTL = 3 * DefaultTimeout
	require.Equal(t, DefaultTimeout, c.GetTimeout())

	c.TTL = 3*DefaultTimeout - 3
	require.Equal(t, DefaultTimeout-1, c.GetTimeout())

	c.TTL = DefaultTTL
	c.Timeout = DefaultTTL / 3
	require.NoError(t, c.Validate())
	require.Equal(t, DefaultTTL/3, c.GetTimeout())

	c.Timeout = time.Millisecond
	require.NoError(t, c.Validate())
	require.Equal(t, time.Millisecond, c.GetTimeout())
}

// Test_Election_Leader checks the instance which is alone: it acquires the lock, and renews it
func Test_Election_Leader(t *testing.T) {
	clock := newTestClock()
	store := newTestStore(clock)

	a := newTestInstance(t, store, "a")

	a.step(t.Context())
	require.True(t, a.leader)
	a.requireChanges(t, change{Type: changeAcquired, Leader: "a"})

	first := requireLock(t, store, "a")

	// The lock is renewed in each round, so it does not expire while the leader works
	for round := 0; round < 10; round++ {
		clock.Add(a.cfg.Interval())

		a.step(t.Context())
		require.True(t, a.leader)

		current := requireLock(t, store, "a")
		require.NotEqual(t, first.GetRev(), current.GetRev())
		require.Equal(t, clock.Now().Add(testTTL), current.TTL.Time)
	}

	require.Equal(t, 10, store.puts)

	// Nothing is reported while the leader is the same
	a.requireChanges(t)
}

// Test_Election_Candidates checks that only one of the instances is the leader, and the other ones follow its changes
func Test_Election_Candidates(t *testing.T) {
	clock := newTestClock()
	store := newTestStore(clock)

	a := newTestInstance(t, store, "a")
	b := newTestInstance(t, store, "b")
	c := newTestInstance(t, store, "c")

	round := func() {
		for _, i := range []*testInstance{a, b, c} {
			i.step(t.Context())
		}

		clock.Add(a.cfg.Interval())
	}

	round()

	require.True(t, a.leader)
	require.False(t, b.leader)
	require.False(t, c.leader)

	a.requireChanges(t, change{Type: changeAcquired, Leader: "a"})
	b.requireChanges(t, change{Type: changeChanged, Leader: "a"})
	c.requireChanges(t, change{Type: changeChanged, Leader: "a"})

	for i := 0; i < 5; i++ {
		round()
	}

	require.True(t, a.leader)
	requireLock(t, store, "a")

	a.requireChanges(t)
	b.requireChanges(t)
	c.requireChanges(t)

	// The candidates do not save anything
	puts := store.puts

	b.step(t.Context())
	c.step(t.Context())

	require.Equal(t, puts, store.puts)

	t.Run("The leader is gone", func(t *testing.T) {
		// The lock is kept for the TTL since the last round of the leader
		for elapsed := a.cfg.Interval(); elapsed < testTTL; elapsed += a.cfg.Interval() {
			b.step(t.Context())
			c.step(t.Context())

			require.False(t, b.leader)
			require.False(t, c.leader)

			clock.Add(a.cfg.Interval())
		}

		b.requireChanges(t)

		b.step(t.Context())
		c.step(t.Context())

		require.True(t, b.leader)
		require.False(t, c.leader)

		b.requireChanges(t, change{Type: changeAcquired, Leader: "b", Previous: "a"})
		c.requireChanges(t, change{Type: changeChanged, Leader: "b", Previous: "a"})

		requireLock(t, store, "b")
	})

	t.Run("The old leader is back", func(t *testing.T) {
		// It did not renew its lock in time, so it is not the leader before it reads the lock
		a.step(t.Context())

		require.False(t, a.leader)
		a.requireChanges(t, change{Type: changeDropped, Previous: "a", Reason: "the lock is not renewed within its TTL"})

		// It is a candidate now
		a.step(t.Context())

		require.False(t, a.leader)
		a.requireChanges(t, change{Type: changeChanged, Leader: "b"})

		a.step(t.Context())

		require.False(t, a.leader)
		a.requireChanges(t)

		requireLock(t, store, "b")
	})
}

// Test_Election_Expired checks the lock which is expired, but not removed yet by the store
func Test_Election_Expired(t *testing.T) {
	clock := newTestClock()
	store := newTestStore(clock)
	store.keep = time.Minute

	a := newTestInstance(t, store, "a")
	b := newTestInstance(t, store, "b")

	a.step(t.Context())
	b.step(t.Context())

	clock.Add(testTTL + 30*time.Second)

	// The lock is not taken over while it exists
	b.step(t.Context())
	require.False(t, b.leader)

	// Its leader did not renew it in time, so it is not the leader anymore
	a.step(t.Context())
	require.False(t, a.leader)
	a.requireChanges(t,
		change{Type: changeAcquired, Leader: "a"},
		change{Type: changeDropped, Previous: "a", Reason: "the lock is not renewed within its TTL"},
	)

	// And it is the leader again once it renews the lock, if it is back before the lock is removed
	a.step(t.Context())
	require.True(t, a.leader)
	a.requireChanges(t, change{Type: changeAcquired, Leader: "a"})
	require.Equal(t, clock.Now().Add(testTTL), requireLock(t, store, "a").TTL.Time)

	clock.Add(testTTL + time.Minute)

	b.step(t.Context())
	require.True(t, b.leader)

	a.step(t.Context())
	require.False(t, a.leader)
}

// Test_Election_Lost checks the leader which lock is gone or changed
func Test_Election_Lost(t *testing.T) {
	leader := func(t *testing.T) (*testStore, *testInstance) {
		store := newTestStore(newTestClock())

		a := newTestInstance(t, store, "a")

		a.step(t.Context())
		require.True(t, a.leader)
		a.requireChanges(t, change{Type: changeAcquired, Leader: "a"})

		return store, a
	}

	t.Run("The lock is removed", func(t *testing.T) {
		store, a := leader(t)

		store.remove()

		a.step(t.Context())
		require.False(t, a.leader)
		a.requireChanges(t, change{Type: changeLost, Previous: "a", Reason: "the lock is removed"})

		// It is acquired again in the next round
		a.step(t.Context())
		require.True(t, a.leader)
		a.requireChanges(t, change{Type: changeAcquired, Leader: "a"})
	})

	t.Run("The lock is replaced", func(t *testing.T) {
		store, a := leader(t)

		store.replace("other")

		a.step(t.Context())
		require.False(t, a.leader)
		a.requireChanges(t, change{Type: changeLost, Leader: "other", Previous: "a", Reason: "the lock is acquired by another instance"})

		a.step(t.Context())
		require.False(t, a.leader)
		a.requireChanges(t)

		requireLock(t, store, "other")
	})

	t.Run("The lock is changed while it is renewed", func(t *testing.T) {
		store, a := leader(t)

		store.putErr = preconditionFailed()

		a.step(t.Context())
		require.False(t, a.leader)
		a.requireChanges(t, change{Type: changeLost, Previous: "a", Reason: "the lock is changed by another instance"})
	})

	t.Run("The lock is replaced after it was read", func(t *testing.T) {
		store, a := leader(t)

		// Another instance saves its lock between the read and the save of the leader, which is not overwritten
		store.beforePut = func() {
			store.replaceLocked("other")
		}

		a.step(t.Context())
		require.False(t, a.leader)
		a.requireChanges(t, change{Type: changeLost, Previous: "a", Reason: "the lock is changed by another instance"})

		requireLock(t, store, "other")

		a.step(t.Context())
		a.requireChanges(t, change{Type: changeChanged, Leader: "other"})
	})

	t.Run("The lock cannot be read", func(t *testing.T) {
		store, a := leader(t)

		value, err := anypb.New(wrapperspb.String("invalid"))
		require.NoError(t, err)

		obj := a.object(store.clock.Now(), nil)
		obj.Object.Object = value

		require.NoError(t, store.Put(t.Context(), testKey, obj))

		a.step(t.Context())
		require.False(t, a.leader)
		a.requireChanges(t, change{Type: changeLost, Previous: "a", Reason: "the lock is acquired by another instance"})

		// The unknown leader keeps the lock
		a.step(t.Context())
		require.False(t, a.leader)
		a.requireChanges(t)
	})
}

// Test_Election_Unavailable checks the store which is not available
func Test_Election_Unavailable(t *testing.T) {
	clock := newTestClock()
	store := newTestStore(clock)

	a := newTestInstance(t, store, "a")
	b := newTestInstance(t, store, "b")

	t.Run("The lock is not acquired", func(t *testing.T) {
		store.setError(errors.Errorf("unavailable"))

		a.step(t.Context())
		require.False(t, a.leader)
		a.requireChanges(t)

		store.setError(nil)

		a.step(t.Context())
		require.True(t, a.leader)
		a.requireChanges(t, change{Type: changeAcquired, Leader: "a"})

		b.step(t.Context())
		b.requireChanges(t, change{Type: changeChanged, Leader: "a"})
	})

	t.Run("The leader is kept until the TTL of its lock", func(t *testing.T) {
		store.setError(errors.Errorf("unavailable"))

		for elapsed := a.cfg.Interval(); elapsed < testTTL; elapsed += a.cfg.Interval() {
			clock.Add(a.cfg.Interval())

			a.step(t.Context())
			require.True(t, a.leader)

			b.step(t.Context())
			require.False(t, b.leader)
		}

		a.requireChanges(t)
		b.requireChanges(t)

		// It is renewed if the store is back in time
		store.setError(nil)

		a.step(t.Context())
		require.True(t, a.leader)
		require.Equal(t, clock.Now().Add(testTTL), requireLock(t, store, "a").TTL.Time)
	})

	t.Run("The leader is dropped the timeout before the TTL of its lock", func(t *testing.T) {
		store.setError(errors.Errorf("unavailable"))

		require.Equal(t, DefaultTimeout, a.cfg.GetTimeout())

		for elapsed := a.cfg.Interval(); elapsed < testTTL; elapsed += a.cfg.Interval() {
			clock.Add(a.cfg.Interval())

			a.step(t.Context())
			require.True(t, a.leader)
		}

		// The lock was renewed two intervals ago
		clock.Add(a.cfg.Interval() - DefaultTimeout - 1)

		a.step(t.Context())
		require.True(t, a.leader)

		clock.Add(1)

		a.step(t.Context())
		require.False(t, a.leader)
		a.requireChanges(t, change{Type: changeDropped, Previous: "a", Reason: "the lock is not renewed within its TTL"})

		// The lock is kept for the timeout, in which the handlers of the instance return
		store.setError(nil)

		b.step(t.Context())
		require.False(t, b.leader)
		b.requireChanges(t)

		clock.Add(DefaultTimeout)

		// The lock is gone then, so any of the instances acquires it
		b.step(t.Context())
		require.True(t, b.leader)
		b.requireChanges(t, change{Type: changeAcquired, Leader: "b", Previous: "a"})

		a.step(t.Context())
		require.False(t, a.leader)
		a.requireChanges(t, change{Type: changeChanged, Leader: "b"})
	})
}

// Test_Election_Created checks the lock which is created by the call which failed for the instance
func Test_Election_Created(t *testing.T) {
	clock := newTestClock()
	store := newTestStore(clock)

	a := newTestInstance(t, store, "a")

	// Saved, but the instance does not know about it
	_, err := store.Create(t.Context(), testKey, a.object(clock.Now(), nil))
	require.NoError(t, err)

	clock.Add(a.cfg.Interval())

	// The instance is the leader once it saves the lock again, so it knows when the lock expires
	a.step(t.Context())
	require.True(t, a.leader)
	a.requireChanges(t, change{Type: changeAcquired, Leader: "a"})
	require.Equal(t, 1, store.puts)
	require.Equal(t, clock.Now().Add(testTTL), requireLock(t, store, "a").TTL.Time)

	clock.Add(a.cfg.Interval())

	a.step(t.Context())
	require.True(t, a.leader)
	require.Equal(t, 2, store.puts)
}

// Test_Election_Gone checks the candidate which sees that the lock is gone
func Test_Election_Gone(t *testing.T) {
	clock := newTestClock()
	store := newTestStore(clock)

	b := newTestInstance(t, store, "b")

	store.replace("a")

	b.step(t.Context())
	b.requireChanges(t, change{Type: changeChanged, Leader: "a"})

	// The lock is removed between the calls of the round
	gone := &goneStore{cachedStore: b.store.(*cachedStore)}
	b.store = gone

	b.step(t.Context())
	require.False(t, b.leader)
	b.requireChanges(t, change{Type: changeGone, Previous: "a"})

	b.store = gone.cachedStore

	b.step(t.Context())
	require.True(t, b.leader)
	b.requireChanges(t, change{Type: changeAcquired, Leader: "b"})
}

// goneStore removes the lock after the Create which did not create it
type goneStore struct {
	*cachedStore
}

func (g *goneStore) Create(ctx context.Context, key string, obj *metaCache.Object) (bool, error) {
	created, err := g.cachedStore.Create(ctx, key, obj)
	if err == nil && !created {
		g.remove()
	}

	return created, err
}

// Test_Election_New checks that the election runs until its context is done
func Test_Election_New(t *testing.T) {
	store := newTestStore(newTestClock())

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	e, err := New(store, Configuration{ID: "a", Key: testKey, TTL: MinTTL})
	require.NoError(t, err)

	e.Start(ctx)

	done := e.Done()

	puts := func() int {
		store.lock.Lock()
		defer store.lock.Unlock()

		return store.puts
	}

	// The lock is acquired and renewed
	require.Eventually(t, func() bool {
		return puts() >= 2
	}, 5*time.Second, 10*time.Millisecond)

	requireLockID(t, store, "a")

	cancel()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		require.Fail(t, "The election is not stopped")
	}

	// Not renewed anymore
	stopped := puts()

	time.Sleep(2 * MinTTL)

	require.Equal(t, stopped, puts())
}

func requireLockID(t *testing.T, store *testStore, id string) {
	obj, exists, err := store.Get(t.Context(), testKey)
	require.NoError(t, err)
	require.True(t, exists)

	var lock pbLeader.Lock
	require.NoError(t, obj.Object.Object.UnmarshalTo(&lock))
	require.Equal(t, id, lock.GetId())
}

// Test_Election_Background checks the election which runs in the background
func Test_Election_Background(t *testing.T) {
	clock := newTestClock()
	store := newTestStore(clock)
	store.setError(errors.Errorf("unavailable"))

	var lock sync.Mutex
	var changes []change

	e := newElection(store, Configuration{ID: "a", Key: testKey, TTL: MinTTL})
	e.hook = func(c change) {
		lock.Lock()
		defer lock.Unlock()

		changes = append(changes, c)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	e.Start(ctx)

	done := e.Done()

	reported := func() []change {
		lock.Lock()
		defer lock.Unlock()

		return append([]change{}, changes...)
	}

	// The store is not ready yet, so it is only initialized
	time.Sleep(2 * e.cfg.Interval())
	require.Empty(t, reported())

	store.lock.Lock()
	require.Positive(t, store.inits)
	require.Zero(t, store.creates)
	store.lock.Unlock()

	store.setError(nil)

	require.Eventually(t, func() bool {
		return len(reported()) == 1
	}, 5*time.Second, 10*time.Millisecond)

	require.Equal(t, []change{{Type: changeAcquired, Leader: "a"}}, reported())

	// The lock is renewed in the background
	require.Eventually(t, func() bool {
		store.lock.Lock()
		defer store.lock.Unlock()

		return store.puts >= 2
	}, 5*time.Second, 10*time.Millisecond)

	cancel()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		require.Fail(t, "The election is not stopped")
	}

	require.Equal(t, []change{
		{Type: changeAcquired, Leader: "a"},
		{Type: changeDropped, Previous: "a", Reason: "the instance is stopped"},
	}, reported())
}
