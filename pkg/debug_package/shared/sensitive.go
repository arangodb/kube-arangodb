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

package shared

import (
	"encoding/json"

	"github.com/arangodb/kube-arangodb/pkg/debug_package/cli"
	"github.com/arangodb/kube-arangodb/pkg/util"
)

// HideSensitiveValues keeps the structure of the JSON values and replaces every leaf with its SHA256.
// Values which can not be parsed are replaced as a whole.
func HideSensitiveValues[T ~[]byte](in T) T {
	if len(in) == 0 || !cli.GetInput().HideSensitiveData {
		return in
	}

	var data any
	if err := json.Unmarshal(in, &data); err == nil {
		if out, err := json.Marshal(hideSensitiveValue(data)); err == nil {
			return out
		}
	}

	out, _ := json.Marshal(util.SHA256(in))
	return out
}

func hideSensitiveValue(in any) any {
	switch v := in.(type) {
	case map[string]any:
		for k := range v {
			v[k] = hideSensitiveValue(v[k])
		}
		return v
	case []any:
		for k := range v {
			v[k] = hideSensitiveValue(v[k])
		}
		return v
	case nil:
		return nil
	default:
		d, err := json.Marshal(v)
		if err != nil {
			return util.SHA256FromString("")
		}
		return util.SHA256(d)
	}
}
