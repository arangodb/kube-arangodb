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
	"time"

	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	adbDriverV2Shared "github.com/arangodb/go-driver/v2/arangodb/shared"

	metaCache "github.com/arangodb/kube-arangodb/integrations/meta/v1/cache"
	"github.com/arangodb/kube-arangodb/pkg/util"
	pbLeader "github.com/arangodb/kube-arangodb/pkg/util/leader/definition"
	"github.com/arangodb/kube-arangodb/pkg/util/shutdown"
)

// Store is the part of the Meta Store which is used by the leader election
type Store interface {
	// Init inits the store
	Init(ctx context.Context) error

	// Create saves the object only if it does not exist yet
	// Returns Created, Error
	Create(ctx context.Context, key string, obj *metaCache.Object) (bool, error)

	// Put saves the object. If the object has the revision, the saved one needs to have the same
	Put(ctx context.Context, key string, obj *metaCache.Object) error

	// Get gets the object
	// Returns Object, Exists, Error
	Get(ctx context.Context, key string) (*metaCache.Object, bool, error)

	// Invalidate removes the object from the local cache, so the next Get reads the saved one
	Invalidate(ctx context.Context, key string)
}

// Election is the leader election between the instances which use the same key in the same Meta Store
type Election interface {
	// Register adds the handler which is called in the interval while this instance is the leader, the first time once
	// it is elected. The call is not stopped by the interval, so the next one is started once the previous one returned.
	// The context of the call is done once this instance is not the leader anymore, or the process is stopped, and the
	// handler needs to return then within the timeout of the election.
	//
	// The handler can be added also to the election which is started.
	Register(name string, interval time.Duration, handler Handler) error

	// Start starts the election in the background. It runs until the context is done, or the process is stopped.
	Start(ctx context.Context)

	// Done is closed once the election is stopped and its handlers returned, or did not return within the timeout
	Done() <-chan struct{}
}

// New returns the leader election of the instance with the ID from the configuration.
//
// The leader is the instance which created the lock in the Meta Store, with its ID and the TTL as the value. It renews
// the lock three times within the TTL. The other instances try to create the lock in the same interval, which succeeds
// once the lock of the leader which is gone is removed by the Meta Store, after its TTL. The lock is not removed by
// the leader which is stopped.
//
// The changes of the leader are logged, and the registered handlers are called while this instance is the leader.
func New(store Store, cfg Configuration) (Election, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return newElection(store, cfg), nil
}

func newElection(store Store, cfg Configuration) *election {
	return &election{
		store:   store,
		cfg:     cfg,
		now:     time.Now,
		process: shutdown.Context(),
		done:    make(chan struct{}),
	}
}

type election struct {
	store Store
	cfg   Configuration

	now func() time.Time

	// process is the context of the process, which is done once the process is stopped
	process context.Context

	// lock protects the fields which are used by the calls of the Election
	lock sync.Mutex

	started bool

	handlers []*worker

	// done is closed once the election is stopped
	done chan struct{}

	// ctx is the context of the started election
	ctx context.Context

	// leader is set while this instance is the leader
	leader bool

	// renewed is the time of the last successful save of the lock by this instance
	renewed time.Time

	// leading is the context of the handlers, which is done once this instance is not the leader anymore
	leading context.Context
	release context.CancelFunc

	// deadline stops the handlers if the lock is not renewed in time
	deadline *time.Timer

	// stopping is closed once the handlers of the instance which is not the leader anymore returned, or did not return
	// within the timeout
	stopping <-chan struct{}

	// observed is the ID of the last known leader, while this instance is not the leader
	observed string

	// hook is called for each change, in tests
	hook func(c change)
}

func (e *election) Start(ctx context.Context) {
	e.lock.Lock()

	if e.started {
		e.lock.Unlock()

		logger.Str("id", e.cfg.ID).Str("key", e.cfg.Key).Warn("Leader election is already started")
		return
	}

	e.started = true

	e.lock.Unlock()

	ctx, cancel := context.WithCancel(ctx)

	// The election is stopped with the process
	stop := context.AfterFunc(e.process, cancel)

	e.ctx = ctx

	go func() {
		defer close(e.done)
		defer cancel()
		defer stop()

		e.run(ctx)
	}()
}

func (e *election) Done() <-chan struct{} {
	return e.done
}

// run runs the rounds of the election until the context is done
func (e *election) run(ctx context.Context) {
	interval := e.cfg.Interval()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	logger.Str("id", e.cfg.ID).Str("key", e.cfg.Key).Str("ttl", e.cfg.TTL.String()).Info("Leader election started")

	initialized := false

	for {
		stepCtx, cancel := context.WithTimeout(ctx, interval)

		if !initialized {
			if err := e.store.Init(stepCtx); err != nil {
				logger.Err(err).Warn("Unable to init the store of the leader election")
			} else {
				initialized = true
			}
		}

		if initialized {
			e.round(stepCtx)
		}

		cancel()

		select {
		case <-ticker.C:
		case <-ctx.Done():
			if e.leader {
				// The lock is not removed, as it cannot be done only if it is still the lock of this instance. It is
				// removed by the Meta Store after its TTL.
				e.drop(changeDropped, "the instance is stopped", "")
			}

			if e.stopping != nil {
				<-e.stopping
			}

			return
		}
	}
}

