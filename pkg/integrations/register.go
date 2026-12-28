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

package integrations

import (
	"context"
	"fmt"
	"sort"
	goStrings "strings"
	"sync"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"github.com/spf13/cobra"

	pbImplAuthenticationV1 "github.com/arangodb/kube-arangodb/integrations/authentication/v1"
	pbAuthenticationV1 "github.com/arangodb/kube-arangodb/integrations/authentication/v1/definition"
	pbImplPongV1 "github.com/arangodb/kube-arangodb/integrations/pong/v1"
	pbShutdownV1 "github.com/arangodb/kube-arangodb/integrations/shutdown/v1/definition"
	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
	integrationsClients "github.com/arangodb/kube-arangodb/pkg/integrations/clients"
	integrationsShared "github.com/arangodb/kube-arangodb/pkg/integrations/shared"
	"github.com/arangodb/kube-arangodb/pkg/logging"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	utilConstantsContext "github.com/arangodb/kube-arangodb/pkg/util/constants/context"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/integration"
	ktls "github.com/arangodb/kube-arangodb/pkg/util/k8sutil/tls"
	"github.com/arangodb/kube-arangodb/pkg/util/svc"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
)

var registerer = util.NewRegisterer[string, Factory]()

func Register(cmd *cobra.Command) error {
	var c configuration

	return c.Register(cmd)
}

type configuration struct {
	registered []Integration

	health struct {
		serviceConfiguration
		shutdownEnabled bool
	}

	services struct {
		internal, external serviceConfiguration
	}
}

type serviceConfiguration struct {
	enabled bool

	address, unix string

	gateway struct {
		enabled bool

		address, unix string
	}

	tls struct {
		keyfile string
	}

	auth struct {
		t string

		token string

		secret string
	}
}

func (s *serviceConfiguration) Config() (svc.Configuration, error) {
	var cfg svc.Configuration

	cfg.Address = s.address
	cfg.Unix = s.unix

	switch goStrings.ToLower(s.auth.t) {
	case authTypeNone, "":
		break
	case authTypeToken:
		if s.auth.token == "" {
			return util.Default[svc.Configuration](), errors.Errorf("Token is empty")
		}

		cfg.Authenticator = authenticator.Required(authenticator.NewTokenAuthenticator(s.auth.token))
	case authTypeJWT:
		if s.auth.secret == "" {
			return util.Default[svc.Configuration](), errors.Errorf("JWT secret path is empty")
		}

		cfg.Authenticator = authenticator.Required(authenticator.NewJWTAuthentication(s.auth.secret))
	case authTypeIntegration:
		// Caller tokens are validated through the AuthenticationV1 service, whose client is only known
		// once the integration endpoint is resolved (see integrationAuth). Until then the listener rejects
		// every call instead of being left open.
		cfg.Authenticator = authenticator.Required(noIdentityAuthenticator{})
	default:
		// An unknown type must not silently leave the listener without authentication.
		return util.Default[svc.Configuration](), errors.Errorf("Unknown auth type: %s", s.auth.t)
	}

	if keyfile := s.tls.keyfile; keyfile != "" {
		cfg.TLSOptions = ktls.NewKeyfileTLSConfig(s.tls.keyfile)
	}

	if s.gateway.enabled {
		cfg.Gateway = &svc.ConfigurationGateway{
			Address: s.gateway.address,
			Unix:    s.gateway.unix,
			MuxExtensions: []runtime.ServeMuxOption{
				runtime.WithIncomingHeaderMatcher(incomingHeaderMatcher),
				runtime.WithOutgoingHeaderMatcher(outgoingHeaderMatcher),
				runtime.WithForwardResponseOption(forwardResponseOption),
			},
		}
	}

	return cfg, nil
}

const (
	authTypeNone  = "none"
	authTypeToken = "token"
	authTypeJWT   = "jwt"
	// authTypeIntegration validates the caller's token through the AuthenticationV1 integration service
	// (served by this sidecar or, for a Pod served by the central integration service, proxied to it), so
	// the sidecar does not need the cluster JWT secret mounted.
	authTypeIntegration = "integration"
)

// noIdentityAuthenticator resolves no identity for any caller; wrapped in authenticator.Required it rejects
// every call.
type noIdentityAuthenticator struct{}

func (noIdentityAuthenticator) ValidateGRPC(ctx context.Context) (*authenticator.Identity, error) {
	return nil, nil
}

