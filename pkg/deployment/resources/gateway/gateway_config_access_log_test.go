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

package gateway

import (
	goHttp "net/http"
	"testing"

	pbEnvoyAccessLogV3 "github.com/envoyproxy/go-control-plane/envoy/config/accesslog/v3"
	pbEnvoyListenerV3 "github.com/envoyproxy/go-control-plane/envoy/config/listener/v3"
	streamAccessLogApi "github.com/envoyproxy/go-control-plane/envoy/extensions/access_loggers/stream/v3"
	httpConnectionManagerAPI "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/network/http_connection_manager/v3"
	"github.com/stretchr/testify/require"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	"github.com/arangodb/kube-arangodb/pkg/util"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

// routedConnectionManagers returns the HTTP connection managers of the listener which serve the routes (the
// "default" route configuration), skipping the plain HTTP to HTTPS redirect one.
func routedConnectionManagers(t *testing.T, listener *pbEnvoyListenerV3.Listener) []*httpConnectionManagerAPI.HttpConnectionManager {
	chains := listener.GetFilterChains()
	if c := listener.GetDefaultFilterChain(); c != nil {
		chains = append(chains, c)
	}

	var r []*httpConnectionManagerAPI.HttpConnectionManager

	for _, chain := range chains {
		for _, filter := range chain.GetFilters() {
			var hcm httpConnectionManagerAPI.HttpConnectionManager
			if err := filter.GetTypedConfig().UnmarshalTo(&hcm); err != nil {
				continue
			}

			if hcm.GetRouteConfig().GetName() == "default" {
				r = append(r, &hcm)
			}
		}
	}

	require.NotEmpty(t, r)

	return r
}

// Test_GatewayConfig_AccessLog checks the access log of the downstream listener, in both forms the listener
// is delivered in: the static bootstrap and the dynamic (LDS) resource.
func Test_GatewayConfig_AccessLog(t *testing.T) {
	type testCase struct {
		options *ConfigOptions

		// format is the expected format of the access log line, empty when no access log is expected
		format string
	}

	testCases := map[string]testCase{
		"No options": {},
		"Unset": {
			options: &ConfigOptions{},
		},
		"Disabled": {
			options: &ConfigOptions{AccessLog: util.NewType(false), AccessLogFormat: util.NewType("%RESPONSE_CODE%")},
		},
		"Enabled": {
			options: &ConfigOptions{AccessLog: util.NewType(true)},
			format:  api.DeploymentSpecGatewayLogsAccessDefaultFormat + "\n",
		},
		"Enabled with an empty format": {
			options: &ConfigOptions{AccessLog: util.NewType(true), AccessLogFormat: util.NewType("")},
			format:  api.DeploymentSpecGatewayLogsAccessDefaultFormat + "\n",
		},
		"Enabled with a format": {
			options: &ConfigOptions{AccessLog: util.NewType(true), AccessLogFormat: util.NewType("%REQ(:METHOD)% %RESPONSE_CODE%")},
			format:  "%REQ(:METHOD)% %RESPONSE_CODE%\n",
		},
		"Enabled with a format ending with a new line": {
			options: &ConfigOptions{AccessLog: util.NewType(true), AccessLogFormat: util.NewType("%RESPONSE_CODE%\n")},
			format:  "%RESPONSE_CODE%\n",
		},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			cfg := Config{
				DefaultDestination: ConfigDestination{
					Targets: []ConfigDestinationTarget{
						ConfigDestinationTargetEndpoint{
							Host: "127.0.0.1",
							Port: 12345,
						},
					},
				},
				Options: tc.options,
			}

			check := func(t *testing.T, listener *pbEnvoyListenerV3.Listener) {
				for _, hcm := range routedConnectionManagers(t, listener) {
					if tc.format == "" {
						require.Empty(t, hcm.GetAccessLog())
						continue
					}

					require.Len(t, hcm.GetAccessLog(), 1)
					require.Equal(t, "envoy.access_loggers.stdout", hcm.GetAccessLog()[0].GetName())

					var stdout streamAccessLogApi.StdoutAccessLog
					require.NoError(t, hcm.GetAccessLog()[0].GetTypedConfig().UnmarshalTo(&stdout))
					require.Equal(t, tc.format, stdout.GetLogFormat().GetTextFormatSource().GetInlineString())
				}
			}

			t.Run("Static", func(t *testing.T) {
				b, err := cfg.Render()
				require.NoError(t, err)

				listeners := b.GetStaticResources().GetListeners()
				require.Len(t, listeners, 1)

				check(t, listeners[0])
			})

			t.Run("Dynamic", func(t *testing.T) {
				lds, err := cfg.RenderLDS()
				require.NoError(t, err)
				require.Len(t, lds.GetResources(), 1)

				var listener pbEnvoyListenerV3.Listener
				require.NoError(t, lds.GetResources()[0].UnmarshalTo(&listener))

				check(t, &listener)
			})
		})
	}
}

