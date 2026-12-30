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

package encryption

import (
	"context"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
)

// NewUnencrypted returns the Base which is used when the encryption is not configured. It is always valid, but it returns the
// NoEncryptionError on Encrypt and Decrypt.
func NewUnencrypted() Base {
	return unencrypted{}
}

// IsUnencrypted tells if the encryption is disabled, which is the Base of NewUnencrypted. Only then the objects are saved
// as they are. Any other Base which can not encrypt, like a Set without encryptions, is an error.
func IsUnencrypted(base Base) bool {
	_, ok := base.(unencrypted)

	return ok
}

type unencrypted struct{}

func (u unencrypted) Validate(_ context.Context) error {
	return nil
}

func (u unencrypted) Encrypt(_ context.Context, _ []byte) (*pbMetaV1.EncryptedStoreObjectEncryption, error) {
	return nil, NewNoEncryptionError()
}

func (u unencrypted) Decrypt(_ context.Context, _ *pbMetaV1.EncryptedStoreObjectEncryption) ([]byte, error) {
	return nil, NewNoEncryptionError()
}