// round runs one round of the election, and starts the handlers which are not started yet if this instance is the leader
func (e *election) round(ctx context.Context) {
	e.step(ctx)

	e.handle()
}

// step runs one round of the election: the leader renews the lock, the other instances try to acquire it
func (e *election) step(ctx context.Context) {
	if e.leader {
		e.renew(ctx)
		return
	}

	e.acquire(ctx)
}

func (e *election) acquire(ctx context.Context) {
	// The lock is not acquired while the handlers of this instance, which was the leader before, did not return yet
	running := e.running()

	if len(running) > 0 {
		logger.Str("id", e.cfg.ID).Strs("handlers", running...).Debug("The leader lock is not acquired until the handlers return")
	} else {
		saved := e.now()

		created, err := e.store.Create(ctx, e.cfg.Key, e.object(saved, nil))
		if err != nil {
			logger.Err(err).Str("id", e.cfg.ID).Debug("Unable to acquire the leader lock")
			return
		}

		if created {
			e.lead(saved)
			return
		}
	}

	lock, rev, exists, err := e.read(ctx)
	if err != nil {
		logger.Err(err).Str("id", e.cfg.ID).Debug("Unable to read the leader lock")
		return
	}

	if !exists {
		// The lock is gone meanwhile, it is acquired in the next round
		e.observe("")
		return
	}

	if lock.GetId() == e.cfg.ID {
		if len(running) > 0 {
			return
		}

		// The lock was saved by this instance: by the call which failed for the instance, but not for the store, or
		// before this instance dropped to be the leader. It is the leader once it saves the lock again.
		saved := e.now()

		if err := e.store.Put(ctx, e.cfg.Key, e.object(saved, rev)); err != nil {
			logger.Err(err).Str("id", e.cfg.ID).Debug("Unable to renew the leader lock of this instance")
			return
		}

		e.lead(saved)
		return
	}

	e.observe(lock.GetId())
}

func (e *election) renew(ctx context.Context) {
	if e.expired() {
		// The handlers are stopped by the deadline already
		e.drop(changeDropped, "the lock is not renewed within its TTL", "")
		return
	}

	lock, rev, exists, err := e.read(ctx)
	if err != nil {
		logger.Err(err).Str("id", e.cfg.ID).Warn("Unable to renew the leader lock")
		return
	}

	if !exists {
		e.drop(changeLost, "the lock is removed", "")
		return
	}

	if lock.GetId() != e.cfg.ID {
		e.drop(changeLost, "the lock is acquired by another instance", lock.GetId())
		return
	}

	saved := e.now()

	if err := e.store.Put(ctx, e.cfg.Key, e.object(saved, rev)); err != nil {
		if adbDriverV2Shared.IsPreconditionFailed(err) {
			e.drop(changeLost, "the lock is changed by another instance", "")
			return
		}

		logger.Err(err).Str("id", e.cfg.ID).Warn("Unable to renew the leader lock")
		return
	}

	e.renewed = saved

	if !e.deadline.Stop() {
		// The handlers are stopped by the deadline, which passed while the lock was saved
		e.drop(changeDropped, "the lock is not renewed within its TTL", "")
		return
	}

	e.deadline.Reset(e.remaining())
}

// remaining is the time for which this instance is the leader without the lock which is renewed. The instance is not
// the leader anymore the timeout before its lock expires, so the handlers can return within the TTL of the lock.
func (e *election) remaining() time.Duration {
	return e.renewed.Add(e.cfg.TTL - e.cfg.GetTimeout()).Sub(e.now())
}

// expired returns true if the lock was not renewed in time
func (e *election) expired() bool {
	return e.remaining() <= 0
}

// read returns the saved lock and its revision
func (e *election) read(ctx context.Context) (*pbLeader.Lock, *string, bool, error) {
	// The object is kept in the local cache until it expires, while the leader saves it again before
	e.store.Invalidate(ctx, e.cfg.Key)

	obj, exists, err := e.store.Get(ctx, e.cfg.Key)
	if err != nil {
		return nil, nil, false, err
	}

	if !exists || obj == nil {
		return nil, nil, false, nil
	}

	var lock pbLeader.Lock

	if v := obj.Object.Object; v != nil {
		if err := v.UnmarshalTo(&lock); err != nil {
			// The lock which cannot be read is the lock of an unknown leader
			logger.Err(err).Str("key", e.cfg.Key).Warn("Unable to read the value of the leader lock")
			return &pbLeader.Lock{}, obj.Rev, true, nil
		}
	}

	return &lock, obj.Rev, true, nil
}

// object returns the lock of this instance which is saved at the provided time, and replaces the one with the provided
// revision
func (e *election) object(now time.Time, rev *string) *metaCache.Object {
	expires := meta.NewTime(now.Add(e.cfg.TTL))

	value, err := anypb.New(&pbLeader.Lock{
		Id:  e.cfg.ID,
		Ttl: durationpb.New(e.cfg.TTL),
	})
	if err != nil {
		// The message is always valid
		logger.Err(err).Warn("Unable to build the value of the leader lock")
	}

	return &metaCache.Object{
		Key: e.cfg.Key,
		Rev: rev,
		TTL: util.NewType(expires),
		Meta: &metaCache.ObjectMeta{
			Updated: meta.NewTime(now),
			Expires: util.NewType(expires),
		},
		Object: metaCache.ObjectProto{
			Object: value,
		},
	}
}