// matches evaluates the access log filter for the response code
func matches(t *testing.T, filter *pbEnvoyAccessLogV3.AccessLogFilter, code uint32) bool {
	if or := filter.GetOrFilter(); or != nil {
		for _, f := range or.GetFilters() {
			if matches(t, f, code) {
				return true
			}
		}

		return false
	}

	comparison := filter.GetStatusCodeFilter().GetComparison()
	require.NotEmpty(t, comparison.GetValue().GetRuntimeKey())

	switch value := comparison.GetValue().GetDefaultValue(); comparison.GetOp() {
	case pbEnvoyAccessLogV3.ComparisonFilter_EQ:
		return code == value
	case pbEnvoyAccessLogV3.ComparisonFilter_GE:
		return code >= value
	default:
		return code <= value
	}
}

func Test_GatewayConfig_SecurityEvents(t *testing.T) {
	for _, accessLog := range []bool{false, true} {
		loggers, err := Config{Options: &ConfigOptions{
			AccessLog:       util.NewType(accessLog),
			AccessLogFormat: util.NewType("%RESPONSE_CODE%"),
			SecurityEvents:  util.NewType(true),
		}}.RenderAccessLog()
		require.NoError(t, err)

		for code := uint32(0); code < 600; code++ {
			expected := fipsLogger.CategoryAPICalls

			switch code {
			case goHttp.StatusUnauthorized:
				expected = fipsLogger.CategoryAuthentication
			case goHttp.StatusForbidden:
				expected = fipsLogger.CategoryViolations
			}

			var formats []string
			for _, l := range loggers {
				require.NoError(t, l.ValidateAll())

				if matches(t, l.GetFilter(), code) {
					var stdout streamAccessLogApi.StdoutAccessLog
					require.NoError(t, l.GetTypedConfig().UnmarshalTo(&stdout))
					formats = append(formats, stdout.GetLogFormat().GetTextFormatSource().GetInlineString())
				}
			}

			require.Equal(t, []string{"security-event=" + expected.Classifier() + " %RESPONSE_CODE%\n"}, formats, "code %d", code)
		}
	}
}