// integrationAuth installs the AuthenticationV1-backed authenticator on a listener configured with the
// "integration" auth type.
func (s *serviceConfiguration) integrationAuth(cfg *svc.Configuration, client cache.Object[pbAuthenticationV1.AuthenticationV1Client]) {
	if goStrings.ToLower(s.auth.t) != authTypeIntegration {
		return
	}

	cfg.Authenticator = authenticator.Required(pbImplAuthenticationV1.NewAuthenticator(client))
}

// externalHandler is implemented by a handler that serves a different, narrower handler on the external
// (network) listener than on the internal (loopback) one - e.g. to keep an integration's internal API off
// the network.
type externalHandler interface {
	External() svc.Handler
}

func (c *configuration) Register(cmd *cobra.Command) error {
	c.registered = util.FormatList(registerer.Items(), func(a util.KV[string, Factory]) Integration {
		return a.V()
	})

	sort.Slice(c.registered, func(i, j int) bool {
		return c.registered[i].Name() < c.registered[j].Name()
	})

	cmd.RunE = c.run

	f := NewFlagEnvHandler(cmd.Flags())

	if err := errors.Errors(
		f.String("database.endpoint", "localhost", "Endpoint of ArangoDB"),
		f.String("database.proto", "http", "Proto of the ArangoDB endpoint"),
		f.Int("database.port", 8529, "Port of ArangoDB"),
		f.String("database.name", "_system", "Database Name"),
		f.String("database.source", "_graphs", "Database Source Collection"),
		f.String("database.auth", "", "Path to the JWT secret folder used to sign a local superuser (server) token for the ArangoDB client. When set, the client authenticates locally instead of minting a token via the CreateToken RPC (which is routed to the central authorization service)"),
		f.StringVar(&c.health.address, "health.address", "0.0.0.0:9091", "Address to expose health service"),
		f.BoolVar(&c.health.shutdownEnabled, "health.shutdown.enabled", true, "Determines if shutdown service should be enabled and exposed"),
		f.StringVar(&c.health.auth.t, "health.auth.type", "None", "Auth type for health service"),
		f.StringVar(&c.health.auth.token, "health.auth.token", "", "Token for health service (when auth service is token)"),
		f.StringVar(&c.health.tls.keyfile, "health.tls.keyfile", "", "Path to the keyfile"),

		f.BoolVar(&c.services.internal.enabled, "services.enabled", true, "Defines if internal access is enabled"),
		f.StringVar(&c.services.internal.address, "services.address", "127.0.0.1:9092", "Address to expose internal services"),
		f.StringVar(&c.services.internal.unix, "services.unix", "", "Path of the UNIX file handler"),
		f.StringVar(&c.services.internal.auth.t, "services.auth.type", "None", "Auth type for internal service (None, Token, JWT or Integration)"),
		f.StringVar(&c.services.internal.auth.token, "services.auth.token", "", "Token for internal service (when auth service is token)"),
		f.StringVar(&c.services.internal.auth.secret, "services.auth.secret", "", "Path to the JWT secret folder used to validate caller tokens (when auth service is jwt)"),
		f.StringVar(&c.services.internal.tls.keyfile, "services.tls.keyfile", "", "Path to the keyfile"),
		f.BoolVar(&c.services.internal.gateway.enabled, "services.gateway.enabled", true, "Defines if internal gateway is enabled"),
		f.StringVar(&c.services.internal.gateway.address, "services.gateway.address", "127.0.0.1:9192", "Address to expose internal gateway services"),
		f.StringVar(&c.services.internal.gateway.unix, "services.gateway.unix", "", "Path of the UNIX file handler for http connections"),

		f.BoolVar(&c.services.external.enabled, "services.external.enabled", false, "Defines if external access is enabled"),
		f.StringVar(&c.services.external.address, "services.external.address", "0.0.0.0:9093", "Address to expose external services"),
		f.StringVar(&c.services.external.auth.t, "services.external.auth.type", "None", "Auth type for external service (None, Token, JWT or Integration)"),
		f.StringVar(&c.services.external.auth.token, "services.external.auth.token", "", "Token for external service (when auth service is token)"),
		f.StringVar(&c.services.external.auth.secret, "services.external.auth.secret", "", "Path to the JWT secret folder used to validate caller tokens (when auth service is jwt)"),
		f.StringVar(&c.services.external.tls.keyfile, "services.external.tls.keyfile", "", "Path to the keyfile"),
		f.BoolVar(&c.services.external.gateway.enabled, "services.external.gateway.enabled", false, "Defines if external gateway is enabled"),
		f.StringVar(&c.services.external.gateway.address, "services.external.gateway.address", "0.0.0.0:9193", "Address to expose external gateway services"),
	); err != nil {
		return err
	}
	for _, service := range c.registered {
		prefix := fmt.Sprintf("integration.%s", service.Name())

		fs := f.WithPrefix(prefix).WithVisibility(GetIntegrationVisibility(service))
		internal, external := GetIntegrationEnablement(service)

		if err := errors.Errors(
			fs.Bool("", false, service.Description()),
			fs.Bool("internal", internal, fmt.Sprintf("Defines if Internal access to service %s is enabled", service.Name())),
			fs.Bool("external", external, fmt.Sprintf("Defines if External access to service %s is enabled", service.Name())),
		); err != nil {
			return err
		}

		if err := service.Register(cmd, fs); err != nil {
			return errors.Wrapf(err, "Unable to register service %s", service.Name())
		}
	}

	return integrationsClients.Register(cmd)
}

