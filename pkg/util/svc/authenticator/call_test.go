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

package authenticator

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	goStrings "strings"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/arangodb/kube-arangodb/pkg/deployment/features"
	"github.com/arangodb/kube-arangodb/pkg/logging"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

const (
	testService = "test.Service"
	testUnary   = "/" + testService + "/Unary"
	testStream  = "/" + testService + "/Stream"
	testToken   = "very-secret-token"
)

type authenticatorFunc func(ctx context.Context) (*Identity, error)

func (a authenticatorFunc) ValidateGRPC(ctx context.Context) (*Identity, error) {
	return a(ctx)
}

type logBuffer struct {
	lock sync.Mutex
	data bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.lock.Lock()
	defer l.lock.Unlock()

	return l.data.Write(p)
}

func (l *logBuffer) String() string {
	l.lock.Lock()
	defer l.lock.Unlock()

	return l.data.String()
}

// records returns the "<category or standard>: <message>" lines and the parsed records
func (l *logBuffer) records(t *testing.T) ([]string, []map[string]any) {
	var lines []string
	var records []map[string]any

	for _, line := range goStrings.Split(goStrings.TrimSpace(l.String()), "\n") {
		if line == "" {
			continue
		}

		var record map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &record))

		name := "standard"
		if v, ok := record[fipsLogger.Field].(string); ok {
			name = goStrings.TrimPrefix(v, fipsLogger.Prefix)
		}

		lines = append(lines, name+": "+record["message"].(string))
		records = append(records, record)
	}

	return lines, records
}

func captureLogs(t *testing.T, fips bool) *logBuffer {
	p := features.FIPS140().EnabledPointer()
	previous := *p
	*p = fips

	var out logBuffer
	logging.Global().SetRoot(zerolog.New(&out))

	t.Cleanup(func() {
		*p = previous
		logging.Global().SetRoot(zerolog.New(os.Stdout))
	})

	return &out
}

// callTestService runs one call against a server which uses the authenticator
func callTestService(t *testing.T, auth Authenticator, method string, result error) error {
	lis := bufconn.Listen(1024 * 1024)

	server := grpc.NewServer(NewInterceptorOptions(auth)...)

	unary := func(name string) grpc.MethodDesc {
		return grpc.MethodDesc{
			MethodName: name,
			Handler: func(srv any, ctx context.Context, dec func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
				var in emptypb.Empty
				if err := dec(&in); err != nil {
					return nil, err
				}

				return interceptor(ctx, &in, &grpc.UnaryServerInfo{FullMethod: method}, func(context.Context, any) (any, error) {
					return &emptypb.Empty{}, result
				})
			},
		}
	}

	parts := goStrings.Split(method, "/")
	desc := grpc.ServiceDesc{ServiceName: parts[1], HandlerType: (*any)(nil)}
	if method == testStream {
		desc.Streams = []grpc.StreamDesc{{
			StreamName:    parts[2],
			ServerStreams: true,
			Handler:       func(any, grpc.ServerStream) error { return result },
		}}
	} else {
		desc.Methods = []grpc.MethodDesc{unary(parts[2])}
	}
	server.RegisterService(&desc, struct{}{})

	go func() {
		_ = server.Serve(lis)
	}()
	defer server.Stop()

	conn, err := grpc.NewClient("passthrough:///test",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	defer conn.Close()

	ctx := metadata.AppendToOutgoingContext(t.Context(), "authorization", "bearer "+testToken)

	if method == testStream {
		stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ServerStreams: true}, method)
		require.NoError(t, err)
		require.NoError(t, stream.CloseSend())

		if err := stream.RecvMsg(&emptypb.Empty{}); !errors.Is(err, io.EOF) {
			return err
		}

		return nil
	}

	return conn.Invoke(ctx, method, &emptypb.Empty{}, &emptypb.Empty{})
}