func Test_AccessLogFormatWithoutQuery(t *testing.T) {
	for in, expected := range map[string]string{
		"": "",
		api.DeploymentSpecGatewayLogsAccessDefaultFormat: api.DeploymentSpecGatewayLogsAccessDefaultFormat,

		// Operators which write the path with its query
		"%REQ(:PATH)%":                          "%PATH(NQ:PATH)%",
		"%REQ(:path)%":                          "%PATH(NQ:PATH)%",
		"%REQ(:PATH):64%":                       "%PATH(NQ:PATH):64%",
		"%REQ(:PATH?X-ENVOY-ORIGINAL-PATH)%":    "%PATH(NQ:PATH)%",
		"%REQ(X-ENVOY-ORIGINAL-PATH?:PATH)%":    "%PATH(NQ:ORIG_OR_PATH)%",
		"%REQ(x-envoy-original-path?:path):32%": "%PATH(NQ:ORIG_OR_PATH):32%",
		"%REQ(X-ENVOY-ORIGINAL-PATH)%":          "%PATH(NQ:ORIG)%",
		"%REQ(X-ENVOY-ORIGINAL-PATH?X-OTHER)%":  "%PATH(NQ:ORIG)%",
		"%REQ(X-OTHER?:PATH)%":                  "%PATH(NQ:PATH)%",
		"%REQ(X-OTHER?X-ENVOY-ORIGINAL-PATH)%":  "%PATH(NQ:ORIG)%",
		"%PATH%":                                "%PATH(NQ)%",
		"%PATH(WQ)%":                            "%PATH(NQ)%",
		"%PATH(WQ:PATH)%":                       "%PATH(NQ:PATH)%",
		"%PATH(WQ:ORIG):16%":                    "%PATH(NQ:ORIG):16%",
		"%PATH(:ORIG_OR_PATH)%":                 "%PATH(NQ:ORIG_OR_PATH)%",
		"%QUERY_PARAM(code)%":                   "-",
		"%QUERY_PARAM(code):8%":                 "-",

		// Operators which do not
		"%PATH(NQ)%":                       "%PATH(NQ)%",
		"%PATH(NQ:PATH):16%":               "%PATH(NQ:PATH):16%",
		"%REQ(:METHOD)% %REQ(:AUTHORITY)%": "%REQ(:METHOD)% %REQ(:AUTHORITY)%",
		"%REQ(X-PATH?USER-AGENT):10%":      "%REQ(X-PATH?USER-AGENT):10%",
		"%REQ_WITHOUT_QUERY(:PATH)%":       "%REQ_WITHOUT_QUERY(:PATH)%",
		"%RESPONSE_CODE% %PROTOCOL%":       "%RESPONSE_CODE% %PROTOCOL%",
		"%UPSTREAM_HOST% path=PATH 100%":   "%UPSTREAM_HOST% path=PATH 100%",

		`[%START_TIME%] "%REQ(:METHOD)% %REQ(X-ENVOY-ORIGINAL-PATH?:PATH)% %PROTOCOL%" %RESPONSE_CODE% code=%QUERY_PARAM(code)% %PATH%`: `[%START_TIME%] "%REQ(:METHOD)% %PATH(NQ:ORIG_OR_PATH)% %PROTOCOL%" %RESPONSE_CODE% code=- %PATH(NQ)%`,
	} {
		t.Run(in, func(t *testing.T) {
			out := AccessLogFormatWithoutQuery(in)

			require.Equal(t, expected, out)
			require.Equal(t, out, AccessLogFormatWithoutQuery(out), "The result is stable")
		})
	}
}

func Test_GatewayConfig_SecurityEvents_WithoutQuery(t *testing.T) {
	options := &ConfigOptions{
		AccessLog:       util.NewType(true),
		AccessLogFormat: util.NewType("%REQ(:METHOD)% %REQ(X-ENVOY-ORIGINAL-PATH?:PATH)% %QUERY_PARAM(code)%"),
	}

	formats := func() []string {
		loggers, err := Config{Options: options}.RenderAccessLog()
		require.NoError(t, err)

		var r []string
		for _, l := range loggers {
			var stdout streamAccessLogApi.StdoutAccessLog
			require.NoError(t, l.GetTypedConfig().UnmarshalTo(&stdout))
			r = append(r, stdout.GetLogFormat().GetTextFormatSource().GetInlineString())
		}

		return r
	}

	// The access log alone is written as configured
	require.Equal(t, []string{"%REQ(:METHOD)% %REQ(X-ENVOY-ORIGINAL-PATH?:PATH)% %QUERY_PARAM(code)%\n"}, formats())

	options.SecurityEvents = util.NewType(true)

	events := formats()
	require.Len(t, events, 3)

	for _, format := range events {
		require.Regexp(t, `^security-event=[a-z-]+ %REQ\(:METHOD\)% %PATH\(NQ:ORIG_OR_PATH\)% -\n$`, format)
	}
}