func (c *configuration) run(cmd *cobra.Command, args []string) error {
	if err := logging.Enable(); err != nil {
		return errors.Wrapf(err, "Unable to enable logger")
	}

	return c.runWithContext(cmd.Context(), cmd)
}

func (c *configuration) runWithContext(ctx context.Context, cmd *cobra.Command) error {
	healthConfig, err := c.health.Config()
	if err != nil {
		return errors.Wrapf(err, "Unable to parse health config")
	}
	internalConfig, err := c.services.internal.Config()
	if err != nil {
		return errors.Wrapf(err, "Unable to parse internal config")
	}
	externalConfig, err := c.services.external.Config()
	if err != nil {
		return errors.Wrapf(err, "Unable to parse external config")
	}

	var internalHandlers, externalHandlers, healthHandlers, allHandlers []svc.Handler

	if utilConstants.CENTRAL_INTEGRATION_SERVICE_ADDRESS.Exists() {
		proxyOpts, proxyHealth := svc.ProxyServer(integration.NewIntegrationConnectionCache(svc.ProxyClientOpts()...))
		internalConfig.Options = append(internalConfig.Options, proxyOpts...)
		internalHandlers = append(internalHandlers, proxyHealth)
	}

	var services []pbImplPongV1.Service

	var db integrationsShared.Database
	var endpoint integrationsShared.Endpoint

	if err := integrationsShared.FillAll(cmd, &db, &endpoint); err != nil {
		return err
	}
	if err := errors.Errors(
		shared.PrefixResourceError("endpoint", endpoint.Validate()),
		shared.PrefixResourceError("database", db.Validate()),
	); err != nil {
		return err
	}

	ctx = utilConstantsContext.ArangoDBClientCache.Set(ctx, db.DatabaseClient(endpoint))
	ctx = integrationsShared.DatabaseSourceContext.Set(ctx, db.SourceCollectionProps())
	ctx = integrationsShared.DatabaseNameContext.Set(ctx, db.Database)
	authClient := endpoint.AuthClient()

	ctx = integrationsShared.AuthClientContext.Set(ctx, authClient)

	c.services.internal.integrationAuth(&internalConfig, authClient)
	c.services.external.integrationAuth(&externalConfig, authClient)

	for _, handler := range c.registered {
		if ok, err := cmd.Flags().GetBool(fmt.Sprintf("integration.%s", handler.Name())); err != nil {
			return err
		} else {
			internalEnabled, err := cmd.Flags().GetBool(fmt.Sprintf("integration.%s.internal", handler.Name()))
			if err != nil {
				return err
			}

			externalEnabled, err := cmd.Flags().GetBool(fmt.Sprintf("integration.%s.external", handler.Name()))
			if err != nil {
				return err
			}

			logger.
				Str("service", handler.Name()).
				Bool("enabled", ok).
				Bool("internal", internalEnabled).
				Bool("external", externalEnabled).
				Info("Service discovered")

			ps := goStrings.Split(handler.Name(), ".")
			if len(ps) < 2 {
				return errors.Errorf("Expected atleast 2 elements")
			}

			services = append(services, pbImplPongV1.Service{
				Name:    goStrings.Join(ps[:len(ps)-1], "."),
				Version: ps[len(ps)-1],
				Enabled: ok,
			})

			if ok && (internalEnabled || externalEnabled) || (c.health.shutdownEnabled && handler.Name() == pbShutdownV1.Name) {
				if svc, err := handler.Handler(ctx, cmd); err != nil {
					return err
				} else {
					allHandlers = append(allHandlers, svc)

					if internalEnabled {
						internalHandlers = append(internalHandlers, svc)
					}

					if externalEnabled {
						if e, ok := svc.(externalHandler); ok {
							externalHandlers = append(externalHandlers, e.External())
						} else {
							externalHandlers = append(externalHandlers, svc)
						}
					}

					if c.health.shutdownEnabled && handler.Name() == pbShutdownV1.Name {
						healthHandlers = append(healthHandlers, svc)
					}
				}
			}
		}
	}

	pong, err := pbImplPongV1.New(services...)
	if err != nil {
		return err
	}

	internalHandlers = append(internalHandlers, pong)
	externalHandlers = append(externalHandlers, pong)
	healthHandlers = append(healthHandlers, pong)
	allHandlers = append(allHandlers, pong)

	health, err := svc.NewHealthService(healthConfig, svc.Readiness, healthHandlers...)
	if err != nil {
		return err
	}

	internalHandlers = append(internalHandlers, health)
	externalHandlers = append(externalHandlers, health)

	healthHandler := health.Start(ctx)

	logger.Str("address", healthHandler.Address()).Bool("ssl", healthConfig.TLSOptions != nil).Info("Health handler started")

	return c.startBackgroundersWithContext(ctx, health, internalConfig, externalConfig, allHandlers, internalHandlers, externalHandlers)
}
func (c *configuration) startBackgroundersWithContext(ctx context.Context, health svc.HealthService, internalConfig, externalConfig svc.Configuration, allHandlers, internalHandlers, externalHandlers []svc.Handler) error {
	var wg sync.WaitGroup

	defer wg.Wait()

	for _, handler := range allHandlers {
		wg.Add(1)
		z := svc.RunBackground(handler)
		defer func(in context.CancelFunc) {
			defer wg.Done()
			in()
		}(z)
	}

	// Ordered shutdown: run the gRPC services on serveCtx rather than directly on the shutdown
	// context, so that when the process begins shutting down we first drain handlers that must finish
	// while the services are still serving (e.g. the debug-output integration uploads the debug
	// directory through the sibling storage-v2 service), and only then stop the services. When no
	// handler implements svc.Drainer, svc.Drain returns immediately and the services stop as before.
	serveCtx, serveCancel := context.WithCancel(context.Background())
	defer serveCancel()

	go func() {
		select {
		case <-serveCtx.Done():
		case <-ctx.Done():
			svc.Drain(context.Background(), allHandlers...)
			serveCancel()
		}
	}()

	return c.startServerWithContext(serveCtx, health, internalConfig, externalConfig, internalHandlers, externalHandlers)
}

