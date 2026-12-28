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
	"fmt"
	goHttp "net/http"
	"sort"
	"time"

	pbEnvoyAccessLogV3 "github.com/envoyproxy/go-control-plane/envoy/config/accesslog/v3"
	pbEnvoyBootstrapV3 "github.com/envoyproxy/go-control-plane/envoy/config/bootstrap/v3"
	pbEnvoyClusterV3 "github.com/envoyproxy/go-control-plane/envoy/config/cluster/v3"
	pbEnvoyCoreV3 "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	pbEnvoyEndpointV3 "github.com/envoyproxy/go-control-plane/envoy/config/endpoint/v3"
	pbEnvoyListenerV3 "github.com/envoyproxy/go-control-plane/envoy/config/listener/v3"
	pbEnvoyRouteV3 "github.com/envoyproxy/go-control-plane/envoy/config/route/v3"
	streamAccessLogApi "github.com/envoyproxy/go-control-plane/envoy/extensions/access_loggers/stream/v3"
	httpFilterAuthzApi "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/http/ext_authz/v3"
	routerAPI "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/http/router/v3"
	tlsInspectorApi "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/listener/tls_inspector/v3"
	httpConnectionManagerAPI "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/network/http_connection_manager/v3"
	upstreamHttpApi "github.com/envoyproxy/go-control-plane/envoy/extensions/upstreams/http/v3"
	discoveryApi "github.com/envoyproxy/go-control-plane/envoy/service/discovery/v3"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
	"github.com/arangodb/kube-arangodb/pkg/util"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
	ugrpc "github.com/arangodb/kube-arangodb/pkg/util/grpc"
)

const (
	// NodeCluster and NodeID identify the gateway's Envoy node. Envoy requires a node identity
	// whenever the config uses SDS; the values only need to be non-empty.
	NodeCluster = "arangodb"
	NodeID      = "arangodb"

	// adminHost and adminPort are the loopback endpoint Envoy binds its admin interface to in every
	// gateway bootstrap (both filesystem and ADS/push). The integration sidecar's activity collector
	// scrapes this endpoint for per-route upstream stats, so both bootstraps must expose it.
	adminHost = "127.0.0.1"
	adminPort = 9901

	// listenerAddressIPv6 and listenerAddressIPv4 are the wildcard addresses the downstream listener
	// binds: the IPv6 one (with IPv4 compatibility) by default, the IPv4 one when IPv6 is disabled.
	listenerAddressIPv6 = "::"
	listenerAddressIPv4 = "0.0.0.0"
)

// RenderAccessLog returns the access loggers of the downstream HTTP connection managers, writing one line per
// handled request, in the configured format, to the standard output of the gateway.
func (c Config) RenderAccessLog() ([]*pbEnvoyAccessLogV3.AccessLog, error) {
	if c.Options.GetSecurityEvents() {
		return c.renderSecurityEvents()
	}

	if !c.Options.GetAccessLog() {
		return nil, nil
	}

	accessLog, err := renderStdoutAccessLog(c.Options.GetAccessLogFormat(), nil)
	if err != nil {
		return nil, err
	}

	return []*pbEnvoyAccessLogV3.AccessLog{accessLog}, nil
}

