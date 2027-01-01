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

	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

// Handler is the code which is called while this instance is the leader. It needs to return once its context is done.
type Handler func(ctx context.Context) error

// worker calls the handler in its interval while this instance is the leader
type worker struct {
	name     string
	interval time.Duration
	handler  Handler

	// done is closed once the calls of the handler are stopped. It is not set if they were never started.
	done chan struct{}
}

// running returns true while the handler can be called
func (w *worker) running() bool {
	if w.done == nil {
		return false
	}

	select {
	case <-w.done:
		return false
	default:
		return true
	}
}

func (e *election) Register(name string, interval time.Duration, handler Handler) error {
	if name == "" {
		return errors.Errorf("Name of the handler of the leader election is required")
	}

	if interval <= 0 {
		return errors.Errorf("Interval of the handler %s of the leader election needs to be positive, got %s", name, interval)
	}

	if handler == nil {
		return errors.Errorf("Handler %s of the leader election is required", name)
	}

	e.lock.Lock()
	defer e.lock.Unlock()

	for _, w := range e.handlers {
		if w.name == name {
			return errors.Errorf("Handler %s of the leader election is already registered", name)
		}
	}

	e.handlers = append(e.handlers, &worker{
		name:     name,
		interval: interval,
		handler:  handler,
	})

	return nil
}

// workers returns the registered handlers
func (e *election) workers() []*worker {
	e.lock.Lock()
	defer e.lock.Unlock()

	return append([]*worker{}, e.handlers...)
}

// running returns the names of the handlers which did not return yet
func (e *election) running() []string {
	var names []string

	for _, w := range e.workers() {
		if w.running() {
			names = append(names, w.name)
		}
	}

	return names
}

// handle starts the handlers which are not started yet, if this instance is the leader
func (e *election) handle() {
	if !e.leader {
		return
	}

	for _, w := range e.workers() {
		if w.running() {
			continue
		}

		w.done = make(chan struct{})

		go e.work(e.leading, w, w.done)
	}
}

// work calls the handler in its interval until the context is done
func (e *election) work(ctx context.Context, w *worker, done chan<- struct{}) {
	defer close(done)

	log := logger.Str("id", e.cfg.ID).Str("handler", w.name)

	log.Info("Leader handler started")
	defer log.Info("Leader handler stopped")

	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	for {
		if ctx.Err() != nil {
			return
		}

		if err := call(ctx, w.handler); err != nil {
			if ctx.Err() != nil {
				log.Err(err).Debug("Leader handler returned an error while it was stopped")
			} else {
				log.Err(err).Warn("Leader handler failed")
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// call calls the handler, and returns the panic of the handler as the error
func call(ctx context.Context, handler Handler) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errors.Errorf("panic: %v", r)
		}
	}()

	return handler(ctx)
}

// stop waits for the handlers which are stopped to return. The returned channel is closed once all of them returned, or
// did not return within the timeout.
func (e *election) stop() <-chan struct{} {
	stopped := make(chan struct{})

	type stopping struct {
		name string
		done <-chan struct{}
	}

	var handlers []stopping

	for _, w := range e.workers() {
		if w.running() {
			handlers = append(handlers, stopping{name: w.name, done: w.done})
		}
	}

	if len(handlers) == 0 {
		close(stopped)
		return stopped
	}

	timeout := e.cfg.GetTimeout()

	go func() {
		defer close(stopped)

		timer := time.NewTimer(timeout)
		defer timer.Stop()

		for id, h := range handlers {
			select {
			case <-h.done:
			case <-timer.C:
				var names []string

				for _, left := range handlers[id:] {
					select {
					case <-left.done:
					default:
						names = append(names, left.name)
					}
				}

				logger.Str("id", e.cfg.ID).Strs("handlers", names...).Str("timeout", timeout.String()).
					Warn("Leader handlers did not return in time. The leader lock is not acquired by this instance until they return")

				return
			}
		}
	}()

	return stopped
}
