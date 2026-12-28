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

package sidecar

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	pbImplAuthorizationV1 "github.com/arangodb/kube-arangodb/integrations/authorization/v1"
	integrationsShared "github.com/arangodb/kube-arangodb/pkg/integrations/shared"
	"github.com/arangodb/kube-arangodb/pkg/logging"
	"github.com/arangodb/kube-arangodb/pkg/util/arangod/db"
	"github.com/arangodb/kube-arangodb/pkg/util/cli"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	utilConstantsContext "github.com/arangodb/kube-arangodb/pkg/util/constants/context"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	ktls "github.com/arangodb/kube-arangodb/pkg/util/k8sutil/tls"
	"github.com/arangodb/kube-arangodb/pkg/util/svc"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
	utilToken "github.com/arangodb/kube-arangodb/pkg/util/token"
	utilTokenLoader "github.com/arangodb/kube-arangodb/pkg/util/token/loader"
)

func Register() (*cobra.Command, error) {
	var cmd cobra.Command

	cmd.Use = "sidecar"
	cmd.Short = "Runs the sidecar as a daemon with serving group"

	flags := []cli.FlagRegisterer{
		flagAddress,
		flagGatewayAddress,
		flagGatewayExternalAddress,
		flagKeyfile,
		flagAuth,
		flagAuthMode,
		flagAuthDeletedTTL,
		flagHealthAddress,
		flagArangodb,
		flagCentralServicesEnabled,
		flagUnixEnabled,
	}
	for _, item := range global.Items() {
		flags = append(flags, item.V.Flags...)
	}

	if err := cli.RegisterFlags(&cmd, flags...); err != nil {
		return nil, err
	}

	cmd.RunE = cli.Runner{
		logging.Runner,
		cli.ValidateFlags(),
	}.With(run).Run

	return &cmd, nil
}

func healthConfiguration(cmd *cobra.Command) (svc.Configuration, error) {
	var cfg svc.Configuration

	if addr, err := flagHealthAddress.Get(cmd); err != nil {
		return svc.Configuration{}, err
	} else {
		cfg.Address = addr
	}

	return cfg, nil
}

func configuration(cmd *cobra.Command) (svc.Configuration, error) {
	var cfg svc.Configuration

	if addr, err := flagAddress.Get(cmd); err != nil {
		return svc.Configuration{}, err
	} else {
		cfg.Address = addr
	}

	// A unix socket for internal service-to-service calls (e.g. authorization.v1 -> authentication.v1
	// Validate). The svc client dials the socket directly, bypassing the network authenticator - which in
	// strict (rbac-enforced/central) mode would otherwise reject these in-process calls with Unauthorized.
	// Enabled by default; when disabled the svc leaves the socket (and its directory) uncreated.
	if unixEnabled, err := flagUnixEnabled.Get(cmd); err != nil {
		return svc.Configuration{}, err
	} else if unixEnabled {
		cfg.Unix = fmt.Sprintf("%s/%s", utilConstants.SidecarUnixSocketMountPath, utilConstants.SidecarUnixSocketMountFile)
	}

	if addr, err := flagGatewayAddress.Get(cmd); err != nil {
		return svc.Configuration{}, err
	} else {
		// The sidecar's HTTP gateway is an in-Pod endpoint (default loopback address), so it opts into
		// plain HTTP. If it is bound to a routable address instead, the svc still serves it over TLS.
		cfg.Gateway = &svc.ConfigurationGateway{Address: addr, Insecure: true}
	}

	// The external gateway address, when set, serves the same routes on a routable listener (the platform
	// gateway reaches the management API here). It always follows the deployment TLS setting.
	if addr, err := flagGatewayExternalAddress.Get(cmd); err != nil {
		return svc.Configuration{}, err
	} else if addr != "" {
		cfg.Gateway.ExternalAddress = addr
	}

	if keyfile, err := flagKeyfile.Get(cmd); err != nil {
		return svc.Configuration{}, err
	} else if keyfile != "" {
		cfg.TLSOptions = ktls.NewKeyfileTLSConfig(keyfile)
	}

	authPath, err := flagAuth.Get(cmd)
	if err != nil {
		return svc.Configuration{}, err
	}
	if authPath != "" {
		cfg.Authenticator = authenticator.NewJWTAuthentication(authPath)
	} else {
		cfg.Authenticator = authenticator.NewAlwaysAuthenticator()
	}

	if am, err := flagAuthMode.Get(cmd); err != nil {
		return svc.Configuration{}, err
	} else if am == string(pbImplAuthorizationV1.ConfigurationTypeCentralPermissive) {
		cfg.Authenticator = authenticator.Anonymous(cfg.Authenticator)
	}

	cfg.Authenticator = authenticator.Required(cfg.Authenticator)

	// When the deployment is authenticated, enforce auth on the unix socket too, so a request forwarded from
	// the network-exposed HTTP gateway (/_management) onto the socket cannot act as superuser. Internal
	// in-process clients authenticate with a server (superuser) token signed from the same cluster secret.
	// The grpc-gateway mux already forwards the caller's Authorization header onto the socket, so no custom
	// header matcher is needed (adding one would duplicate the header and the JWT check rejects two values).
	if authPath != "" {
		secret, err := utilTokenLoader.LoadSecretSetFromDirectory(authPath)
		if err != nil {
			return svc.Configuration{}, errors.Wrapf(err, "Unable to load JWT secret from %s", authPath)
		}

		serverToken, err := secret.Sign(utilToken.NewClaims().With(utilToken.WithDefaultClaims(), utilToken.WithServerID("kube-arangodb")))
		if err != nil {
			return svc.Configuration{}, errors.Wrapf(err, "Unable to sign server token")
		}

		cfg.ServerToken = serverToken
		cfg.AuthenticateUnix = true
	}

	return cfg, nil
}

