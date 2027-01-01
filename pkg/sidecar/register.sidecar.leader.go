//
// DISCLAIMER
//
// Copyright 2026-2027 ArangoDB GmbH, Cologne, Germany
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
	"time"

	"github.com/spf13/cobra"

	pbImplMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1"
	"github.com/arangodb/kube-arangodb/pkg/sidecar/services/leader"
	"github.com/arangodb/kube-arangodb/pkg/util/cli"
	utilLeader "github.com/arangodb/kube-arangodb/pkg/util/leader"
	"github.com/arangodb/kube-arangodb/pkg/util/shutdown"
	"github.com/arangodb/kube-arangodb/pkg/util/svc"
)

var (
	flagLeaderTTL = cli.Flag[time.Duration]{
		Name:        "leader.ttl",
		Description: "TTL of the leader lock. The lock is renewed three times within the TTL",
		Default:     utilLeader.DefaultTTL,
	}
)

func init() {
	register("leader", func(ctx context.Context, cmd *cobra.Command) (svc.Handler, bool, error) {
		// The lock is saved in the Meta Store, which is a central service
		if v, err := flagCentralServicesEnabled.Get(cmd); err != nil {
			return nil, false, err
		} else if !v {
			return nil, false, nil
		}

		ttl, err := flagLeaderTTL.Get(cmd)
		if err != nil {
			return nil, false, err
		}

		// The lock is always read from the store, so the local cache is not limited
		store, err := pbImplMetaV1.NewRemoteCache(ctx, 0)
		if err != nil {
			return nil, false, err
		}

		// The ID of the run is unique for each start of the sidecar
		election, err := utilLeader.New(store, utilLeader.Configuration{
			ID:  shutdown.BootID(),
			Key: leader.Key,
			TTL: ttl,
		})
		if err != nil {
			return nil, false, err
		}

		// The election runs until the sidecar is stopped
		return leader.New(ctx, election), true, nil
	},
		flagLeaderTTL,
	)
}
