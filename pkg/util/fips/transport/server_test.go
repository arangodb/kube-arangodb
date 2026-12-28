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
	"crypto/x509"
	"net"
	goHttp "net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"github.com/arangodb/kube-arangodb/pkg/logging"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

// Test_Server_Handshake checks both servers: a failed handshake is logged, a closed connection and a successful one are not
func Test_Server_Handshake(t *testing.T) {
	logger := logging.Global().RegisterAndGetLogger("test-handshake", logging.Info)

	servers := map[string]func(t *testing.T) (string, *x509.Certificate){
		"HTTP": func(t *testing.T) (string, *x509.Certificate) {
			server := httptest.NewUnstartedServer(goHttp.HandlerFunc(func(goHttp.ResponseWriter, *goHttp.Request) {}))
			server.Config.ErrorLog = ServerErrorLog(logger)
			server.StartTLS()
			t.Cleanup(server.Close)

			return server.Listener.Addr().String(), server.Certificate()
		},
		"GRPC": func(t *testing.T) (string, *x509.Certificate) {
			certificates := httptest.NewUnstartedServer(nil)
			certificates.StartTLS()
			t.Cleanup(certificates.Close)

			ln, err := net.Listen("tcp", "127.0.0.1:0")
			require.NoError(t, err)

			server := grpc.NewServer(grpc.Creds(ServerTLS(&tls.Config{
				Certificates: certificates.TLS.Certificates,
				MinVersion:   tls.VersionTLS12,
			}, logger)))
			go func() {
				_ = server.Serve(ln)
			}()
			t.Cleanup(server.Stop)

			return ln.Addr().String(), certificates.Certificate()
		},
	}

	for name, start := range servers {
		t.Run(name, func(t *testing.T) {
			out := fipsLogger.Capture(t, true)
			addr, ca := start(t)

			roots := x509.NewCertPool()
			roots.AddCert(ca)

			// Accepted
			conn, err := tls.Dial("tcp", addr, &tls.Config{
				RootCAs:    roots,
				NextProtos: []string{"h2", "http/1.1"},
				MinVersion: tls.VersionTLS13,
			})
			require.NoError(t, err)
			require.NoError(t, conn.Close())

			// TCP probe
			probe, err := net.Dial("tcp", addr)
			require.NoError(t, err)
			require.NoError(t, probe.Close())

			time.Sleep(200 * time.Millisecond)
			require.Empty(t, out.Events(t))

			// Not a TLS client
			plain, err := net.Dial("tcp", addr)
			require.NoError(t, err)
			defer plain.Close()
			_, err = plain.Write([]byte("this is not a TLS client hello message"))
			require.NoError(t, err)

			require.Eventually(t, func() bool { return len(out.Events(t)) > 0 }, 5*time.Second, 10*time.Millisecond)
			require.Equal(t, []string{"violations: TLS handshake failed"}, out.Events(t))
			require.Contains(t, out.String(), plain.LocalAddr().String())
		})
	}
}
