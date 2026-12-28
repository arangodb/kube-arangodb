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

package svc

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbPongV1 "github.com/arangodb/kube-arangodb/integrations/pong/v1/definition"
	pbSharedV1 "github.com/arangodb/kube-arangodb/integrations/shared/v1/definition"
	ugrpc "github.com/arangodb/kube-arangodb/pkg/util/grpc"
)

// switchPong is a pong service which can fail its calls and its health
type switchPong struct {
	pbPongV1.UnimplementedPongV1Server

	lock sync.Mutex

	err       error
	unhealthy bool

	calls atomic.Int32
}

func (p *switchPong) set(err error, unhealthy bool) {
	p.lock.Lock()
	defer p.lock.Unlock()

	p.err = err
	p.unhealthy = unhealthy
}

func (p *switchPong) Gateway(ctx context.Context, mux *runtime.ServeMux, conn *grpc.ClientConn) error {
	return nil
}

func (p *switchPong) Name() string {
	return "pong"
}

func (p *switchPong) Health(ctx context.Context) HealthState {
	p.lock.Lock()
	defer p.lock.Unlock()

	if p.unhealthy {
		return Unhealthy
	}

	return Healthy
}

func (p *switchPong) Register(registrar *grpc.Server) {
	pbPongV1.RegisterPongV1Server(registrar, p)
}

func (p *switchPong) Ping(ctx context.Context, empty *pbSharedV1.Empty) (*pbPongV1.PongV1PingResponse, error) {
	p.lock.Lock()
	defer p.lock.Unlock()

	p.calls.Add(1)

	if p.err != nil {
		return nil, p.err
	}

	return &pbPongV1.PongV1PingResponse{}, nil
}

// proxyUpstream is a running service with the health service, like a Pod of the central service
type proxyUpstream struct {
	pong *switchPong

	service Service
	stop    context.CancelFunc
	wait    func() error
}

func newProxyUpstream(t *testing.T) *proxyUpstream {
	u := &proxyUpstream{pong: &switchPong{}}

	health, err := NewHealthService(Configuration{Address: "127.0.0.1:0"}, Readiness, u.pong)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())

	// Like the sidecar does: the state of the handlers is served by the health service
	st := health.StartWithHealth(ctx, health)

	u.service = health
	u.stop = cancel
	u.wait = st.Wait

	t.Cleanup(func() {
		cancel()
		_ = st.Wait()
	})

	return u
}

// proxyUpstreams connects to the upstreams one after the other, like a Service which routes each new connection
// to the Pod which is ready
type proxyUpstreams struct {
	t *testing.T

	lock sync.Mutex

	upstreams []*proxyUpstream
	dials     int
}

func (p *proxyUpstreams) dial(_ context.Context) (*grpc.ClientConn, time.Duration, error) {
	p.lock.Lock()
	defer p.lock.Unlock()

	upstream := p.upstreams[min(p.dials, len(p.upstreams)-1)]
	p.dials++

	conn, err := upstream.service.Dial(ProxyClientOpts()...)
	if err != nil {
		return nil, 0, err
	}

	p.t.Cleanup(func() {
		_ = conn.Close()
	})

	return conn, time.Hour, nil
}

func (p *proxyUpstreams) count() int {
	p.lock.Lock()
	defer p.lock.Unlock()

	return p.dials
}

// newProxy starts the proxy in front of the upstreams and returns the pong client of the proxy
func newProxy(t *testing.T, minAge time.Duration, upstreams ...*proxyUpstream) (pbPongV1.PongV1Client, Handler, *proxyUpstreams) {
	u := &proxyUpstreams{t: t, upstreams: upstreams}

	conn := ugrpc.NewConnection(u.dial, func(in *ugrpc.ConnectionOptions) {
		in.FailureMinAge = minAge
		in.FailureDrain = 100 * time.Millisecond
	})

	opts, health := ProxyServer(conn)

	proxy, err := NewService(Configuration{Address: "127.0.0.1:0", Options: opts})
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())

	st := proxy.Start(ctx)

	t.Cleanup(func() {
		cancel()
		_ = st.Wait()
	})

	client, err := proxy.Dial()
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = client.Close()
	})

	return pbPongV1.NewPongV1Client(client), health, u
}

func ping(client pbPongV1.PongV1Client) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := client.Ping(ctx, &pbSharedV1.Empty{})

	return err
}

