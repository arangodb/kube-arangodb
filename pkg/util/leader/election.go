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
	"time"

	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	adbDriverV2Shared "github.com/arangodb/go-driver/v2/arangodb/shared"

	metaCache "github.com/arangodb/kube-arangodb/integrations/meta/v1/cache"
	"github.com/arangodb/kube-arangodb/pkg/util"
	pbLeader "github.com/arangodb/kube-arangodb/pkg/util/leader/definition"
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
	// Run takes part in the election until the context is done
	Run(ctx context.Context)
}

// New returns the leader election of the instance with the ID from the configuration.
//
// The leader is the instance which created the lock in the Meta Store, with its ID and the TTL as the value. It renews
// the lock three times within the TTL. The other instances try to create the lock in the same interval, which succeeds
// once the lock of the leader which is gone is removed by the Meta Store, after its TTL.
//
// The changes of the leader are only logged for now.
func New(store Store, cfg Configuration) (Election, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return newElection(store, cfg), nil
}

func newElection(store Store, cfg Configuration) *election {
	return &election{
		store: store,
		cfg:   cfg,
		now:   time.Now,
	}
}

type election struct {
	store Store
	cfg   Configuration

	now func() time.Time

	// leader is set while this instance is the leader
	leader bool

	// renewed is the time of the last successful save of the lock by this instance
	renewed time.Time

	// observed is the ID of the last known leader, while this instance is not the leader
	observed string

	// hook is called for each change, in tests
	hook func(c change)
}

// Run runs the rounds of the election until the context is done
func (e *election) Run(ctx context.Context) {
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
			e.step(stepCtx)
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

			return
		}
	}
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
	created, err := e.store.Create(ctx, e.cfg.Key, e.object(nil))
	if err != nil {
		logger.Err(err).Str("id", e.cfg.ID).Debug("Unable to acquire the leader lock")
		return
	}

	if created {
		e.lead()
		return
	}

	lock, _, exists, err := e.read(ctx)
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
		// The lock was created by this instance, e.g. by the call which failed for the instance, but not for the store
		e.lead()
		return
	}

	e.observe(lock.GetId())
}

func (e *election) renew(ctx context.Context) {
	lock, rev, exists, err := e.read(ctx)
	if err != nil {
		e.failed(err)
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

	if err := e.store.Put(ctx, e.cfg.Key, e.object(rev)); err != nil {
		if adbDriverV2Shared.IsPreconditionFailed(err) {
			e.drop(changeLost, "the lock is changed by another instance", "")
			return
		}

		e.failed(err)
		return
	}

	e.renewed = e.now()
}

// failed is called if the lock cannot be renewed. The instance is the leader until the TTL of the lock it saved is over.
func (e *election) failed(err error) {
	if e.now().Sub(e.renewed) < e.cfg.TTL {
		logger.Err(err).Str("id", e.cfg.ID).Warn("Unable to renew the leader lock")
		return
	}

	logger.Err(err).Str("id", e.cfg.ID).Warn("Unable to renew the leader lock within its TTL")

	e.drop(changeDropped, "the lock is not renewed within its TTL", "")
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

// object returns the lock of this instance, which replaces the one with the provided revision
func (e *election) object(rev *string) *metaCache.Object {
	now := e.now()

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
