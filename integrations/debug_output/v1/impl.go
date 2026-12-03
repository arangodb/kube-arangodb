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
	"io/fs"
	"path"
	"path/filepath"
	goStrings "strings"

	"google.golang.org/grpc"

	pbDebugOutputV1 "github.com/arangodb/kube-arangodb/integrations/debug_output/v1/definition"
	pbStorageV2 "github.com/arangodb/kube-arangodb/integrations/storage/v2/definition"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	ugrpc "github.com/arangodb/kube-arangodb/pkg/util/grpc"
	"github.com/arangodb/kube-arangodb/pkg/util/shutdown"
	"github.com/arangodb/kube-arangodb/pkg/util/svc"
)

// New builds the DebugOutputV1 handler. When enabled it spawns a watcher that, on process shutdown, uploads
// the configured debug directory to the storage-v2 integration. It has no RPCs of its own.
func New(cfg Configuration) svc.Handler {
	i := &impl{cfg: cfg}

	// The integration is only ever instantiated when its profile enables it, so collection is unconditional.
	go i.collectOnShutdown()

	return i
}

var _ svc.Handler = &impl{}

type impl struct {
	cfg Configuration
}

func (i *impl) Name() string {
	return pbDebugOutputV1.Name
}

func (i *impl) Health(ctx context.Context) svc.HealthState {
	return svc.Healthy
}

func (i *impl) Register(registrar *grpc.Server) {}

// collectOnShutdown blocks until the process begins shutting down, then uploads the debug directory. Both the
// native and non-native paths cancel shutdown.Context(): on the native path the kubelet delivers SIGTERM to
// the integration sidecar after the main container (native sidecar ordering), and on the non-native path the
// ordered-shutdown integration's Shutdown RPC calls shutdown.Stop. In both cases the debug directory is
// already complete. The upload is best-effort within the pod termination grace period.
func (i *impl) collectOnShutdown() {
	<-shutdown.Context().Done()

	if err := i.collect(); err != nil {
		logger.Err(err).Warn("Debug output collection failed")
	}
}

func (i *impl) collect() error {
	ctx, c := context.WithTimeout(context.Background(), i.cfg.Timeout)
	defer c()

	logger.Info("Collecting debug output")

	addr, ok := utilConstants.INTEGRATION_SERVICE_ADDRESS.Lookup()
	if !ok {
		return errors.Errorf("Address of the Service not defined")
	}

	client, closeConn, err := ugrpc.NewGRPCClient(ctx, pbStorageV2.NewStorageV2Client, addr)
	if err != nil {
		return err
	}
	defer closeConn.Close()

	return filepath.Walk(i.cfg.Path, func(p string, info fs.FileInfo, err error) error {
		if err != nil {
			return err
		}

		log := logger.Str("file", p)

		if info.IsDir() {
			return nil
		}

		if info.Size() == 0 {
			log.Info("Skip empty file")
			return nil
		}

		k := goStrings.TrimPrefix(p, i.cfg.Path)

		prefix := []string{"debug", "pod"}

		if v, ok := utilConstants.EnvOperatorPodNamespaceEnv.Lookup(); ok {
			prefix = append(prefix, v)
		}

		if v, ok := utilConstants.EnvOperatorPodNameEnv.Lookup(); ok {
			prefix = append(prefix, v)
		}

		prefix = append(prefix, k)

		if _, err := pbStorageV2.SendFile(ctx, client, path.Join(prefix...), p); err != nil {
			log.Err(err).Warn("Failed to send debug file to storage")
		} else {
			log.Info("Debug file sent")
		}

		return nil
	})
}
