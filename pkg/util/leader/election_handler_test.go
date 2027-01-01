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
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	metaCache "github.com/arangodb/kube-arangodb/integrations/meta/v1/cache"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

// testHandler is the handler which keeps its calls
type testHandler struct {
	lock sync.Mutex

	calls int

	// active is the number of the calls which did not return yet
	active int

	// overlapped is set if the handler was called before its previous call returned
	overlapped bool

	// stopped is the number of the calls which context was done before they returned
	stopped int

	// call is the code of the handler, with the number of the call which starts with one
	call func(ctx context.Context, call int) error
}

func (h *testHandler) handle(ctx context.Context) error {
	h.lock.Lock()

	h.calls++
	h.active++

	if h.active > 1 {
		h.overlapped = true
	}

	call, f := h.calls, h.call

	h.lock.Unlock()

	defer func() {
		h.lock.Lock()
		defer h.lock.Unlock()

		h.active--

		if ctx.Err() != nil {
			h.stopped++
		}
	}()

	if f == nil {
		return nil
	}

	return f(ctx, call)
}

func (h *testHandler) get() (calls, active, stopped int, overlapped bool) {
	h.lock.Lock()
	defer h.lock.Unlock()

	return h.calls, h.active, h.stopped, h.overlapped
}

func (h *testHandler) count() int {
	calls, _, _, _ := h.get()

	return calls
}

// requireCalled waits until the handler is called at least the provided number of times
func (h *testHandler) requireCalled(t *testing.T, calls int) {
	t.Helper()

	require.Eventually(t, func() bool {
		return h.count() >= calls
	}, 5*time.Second, time.Millisecond)
}

// requireNotCalled checks that the handler is not called anymore
func (h *testHandler) requireNotCalled(t *testing.T) {
	t.Helper()

	calls, active, _, _ := h.get()
	require.Zero(t, active)

	time.Sleep(10 * testInterval)

	require.Equal(t, calls, h.count())
}

// block waits until the context is done, as the handler which works for the whole time does
func block(ctx context.Context, _ int) error {
	<-ctx.Done()

	return ctx.Err()
}

const testInterval = 5 * time.Millisecond

// newHandlerInstance returns the instance with the real time, and the lock which is removed once it is expired
func newHandlerInstance(t *testing.T, id string, ttl, timeout time.Duration) (*testStore, *testInstance) {
	store := newTestStore(newRealClock())

	i := newTestInstance(t, store, id)

	i.cfg.TTL = ttl
	i.cfg.Timeout = timeout

	require.NoError(t, i.cfg.Validate())

	return store, i
}

// requireStopped waits until the handlers of the instance which is not the leader anymore returned
func (i *testInstance) requireStopped(t *testing.T) {
	t.Helper()

	require.NotNil(t, i.stopping)

	select {
	case <-i.stopping:
	case <-time.After(5 * time.Second):
		require.Fail(t, "The handlers are not stopped")
	}
}

func Test_Election_Handler_Register(t *testing.T) {
	e, err := New(newTestStore(newTestClock()), Configuration{ID: "a", Key: testKey, TTL: testTTL})
	require.NoError(t, err)

	handler := func(ctx context.Context) error {
		return nil
	}

	require.NoError(t, e.Register("first", time.Second, handler))
	require.NoError(t, e.Register("second", time.Second, handler))

	require.EqualError(t, e.Register("", time.Second, handler), "Name of the handler of the leader election is required")
	require.EqualError(t, e.Register("third", 0, handler), "Interval of the handler third of the leader election needs to be positive, got 0s")
	require.EqualError(t, e.Register("third", -time.Second, handler), "Interval of the handler third of the leader election needs to be positive, got -1s")
	require.EqualError(t, e.Register("third", time.Second, nil), "Handler third of the leader election is required")
	require.EqualError(t, e.Register("first", time.Second, handler), "Handler first of the leader election is already registered")

	require.Len(t, e.(*election).workers(), 2)
}

