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

package reconcile

import (
	"testing"

	"github.com/stretchr/testify/require"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

// Test_actionSecurityEvents_Known fails for a new action until it is assigned in actionSecurityEvents
func Test_actionSecurityEvents_Known(t *testing.T) {
	require.NotEmpty(t, definedActions)

	for action := range definedActions {
		_, known := actionSecurityEvents(action)
		require.True(t, known, "Action %s is not assigned to a security event category", action)
	}
}

func Test_logActionResult(t *testing.T) {
	rotate := api.Action{Type: api.ActionTypeRotateMember, MemberID: "PRMR-1", Reason: "Rotation required"}
	started := rotate
	started.StartTime = util.NewType(meta.Now())

	for name, tc := range map[string]struct {
		action      api.Action
		done, abort bool
		err         error
		events      []string
	}{
		"Started":     {action: rotate, events: []string{"privileged-operations: Operation started"}},
		"In progress": {action: started},
		"Completed":   {action: started, done: true, events: []string{"privileged-operations: Operation completed"}},
		"Aborted": {action: started, abort: true,
			events: []string{"system-errors: Action aborted", "privileged-operations: Operation aborted"}},
		"Failed": {action: started, err: errors.Errorf("Broken"),
			events: []string{"system-errors: Action failed", "privileged-operations: Operation failed"}},
		"Two categories": {action: api.Action{Type: api.ActionTypeJWTAdd}, done: true,
			events: []string{"privileged-operations: Operation completed", "account-management: Operation completed"}},
		"Bookkeeping":        {action: api.Action{Type: api.ActionTypeIdle}, done: true},
		"Bookkeeping failed": {action: api.Action{Type: api.ActionTypeIdle}, err: errors.Errorf("Broken"), events: []string{"system-errors: Action failed"}},
	} {
		t.Run(name, func(t *testing.T) {
			out := fipsLogger.Capture(t, true)

			logActionResult(logger, "example", tc.action, tc.done, tc.abort, tc.err)
			require.Equal(t, tc.events, out.Events(t))

			for _, record := range out.EventRecords(t) {
				require.Equal(t, "example", record["deployment"])
				require.Equal(t, tc.action.Type.String(), record["action"])
			}
		})
	}
}