// renderSecurityEvents returns one logger per security event category. The filters are exclusive and cover all
// response codes, so each request is logged once.
func (c Config) renderSecurityEvents() ([]*pbEnvoyAccessLogV3.AccessLog, error) {
	var r []*pbEnvoyAccessLogV3.AccessLog

	for _, event := range []struct {
		category fipsLogger.Category
		filter   *pbEnvoyAccessLogV3.AccessLogFilter
	}{
		{
			category: fipsLogger.CategoryAuthentication,
			filter:   statusCodeFilter(pbEnvoyAccessLogV3.ComparisonFilter_EQ, goHttp.StatusUnauthorized),
		},
		{
			category: fipsLogger.CategoryViolations,
			filter:   statusCodeFilter(pbEnvoyAccessLogV3.ComparisonFilter_EQ, goHttp.StatusForbidden),
		},
		{
			category: fipsLogger.CategoryAPICalls,
			filter: &pbEnvoyAccessLogV3.AccessLogFilter{
				FilterSpecifier: &pbEnvoyAccessLogV3.AccessLogFilter_OrFilter{
					OrFilter: &pbEnvoyAccessLogV3.OrFilter{
						Filters: []*pbEnvoyAccessLogV3.AccessLogFilter{
							statusCodeFilter(pbEnvoyAccessLogV3.ComparisonFilter_LE, goHttp.StatusUnauthorized-1),
							statusCodeFilter(pbEnvoyAccessLogV3.ComparisonFilter_EQ, goHttp.StatusPaymentRequired),
							statusCodeFilter(pbEnvoyAccessLogV3.ComparisonFilter_GE, goHttp.StatusForbidden+1),
						},
					},
				},
			},
		},
	} {
		// Always in the default format, also if the access log has its own: that one can write the query of the
		// request, which carries the authorization code of the OpenID callback
		accessLog, err := renderStdoutAccessLog(fmt.Sprintf("%s=%s %s\n", fipsLogger.Field, event.category.Classifier(), api.DeploymentSpecGatewayLogsAccessDefaultFormat), event.filter)
		if err != nil {
			return nil, err
		}

		r = append(r, accessLog)
	}

	return r, nil
}

func statusCodeFilter(op pbEnvoyAccessLogV3.ComparisonFilter_Op, code uint32) *pbEnvoyAccessLogV3.AccessLogFilter {
	return &pbEnvoyAccessLogV3.AccessLogFilter{
		FilterSpecifier: &pbEnvoyAccessLogV3.AccessLogFilter_StatusCodeFilter{
			StatusCodeFilter: &pbEnvoyAccessLogV3.StatusCodeFilter{
				Comparison: &pbEnvoyAccessLogV3.ComparisonFilter{
					Op: op,
					Value: &pbEnvoyCoreV3.RuntimeUInt32{
						DefaultValue: code,
						// Required by Envoy, the runtime does not define it
						RuntimeKey: "gateway.security_events.status_code",
					},
				},
			},
		},
	}
}

func renderStdoutAccessLog(format string, filter *pbEnvoyAccessLogV3.AccessLogFilter) (*pbEnvoyAccessLogV3.AccessLog, error) {
	cfg, err := anypb.New(&streamAccessLogApi.StdoutAccessLog{
		AccessLogFormat: &streamAccessLogApi.StdoutAccessLog_LogFormat{
			LogFormat: &pbEnvoyCoreV3.SubstitutionFormatString{
				Format: &pbEnvoyCoreV3.SubstitutionFormatString_TextFormatSource{
					TextFormatSource: &pbEnvoyCoreV3.DataSource{
						Specifier: &pbEnvoyCoreV3.DataSource_InlineString{
							InlineString: format,
						},
					},
				},
			},
		},
	})
	if err != nil {
		return nil, errors.Wrapf(err, "Unable to create access log configuration")
	}

	return &pbEnvoyAccessLogV3.AccessLog{
		Name:   "envoy.access_loggers.stdout",
		Filter: filter,
		ConfigType: &pbEnvoyAccessLogV3.AccessLog_TypedConfig{
			TypedConfig: cfg,
		},
	}, nil
}

// adminInterface returns the Envoy admin configuration bound to the loopback admin endpoint. Both the
// static (filesystem) and ADS (push) bootstraps include it so the co-located activity collector can scrape
// per-route upstream stats; without it the collector has nothing to read.
func adminInterface() *pbEnvoyBootstrapV3.Admin {
	return &pbEnvoyBootstrapV3.Admin{
		Address: &pbEnvoyCoreV3.Address{
			Address: &pbEnvoyCoreV3.Address_SocketAddress{
				SocketAddress: &pbEnvoyCoreV3.SocketAddress{
					Address:       adminHost,
					PortSpecifier: &pbEnvoyCoreV3.SocketAddress_PortValue{PortValue: adminPort},
				},
			},
		},
	}
}