// Test_Election_Handler_Calls checks that the handlers are called in their interval only while the instance is the leader
func Test_Election_Handler_Calls(t *testing.T) {
	store := newTestStore(newTestClock())

	a := newTestInstance(t, store, "a")
	b := newTestInstance(t, store, "b")

	var first, second, other testHandler

	require.NoError(t, a.Register("first", testInterval, first.handle))
	require.NoError(t, a.Register("second", 4*testInterval, second.handle))
	require.NoError(t, b.Register("other", testInterval, other.handle))

	// Not called before the election
	time.Sleep(10 * testInterval)

	require.Zero(t, first.count())
	require.Zero(t, second.count())

	a.round(t.Context())
	b.round(t.Context())

	require.True(t, a.leader)
	require.False(t, b.leader)

	// Each handler is called in its interval
	first.requireCalled(t, 20)
	second.requireCalled(t, 3)

	require.Less(t, second.count(), first.count()/2)

	// Not called by the instance which is not the leader
	require.Zero(t, other.count())
	require.Empty(t, b.running())

	// The handlers are started once
	a.round(t.Context())
	a.round(t.Context())

	require.ElementsMatch(t, []string{"first", "second"}, a.running())

	_, _, stopped, overlapped := first.get()
	require.Zero(t, stopped)
	require.False(t, overlapped)

	// The lock is acquired by another instance, so the handlers are stopped
	store.replace("other")

	a.round(t.Context())
	require.False(t, a.leader)

	a.requireStopped(t)
	require.Empty(t, a.running())

	first.requireNotCalled(t)
	second.requireNotCalled(t)

	// And started again once the instance is the leader again
	store.remove()

	calls := first.count()

	a.round(t.Context())
	require.True(t, a.leader)

	first.requireCalled(t, calls+5)
	require.Zero(t, other.count())
}

// Test_Election_Handler_Stopped checks that the context of the call is done once the instance is not the leader anymore
func Test_Election_Handler_Stopped(t *testing.T) {
	for name, lose := range map[string]func(store *testStore){
		"The lock is removed": func(store *testStore) {
			store.remove()
		},
		"The lock is replaced": func(store *testStore) {
			store.replace("other")
		},
		"The lock is changed": func(store *testStore) {
			store.lock.Lock()
			defer store.lock.Unlock()

			store.putErr = preconditionFailed()
		},
	} {
		t.Run(name, func(t *testing.T) {
			store := newTestStore(newTestClock())

			a := newTestInstance(t, store, "a")

			handler := testHandler{call: block}

			require.NoError(t, a.Register("handler", testInterval, handler.handle))

			a.round(t.Context())
			require.True(t, a.leader)

			handler.requireCalled(t, 1)

			// The call is not stopped while the instance is the leader
			a.round(t.Context())

			time.Sleep(10 * testInterval)

			calls, active, stopped, _ := handler.get()
			require.Equal(t, 1, calls)
			require.Equal(t, 1, active)
			require.Zero(t, stopped)

			lose(store)

			a.round(t.Context())
			require.False(t, a.leader)

			a.requireStopped(t)

			calls, active, stopped, _ = handler.get()
			require.Equal(t, 1, calls)
			require.Zero(t, active)
			require.Equal(t, 1, stopped)
		})
	}
}

