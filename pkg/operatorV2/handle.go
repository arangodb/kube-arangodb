//
// DISCLAIMER
//
// Copyright 2023-2026 ArangoDB GmbH, Cologne, Germany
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
	"cmp"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
)

type Condition struct {
	Status  bool
	Reason  string
	Message string
	Hash    string
}

func WithCondition(conditions *api.ConditionList, condition api.ConditionType, hash Hash, revision Revision, changed bool, err error) (bool, error) {
	if changed || err != nil {
		// Condition should be false
		if updateCondition(conditions, condition, false, "Not ready", "Not ready", hash.Checksum(), revision.Revision()) {
			changed = true
		}
	} else {
		if updateCondition(conditions, condition, true, "Ready", "Ready", hash.Checksum(), revision.Revision()) {
			changed = true
		}
	}

	if err == nil || IsStop(err) {
		if changed {
			err = Reconcile("Condition changed")
		}
	}

	return changed, err
}

// WithConditionChange applies the condition returned by the handler. The hash of the condition is used if the hash is empty
func WithConditionChange(conditions *api.ConditionList, condition api.ConditionType, c *Condition, hash Hash, revision Revision, changed bool, err error) (bool, error) {
	if c == nil {
		if conditions.Remove(condition) {
			changed = true
		}
	} else {
		if updateCondition(conditions, condition, c.Status, c.Reason, c.Message, cmp.Or(hash.Checksum(), c.Hash), revision.Revision()) {
			changed = true
		}
	}

	if err == nil || IsStop(err) {
		if changed {
			err = Reconcile("Condition changed")
		}
	}

	if err == nil && changed {
		err = Reconcile("Condition changed")
	}

	return changed, err
}

// updateCondition updates the condition together with its hash and revision
// Returns true when changes were made, false otherwise.
func updateCondition(conditions *api.ConditionList, condition api.ConditionType, status bool, reason, message, hash string, revision *int64) bool {
	return conditions.UpdateWithHashAndRevision(condition, status, reason, message, hash, revision)
}
