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
	"time"

	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

const (
	// DefaultTTL is the default TTL of the leader lock
	DefaultTTL = 30 * time.Second

	// MinTTL is the lowest TTL of the leader lock, as the lock is renewed and checked three times within the TTL
	MinTTL = time.Second
)

type Configuration struct {
	// ID is the unique identifier of the run, which is saved as the value of the lock
	ID string

	// Key of the lock in the Meta Store
	Key string

	// TTL of the lock. The lock is renewed by the leader, and removed by the Meta Store once it is not renewed for this time
	TTL time.Duration
}

func (c Configuration) Validate() error {
	if c.ID == "" {
		return errors.Errorf("ID of the leader election is required")
	}

	if c.Key == "" {
		return errors.Errorf("Key of the leader election is required")
	}

	if c.TTL < MinTTL {
		return errors.Errorf("TTL of the leader election needs to be at least %s, got %s", MinTTL, c.TTL)
	}

	return nil
}

// Interval is the time between the attempts to acquire or to renew the lock
func (c Configuration) Interval() time.Duration {
	return c.TTL / 3
}
