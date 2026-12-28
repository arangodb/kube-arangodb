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

package logger

// Category is a security event category of the platform-wide classifier catalog
type Category string

const (
	// Prefix starts every security event classifier
	Prefix = "arango-security-event-"

	// Field is the log field which holds the classifier
	Field = "security-event"
)

// The suffixes are fixed by the platform catalog, log filters at the boundary depend on the exact values.
const (
	CategoryAuthentication       Category = "authentication"
	CategoryAccessControl        Category = "access-control"
	CategoryAccountManagement    Category = "account-management"
	CategorySystemAccess         Category = "system-access"
	CategoryConfigurationChanges Category = "configuration-changes"
	CategoryPrivilegedOperations Category = "privileged-operations"
	CategoryDataAccess           Category = "data-access"
	CategoryViolations           Category = "violations"
	CategoryAPICalls             Category = "api-calls"
	CategorySessionManagement    Category = "session-management"
	CategoryAuditLogAccess       Category = "audit-log-access"
	CategorySystemErrors         Category = "system-errors"

	// CategoryNetwork is part of the catalog but never emitted: network events which the process observes are
	// recorded as CategoryViolations or CategorySystemErrors
	CategoryNetwork Category = "network"
	// CategoryTimeSynchronization is part of the catalog but never emitted: it is not observable from a container
	CategoryTimeSynchronization Category = "time-synchronization"
)

// Classifier returns the literal which marks the log records of the category. It is also the filter expression.
func (c Category) Classifier() string {
	return Prefix + string(c)
}
