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
	"time"

	"github.com/spf13/cobra"

	pbImplDebugOutputV1 "github.com/arangodb/kube-arangodb/integrations/debug_output/v1"
	pbDebugOutputV1 "github.com/arangodb/kube-arangodb/integrations/debug_output/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/svc"
)

func init() {
	registerer.Register(pbDebugOutputV1.Name, func() Integration {
		return &debugOutputV1{}
	})
}

type debugOutputV1 struct {
	Configuration pbImplDebugOutputV1.Configuration
}

func (s *debugOutputV1) Name() string {
	return pbDebugOutputV1.Name
}

func (s *debugOutputV1) Description() string {
	return "DebugOutputV1 Handler: uploads the debug directory to the storage-v2 integration on shutdown"
}

func (s *debugOutputV1) Register(cmd *cobra.Command, fs FlagEnvHandler) error {
	return errors.Errors(
		fs.StringVar(&s.Configuration.Path, "path", "/debug", "Path of the debug output directory"),
		fs.DurationVar(&s.Configuration.Timeout, "timeout", time.Minute, "Timeout of the debug output collection"),
	)
}

func (s *debugOutputV1) Handler(ctx context.Context, cmd *cobra.Command) (svc.Handler, error) {
	return pbImplDebugOutputV1.New(s.Configuration), nil
}
