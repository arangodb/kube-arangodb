//
// DISCLAIMER
//
// Copyright 2016-2026 ArangoDB GmbH, Cologne, Germany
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

package operator

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/arangodb/kube-arangodb/pkg/operatorV2/operation"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

func Test_Worker_Empty(t *testing.T) {
	// Arrange
	name, image := newImage(false)
	o := NewOperator(name, name, image)

	ctx, cancel := context.WithCancel(context.Background())

	item := randomItem()

	// Act
	require.NoError(t, o.Start(ctx, 0))

	err := o.ProcessItem(item)

	cancel()

	// Assert
	assert.NoError(t, err)
}

func Test_Worker_CatchAll(t *testing.T) {
	// Arrange
	name, image := newImage(false)
	o := NewOperator(name, name, image)

	ctx, cancel := context.WithCancel(context.Background())

	item := randomItem()

	m, i := mockSimpleObject(name, true)
	require.NoError(t, o.RegisterHandler(m))

	// Act
	require.NoError(t, o.Start(ctx, 0))

	err := o.ProcessItem(item)

	cancel()

	// Assert
	assert.NoError(t, err)
	assert.Len(t, i, 1)

	receivedItem := <-i
	assert.Equal(t, item, receivedItem)

	close(i)
}

func Test_Worker_EnsureFirstProcessStopLoop(t *testing.T) {
	// Arrange
	name, image := newImage(false)
	o := NewOperator(name, name, image)

	ctx, cancel := context.WithCancel(context.Background())

	item := randomItem()

	m, i := mockSimpleObject(name, true)
	require.NoError(t, o.RegisterHandler(m))

	m2, i2 := mockSimpleObject(name, true)
	require.NoError(t, o.RegisterHandler(m2))

	// Act
	require.NoError(t, o.Start(ctx, 0))

	err := o.ProcessItem(item)

	cancel()

	// Assert
	assert.NoError(t, err)
	assert.Len(t, i, 1)
	assert.Len(t, i2, 0)

	receivedItem := <-i
	assert.Equal(t, item, receivedItem)

	close(i)
	close(i2)
}

func Test_Worker_EnsureObjectIsProcessedBySecondHandler(t *testing.T) {
	// Arrange
	name, image := newImage(false)
	o := NewOperator(name, name, image)

	ctx, cancel := context.WithCancel(context.Background())

	item := randomItem()

	m, i := mockSimpleObject(name, false)
	require.NoError(t, o.RegisterHandler(m))

	m2, i2 := mockSimpleObject(name, true)
	require.NoError(t, o.RegisterHandler(m2))

	// Act
	require.NoError(t, o.Start(ctx, 0))

	err := o.ProcessItem(item)

	cancel()

	// Assert
	assert.NoError(t, err)
	assert.Len(t, i, 0)
	assert.Len(t, i2, 1)

	receivedItem := <-i2
	assert.Equal(t, item, receivedItem)

	close(i)
	close(i2)
}

func Test_Worker_SecurityEvents(t *testing.T) {
	name, image := newImage(false)
	o := NewOperator(name, name, image).(*operator)

	item := randomItem()
	item.Operation = operation.Update

	require.NoError(t, o.RegisterHandler(newMockHandler(name, func(operation.Item) error {
		return errors.Errorf("Broken")
	}, func(operation.Item) bool { return true })))

	out := fipsLogger.Capture(t, true)

	o.workqueue.Add(item)
	require.True(t, o.processNextItem())

	require.Equal(t, []string{"system-errors: Reconciliation failed"}, out.Events(t))

	for _, record := range out.EventRecords(t) {
		if record[fipsLogger.Field] != nil {
			require.Equal(t, item.Kind, record["kind"])
			require.Equal(t, item.Name, record["name"])
		}
	}
}
