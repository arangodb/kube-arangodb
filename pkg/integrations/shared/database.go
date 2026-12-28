//
// DISCLAIMER
//
// Copyright 2025-2026 ArangoDB GmbH, Cologne, Germany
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

package shared

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	adbDriverV2 "github.com/arangodb/go-driver/v2/arangodb"
	adbDriverV2Connection "github.com/arangodb/go-driver/v2/connection"

	pbAuthenticationV1 "github.com/arangodb/kube-arangodb/integrations/authentication/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util"
	arangodClient "github.com/arangodb/kube-arangodb/pkg/util/arangod/client"
	"github.com/arangodb/kube-arangodb/pkg/util/arangod/db"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/fips/transport"
	operatorHTTP "github.com/arangodb/kube-arangodb/pkg/util/http"
)

type Database struct {
	Proto    string
	Endpoint string
	Port     int
	Database string

	// Auth, when set, points to a JWT secret folder used to sign a local superuser (WithServerID) token
	// for the ArangoDB client. This keeps the sidecar authentication local (the pre-central "old mode"),
	// avoiding the CreateToken RPC which is routed to the central authorization service.
	Auth string

	Source DatabaseSource
}

const (
	DatabaseSourceContext util.ContextObject[db.CollectionProps] = "integration-client-database-source"
	DatabaseNameContext   util.ContextObject[string]             = "integration-client-database-name"
)

type DatabaseSource struct {
	Collection string
}

func (d *Database) Validate() error {
	if d == nil {
		return errors.Errorf("Database Ref is empty")
	}

	if d.Endpoint == "" {
		return errors.Errorf("Database Endpoint is empty")
	}

	if d.Proto == "" {
		return errors.Errorf("Database Proto is empty")
	}

	if d.Database == "" {
		return errors.Errorf("Database Database is empty")
	}
	if d.Source.Collection == "" {
		return errors.Errorf("Database Source Collection is empty")
	}

	return nil
}

func (d *Database) New(cmd *cobra.Command) error {
	if d == nil {
		return errors.Errorf("Database Ref is empty")
	}

	f := cmd.Flags()

	dbE, err := f.GetString("database.endpoint")
	if err != nil {
		return err
	}

	dbP, err := f.GetString("database.proto")
	if err != nil {
		return err
	}

	dbPort, err := f.GetInt("database.port")
	if err != nil {
		return err
	}
	dbName, err := f.GetString("database.name")
	if err != nil {
		return err
	}
	dbSource, err := f.GetString("database.source")
	if err != nil {
		return err
	}
	dbAuth, err := f.GetString("database.auth")
	if err != nil {
		return err
	}

	*d = Database{
		Proto:    dbP,
		Endpoint: dbE,
		Port:     dbPort,
		Database: dbName,
		Auth:     dbAuth,
		Source: DatabaseSource{
			Collection: dbSource,
		},
	}

	return d.Validate()
}

func (d *Database) DatabaseClient(endpoint Endpoint) cache.Object[adbDriverV2.Client] {
	auth := endpoint.AuthClient()
	localAuth := arangodClient.FolderArangoDBAuthentication(d.Auth)

	return cache.NewObject(func(ctx context.Context) (adbDriverV2.Client, time.Duration, error) {
		if d == nil {
			return nil, 0, errors.Errorf("Database Ref is empty")
		}

		// Prefer a locally-signed superuser (WithServerID) token from the mounted JWT secret. This keeps
		// the sidecar authentication local (the pre-central "old mode") and avoids the CreateToken RPC,
		// which is routed to the central authorization service and denied under rbac-enforced.
		authentication, local, err := localAuth.Authentication(ctx)
		if err != nil {
			return nil, 0, err
		}

		// The local token is signed with a one hour validity; refresh the client ahead of expiry.
		ttl := 45 * time.Minute
		if !local {
			// No local JWT secret configured: fall back to the CreateToken-based root request modifier.
			ac, err := auth.Get(ctx)
			if err != nil {
				return nil, 0, err
			}
			authentication = pbAuthenticationV1.NewRootRequestModifier(ac)
			ttl = time.Hour
		}

		client := adbDriverV2.NewClient(adbDriverV2Connection.NewHttpConnection(adbDriverV2Connection.HttpConfiguration{
			Authentication: authentication,
			Endpoint: adbDriverV2Connection.NewRoundRobinEndpoints([]string{
				fmt.Sprintf("%s://%s:%d", d.Proto, d.Endpoint, d.Port),
			}),
			ContentType:    adbDriverV2Connection.ApplicationJSON,
			ArangoDBConfig: adbDriverV2Connection.ArangoDBConfiguration{},
			Transport:      transport.ArangoDB(operatorHTTP.RoundTripperWithShortTransport(operatorHTTP.WithTransportTLS(operatorHTTP.Insecure))),
		}))

		return client, ttl, nil
	})
}

func (d *Database) SourceCollectionProps() db.CollectionProps {
	if d == nil || d.Source.Collection == "" {
		return func(ctx context.Context, db adbDriverV2.Database) (*adbDriverV2.CreateCollectionPropertiesV2, error) {
			return nil, errors.Errorf("Source Collection is empty")
		}
	}
	return db.SourceCollectionProps(d.Source.Collection)
}
