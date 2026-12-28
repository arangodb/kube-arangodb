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

// Package logger provides one logger per security event category. While the fips140 feature is enabled the records are
// always written, regardless of the log levels and sampling. Otherwise they are dropped, so callers do not check it.
//
// It is separate from pkg/util/fips, which has to stay free of project imports.
package logger

import (
	"github.com/arangodb/kube-arangodb/pkg/deployment/features"
	"github.com/arangodb/kube-arangodb/pkg/logging"
)

var (
	authentication       = newLogger(logging.Global(), CategoryAuthentication)
	accessControl        = newLogger(logging.Global(), CategoryAccessControl)
	accountManagement    = newLogger(logging.Global(), CategoryAccountManagement)
	systemAccess         = newLogger(logging.Global(), CategorySystemAccess)
	configurationChanges = newLogger(logging.Global(), CategoryConfigurationChanges)
	privilegedOperations = newLogger(logging.Global(), CategoryPrivilegedOperations)
	dataAccess           = newLogger(logging.Global(), CategoryDataAccess)
	violations           = newLogger(logging.Global(), CategoryViolations)
	apiCalls             = newLogger(logging.Global(), CategoryAPICalls)
	sessionManagement    = newLogger(logging.Global(), CategorySessionManagement)
	auditLogAccess       = newLogger(logging.Global(), CategoryAuditLogAccess)
	systemErrors         = newLogger(logging.Global(), CategorySystemErrors)
)

// Enabled reports whether the security events are written
func Enabled() bool {
	return features.FIPS140().Enabled()
}

func newLogger(factory logging.Factory, category Category) logging.Logger {
	return factory.Get(Field, logging.WithGate(Enabled), logging.WithErrorMapper(logging.ErrWithoutQuery)).Str(Field, category.Classifier())
}

// Authentication returns the logger which records login, logout and token validation outcomes
func Authentication() logging.Logger {
	return authentication
}

// AccessControl returns the logger which records authorization decisions and changes of roles, policies and bindings
func AccessControl() logging.Logger {
	return accessControl
}

// AccountManagement returns the logger which records the lifecycle of users and credentials
func AccountManagement() logging.Logger {
	return accountManagement
}

// SystemAccess returns the logger which records process start, leadership and connections to the managed systems
func SystemAccess() logging.Logger {
	return systemAccess
}

// ConfigurationChanges returns the logger which records changes of the managed configuration
func ConfigurationChanges() logging.Logger {
	return configurationChanges
}

// PrivilegedOperations returns the logger which records administrative operations, like maintenance, member removal or key rotation
func PrivilegedOperations() logging.Logger {
	return privilegedOperations
}

// DataAccess returns the logger which records access to and modification of data
func DataAccess() logging.Logger {
	return dataAccess
}

// Violations returns the logger which records rejected and denied requests, including the ones rejected at a listener
func Violations() logging.Logger {
	return violations
}

// APICalls returns the logger which records API calls and their failures
func APICalls() logging.Logger {
	return apiCalls
}

// SessionManagement returns the logger which records the lifecycle of sessions
func SessionManagement() logging.Logger {
	return sessionManagement
}

// AuditLogAccess returns the logger which records access to the audit log
func AuditLogAccess() logging.Logger {
	return auditLogAccess
}

// SystemErrors returns the logger which records errors and failures, including lost connectivity between the nodes
func SystemErrors() logging.Logger {
	return systemErrors
}