type Config struct {
	DefaultDestination ConfigDestination `json:"defaultDestination,omitempty"`

	Destinations ConfigDestinations `json:"destinations,omitempty"`

	DefaultTLS *ConfigTLS `json:"defaultTLS,omitempty"`

	IntegrationSidecar ConfigDestinationTarget `json:"integrationSidecar,omitempty"`

	SNI ConfigSNIList `json:"sni,omitempty"`

	Options *ConfigOptions `json:"options,omitempty"`
}

func (c Config) Validate() error {
	return errors.Errors(
		shared.PrefixResourceErrors("defaultDestination", c.DefaultDestination.Validate()),
		shared.ValidateOptionalInterfacePath("integrationSidecar", c.IntegrationSidecar),
		shared.PrefixResourceErrors("destinations", c.Destinations.Validate()),
		shared.PrefixResourceErrors("sni", c.SNI.Validate()),
	)
}

func (c Config) RenderYAML() ([]byte, string, *pbEnvoyBootstrapV3.Bootstrap, error) {
	cfg, err := c.Render()
	if err != nil {
		return nil, "", nil, err
	}

	data, err := ugrpc.MarshalYAML(cfg, ugrpc.WithUseProtoNames(true))
	if err != nil {
		return nil, "", nil, err
	}
	return data, util.SHA256(data), cfg, nil
}

func (c Config) RenderCDSYAML() ([]byte, string, *discoveryApi.DiscoveryResponse, error) {
	cfg, err := c.RenderCDS()
	if err != nil {
		return nil, "", nil, err
	}

	data, err := ugrpc.MarshalYAML(cfg, ugrpc.WithUseProtoNames(true))
	if err != nil {
		return nil, "", nil, err
	}
	return data, util.SHA256(data), cfg, nil
}

func (c Config) RenderLDSYAML() ([]byte, string, *discoveryApi.DiscoveryResponse, error) {
	cfg, err := c.RenderLDS()
	if err != nil {
		return nil, "", nil, err
	}

	data, err := ugrpc.MarshalYAML(cfg, ugrpc.WithUseProtoNames(true))
	if err != nil {
		return nil, "", nil, err
	}
	return data, util.SHA256(data), cfg, nil
}

func (c Config) RenderCDS() (*discoveryApi.DiscoveryResponse, error) {
	if err := c.Validate(); err != nil {
		return nil, errors.Wrapf(err, "Validation failed")
	}

	clusters, err := c.RenderClusters()
	if err != nil {
		return nil, errors.Wrapf(err, "Unable to render clusters")
	}

	return DynamicConfigResponse(clusters...)
}

func (c Config) RenderLDS() (*discoveryApi.DiscoveryResponse, error) {
	if err := c.Validate(); err != nil {
		return nil, errors.Wrapf(err, "Validation failed")
	}

	listener, err := c.RenderListener()
	if err != nil {
		return nil, errors.Wrapf(err, "Unable to render listener")
	}

	return DynamicConfigResponse(listener)
}

func (c Config) Render() (*pbEnvoyBootstrapV3.Bootstrap, error) {
	if err := c.Validate(); err != nil {
		return nil, errors.Wrapf(err, "Validation failed")
	}

	clusters, err := c.RenderClusters()
	if err != nil {
		return nil, errors.Wrapf(err, "Unable to render clusters")
	}

	listener, err := c.RenderListener()
	if err != nil {
		return nil, errors.Wrapf(err, "Unable to render listener")
	}

	return &pbEnvoyBootstrapV3.Bootstrap{
		// Node identity is required by Envoy whenever the config uses SDS (the listener's
		// tls_certificate_sds_secret_configs); without it Envoy fails to initialize with
		// "TlsCertificateSdsApi: node 'id' and 'cluster' are required". The static bootstrap serves a
		// single gateway instance, so constant values suffice.
		Node: &pbEnvoyCoreV3.Node{
			Id:      NodeID,
			Cluster: NodeCluster,
		},
		Admin: adminInterface(),
		StaticResources: &pbEnvoyBootstrapV3.Bootstrap_StaticResources{
			Listeners: []*pbEnvoyListenerV3.Listener{
				listener,
			},
			Clusters: clusters,
		},
	}, nil
}