// Test_Election_Handler_Long checks that the call which takes more time than the interval is not stopped, and that the
// handler is not called again before it returns
func Test_Election_Handler_Long(t *testing.T) {
	store := newTestStore(newTestClock())

	a := newTestInstance(t, store, "a")

	const duration = 20 * testInterval

	handler := testHandler{call: func(ctx context.Context, _ int) error {
		select {
		case <-time.After(duration):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}

	require.NoError(t, a.Register("handler", testInterval, handler.handle))

	started := time.Now()

	a.round(t.Context())

	handler.requireCalled(t, 4)

	// The fourth call is started once three calls returned
	require.GreaterOrEqual(t, time.Since(started), 3*duration)

	calls, _, stopped, overlapped := handler.get()
	require.Equal(t, 4, calls)
	require.Zero(t, stopped)
	require.False(t, overlapped)
}

// Test_Election_Handler_Failed checks that the handler which fails is called again in its interval, and that it does
// not change the other handlers or the leader
func Test_Election_Handler_Failed(t *testing.T) {
	store := newTestStore(newTestClock())

	a := newTestInstance(t, store, "a")

	failing := testHandler{call: func(ctx context.Context, call int) error {
		switch call % 3 {
		case 0:
			return errors.Errorf("failed")
		case 1:
			panic("failed")
		default:
			return nil
		}
	}}

	var other testHandler

	require.NoError(t, a.Register("failing", testInterval, failing.handle))
	require.NoError(t, a.Register("other", testInterval, other.handle))

	a.round(t.Context())

	failing.requireCalled(t, 10)
	other.requireCalled(t, 10)

	a.round(t.Context())

	require.True(t, a.leader)
	require.ElementsMatch(t, []string{"failing", "other"}, a.running())

	a.requireChanges(t, change{Type: changeAcquired, Leader: "a"})
}

// Test_Election_Handler_Late checks the handler which is added once the instance is the leader
func Test_Election_Handler_Late(t *testing.T) {
	store := newTestStore(newTestClock())

	a := newTestInstance(t, store, "a")

	var first, late testHandler

	require.NoError(t, a.Register("first", testInterval, first.handle))

	a.round(t.Context())

	first.requireCalled(t, 1)

	require.NoError(t, a.Register("late", testInterval, late.handle))

	// It is started with the next round
	time.Sleep(10 * testInterval)
	require.Zero(t, late.count())

	a.round(t.Context())

	late.requireCalled(t, 5)

	require.ElementsMatch(t, []string{"first", "late"}, a.running())
}

// Test_Election_Handler_Deadline checks that the handlers are stopped the timeout before the lock expires, if it is not
// renewed. It is done without the round of the election, which can wait for the store.
func Test_Election_Handler_Deadline(t *testing.T) {
	const (
		ttl     = 1500 * time.Millisecond
		timeout = 500 * time.Millisecond
	)

	t.Run("The lock is not renewed", func(t *testing.T) {
		_, a := newHandlerInstance(t, "a", ttl, timeout)

		handler := testHandler{call: block}

		require.NoError(t, a.Register("handler", testInterval, handler.handle))

		started := time.Now()

		a.round(t.Context())
		require.True(t, a.leader)

		handler.requireCalled(t, 1)

		// The handlers work until the timeout before the lock expires
		time.Sleep(ttl - timeout - 300*time.Millisecond - time.Since(started))

		_, _, stopped, _ := handler.get()
		require.Zero(t, stopped)

		require.Eventually(t, func() bool {
			_, active, stopped, _ := handler.get()

			return active == 0 && stopped == 1
		}, 5*time.Second, time.Millisecond)

		require.GreaterOrEqual(t, time.Since(started), ttl-timeout)
		require.Less(t, time.Since(started), ttl)

		// The instance is not the leader anymore with the next round, before it reads the lock
		a.requireChanges(t, change{Type: changeAcquired, Leader: "a"})

		a.round(t.Context())
		require.False(t, a.leader)
		a.requireChanges(t, change{Type: changeDropped, Previous: "a", Reason: "the lock is not renewed within its TTL"})
	})

	t.Run("The lock is renewed", func(t *testing.T) {
		store, a := newHandlerInstance(t, "a", ttl, timeout)

		handler := testHandler{call: block}

		require.NoError(t, a.Register("handler", testInterval, handler.handle))

		// The time of the instance is the time when the lock was built, as the store can need time to save it
		requireSaved := func() {
			obj, exists, err := store.Get(t.Context(), testKey)
			require.NoError(t, err)
			require.True(t, exists)

			require.True(t, a.renewed.Equal(obj.Meta.Updated.Time))
			require.True(t, a.renewed.Add(ttl).Equal(obj.TTL.Time))
		}

		started := time.Now()

		a.round(t.Context())

		handler.requireCalled(t, 1)

		requireSaved()

		// The deadline is moved by each renew of the lock
		for time.Since(started) < 2*ttl {
			time.Sleep(a.cfg.Interval() / 2)

			store.lock.Lock()
			store.beforePut = func() {
				time.Sleep(10 * testInterval)
			}
			store.lock.Unlock()

			a.round(t.Context())
			require.True(t, a.leader)

			requireSaved()
		}

		calls, active, stopped, _ := handler.get()
		require.Equal(t, 1, calls)
		require.Equal(t, 1, active)
		require.Zero(t, stopped)
	})

	t.Run("The lock is renewed after the deadline", func(t *testing.T) {
		store, a := newHandlerInstance(t, "a", ttl, timeout)

		handler := testHandler{call: block}

		require.NoError(t, a.Register("handler", testInterval, handler.handle))

		a.round(t.Context())
		require.True(t, a.leader)

		handler.requireCalled(t, 1)

		// The save of the lock takes more time than the instance has. The lock is saved, but the handlers are stopped
		// already, so the instance is not the leader until it saves the lock again.
		store.lock.Lock()
		store.beforePut = func() {
			time.Sleep(ttl - timeout + 200*time.Millisecond)
		}
		store.lock.Unlock()

		a.round(t.Context())
		require.False(t, a.leader)
		require.Equal(t, 1, store.puts)

		a.requireChanges(t,
			change{Type: changeAcquired, Leader: "a"},
			change{Type: changeDropped, Previous: "a", Reason: "the lock is not renewed within its TTL"},
		)

		a.requireStopped(t)

		_, active, stopped, _ := handler.get()
		require.Zero(t, active)
		require.Equal(t, 1, stopped)

		a.round(t.Context())
		require.True(t, a.leader)
		require.Equal(t, 2, store.puts)

		handler.requireCalled(t, 2)
	})
}

// Test_Election_Handler_Stuck checks the handler which does not return once its context is done: the lock is not
// acquired by the instance until it returns
func Test_Election_Handler_Stuck(t *testing.T) {
	store := newTestStore(newTestClock())

	a := newTestInstance(t, store, "a")
	a.cfg.Timeout = 10 * testInterval

	release := make(chan struct{})

	stuck := testHandler{call: func(ctx context.Context, _ int) error {
		<-release

		return nil
	}}

	var other testHandler

	require.NoError(t, a.Register("stuck", testInterval, stuck.handle))
	require.NoError(t, a.Register("other", testInterval, other.handle))

	a.round(t.Context())
	require.True(t, a.leader)

	stuck.requireCalled(t, 1)
	other.requireCalled(t, 1)

	store.remove()

	stopped := time.Now()

	a.round(t.Context())
	require.False(t, a.leader)
	a.requireChanges(t,
		change{Type: changeAcquired, Leader: "a"},
		change{Type: changeLost, Previous: "a", Reason: "the lock is removed"},
	)

	// The handlers have the timeout to return
	a.requireStopped(t)
	require.GreaterOrEqual(t, time.Since(stopped), a.cfg.Timeout)

	require.Equal(t, []string{"stuck"}, a.running())
	other.requireNotCalled(t)

	// The lock is free, but it is not acquired by the instance
	creates := store.creates

	a.round(t.Context())
	a.round(t.Context())

	require.False(t, a.leader)
	require.Equal(t, creates, store.creates)
	a.requireChanges(t)

	_, exists, err := store.Get(t.Context(), testKey)
	require.NoError(t, err)
	require.False(t, exists)

	// The instance still follows the other instances
	store.replace("other")

	a.round(t.Context())
	a.requireChanges(t, change{Type: changeChanged, Leader: "other"})

	store.remove()

	// Also not with its own lock, which is kept by the store
	_, err = store.Create(t.Context(), testKey, a.object(store.clock.Now(), nil))
	require.NoError(t, err)

	a.round(t.Context())
	require.False(t, a.leader)
	require.Zero(t, store.puts)

	store.remove()

	a.round(t.Context())
	a.requireChanges(t, change{Type: changeGone, Previous: "other"})

	// It is acquired once the handler returned
	close(release)

	require.Eventually(t, func() bool {
		return len(a.running()) == 0
	}, 5*time.Second, time.Millisecond)

	a.round(t.Context())
	require.True(t, a.leader)
	a.requireChanges(t, change{Type: changeAcquired, Leader: "a"})

	stuck.requireCalled(t, 2)
	require.ElementsMatch(t, []string{"stuck", "other"}, a.running())
}

// holdStore is the store which does not answer the read of the lock until it is released, also if the context of the
// call is done
type holdStore struct {
	Store

	lock sync.Mutex

	enabled bool

	held    chan struct{}
	release chan struct{}
}

func (h *holdStore) hold() {
	h.lock.Lock()
	defer h.lock.Unlock()

	h.enabled = true
}

func (h *holdStore) Get(ctx context.Context, key string) (*metaCache.Object, bool, error) {
	h.lock.Lock()
	enabled := h.enabled
	h.enabled = false
	h.lock.Unlock()

	if enabled {
		close(h.held)

		<-h.release
	}

	return h.Store.Get(ctx, key)
}

// backgroundInstance is the started election with the changes it reported
type backgroundInstance struct {
	*election

	lock sync.Mutex

	changes []change
}

func newBackgroundInstance(store Store, ttl, timeout time.Duration) *backgroundInstance {
	b := &backgroundInstance{election: newElection(store, Configuration{ID: "a", Key: testKey, TTL: ttl, Timeout: timeout})}

	b.hook = func(c change) {
		b.lock.Lock()
		defer b.lock.Unlock()

		b.changes = append(b.changes, c)
	}

	return b
}

func (b *backgroundInstance) reported() []change {
	b.lock.Lock()
	defer b.lock.Unlock()

	return append([]change{}, b.changes...)
}

func requireDone(t *testing.T, done <-chan struct{}) {
	t.Helper()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		require.Fail(t, "The election is not stopped")
	}
}

func requireNotDone(t *testing.T, done <-chan struct{}) {
	t.Helper()

	select {
	case <-done:
		require.Fail(t, "The election is stopped")
	default:
	}
}

// Test_Election_Handler_Stop checks the handlers of the election which is stopped
func Test_Election_Handler_Stop(t *testing.T) {
	const ttl = MinTTL

	t.Run("By the context", func(t *testing.T) {
		a := newBackgroundInstance(newTestStore(newRealClock()), ttl, 0)

		handler := testHandler{call: block}

		require.NoError(t, a.Register("handler", testInterval, handler.handle))

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		a.Start(ctx)

		handler.requireCalled(t, 1)
		requireNotDone(t, a.Done())

		cancel()

		requireDone(t, a.Done())

		calls, active, stopped, _ := handler.get()
		require.Equal(t, 1, calls)
		require.Zero(t, active)
		require.Equal(t, 1, stopped)

		require.Equal(t, []change{
			{Type: changeAcquired, Leader: "a"},
			{Type: changeDropped, Previous: "a", Reason: "the instance is stopped"},
		}, a.reported())
	})

	t.Run("By the process", func(t *testing.T) {
		a := newBackgroundInstance(newTestStore(newRealClock()), ttl, 0)

		process, stop := context.WithCancel(t.Context())
		defer stop()

		a.process = process

		handler := testHandler{call: block}

		require.NoError(t, a.Register("handler", testInterval, handler.handle))

		a.Start(t.Context())

		handler.requireCalled(t, 1)
		requireNotDone(t, a.Done())

		stop()

		requireDone(t, a.Done())

		_, active, stopped, _ := handler.get()
		require.Zero(t, active)
		require.Equal(t, 1, stopped)

		require.Equal(t, []change{
			{Type: changeAcquired, Leader: "a"},
			{Type: changeDropped, Previous: "a", Reason: "the instance is stopped"},
		}, a.reported())
	})

	t.Run("With the handler which does not return", func(t *testing.T) {
		const timeout = 20 * testInterval

		a := newBackgroundInstance(newTestStore(newRealClock()), ttl, timeout)

		release := make(chan struct{})
		defer close(release)

		handler := testHandler{call: func(ctx context.Context, _ int) error {
			<-release

			return nil
		}}

		require.NoError(t, a.Register("handler", testInterval, handler.handle))

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		a.Start(ctx)

		handler.requireCalled(t, 1)

		stopped := time.Now()

		cancel()

		// The election waits for the handler only for the timeout
		requireDone(t, a.Done())
		require.GreaterOrEqual(t, time.Since(stopped), timeout)

		_, active, _, _ := handler.get()
		require.Equal(t, 1, active)
	})

	t.Run("While the store does not answer", func(t *testing.T) {
		store := &holdStore{Store: newTestStore(newRealClock()), held: make(chan struct{}), release: make(chan struct{})}

		// The handlers are not stopped by the deadline of the lock in the time of the test
		a := newBackgroundInstance(store, 3*time.Second, 10*testInterval)

		handler := testHandler{call: block}

		require.NoError(t, a.Register("handler", testInterval, handler.handle))

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		a.Start(ctx)

		handler.requireCalled(t, 1)

		// The round of the election waits for the store
		store.hold()

		select {
		case <-store.held:
		case <-time.After(5 * time.Second):
			require.Fail(t, "The store is not called")
		}

		cancel()

		// The handler is stopped without the round of the election
		require.Eventually(t, func() bool {
			_, active, stopped, _ := handler.get()

			return active == 0 && stopped == 1
		}, 500*time.Millisecond, time.Millisecond)

		requireNotDone(t, a.Done())

		close(store.release)

		requireDone(t, a.Done())
	})

	t.Run("Without the leader", func(t *testing.T) {
		store := newTestStore(newRealClock())
		store.replace("other")

		a := newBackgroundInstance(store, ttl, 0)

		var handler testHandler

		require.NoError(t, a.Register("handler", testInterval, handler.handle))

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		a.Start(ctx)

		require.Eventually(t, func() bool {
			return len(a.reported()) == 1
		}, 5*time.Second, time.Millisecond)

		cancel()

		requireDone(t, a.Done())

		require.Zero(t, handler.count())
		require.Equal(t, []change{{Type: changeChanged, Leader: "other"}}, a.reported())
	})
}

// Test_Election_Handler_Started checks the handler which is added to the started election, and the election which is
// started more than once
func Test_Election_Handler_Started(t *testing.T) {
	store := newTestStore(newRealClock())

	a := newBackgroundInstance(store, MinTTL, 0)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	a.Start(ctx)
	a.Start(ctx)
	a.Start(t.Context())

	require.Eventually(t, func() bool {
		return len(a.reported()) == 1
	}, 5*time.Second, time.Millisecond)

	var handler testHandler

	require.NoError(t, a.Register("handler", testInterval, handler.handle))

	// It is started with the next round
	handler.requireCalled(t, 5)

	cancel()

	requireDone(t, a.Done())

	handler.requireNotCalled(t)

	// The election was started once, so it is stopped by its context
	store.lock.Lock()
	defer store.lock.Unlock()

	require.Equal(t, 1, store.inits)
	require.Equal(t, 1, store.creates)
}
