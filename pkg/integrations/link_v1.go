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

package integrations

import (
	"context"

	"github.com/spf13/cobra"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	pbImplAuthorizationV1Shared "github.com/arangodb/kube-arangodb/integrations/authorization/v1/shared"
	pbImplLinkV1 "github.com/arangodb/kube-arangodb/integrations/link/v1"
	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	pbStorageV2 "github.com/arangodb/kube-arangodb/integrations/storage/v2/definition"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/svc"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authentication"
)

func init() {
	registerer.Register(pbImplLinkV1.Name, func() Integration {
		return &linkV1{}
	})
}

type linkV1 struct {
	linkID string

	rbac bool
}

// linkV1Handler is the LinkV1 integration as served by the sidecar: the full integration (internal and
// external API) on the internal, loopback listener, and a narrower handler - the external API only, with
// the authorization check - on the external, network listener.
type linkV1Handler struct {
	pbImplLinkV1.Interface

	external svc.Handler
}

// The svc framework discovers the HTTP gateway and the background loop by type assertion, so make sure
// the handler keeps both (and the external view) - losing one silently drops the link HTTP API or the
// heartbeat.
var _ svc.HandlerGateway = linkV1Handler{}
var _ svc.Background = linkV1Handler{}
var _ externalHandler = linkV1Handler{}

// External returns the handler served on the external (network) listener.
func (h linkV1Handler) External() svc.Handler {
	return h.external
}

func (b *linkV1) Name() string {
	return pbImplLinkV1.Name
}

func (b *linkV1) Description() string {
	return "LinkV1 Integration"
}

func (b *linkV1) Register(cmd *cobra.Command, fs FlagEnvHandler) error {
	return errors.Errors(
		fs.StringVar(&b.linkID, "connector-id", "", "Link UUID"),
		fs.BoolVar(&b.rbac, "rbac", false, "Authorize every external API call (link:<Action> on the link id) through the AuthorizationV1 service"),
	)
}

func (b *linkV1) Handler(ctx context.Context, cmd *cobra.Command) (svc.Handler, error) {
	if b.linkID == "" {
		return nil, errors.Errorf("Connector ID is required")
	}

	addr := utilConstants.INTEGRATION_SERVICE_ADDRESS.Get()
	if addr == "" {
		return nil, errors.Errorf("%s is required", utilConstants.INTEGRATION_SERVICE_ADDRESS)
	}

	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, errors.Wrapf(err, "Unable to connect to internal gRPC")
	}

	metaClient := pbMetaV1.NewMetaV1Client(conn)
	storageClient := pbStorageV2.NewStorageV2Client(conn)

	link := pbImplLinkV1.New(metaClient, storageClient, b.linkID)

	// With RBAC on, every external call is authorized through the AuthorizationV1 service before it reaches
	// the link. The check is made on behalf of the caller, so its token is forwarded on a dedicated
	// connection: the central service authenticates the original caller rather than receiving an
	// unauthenticated evaluation request.
	var authz pbImplAuthorizationV1Shared.Evaluator
	if b.rbac {
		authzConn, err := grpc.NewClient(addr, append([]grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())},
			authentication.NewInterceptorClientOptions(authentication.NewForwardedAuthentication())...)...)
		if err != nil {
			return nil, errors.Wrapf(err, "Unable to connect to internal gRPC")
		}

		authz = pbImplLinkV1.NewEvaluator(authzConn)
	}

	return linkV1Handler{
		Interface: link,
		external:  pbImplLinkV1.External(link, authz, b.linkID),
	}, nil
}

func (*linkV1) Init(ctx context.Context, cmd *cobra.Command) error {
	return nil
}

// EnabledTypes returns that link is available on both internal and external listeners.
// External listener exposes only LinkV1External (AI tool facing REST API), see linkV1Handler.External.
// Internal listener exposes LinkV1Internal (link process facing gRPC + HTTP API) and LinkV1External.
func (*linkV1) EnabledTypes() (internal, external bool) {
	return true, true
}