func (c Config) RenderClusters() ([]*pbEnvoyClusterV3.Cluster, error) {
	def, err := c.DefaultDestination.RenderCluster("default", c.Options)
	if err != nil {
		return nil, err
	}
	clusters := []*pbEnvoyClusterV3.Cluster{
		def,
	}

	if i := c.IntegrationSidecar; i != nil {
		hpo, err := anypb.New(&upstreamHttpApi.HttpProtocolOptions{
			UpstreamProtocolOptions: &upstreamHttpApi.HttpProtocolOptions_ExplicitHttpConfig_{
				ExplicitHttpConfig: &upstreamHttpApi.HttpProtocolOptions_ExplicitHttpConfig{
					ProtocolConfig: &upstreamHttpApi.HttpProtocolOptions_ExplicitHttpConfig_Http2ProtocolOptions{
						Http2ProtocolOptions: &pbEnvoyCoreV3.Http2ProtocolOptions{
							ConnectionKeepalive: &pbEnvoyCoreV3.KeepaliveSettings{
								Interval:               durationpb.New(15 * time.Second),
								Timeout:                durationpb.New(30 * time.Second),
								ConnectionIdleInterval: durationpb.New(60 * time.Second),
							},
						},
					},
				},
			},
		})
		if err != nil {
			return nil, err
		}
		cluster := &pbEnvoyClusterV3.Cluster{
			Name:                 utilConstants.EnvoyIntegrationSidecarCluster,
			ConnectTimeout:       durationpb.New(time.Second),
			LbPolicy:             pbEnvoyClusterV3.Cluster_ROUND_ROBIN,
			ClusterDiscoveryType: evaluateClusterDiscoveryType(i),
			LoadAssignment: &pbEnvoyEndpointV3.ClusterLoadAssignment{
				ClusterName: utilConstants.EnvoyIntegrationSidecarCluster,
				Endpoints: []*pbEnvoyEndpointV3.LocalityLbEndpoints{
					{
						LbEndpoints: []*pbEnvoyEndpointV3.LbEndpoint{
							i.RenderEndpoint(),
						},
					},
				},
			},
			TypedExtensionProtocolOptions: map[string]*anypb.Any{
				"envoy.extensions.upstreams.http.v3.HttpProtocolOptions": hpo,
			},
		}

		clusters = append(clusters, cluster)
	}

	options := c.Options

	for k, v := range c.Destinations {
		name := fmt.Sprintf("cluster_%s", util.SHA256FromString(k))
		c, err := v.RenderCluster(name, options)
		if err != nil {
			return nil, err
		}

		if c == nil {
			continue
		}
		clusters = append(clusters, c)
	}

	sort.Slice(clusters, func(i, j int) bool {
		return clusters[i].Name < clusters[j].Name
	})

	return clusters, nil
}

func (c Config) RenderRoutes() ([]*pbEnvoyRouteV3.Route, error) {
	def, err := c.DefaultDestination.RenderRoute("default", "/")
	if err != nil {
		return nil, err
	}
	routes := []*pbEnvoyRouteV3.Route{
		def,
	}

	for k, v := range c.Destinations {
		name := fmt.Sprintf("cluster_%s", util.SHA256FromString(k))
		c, err := v.RenderRoute(name, k)
		if err != nil {
			return nil, err
		}

		routes = append(routes, c)
	}

	sort.SliceStable(routes, func(i, j int) bool {
		iPath := routes[i].GetMatch().GetPath()
		iPrefix := routes[i].GetMatch().GetPrefix()

		jPath := routes[j].GetMatch().GetPath()
		jPrefix := routes[j].GetMatch().GetPrefix()

		if iPath != "" && jPath != "" {
			return iPath > jPath
		} else if iPath == "" && jPath != "" {
			return false
		} else if iPath != "" && jPath == "" {
			return true
		} else {
			return iPrefix > jPrefix
		}
	})

	return routes, nil
}

