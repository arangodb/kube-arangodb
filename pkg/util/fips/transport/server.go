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

package transport

import (
	"crypto/tls"
	"io"
	stdLog "log"
	"net"
	goStrings "strings"

	"google.golang.org/grpc/credentials"

	"github.com/arangodb/kube-arangodb/pkg/logging"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

const (
	tlsHandshakeErrorPrefix = "http: TLS handshake error from "
	tlsHandshakeFailed      = "TLS handshake failed"
)

// ServerErrorLog returns the error log of a goHttp.Server, which reports the failed TLS handshakes only there
func ServerErrorLog(logger logging.Logger) *stdLog.Logger {
	return stdLog.New(serverErrorLog{logger: logger}, "", 0)
}

type serverErrorLog struct {
	logger logging.Logger
}

func (s serverErrorLog) Write(p []byte) (int, error) {
	msg := goStrings.TrimSpace(string(p))

	details, ok := goStrings.CutPrefix(msg, tlsHandshakeErrorPrefix)
	if !ok {
		s.logger.Str("error", msg).Warn("HTTP server error")
		return len(p), nil
	}

	peer, reason, _ := goStrings.Cut(details, ": ")
	logHandshake(s.logger, peer, reason, goStrings.HasSuffix(reason, io.EOF.Error()))

	return len(p), nil
}

// ServerTLS returns the TLS credentials of a gRPC server which log the failed handshakes
func ServerTLS(config *tls.Config, logger logging.Logger) credentials.TransportCredentials {
	return serverCredentials{TransportCredentials: credentials.NewTLS(config), logger: logger}
}

type serverCredentials struct {
	credentials.TransportCredentials

	logger logging.Logger
}

func (s serverCredentials) ServerHandshake(conn net.Conn) (net.Conn, credentials.AuthInfo, error) {
	c, info, err := s.TransportCredentials.ServerHandshake(conn)
	if err != nil {
		logHandshake(s.logger, conn.RemoteAddr().String(), err.Error(), errors.Is(err, io.EOF))
	}

	return c, info, err
}

func (s serverCredentials) Clone() credentials.TransportCredentials {
	return serverCredentials{TransportCredentials: s.TransportCredentials.Clone(), logger: s.logger}
}

func logHandshake(logger logging.Logger, peer, reason string, closed bool) {
	if closed {
		// The client only opened the connection, like the TCP probes do
		logger.Str("peer", peer).Str("reason", reason).Debug("Connection closed before the TLS handshake")
		return
	}

	fipsLogger.Violations().Str("peer", peer).Str("reason", reason).Warn(tlsHandshakeFailed)
	logger.Str("peer", peer).Str("reason", reason).Warn(tlsHandshakeFailed)
}