func (c *configuration) startServerWithContext(ctx context.Context, health svc.HealthService, internalConfig, externalConfig svc.Configuration, internalHandlers, externalHandlers []svc.Handler) error {
	var wg sync.WaitGroup

	var internal, external error

	if c.services.internal.enabled {
		wg.Add(1)

		go func() {
			defer wg.Done()
			svc, err := svc.NewService(internalConfig, internalHandlers...)
			if err != nil {
				logger.Err(internal).Error("Service handler creation failed")
				return
			}

			s := svc.StartWithHealth(ctx, health)

			logger.Str("address", s.Address()).Str("httpAddress", s.HTTPAddress()).Str("type", "internal").Bool("ssl", internalConfig.TLSOptions != nil).Info("Service handler started")

			internal = s.Wait()

			if internal != nil {
				logger.Err(internal).Str("address", s.Address()).Str("type", "internal").Error("Service handler failed")
			}
		}()
	}

	if c.services.external.enabled {
		wg.Add(1)

		go func() {
			defer wg.Done()
			svc, err := svc.NewService(externalConfig, externalHandlers...)
			if err != nil {
				logger.Err(internal).Error("Service handler creation failed")
				return
			}

			s := svc.StartWithHealth(ctx, health)

			logger.Str("address", s.Address()).Str("type", "external").Bool("ssl", externalConfig.TLSOptions != nil).Info("Service handler started")

			external = s.Wait()

			if external != nil {
				logger.Err(external).Str("address", s.Address()).Str("type", "external").Error("Service handler failed")
			}
		}()
	}

	wg.Wait()

	return errors.Errors(internal, external)
}
