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

package v1

import (
	"fmt"
	"time"

	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/strings"
)

func NewConfiguration() Configuration {
	return Configuration{}
}

type Configuration struct {
	Prefix string
	TTL    time.Duration

	// Keys is the path to the mounted platform keys. Empty disables the platform layer.
	Keys string
}

func (c Configuration) sealKeys() (SealKeys, error) {
	if c.Keys == "" {
		return SealKeys{marker: true}, nil
	}

	return LoadSealKeys(c.Keys)
}

func (c Configuration) With(mods ...util.ModR[Configuration]) Configuration {
	n := c

	for _, mod := range mods {
		n = mod(n)
	}

	return n
}

func (c Configuration) Key(parts ...string) string {
	key := strings.Join(parts, "_")
	if c.Prefix == "" {
		return key
	}

	return fmt.Sprintf("%s_%s", c.Prefix, key)
}

func (c Configuration) Validate() error {
	return errors.Errors()
}
