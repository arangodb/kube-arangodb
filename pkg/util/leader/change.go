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
	"time"
)

type changeType string

const (
	// changeAcquired - this instance became the leader
	changeAcquired changeType = "acquired"
	// changeLost - this instance is not the leader anymore, as its lock is gone or replaced
	changeLost changeType = "lost"
	// changeDropped - this instance gave up to be the leader
	changeDropped changeType = "dropped"
	// changeChanged - another instance became the leader
	changeChanged changeType = "changed"
	// changeGone - the lock of another instance is gone, and there is no leader
	changeGone changeType = "gone"
)

// change is the change of the leader which is seen by this instance
type change struct {
	Type changeType

	// Leader is the ID of the leader after the change, empty if there is none
	Leader string

	// Previous is the ID of the leader before the change, empty if there was none or it is not known
	Previous string

	// Reason of the change, if this instance is not the leader anymore
	Reason string
}

func (e *election) report(c change) {
	log := logger.Str("id", e.cfg.ID).Str("leader", c.Leader).Str("previous", c.Previous).Str("ttl", e.cfg.TTL.String())

	switch c.Type {
	case changeAcquired:
		log.Info("Leader changed: this instance is the leader")
	case changeLost:
		log.Str("reason", c.Reason).Warn("Leader dropped: this instance lost the leader lock")
	case changeDropped:
		log.Str("reason", c.Reason).Warn("Leader dropped: this instance is not the leader anymore")
	case changeChanged:
		log.Info("Leader changed")
	case changeGone:
		log.Info("Leader dropped: there is no leader")
	}

	if e.hook != nil {
		e.hook(c)
	}
}

// lead marks this instance as the leader, with the lock which was saved at the provided time
func (e *election) lead(saved time.Time) {
	previous := e.observed

	parent := e.ctx
	if parent == nil {
		parent = context.Background()
	}

	e.leader = true
	e.renewed = saved

	// The handlers are stopped once this instance is not the leader anymore, or the lock is not renewed in time. It is
	// done by the timer, as the round of the election can wait for the store.
	e.leading, e.release = context.WithCancel(parent)
	e.deadline = time.AfterFunc(e.remaining(), e.release)

	e.report(change{Type: changeAcquired, Leader: e.cfg.ID, Previous: previous})
}

// drop marks this instance as not the leader anymore, and stops its handlers. The leader is the ID of the instance
// which is the leader now, if it is known.
func (e *election) drop(t changeType, reason, leader string) {
	e.leader = false
	e.observed = leader

	if e.deadline != nil {
		e.deadline.Stop()
	}

	if e.release != nil {
		e.release()
	}

	e.stopping = e.stop()

	e.report(change{Type: t, Leader: leader, Previous: e.cfg.ID, Reason: reason})
}

// observe keeps the leader which is seen by this instance, and reports if it is not the same as before
func (e *election) observe(leader string) {
	if leader == e.observed {
		return
	}

	previous := e.observed

	e.observed = leader

	if leader == "" {
		e.report(change{Type: changeGone, Previous: previous})
		return
	}

	e.report(change{Type: changeChanged, Leader: leader, Previous: previous})
}