func run(cmd *cobra.Command, args []string) error {
	return runWithContext(cmd.Context(), cmd)
}

func runWithContext(ctx context.Context, cmd *cobra.Command) error {
	var handlers []svc.Handler

	database := arangoDBDatabaseClient(cmd)

	ctx = utilConstantsContext.ArangoDBClientCache.Set(ctx, database)

	if endpoint, err := flagArangodb.Get(cmd); err != nil {
		return err
	} else if endpoint != "" {
		// The health of the sidecar follows the availability of its ArangoDB
		handlers = append(handlers, newDatabaseHealth(database))
	}

	handler, authz, authzStrict, enabled, err := newAuthorizationClient(ctx, cmd)
	if err != nil {
		return err
	}

	ctx = utilConstantsContext.AuthZClientPlugin.Set(ctx, authz)
	ctx = utilConstantsContext.AuthZClientStrictPlugin.Set(ctx, authzStrict)
	ctx = integrationsShared.DatabaseNameContext.Set(ctx, "_system")
	ctx = integrationsShared.DatabaseSourceContext.Set(ctx, db.SourceCollectionProps("_users"))

	if enabled {
		handlers = append(handlers, handler)
	}

	for _, item := range global.Items() {
		if handler, ok, err := item.V.Build(ctx, cmd); err != nil {
			return err
		} else if ok {
			handlers = append(handlers, handler)
		}
	}

	return runWithHealth(ctx, cmd, handlers...)
}

func runWithHealth(ctx context.Context, cmd *cobra.Command, handlers ...svc.Handler) error {
	cfg, err := healthConfiguration(cmd)
	if err != nil {
		return err
	}

	// The health listener serves ONLY the gRPC health service. It binds a routable address (the kubelet
	// probes it over the Pod IP), has no authenticator and no TLS, so the service handlers must never be
	// registered on it - doing so would expose every API (token minting, RBAC management, ...) to any
	// in-cluster caller as superuser. The handlers' health state still reaches it through StartWithHealth
	// on the main service below.
	health, err := svc.NewHealthService(cfg, svc.Readiness)
	if err != nil {
		return err
	}

	healthHandler := health.Start(ctx)

	var svcs []svc.Handler
	svcs = append(svcs, health)
	svcs = append(svcs, handlers...)

	logger.Str("address", healthHandler.Address()).Info("Health handler started")

	return runServer(cmd.Context(), cmd, health, svcs...)
}

func runServer(ctx context.Context, cmd *cobra.Command, health svc.Health, handlers ...svc.Handler) error {
	cfg, err := configuration(cmd)
	if err != nil {
		return err
	}

	svc, err := svc.NewService(cfg, handlers...)
	if err != nil {
		return err
	}

	s := svc.StartWithHealth(ctx, health)

	logger.Str("address", s.Address()).Str("httpAddress", s.HTTPAddress()).Str("type", "internal").Bool("ssl", cfg.TLSOptions != nil).Info("Service handler started")

	return s.Wait()
}
