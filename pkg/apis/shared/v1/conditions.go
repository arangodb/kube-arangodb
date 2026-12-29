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

package v1

import (
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/arangodb/kube-arangodb/pkg/util"
)

// ConditionType is a strongly typed condition name
type ConditionType string

func (c ConditionType) String() string {
	return string(c)
}

// Condition represents one current condition of a deployment or deployment member.
// A condition might not show up if it is not happening.
// For example, if a cluster is not upgrading, the Upgrading condition would not show up.
type Condition struct {
	// Type of  condition.
	Type ConditionType `json:"type"`
	// Status of the condition, one of True, False, Unknown.
	Status core.ConditionStatus `json:"status"`
	// The last time this condition was updated.
	LastUpdateTime meta.Time `json:"lastUpdateTime,omitempty"`
	// Last time the condition transitioned from one status to another.
	LastTransitionTime meta.Time `json:"lastTransitionTime,omitempty"`
	// The reason for the condition's last transition.
	Reason string `json:"reason,omitempty"`
	// A human readable message indicating details about the transition.
	Message string `json:"message,omitempty"`
	// Hash keep propagation hash id, for example checksum of secret
	Hash string `json:"hash,omitempty"`
	// Revision keeps the generation from the metadata of the object for which the condition was evaluated
	Revision *int64 `json:"revision,omitempty"`
	// Params keeps additional params for the condition
	Params ConditionParams `json:"params,omitempty"`
}

func (c Condition) IsTrue() bool {
	return c.Status == core.ConditionTrue
}

// Equal checks for equality
func (c Condition) Equal(other Condition) bool {
	return c.Type == other.Type &&
		c.Status == other.Status &&
		c.Params.Equal(other.Params) &&
		util.TimeCompareEqual(c.LastUpdateTime, other.LastUpdateTime) &&
		util.TimeCompareEqual(c.LastTransitionTime, other.LastTransitionTime) &&
		c.Reason == other.Reason &&
		c.Message == other.Message &&
		c.Hash == other.Hash &&
		ptr.Equal(c.Revision, other.Revision)
}

// ConditionList is a list of conditions.
// Each type is allowed only once.
type ConditionList []Condition

// Equal checks for equality
func (list ConditionList) Equal(other ConditionList) bool {
	if len(list) != len(other) {
		return false
	}

	for i := 0; i < len(list); i++ {
		c, found := other.Get(list[i].Type)
		if !found {
			return false
		}

		if !list[i].Equal(c) {
			return false
		}
	}

	return true
}

// IsTrue return true when a condition with given type exists and its status is `True`.
func (list ConditionList) IsTrue(conditionType ConditionType) bool {
	c, found := list.Get(conditionType)
	return found && c.IsTrue()
}

// Hash return hash of the Condition. Empty string if ConditionType not found
func (list ConditionList) Hash(conditionType ConditionType) string {
	c, found := list.Get(conditionType)
	if found {
		return c.Hash
	}
	return ""
}

// Check create a condition checker.
func (list ConditionList) Check(conditionType ConditionType) ConditionCheck {
	c, ok := list.Get(conditionType)

	return conditionCheck{
		condition: c,
		exists:    ok,
	}
}

// Get a condition by type.
// Returns true if found, false if not found.
func (list ConditionList) Get(conditionType ConditionType) (Condition, bool) {
	// Covers nil and empty lists
	if len(list) == 0 {
		return Condition{}, false
	}

	for _, x := range list {
		if x.Type == conditionType {
			return x, true
		}
	}
	// Not found
	return Condition{}, false
}

// Touch update condition LastUpdateTime if condition exists
func (list *ConditionList) Touch(conditionType ConditionType) bool {
	src := *list
	for i, x := range src {
		if x.Type == conditionType {
			src[i].LastUpdateTime = meta.Now()
			return true
		}
	}

	return false
}

func (list ConditionList) Index(conditionType ConditionType) int {
	for i, x := range list {
		if x.Type == conditionType {
			return i
		}
	}

	return -1
}

func (list *ConditionList) update(conditionType ConditionType, status bool, reason, message, hash string, revision *int64) bool {
	src := *list
	statusX := core.ConditionFalse
	if status {
		statusX = core.ConditionTrue
	}

	index := list.Index(conditionType)

	if index == -1 {
		// Not found
		now := meta.Now()
		*list = append(src, Condition{
			Type:               conditionType,
			LastUpdateTime:     now,
			LastTransitionTime: now,
			Status:             statusX,
			Reason:             reason,
			Message:            message,
			Hash:               hash,
			Revision:           revision,
		})
		return true
	}

	if src[index].Status != statusX {
		// Transition to another status
		src[index].Status = statusX
		now := meta.Now()
		src[index].LastTransitionTime = now
		src[index].LastUpdateTime = now
		src[index].Reason = reason
		src[index].Message = message
		src[index].Hash = hash
		src[index].Revision = revision
	} else if src[index].Reason != reason || src[index].Message != message || src[index].Hash != hash || !ptr.Equal(src[index].Revision, revision) {
		src[index].LastUpdateTime = meta.Now()
		src[index].Reason = reason
		src[index].Message = message
		src[index].Hash = hash
		src[index].Revision = revision
	} else {
		return false
	}
	return true
}

// Update the condition, replacing an old condition with same type (if any)
// Returns true when changes were made, false otherwise.
func (list *ConditionList) Update(conditionType ConditionType, status bool, reason, message string) bool {
	return list.update(conditionType, status, reason, message, "", nil)
}

// UpdateWithHash updates the condition, replacing an old condition with same type (if any)
// Returns true when changes were made, false otherwise.
func (list *ConditionList) UpdateWithHash(conditionType ConditionType, status bool, reason, message, hash string) bool {
	return list.update(conditionType, status, reason, message, hash, nil)
}

// UpdateWithRevision updates the condition, replacing an old condition with same type (if any)
// Returns true when changes were made, false otherwise.
func (list *ConditionList) UpdateWithRevision(conditionType ConditionType, status bool, reason, message string, revision *int64) bool {
	return list.update(conditionType, status, reason, message, "", revision)
}

// UpdateWithHashAndRevision updates the condition, replacing an old condition with same type (if any)
// Returns true when changes were made, false otherwise.
func (list *ConditionList) UpdateWithHashAndRevision(conditionType ConditionType, status bool, reason, message, hash string, revision *int64) bool {
	return list.update(conditionType, status, reason, message, hash, revision)
}

// Remove the condition with given type.
// Returns true if removed, or false if not found.
func (list *ConditionList) Remove(conditionType ConditionType) bool {
	src := *list
	for i, x := range src {
		if x.Type == conditionType {
			*list = append(src[:i], src[i+1:]...)
			return true
		}
	}
	// Not found
	return false
}