// Test_Proxy_Reconnect_FailedCall verifies that a call which the upstream does not answer replaces the connection,
// so the next call reaches the other upstream.
func Test_Proxy_Reconnect_FailedCall(t *testing.T) {
	for name, code := range map[string]codes.Code{
		"Unavailable":      codes.Unavailable,
		"Internal":         codes.Internal,
		"DeadlineExceeded": codes.DeadlineExceeded,
	} {
		t.Run(name, func(t *testing.T) {
			first, second := newProxyUpstream(t), newProxyUpstream(t)

			client, _, upstreams := newProxy(t, 0, first, second)

			require.NoError(t, ping(client))
			require.NoError(t, ping(client))
			require.EqualValues(t, 2, first.pong.calls.Load())
			require.Equal(t, 1, upstreams.count(), "the connection is reused")

			first.pong.set(status.Error(code, "not answering"), false)

			// The failed call is returned to the caller as it is
			require.Equal(t, code, status.Code(ping(client)))

			// And the next one goes to the other upstream
			require.NoError(t, ping(client))
			require.NoError(t, ping(client))

			require.Equal(t, 2, upstreams.count())
			require.EqualValues(t, 3, first.pong.calls.Load())
			require.EqualValues(t, 2, second.pong.calls.Load())
		})
	}
}

// Test_Proxy_Reconnect_Stopped verifies the upstream which is gone
func Test_Proxy_Reconnect_Stopped(t *testing.T) {
	first, second := newProxyUpstream(t), newProxyUpstream(t)

	client, _, upstreams := newProxy(t, 0, first, second)

	require.NoError(t, ping(client))

	first.stop()
	require.NoError(t, first.wait())

	require.Equal(t, codes.Unavailable, status.Code(ping(client)))

	require.NoError(t, ping(client))
	require.Equal(t, 2, upstreams.count())
	require.EqualValues(t, 1, second.pong.calls.Load())
}

// Test_Proxy_Reconnect_ApplicationError verifies that the answers of the upstream keep the connection
func Test_Proxy_Reconnect_ApplicationError(t *testing.T) {
	for name, err := range map[string]error{
		"PermissionDenied": status.Error(codes.PermissionDenied, "denied"),
		"Unauthenticated":  status.Error(codes.Unauthenticated, "no token"),
		"NotFound":         status.Error(codes.NotFound, "missing"),
		"InvalidArgument":  status.Error(codes.InvalidArgument, "invalid"),
		"AlreadyExists":    status.Error(codes.AlreadyExists, "exists"),
	} {
		t.Run(name, func(t *testing.T) {
			first, second := newProxyUpstream(t), newProxyUpstream(t)

			client, _, upstreams := newProxy(t, 0, first, second)

			first.pong.set(err, false)

			for i := 0; i < 5; i++ {
				require.Equal(t, status.Code(err), status.Code(ping(client)))
			}

			require.Equal(t, 1, upstreams.count())
			require.EqualValues(t, 5, first.pong.calls.Load())
			require.EqualValues(t, 0, second.pong.calls.Load())
		})
	}
}

// Test_Proxy_Reconnect_NewConnectionKept verifies that the calls to an upstream which is down do not dial each time
func Test_Proxy_Reconnect_NewConnectionKept(t *testing.T) {
	first, second := newProxyUpstream(t), newProxyUpstream(t)

	client, _, upstreams := newProxy(t, time.Hour, first, second)

	first.pong.set(status.Error(codes.Unavailable, "not answering"), false)

	for i := 0; i < 5; i++ {
		require.Equal(t, codes.Unavailable, status.Code(ping(client)))
	}

	require.Equal(t, 1, upstreams.count())
	require.EqualValues(t, 5, first.pong.calls.Load())
}

// Test_Proxy_Reconnect_HealthCheck verifies that a failed health check of the upstream always replaces the
// connection, also a new one, while the calls still succeed.
func Test_Proxy_Reconnect_HealthCheck(t *testing.T) {
	first, second := newProxyUpstream(t), newProxyUpstream(t)

	client, health, upstreams := newProxy(t, time.Hour, first, second)

	require.NoError(t, ping(client))
	require.Equal(t, Healthy, health.Health(context.Background()))
	require.Equal(t, 1, upstreams.count())

	// The upstream is not ready, but it still answers the calls
	first.pong.set(nil, true)

	require.Eventually(t, func() bool {
		return health.Health(context.Background()) == Unhealthy
	}, 5*time.Second, 50*time.Millisecond)

	// The next health check and the next call use the upstream which is ready
	require.Equal(t, Healthy, health.Health(context.Background()))
	require.Equal(t, 2, upstreams.count())

	calls := first.pong.calls.Load()

	require.NoError(t, ping(client))
	require.Equal(t, calls, first.pong.calls.Load())
	require.EqualValues(t, 1, second.pong.calls.Load())
	require.Equal(t, 2, upstreams.count())
}

// Test_Proxy_Reconnect_HealthCheckStopped verifies the health check of an upstream which is gone
func Test_Proxy_Reconnect_HealthCheckStopped(t *testing.T) {
	first, second := newProxyUpstream(t), newProxyUpstream(t)

	_, health, upstreams := newProxy(t, time.Hour, first, second)

	require.Equal(t, Healthy, health.Health(context.Background()))

	first.stop()
	require.NoError(t, first.wait())

	require.Equal(t, Unhealthy, health.Health(context.Background()))
	require.Equal(t, Healthy, health.Health(context.Background()))
	require.Equal(t, 2, upstreams.count())
}
