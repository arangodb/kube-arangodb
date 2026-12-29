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

//go:build testing

package logger

import (
	"bytes"
	"encoding/json"
	"os"
	goStrings "strings"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/arangodb/kube-arangodb/pkg/deployment/features"
	"github.com/arangodb/kube-arangodb/pkg/logging"
)

// Capture collects the records of all loggers until the end of the test, with the security events switched on or off
func Capture(t *testing.T, enabled bool) *Captured {
	p := features.FIPS140().EnabledPointer()
	previous := *p
	*p = enabled

	var out Captured
	logging.Global().SetRoot(zerolog.New(&out))

	t.Cleanup(func() {
		*p = previous
		logging.Global().SetRoot(zerolog.New(os.Stdout))
	})

	return &out
}

// Captured keeps the captured records
type Captured struct {
	lock sync.Mutex
	data bytes.Buffer
}

func (c *Captured) Write(p []byte) (int, error) {
	c.lock.Lock()
	defer c.lock.Unlock()

	return c.data.Write(p)
}

// String returns the raw output
func (c *Captured) String() string {
	c.lock.Lock()
	defer c.lock.Unlock()

	return c.data.String()
}

// Records returns all records
func (c *Captured) Records(t *testing.T) []map[string]any {
	var records []map[string]any

	for _, line := range goStrings.Split(goStrings.TrimSpace(c.String()), "\n") {
		if line == "" {
			continue
		}

		var record map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &record))
		records = append(records, record)
	}

	return records
}

// EventRecords returns the records of the security events
func (c *Captured) EventRecords(t *testing.T) []map[string]any {
	var records []map[string]any

	for _, record := range c.Records(t) {
		if _, ok := record[Field].(string); ok {
			records = append(records, record)
		}
	}

	return records
}

// Events returns the security events in the form "<category>: <message>"
func (c *Captured) Events(t *testing.T) []string {
	var events []string

	for _, record := range c.Records(t) {
		if v, ok := record[Field].(string); ok {
			events = append(events, goStrings.TrimPrefix(v, Prefix)+": "+record["message"].(string))
		}
	}

	return events
}
