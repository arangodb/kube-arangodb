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

// Base encrypts and decrypts the secrets the objects of the Meta Store are encrypted with. It is implemented by the Set.
type Base interface {
	// Validate returns an error if the encryption cannot be used, for example if the configured secret is missing.
	Validate(ctx context.Context) error

	// Encrypt returns the encrypted secret. It is safe to be saved together with the object.
	Encrypt(ctx context.Context, secret []byte) (*pbMetaV1.EncryptedStoreObjectEncryption, error)

	// Decrypt returns the plain secret, which encrypts and decrypts the object. It must never be saved or logged.
	Decrypt(ctx context.Context, in *pbMetaV1.EncryptedStoreObjectEncryption) ([]byte, error)
}

// Encryption is the encryption with a single configured secret. It creates and reads one set.
type Encryption interface {
	// ID returns the ID of the configured secret. It is saved in the set, so the set can be matched with the Encryption.
	ID() string

	// Type returns the type of the encryption. It is saved in the set.
	Type() pbMetaV1.EncryptedStoreObjectEncryptionType

	// Validate returns an error if the Encryption cannot be used, for example if the configured secret is missing.
	Validate(ctx context.Context) error

	// Encrypt returns the set with the encrypted secret. The set is safe to be saved together with the object.
	Encrypt(ctx context.Context, secret []byte) (*pbMetaV1.EncryptedStoreObjectEncryptionSet, error)

	// Decrypt returns the plain secret of the set, which encrypts and decrypts the object. It must never be saved or logged.
	Decrypt(ctx context.Context, set *pbMetaV1.EncryptedStoreObjectEncryptionSet) ([]byte, error)
}
