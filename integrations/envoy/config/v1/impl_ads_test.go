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

package v1

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	pbEnvoyClusterV3 "github.com/envoyproxy/go-control-plane/envoy/config/cluster/v3"
	pbEnvoyCoreV3 "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	discoveryservice "github.com/envoyproxy/go-control-plane/envoy/service/discovery/v3"
	cachetypes "github.com/envoyproxy/go-control-plane/pkg/cache/types"
	resourcev3 "github.com/envoyproxy/go-control-plane/pkg/resource/v3"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
)

// Test_XDS_FastReload proves that a config change propagates to a connected Envoy (ADS client) near
// instantly over the stream - not on a polling/sync interval - which is the point of push mode. It starts
// the real ADS server, connects a client, then measures the time from SetSnapshot to the client receiving
// the update.
func Test_XDS_FastReload(t *testing.T) {
	h, err := New("", "", "")
	require.NoError(t, err)
	i := h.(*impl)

	// Served like the sidecar's trusted unix listener, which is how Envoy reaches the ADS server: every
	// caller is the local superuser identity.
	conn := serveADS(t, i, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	stream, err := discoveryservice.NewAggregatedDiscoveryServiceClient(conn).StreamAggregatedResources(ctx)
	require.NoError(t, err)

	node := &pbEnvoyCoreV3.Node{Id: "gtw-1"}

	// Subscribe to CDS and receive the initial (empty) snapshot.
	require.NoError(t, stream.Send(&discoveryservice.DiscoveryRequest{Node: node, TypeUrl: resourcev3.ClusterType}))

	resp1, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, "empty", resp1.GetVersionInfo())
	require.Empty(t, resp1.GetResources())

	// ACK the initial snapshot so the server will push the next version.
	require.NoError(t, stream.Send(&discoveryservice.DiscoveryRequest{
		Node:          node,
		TypeUrl:       resourcev3.ClusterType,
		VersionInfo:   resp1.GetVersionInfo(),
		ResponseNonce: resp1.GetNonce(),
	}))

	// Push a new config and measure how quickly the client receives it.
	newCluster := &pbEnvoyClusterV3.Cluster{
		Name:                 "fast_cluster",
		ConnectTimeout:       durationpb.New(time.Second),
		ClusterDiscoveryType: &pbEnvoyClusterV3.Cluster_Type{Type: pbEnvoyClusterV3.Cluster_STATIC},
	}

	start := time.Now()
	require.NoError(t, i.SetSnapshot("fast-v2", map[resourcev3.Type][]cachetypes.Resource{
		resourcev3.ClusterType: {newCluster},
	}))

	resp2, err := stream.Recv()
	elapsed := time.Since(start)
	require.NoError(t, err)

	require.Equal(t, "fast-v2", resp2.GetVersionInfo())

	// The push must reach the client near-instantly over the ADS stream, not after a sync/poll interval.
	require.Less(t, elapsed, 2*time.Second, "ADS push propagation took too long: %s", elapsed)

	t.Logf("ADS config push propagated to the client in %s", elapsed)
}

// serveADS serves the integration on a loopback listener guarded by the given authenticator (nil is the
// trusted, always-superuser authenticator of the unix listener) and returns a client connection to it.
func serveADS(t *testing.T, i *impl, auth authenticator.Authenticator) *grpc.ClientConn {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	srv := grpc.NewServer(authenticator.NewInterceptorOptions(auth)...)
	i.Register(srv)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	return conn
}

// namedUserAuthenticator authenticates every caller as an ordinary named user.
type namedUserAuthenticator struct{}

func (namedUserAuthenticator) ValidateGRPC(ctx context.Context) (*authenticator.Identity, error) {
	return &authenticator.Identity{User: util.NewType("alice")}, nil
}

// requireSentOrClosed accepts the outcome of sending on a stream the server rejects as soon as it is opened:
// the request is either sent, or finds the stream already closed by the server - which a send reports as
// io.EOF, the status itself being delivered by the next receive.
func requireSentOrClosed(t *testing.T, err error) {
	if err != nil {
		require.ErrorIs(t, err, io.EOF)
	}
}

// Test_XDS_Stream_RequiresSuperuser asserts the gateway config stream cannot be opened by an ordinary
// authenticated user: on the network listener only the operator (a superuser/server identity) may read it.
func Test_XDS_Stream_RequiresSuperuser(t *testing.T) {
	h, err := New("", "", "")
	require.NoError(t, err)

	conn := serveADS(t, h.(*impl), namedUserAuthenticator{})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	t.Run("State of the world stream", func(t *testing.T) {
		stream, err := discoveryservice.NewAggregatedDiscoveryServiceClient(conn).StreamAggregatedResources(ctx)
		require.NoError(t, err)

		requireSentOrClosed(t, stream.Send(&discoveryservice.DiscoveryRequest{Node: &pbEnvoyCoreV3.Node{Id: "intruder"}, TypeUrl: resourcev3.ClusterType}))

		_, err = stream.Recv()
		require.Error(t, err)
		require.Equal(t, codes.PermissionDenied, status.Code(err))
	})

	t.Run("Delta stream", func(t *testing.T) {
		stream, err := discoveryservice.NewAggregatedDiscoveryServiceClient(conn).DeltaAggregatedResources(ctx)
		require.NoError(t, err)

		requireSentOrClosed(t, stream.Send(&discoveryservice.DeltaDiscoveryRequest{Node: &pbEnvoyCoreV3.Node{Id: "intruder"}, TypeUrl: resourcev3.ClusterType}))

		_, err = stream.Recv()
		require.Error(t, err)
		require.Equal(t, codes.PermissionDenied, status.Code(err))
	})
}
