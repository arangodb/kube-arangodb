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

import (
	"bytes"
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	goStrings "strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"

	"github.com/arangodb/kube-arangodb/pkg/deployment/features"
	"github.com/arangodb/kube-arangodb/pkg/logging"
	"github.com/arangodb/kube-arangodb/pkg/util/fips"
)

// catalog repeats the platform catalog on purpose: a change of a constant has to fail here
var catalog = map[Category]string{
	CategoryAuthentication:       "arango-security-event-authentication",
	CategoryAccessControl:        "arango-security-event-access-control",
	CategoryAccountManagement:    "arango-security-event-account-management",
	CategorySystemAccess:         "arango-security-event-system-access",
	CategoryConfigurationChanges: "arango-security-event-configuration-changes",
	CategoryPrivilegedOperations: "arango-security-event-privileged-operations",
	CategoryDataAccess:           "arango-security-event-data-access",
	CategoryViolations:           "arango-security-event-violations",
	CategoryAPICalls:             "arango-security-event-api-calls",
	CategorySessionManagement:    "arango-security-event-session-management",
	CategoryAuditLogAccess:       "arango-security-event-audit-log-access",
	CategorySystemErrors:         "arango-security-event-system-errors",
	CategoryNetwork:              "arango-security-event-network",
	CategoryTimeSynchronization:  "arango-security-event-time-synchronization",
}

var loggers = map[Category]logging.Logger{
	CategoryAuthentication:       Authentication(),
	CategoryAccessControl:        AccessControl(),
	CategoryAccountManagement:    AccountManagement(),
	CategorySystemAccess:         SystemAccess(),
	CategoryConfigurationChanges: ConfigurationChanges(),
	CategoryPrivilegedOperations: PrivilegedOperations(),
	CategoryDataAccess:           DataAccess(),
	CategoryViolations:           Violations(),
	CategoryAPICalls:             APICalls(),
	CategorySessionManagement:    SessionManagement(),
	CategoryAuditLogAccess:       AuditLogAccess(),
	CategorySystemErrors:         SystemErrors(),
}

func setEnabled(t *testing.T, v bool) {
	f := features.FIPS140().EnabledPointer()

	previous := *f
	t.Cleanup(func() { *f = previous })

	*f = v
}

func Test_Catalog(t *testing.T) {
	require.Len(t, catalog, 14)

	for category, literal := range catalog {
		require.Equal(t, literal, category.Classifier())
	}
}

// Test_Enabled checks that the loggers follow the feature flag, whose default is the runtime FIPS mode
func Test_Enabled(t *testing.T) {
	setEnabled(t, false)

	cmd := &cobra.Command{}
	require.NoError(t, features.BindFlags(cmd))
	require.Equal(t, fips.Enabled(), Enabled())

	for _, v := range []bool{true, false} {
		require.NoError(t, cmd.Flags().Set(features.GetFeatureArgName(features.FIPS140().Name()), strconv.FormatBool(v)))
		require.Equal(t, v, Enabled())
	}
}

// Test_Enabled_Env checks that the environment variables passed to a sidecar enable the loggers there
func Test_Enabled_Env(t *testing.T) {
	setEnabled(t, false)
	require.Empty(t, features.EnabledEnvs(features.FIPS140()))

	setEnabled(t, true)
	envs := features.EnabledEnvs(features.FIPS140())
	require.Len(t, envs, 1)

	setEnabled(t, false)
	t.Setenv(envs[0].Name, envs[0].Value)
	require.NoError(t, features.BindFlags(&cobra.Command{}))
	require.True(t, Enabled())
}

func Test_Loggers(t *testing.T) {
	setEnabled(t, true)

	formats := map[string]func(out *bytes.Buffer) zerolog.Logger{
		"JSON": func(out *bytes.Buffer) zerolog.Logger { return zerolog.New(out) },
		"Pretty": func(out *bytes.Buffer) zerolog.Logger {
			return zerolog.New(zerolog.ConsoleWriter{Out: out, NoColor: true})
		},
	}

	// Everything except the two categories which are never emitted
	require.Len(t, loggers, 12)

	for name, format := range formats {
		t.Run(name, func(t *testing.T) {
			for category := range loggers {
				var out bytes.Buffer
				newLogger(logging.NewFactory(format(&out)), category).Str("user", "root").Info("Event %d", 1)

				require.Equal(t, 1, goStrings.Count(out.String(), "\n"))
				require.Contains(t, out.String(), "Event 1")
				require.Contains(t, out.String(), "root")

				for other, expression := range catalog {
					require.Equal(t, category == other, regexp.MustCompile(expression).Match(out.Bytes()),
						"%s matched by %s", category, other)
				}
			}
		})
	}
}

// Test_Loggers_Global checks that each exported logger carries the classifier of its category
func Test_Loggers_Global(t *testing.T) {
	setEnabled(t, true)

	var out bytes.Buffer
	logging.Global().SetRoot(zerolog.New(&out))
	t.Cleanup(func() { logging.Global().SetRoot(zerolog.New(os.Stdout)) })

	for category, l := range loggers {
		out.Reset()
		l.Info("Event")

		var record map[string]any
		require.NoError(t, json.Unmarshal(out.Bytes(), &record))
		require.Equal(t, catalog[category], record[Field])
	}
}

func Test_Loggers_IgnoreLevels(t *testing.T) {
	setEnabled(t, true)

	for _, level := range []zerolog.Level{zerolog.ErrorLevel, zerolog.Disabled} {
		var out bytes.Buffer

		factory := logging.NewFactory(zerolog.New(&out))
		standard := factory.RegisterAndGetLogger("standard", logging.Info)
		factory.Configure(logging.Config{
			Levels:   map[string]logging.Level{logging.TopicAll: logging.Level(level), Field: logging.Level(level)},
			Sampling: true,
		})
		l := newLogger(factory, CategoryAuthentication)

		standard.Info("Standard")
		require.Empty(t, out.String())

		// Repeated records are not sampled
		l.Debug("Event")
		l.Debug("Event")
		require.Equal(t, 2, goStrings.Count(out.String(), CategoryAuthentication.Classifier()))
	}
}

func Test_Loggers_Disabled(t *testing.T) {
	setEnabled(t, false)

	var out bytes.Buffer
	factory := logging.NewFactory(zerolog.New(&out))
	standard := factory.RegisterAndGetLogger("standard", logging.Info)

	newLogger(factory, CategoryViolations).Wrap(func(in *zerolog.Event) *zerolog.Event {
		require.Fail(t, "Fields of a dropped record are evaluated")
		return in
	}).Error("Event")
	require.Empty(t, out.String())

	standard.Info("Standard")

	var record map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &record))
	require.Equal(t, "Standard", record["message"])
	require.NotContains(t, record, Field)
}

// Test_Loggers_Switch checks that the feature applies to the loggers which already exist
func Test_Loggers_Switch(t *testing.T) {
	setEnabled(t, false)

	var out bytes.Buffer
	l := newLogger(logging.NewFactory(zerolog.New(&out)), CategoryAPICalls)

	l.Info("Event")
	require.Empty(t, out.String())

	setEnabled(t, true)
	l.Info("Event")
	require.Contains(t, out.String(), CategoryAPICalls.Classifier())
}