func (c Config) RenderIntegrationSidecarFilter() (*httpConnectionManagerAPI.HttpFilter, error) {
	e, err := anypb.New(&httpFilterAuthzApi.ExtAuthz{
		Services: &httpFilterAuthzApi.ExtAuthz_GrpcService{
			GrpcService: &pbEnvoyCoreV3.GrpcService{
				TargetSpecifier: &pbEnvoyCoreV3.GrpcService_EnvoyGrpc_{
					EnvoyGrpc: &pbEnvoyCoreV3.GrpcService_EnvoyGrpc{
						ClusterName: "integration_sidecar",
					},
				},
				Timeout: durationpb.New(2 * time.Second),
			},
		},
		IncludePeerCertificate: true,
	})
	if err != nil {
		return nil, err
	}

	return &httpConnectionManagerAPI.HttpFilter{
		Name: utilConstants.EnvoyIntegrationSidecarFilterName,
		ConfigType: &httpConnectionManagerAPI.HttpFilter_TypedConfig{
			TypedConfig: e,
		},
		IsOptional: false,
	}, nil
}

// listenerHttp2ProtocolOptions configures the gateway downstream listener for RFC 8441
// Extended CONNECT so clients can tunnel WebSocket upgrades over HTTP/2.
func listenerHttp2ProtocolOptions() *pbEnvoyCoreV3.Http2ProtocolOptions {
	return &pbEnvoyCoreV3.Http2ProtocolOptions{
		AllowConnect: true,
	}
}

// hasHTTP2WebSocketUpgrade reports whether any destination (the default or a named one) allows a
// websocket upgrade to an HTTP/2 upstream. It gates RFC 8441 Extended CONNECT on the downstream
// listener: it is advertised only when a route can actually forward a websocket over HTTP/2 to the
// backend. For an HTTP/1 upstream the websocket is served over the classic HTTP/1 Upgrade, so
// advertising Extended CONNECT would only add a fragile HTTP/2->HTTP/1 translation to the path.
func (c Config) hasHTTP2WebSocketUpgrade() bool {
	if c.DefaultDestination.hasHTTP2WebSocketUpgrade() {
		return true
	}

	for _, d := range c.Destinations {
		if d.hasHTTP2WebSocketUpgrade() {
			return true
		}
	}

	return false
}

func (c Config) RenderFilters() ([]*pbEnvoyListenerV3.Filter, error) {
	httpFilterConfigType, err := anypb.New(&routerAPI.Router{})
	if err != nil {
		return nil, errors.Wrapf(err, "Unable to render route config")
	}

	routes, err := c.RenderRoutes()
	if err != nil {
		return nil, errors.Wrapf(err, "Unable to render routes")
	}

	var httpFilters []*httpConnectionManagerAPI.HttpFilter

	if i := c.IntegrationSidecar; i != nil {
		q, err := c.RenderIntegrationSidecarFilter()
		if err != nil {
			return nil, err
		}
		httpFilters = append(httpFilters, q)
	}

	httpConnectionManager := &httpConnectionManagerAPI.HttpConnectionManager{
		StatPrefix:                 "ingress_http",
		CodecType:                  httpConnectionManagerAPI.HttpConnectionManager_AUTO,
		ServerHeaderTransformation: httpConnectionManagerAPI.HttpConnectionManager_PASS_THROUGH,
		MergeSlashes:               c.Options.GetMergeSlashes(),

		RouteSpecifier: &httpConnectionManagerAPI.HttpConnectionManager_RouteConfig{
			RouteConfig: &pbEnvoyRouteV3.RouteConfiguration{
				Name:                           "default",
				MaxDirectResponseBodySizeBytes: wrapperspb.UInt32(utilConstants.MaxInventorySize),
				VirtualHosts: []*pbEnvoyRouteV3.VirtualHost{
					{
						Name:    "default",
						Domains: []string{"*"},
						Routes:  routes,
					},
				},
				ValidateClusters: &wrapperspb.BoolValue{
					Value: false,
				},
			},
		},
		HttpFilters: append(httpFilters, &httpConnectionManagerAPI.HttpFilter{
			Name: "envoy.filters.http.routerAPI",
			ConfigType: &httpConnectionManagerAPI.HttpFilter_TypedConfig{
				TypedConfig: httpFilterConfigType,
			},
		},
		),
	}

	accessLog, err := c.RenderAccessLog()
	if err != nil {
		return nil, err
	}

	httpConnectionManager.AccessLog = accessLog

	// Enable RFC 8441 Extended CONNECT on the downstream listener only when the WebSockets-over-HTTP/2
	// option is on (gated by the hidden gateway-websockets feature) and a destination allows a
	// websocket upgrade to an HTTP/2 upstream. HTTP/1 upstreams keep the classic HTTP/1 Upgrade path.
	if c.Options.GetWebSocketsHTTP2() && c.hasHTTP2WebSocketUpgrade() {
		httpConnectionManager.Http2ProtocolOptions = listenerHttp2ProtocolOptions()
	}

	filterConfigType, err := anypb.New(httpConnectionManager)
	if err != nil {
		return nil, errors.Wrapf(err, "Unable to render http connection manager")
	}

	return []*pbEnvoyListenerV3.Filter{
		{
			Name: "envoy.filters.network.httpConnectionManagerAPI",
			ConfigType: &pbEnvoyListenerV3.Filter_TypedConfig{
				TypedConfig: filterConfigType,
			},
		},
	}, nil
}

