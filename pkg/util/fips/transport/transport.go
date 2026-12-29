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

// Package transport records the security events of the requests sent by the process.
package transport

import (
	"context"
	goHttp "net/http"
	"net/http/httptrace"
	"strconv"
	goStrings "strings"
	"sync"
	"time"

	"github.com/arangodb/kube-arangodb/pkg/logging"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

// request describes a request to the target
type request struct {
	// write is set if the request changes the target
	write bool

	// quiet requests repeat constantly without changing anything of interest, so only their failures are logged
	quiet bool

	// key groups the reads which fail together, see failures
	key string

	// events are the loggers of the categories the change belongs to, besides the API call
	events []logging.Logger

	fields func(l logging.Logger) logging.Logger
}

type roundTripper struct {
	parent goHttp.RoundTripper

	target   string
	classify func(req *goHttp.Request) request

	failures    *failures
	connections *connections
}

// connections keeps the addresses a host is connected at. A client which does not keep its connections open, like
// the one of the operator to ArangoDB, connects again for most of its requests, so a connection is recorded when
// the host is reached at an address for the first time, and again after the host failed, not each time.
type connections struct {
	lock sync.Mutex

	known map[string]struct{}
}

const connectionsMaxAddresses = 1024

// established stores the address of the host and returns true if it is new
func (c *connections) established(host, address string) bool {
	c.lock.Lock()
	defer c.lock.Unlock()

	key := host + " " + address

	if _, ok := c.known[key]; ok {
		return false
	}

	if len(c.known) >= connectionsMaxAddresses || c.known == nil {
		// Addresses which are gone for good are never forgotten otherwise
		c.known = map[string]struct{}{}
	}

	c.known[key] = struct{}{}

	return true
}

// failed forgets the addresses of the host, so that the next connection to it is recorded again
func (c *connections) failed(host string) {
	c.lock.Lock()
	defer c.lock.Unlock()

	for key := range c.known {
		if goStrings.HasPrefix(key, host+" ") {
			delete(c.known, key)
		}
	}
}

// failures keeps the last failure of the reads per host and request key. Reads are repeated constantly, so a host
// which is down is recorded when it starts to fail, when the kind of the failure changes and when it responds again,
// not with each read.
type failures struct {
	lock sync.Mutex

	hosts map[string]string
}

const failuresMaxHosts = 1024

// changed stores the failure of the host (empty if the read succeeded) and returns the previous one, if it differs
func (f *failures) changed(host, failure string) (string, bool) {
	f.lock.Lock()
	defer f.lock.Unlock()

	previous := f.hosts[host]
	if previous == failure {
		return previous, false
	}

	if failure == "" {
		delete(f.hosts, host)
		return previous, true
	}

	if len(f.hosts) >= failuresMaxHosts {
		// Hosts which are gone for good never succeed again
		f.hosts = map[string]string{}
	}

	if f.hosts == nil {
		f.hosts = map[string]string{}
	}

	f.hosts[host] = failure

	return previous, true
}

// RoundTrip passes the request to the parent. Changes and failures are logged, but not successful reads. Repeated
// failures of the reads from a host are logged once, see failures. The security events are written in the FIPS mode
// only, the records of the standard logger always.
func (r roundTripper) RoundTrip(req *goHttp.Request) (*goHttp.Response, error) {
	start := time.Now()

	resp, err := r.parent.RoundTrip(req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			if info.Reused {
				return
			}

			address := ""
			if info.Conn != nil {
				address = info.Conn.RemoteAddr().String()
			}

			if !r.connections.established(req.URL.Host, address) {
				return
			}

			fields := func(l logging.Logger) logging.Logger {
				return l.Str("target", r.target).Str("host", req.URL.Host).Str("address", address)
			}

			fields(fipsLogger.SystemAccess()).Info("Connection established")
			fields(logger).Debug("Connection established")
		},
	})))

	if errors.Is(err, context.Canceled) {
		return resp, err
	}

	if err != nil {
		r.connections.failed(req.URL.Host)
	}

	c := r.classify(req)

	failed := err != nil || resp.StatusCode >= goHttp.StatusBadRequest

	if failed && !c.write && err == nil && resp.StatusCode == goHttp.StatusNotFound {
		// Reads check if the object exists
		return resp, err
	}

	recovered := false

	if !c.write {
		failure := ""
		if err != nil {
			failure = "error"
		} else if failed {
			failure = strconv.Itoa(resp.StatusCode)
		}

		previous, changed := r.failures.changed(req.URL.Host+" "+c.key, failure)
		if !changed {
			return resp, err
		}

		recovered = !failed && previous != ""
	}

	if !failed && !recovered && (!c.write || c.quiet) {
		return resp, err
	}

	fields := func(l logging.Logger) logging.Logger {
		l = c.fields(l.
			Str("target", r.target).
			Str("host", req.URL.Host).
			Str("method", req.Method).
			SinceStart("duration", start))

		if err != nil {
			return l.Err(err)
		}

		return l.Int("code", resp.StatusCode)
	}

	if recovered {
		fields(fipsLogger.APICalls()).Info("Requests succeed again")
		fields(logger).Info("Requests succeed again")

		return resp, nil
	}

	if !failed {
		fields(logger).Debug("Request succeeded")
		fields(fipsLogger.APICalls()).Info("Request succeeded")
		for _, l := range c.events {
			fields(l).Info("Change applied")
		}

		return resp, nil
	}

	if c.write {
		// The caller handles the error of its change
		fields(logger).Debug("Request failed")
	} else {
		fields(logger).Warn("Requests fail")
	}

	fields(fipsLogger.APICalls()).Warn("Request failed")
	if c.write {
		for _, l := range c.events {
			fields(l).Warn("Change failed")
		}
	}

	switch {
	case err != nil:
		fields(fipsLogger.SystemErrors()).Error("Connection failed")
	case resp.StatusCode == goHttp.StatusUnauthorized || resp.StatusCode == goHttp.StatusForbidden:
		fields(fipsLogger.Violations()).Warn("Request rejected")
	case resp.StatusCode >= goHttp.StatusInternalServerError:
		fields(fipsLogger.SystemErrors()).Error("Request failed on the server")
	}

	return resp, err
}

// CloseIdleConnections keeps the function of the parent available for goHttp.Client
func (r roundTripper) CloseIdleConnections() {
	if c, ok := r.parent.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

func isWrite(req *goHttp.Request) bool {
	switch req.Method {
	case "", goHttp.MethodGet, goHttp.MethodHead, goHttp.MethodOptions:
		return false
	default:
		return true
	}
}
