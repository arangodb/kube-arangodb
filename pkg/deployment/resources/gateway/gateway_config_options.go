//
// DISCLAIMER
//
// Copyright 2024-2026 ArangoDB GmbH, Cologne, Germany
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
	goStrings "strings"
)

type ConfigOptions struct {
	MergeSlashes *bool `json:"mergeSlashes,omitempty"`

	// WebSocketsHTTP2 enables RFC 8441 Extended CONNECT on the downstream listener so WebSocket
	// upgrades can be tunneled over HTTP/2. It is still gated on a destination declaring a websocket
	// upgrade. Defaults to false.
	WebSocketsHTTP2 *bool `json:"webSocketsHTTP2,omitempty"`

	// DisableIPv6 makes the downstream listener bind the IPv4 wildcard address only. By default the
	// listener binds the IPv6 wildcard address with IPv4 compatibility, so it accepts both IPv6 and
	// IPv4 connections on a single socket. Defaults to false.
	DisableIPv6 *bool `json:"disableIPv6,omitempty"`

	// AccessLog enables the access log of the downstream listener: one line per handled request on the
	// standard output of the gateway. Defaults to false.
	AccessLog *bool `json:"accessLog,omitempty"`

	// AccessLogFormat is the format of the access log line (Envoy command operators). When empty,
	// DefaultAccessLogFormat is used.
	AccessLogFormat *string `json:"accessLogFormat,omitempty"`
}

// DefaultAccessLogFormat is the access log line used when no format is configured. It carries what is
// needed to tell why a request failed at the gateway: the response flags and code details, the upstream
// transport failure reason (TLS / connect errors) and the upstream host and cluster the request was routed
// to. The path is logged without its query string and no header values are logged, so no credentials end up
// in the log. The "access" marker tells the lines apart from the gateway's own log on the same output.
const DefaultAccessLogFormat = `[%START_TIME%] access "%REQ(:METHOD)% %PATH(NQ)% %PROTOCOL%" code=%RESPONSE_CODE% flags=%RESPONSE_FLAGS% details=%RESPONSE_CODE_DETAILS% upstream_failure="%UPSTREAM_TRANSPORT_FAILURE_REASON%" termination="%CONNECTION_TERMINATION_DETAILS%" duration_ms=%DURATION% upstream_ms=%RESPONSE_DURATION% attempts=%UPSTREAM_REQUEST_ATTEMPT_COUNT% upstream_host=%UPSTREAM_HOST% upstream_cluster=%UPSTREAM_CLUSTER% authority=%REQ(:AUTHORITY)% downstream=%DOWNSTREAM_REMOTE_ADDRESS_WITHOUT_PORT%`

func (c *ConfigOptions) Validate() error {
	return nil
}

func (c *ConfigOptions) GetMergeSlashes() bool {
	if c == nil || c.MergeSlashes == nil {
		return true
	}

	return *c.MergeSlashes
}

func (c *ConfigOptions) GetWebSocketsHTTP2() bool {
	if c == nil || c.WebSocketsHTTP2 == nil {
		return false
	}

	return *c.WebSocketsHTTP2
}

func (c *ConfigOptions) GetDisableIPv6() bool {
	if c == nil || c.DisableIPv6 == nil {
		return false
	}

	return *c.DisableIPv6
}

func (c *ConfigOptions) GetAccessLog() bool {
	if c == nil || c.AccessLog == nil {
		return false
	}

	return *c.AccessLog
}

// GetAccessLogFormat returns the access log line format, terminated with a new line: the configured one, or
// DefaultAccessLogFormat when none is set.
func (c *ConfigOptions) GetAccessLogFormat() string {
	format := DefaultAccessLogFormat

	if c != nil && c.AccessLogFormat != nil && *c.AccessLogFormat != "" {
		format = *c.AccessLogFormat
	}

	if !goStrings.HasSuffix(format, "\n") {
		format += "\n"
	}

	return format
}