func (c Config) RenderDefaultFilterChain() (*pbEnvoyListenerV3.FilterChain, error) {
	filters, err := c.RenderFilters()
	if err != nil {
		return nil, err
	}

	ret := &pbEnvoyListenerV3.FilterChain{
		Filters: filters,
	}

	if tls, err := c.DefaultTLS.RenderListenerTransportSocket(); err != nil {
		return nil, err
	} else {
		ret.TransportSocket = tls
	}

	return ret, nil
}

func (c Config) RenderSecondaryFilterChains() ([]*pbEnvoyListenerV3.FilterChain, error) {
	var r []*pbEnvoyListenerV3.FilterChain

	if chain, err := c.HttpToHttpsChain(); err != nil {
		return nil, err
	} else if chain != nil {
		r = append(r, chain)
	}

	if len(c.SNI) > 0 {
		filters, err := c.RenderFilters()
		if err != nil {
			return nil, err
		}

		chain, err := c.SNI.RenderFilterChain(filters)
		if err != nil {
			return nil, err
		}

		r = append(r, chain...)
	}

	return r, nil
}

func (c Config) HttpToHttpsChain() (*pbEnvoyListenerV3.FilterChain, error) {
	if c.DefaultTLS == nil {
		return nil, nil
	}

	httpFilterConfigType, err := anypb.New(&routerAPI.Router{})
	if err != nil {
		return nil, errors.Wrapf(err, "Unable to create router filter configuration for HTTP to HTTPS redirect")
	}

	var accessLog []*pbEnvoyAccessLogV3.AccessLog

	if c.Options.GetSecurityEvents() {
		// The redirect does not have the access log, but it serves requests as well
		accessLog, err = c.RenderAccessLog()
		if err != nil {
			return nil, err
		}
	}

	filterConfigType, err := anypb.New(&httpConnectionManagerAPI.HttpConnectionManager{
		AccessLog:  accessLog,
		StatPrefix: "ingress_http",
		CodecType:  httpConnectionManagerAPI.HttpConnectionManager_AUTO,
		RouteSpecifier: &httpConnectionManagerAPI.HttpConnectionManager_RouteConfig{
			RouteConfig: &pbEnvoyRouteV3.RouteConfiguration{
				Name:                           "local_http",
				MaxDirectResponseBodySizeBytes: wrapperspb.UInt32(utilConstants.MaxInventorySize),
				VirtualHosts: []*pbEnvoyRouteV3.VirtualHost{
					{
						Name:    "local_http",
						Domains: []string{"*"},
						Routes: []*pbEnvoyRouteV3.Route{
							{
								Match: &pbEnvoyRouteV3.RouteMatch{
									PathSpecifier: &pbEnvoyRouteV3.RouteMatch_Prefix{
										Prefix: "/",
									},
								},
								Action: &pbEnvoyRouteV3.Route_Redirect{
									Redirect: &pbEnvoyRouteV3.RedirectAction{
										SchemeRewriteSpecifier: &pbEnvoyRouteV3.RedirectAction_HttpsRedirect{
											HttpsRedirect: true,
										},
									},
								},
							},
						},
					},
				},
			},
		},
		HttpFilters: []*httpConnectionManagerAPI.HttpFilter{
			{
				Name: "envoy.filters.http.router",
				ConfigType: &httpConnectionManagerAPI.HttpFilter_TypedConfig{
					TypedConfig: httpFilterConfigType,
				},
			},
		},
	})
	if err != nil {
		return nil, errors.Wrapf(err, "Unable to create HTTP connection manager configuration for HTTP to HTTPS redirect")
	}

	return &pbEnvoyListenerV3.FilterChain{
		FilterChainMatch: &pbEnvoyListenerV3.FilterChainMatch{
			TransportProtocol: "raw_buffer",
		},
		Filters: []*pbEnvoyListenerV3.Filter{
			{
				Name: "envoy.filters.network.http_connection_manager",
				ConfigType: &pbEnvoyListenerV3.Filter_TypedConfig{
					TypedConfig: filterConfigType,
				},
			},
		},
	}, nil
}

