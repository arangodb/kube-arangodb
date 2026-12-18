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

package svc

import (
	"context"
	"sync"
)

// Drainer is a handler that must perform shutdown work while the services are still serving. For
// example the debug-output integration uploads the debug directory through the sibling storage-v2
// service, so that service must stay up until the upload finishes. Drain is invoked once when the
// process begins shutting down, BEFORE the gRPC services are stopped, and must block until its work
// completes. Implementations are expected to bound their own work (e.g. with a timeout), because the
// services do not stop until every Drain returns.
type Drainer interface {
	Drain(ctx context.Context)
}

// Drain runs Drain on every handler that implements Drainer, concurrently, and blocks until all of
// them return. Handlers that do not implement Drainer are skipped, so when none need draining Drain
// returns immediately and the services stop without any added delay.
func Drain(ctx context.Context, handlers ...Handler) {
	var wg sync.WaitGroup

	for _, h := range handlers {
		d, ok := h.(Drainer)
		if !ok {
			continue
		}

		wg.Add(1)
		go func(d Drainer) {
			defer wg.Done()
			d.Drain(ctx)
		}(d)
	}

	wg.Wait()
}
