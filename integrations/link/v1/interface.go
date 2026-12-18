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
	pbLinkV1 "github.com/arangodb/kube-arangodb/integrations/link/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util/svc"
)

// Interface is the LinkV1 integration service: its internal and external gRPC servers and the
// svc.Handler lifecycle. The HTTP gateway registration and the background heartbeat are part of the
// interface on purpose: a wrapper that embeds Interface then keeps serving the HTTP API and running the
// heartbeat, instead of silently dropping them because the svc framework discovers both by type assertion.
type Interface interface {
	pbLinkV1.LinkV1InternalServer
	pbLinkV1.LinkV1ExternalServer

	svc.Handler
	svc.HandlerGateway
	svc.Background
}