// listenerAddress returns the address the downstream listener binds. By default it is the IPv6 wildcard
// address with IPv4 compatibility: a single dual-stack socket which accepts IPv6 connections and IPv4
// ones, so the gateway is reachable in IPv4, IPv6 and dual-stack clusters. Envoy reports the IPv4 peers
// of such a socket as plain IPv4 addresses. With DisableIPv6 set the listener binds the IPv4 wildcard
// address only, for nodes without IPv6 support where an IPv6 socket cannot be created.
func (c Config) listenerAddress() *pbEnvoyCoreV3.Address {
	socket := &pbEnvoyCoreV3.SocketAddress{
		Address:       listenerAddressIPv6,
		Ipv4Compat:    true,
		PortSpecifier: &pbEnvoyCoreV3.SocketAddress_PortValue{PortValue: shared.ArangoPort},
	}

	if c.Options.GetDisableIPv6() {
		socket.Address = listenerAddressIPv4
		socket.Ipv4Compat = false
	}

	return &pbEnvoyCoreV3.Address{
		Address: &pbEnvoyCoreV3.Address_SocketAddress{
			SocketAddress: socket,
		},
	}
}

func (c Config) RenderListener() (*pbEnvoyListenerV3.Listener, error) {
	filterChains, err := c.RenderSecondaryFilterChains()
	if err != nil {
		return nil, errors.Wrapf(err, "Unable to render secondary filter chains")
	}

	defaultFilterChain, err := c.RenderDefaultFilterChain()
	if err != nil {
		return nil, errors.Wrapf(err, "Unable to render default filter")
	}

	var listenerFilters []*pbEnvoyListenerV3.ListenerFilter

	if c.DefaultTLS != nil {
		w, err := anypb.New(&tlsInspectorApi.TlsInspector{})
		if err != nil {
			return nil, errors.Wrapf(err, "Unable to render TLS Inspector")
		}

		listenerFilters = append(listenerFilters, &pbEnvoyListenerV3.ListenerFilter{
			Name: "envoy.filters.listener.tls_inspector",
			ConfigType: &pbEnvoyListenerV3.ListenerFilter_TypedConfig{
				TypedConfig: w,
			},
		})
	}

	return &pbEnvoyListenerV3.Listener{
		Name:               "default",
		Address:            c.listenerAddress(),
		FilterChains:       filterChains,
		ListenerFilters:    listenerFilters,
		DefaultFilterChain: defaultFilterChain,
	}, nil
}