func Test_Interceptor_Logs(t *testing.T) {
	user := authenticatorFunc(func(context.Context) (*Identity, error) {
		return &Identity{User: util.NewType("alice")}, nil
	})
	none := authenticatorFunc(func(context.Context) (*Identity, error) { return nil, nil })
	invalid := authenticatorFunc(func(context.Context) (*Identity, error) { return nil, errors.Errorf("Invalid token") })
	anonymous := authenticatorFunc(func(context.Context) (*Identity, error) {
		return &Identity{User: util.NewType(AnonymousUser)}, nil
	})

	for name, tc := range map[string]struct {
		auth   Authenticator
		method string
		result error

		code     codes.Code
		events   []string
		standard []string
		user     any
	}{
		"Accepted": {
			auth:     user,
			events:   []string{"authentication: Authentication succeeded", "api-calls: API call succeeded"},
			standard: []string{"standard: Call succeeded"},
			user:     "alice",
		},
		"Invalid credentials": {
			auth: invalid,
			code: codes.Unauthenticated,
			events: []string{"authentication: Authentication failed", "api-calls: API call failed",
				"violations: API call rejected"},
			standard: []string{"standard: Call rejected"},
		},
		"Identity required": {
			auth: Required(none),
			code: codes.Unauthenticated,
			events: []string{"authentication: Authentication failed", "api-calls: API call failed",
				"violations: API call rejected"},
			standard: []string{"standard: Call rejected"},
		},
		"Credentials not accepted": {
			auth: none,
			events: []string{"authentication: Authentication failed, the credentials are not accepted",
				"api-calls: API call succeeded"},
			standard: []string{"standard: Credentials are not accepted, the call continues without an identity",
				"standard: Call succeeded"},
		},
		"Anonymous": {
			auth:     anonymous,
			events:   []string{"authentication: Call without credentials", "api-calls: API call succeeded"},
			standard: []string{"standard: Call succeeded"},
			user:     AnonymousUser,
		},
		"Permission denied": {
			auth:   user,
			result: status.Error(codes.PermissionDenied, "Denied"),
			code:   codes.PermissionDenied,
			events: []string{"authentication: Authentication succeeded", "api-calls: API call failed",
				"violations: API call rejected"},
			standard: []string{"standard: Call rejected"},
			user:     "alice",
		},
		"Failed": {
			auth:     user,
			result:   status.Error(codes.Internal, "Broken"),
			code:     codes.Internal,
			events:   []string{"authentication: Authentication succeeded", "api-calls: API call failed"},
			standard: []string{"standard: Call failed"},
			user:     "alice",
		},
		"Listener without authentication": {
			auth:     Required(NewAlwaysAuthenticator()),
			events:   []string{"api-calls: API call succeeded"},
			standard: []string{"standard: Call succeeded"},
			user:     "",
		},
		"Token validation is public": {
			auth:     invalid,
			method:   authenticationValidateFullMethod,
			events:   []string{"api-calls: API call succeeded"},
			standard: []string{"standard: Call succeeded"},
		},
		"Health check": {
			auth:   invalid,
			method: "/grpc.health.v1.Health/Check",
		},
	} {
		t.Run(name, func(t *testing.T) {
			methods := []string{testUnary, testStream}
			if tc.method != "" {
				methods = []string{tc.method}
			}

			for _, method := range methods {
				for _, fips := range []bool{false, true} {
					out := captureLogs(t, fips)

					require.Equal(t, tc.code, status.Code(callTestService(t, tc.auth, method, tc.result)))

					expected := tc.standard
					if fips {
						expected = append(append([]string{}, tc.events...), tc.standard...)
					}

					lines, records := out.records(t)
					require.ElementsMatch(t, expected, lines)
					require.NotContains(t, out.String(), testToken)

					for _, record := range records {
						require.Equal(t, method, record["method"])
						require.Equal(t, "bufconn", record["peer"])
						require.Equal(t, tc.user, record["user"])
					}
				}
			}
		})
	}
}
