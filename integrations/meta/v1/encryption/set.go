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
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/crypto"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

// NewSet returns the Set with the Encryptions. If there are none, all its functions return the NoEncryptionError.
func NewSet(encryptions ...Encryption) Base {
	return Set(encryptions)
}

// Set is the list of the Encryptions. The secret is encrypted with all of them, and any of them can decrypt it.
type Set []Encryption

// Validate returns an error if the list is empty, has duplicates or if any of the Encryptions cannot be used.
func (s Set) Validate(ctx context.Context) error {
	if len(s) == 0 {
		return NewNoEncryptionError()
	}

	var errs []error

	for i, encryption := range s {
		for _, other := range s[:i] {
			if encryption.ID() == other.ID() && encryption.Type() == other.Type() {
				errs = append(errs, errors.Errorf("Encryption %s of type %s is defined more than once", encryption.ID(), encryption.Type()))
				break
			}
		}

		if err := encryption.Validate(ctx); err != nil {
			errs = append(errs, errors.Wrapf(err, "Encryption %s of type %s is not valid", encryption.ID(), encryption.Type()))
		}
	}

	return errors.Errors(errs...)
}

// Encrypt returns the secret encrypted with all the Encryptions. It fails if any of them fails.
func (s Set) Encrypt(ctx context.Context, secret []byte) (*pbMetaV1.EncryptedStoreObjectEncryption, error) {
	if len(secret) == 0 {
		return nil, errors.Errorf("Secret is empty")
	}

	sets := make([]*pbMetaV1.EncryptedStoreObjectEncryptionSet, 0, len(s))

	for _, encryption := range s {
		set, err := encryption.Encrypt(ctx, secret)
		if err != nil {
			return nil, err
		}

		sets = append(sets, set)
	}

	if len(sets) == 0 {
		return nil, NewNoEncryptionError()
	}

	return &pbMetaV1.EncryptedStoreObjectEncryption{
		Hash: secretHash(secret),
		Sets: sets,
	}, nil
}

// Decrypt returns the secret from the first set which can be decrypted. The sets which do not match any of the Encryptions are
// skipped. If the matching set cannot be decrypted, the next ones are tried.
func (s Set) Decrypt(ctx context.Context, in *pbMetaV1.EncryptedStoreObjectEncryption) ([]byte, error) {
	var errs []error

	for _, set := range in.GetSets() {
		for _, encryption := range s {
			secret, err := encryption.Decrypt(ctx, set)
			if err != nil {
				if !IsSetMismatchError(err) {
					errs = append(errs, err)
				}

				continue
			}

			if secretHash(secret) != in.GetHash() {
				errs = append(errs, errors.Errorf("Secret of the set %s of type %s has an invalid hash", set.GetId(), set.GetType()))
				continue
			}

			return secret, nil
		}
	}

	if len(errs) == 0 {
		return nil, NewNoEncryptionError()
	}

	return nil, errors.Errors(errs...)
}

// secretHash returns the SHA256 checksum of the AES key. The checksum of the secret must never be used here: it is the AES key
// itself, and the hash is saved in plain text together with the object.
func secretHash(secret []byte) string {
	return util.SHA256(crypto.EncryptionKey(secret).Key())
}
