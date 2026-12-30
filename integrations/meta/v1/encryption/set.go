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
	"slices"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/crypto"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

// maxSets is the number of the encryptions of a Set, and of the sets of an object. It limits the calls to the encryptions,
// like the KMS, a single object can cause.
const maxSets = 16

// NewSet returns the Set with the Encryptions. If there are none, all its functions return the NoEncryptionError. The
// order of the Encryptions is the order in which they are used to decrypt. The list is copied, so it can not be changed
// afterwards.
func NewSet(encryptions ...Encryption) Base {
	return Set(slices.Clone(encryptions))
}

// NewDecryptOnly returns the Encryption which decrypts as the given one, but is skipped when a secret is encrypted. It
// keeps the objects of a key readable while the new objects do not depend on it anymore.
func NewDecryptOnly(encryption Encryption) Encryption {
	return decryptOnly{Encryption: encryption}
}

type decryptOnly struct {
	Encryption
}

func (d decryptOnly) Encrypt(_ context.Context, _ []byte) (*pbMetaV1.EncryptedStoreObjectEncryptionSet, error) {
	return nil, NewDecryptOnlyError(d.Encryption)
}

// Validate does not check the encryption: a key which is retired may not be allowed to encrypt anymore, and there is no
// encrypted secret to decrypt.
func (d decryptOnly) Validate(_ context.Context) error {
	return nil
}

// Set is the list of the Encryptions. The secret is encrypted with all of them, and any of them can decrypt it.
type Set []Encryption

// Validate returns an error if the list is empty or too long, has duplicates, has no Encryption which encrypts, or if any
// of the Encryptions cannot be used.
func (s Set) Validate(ctx context.Context) error {
	if len(s) == 0 {
		return NewNoEncryptionError()
	}

	var errs []error

	if len(s) > maxSets {
		errs = append(errs, errors.Errorf("%d encryptions are defined, at most %d are allowed", len(s), maxSets))
	}

	encrypts := false

	for i, encryption := range s {
		if encryption == nil {
			errs = append(errs, errors.Errorf("Encryption %d is not set", i))
			continue
		}

		if _, ok := encryption.(decryptOnly); !ok {
			encrypts = true
		}

		for _, other := range s[:i] {
			if other != nil && encryption.ID() == other.ID() && encryption.Type() == other.Type() {
				errs = append(errs, errors.Errorf("Encryption %s of type %s is defined more than once", encryption.ID(), encryption.Type()))
				break
			}
		}

		if err := encryption.Validate(ctx); err != nil {
			errs = append(errs, errors.Wrapf(err, "Encryption %s of type %s is not valid", encryption.ID(), encryption.Type()))
		}
	}

	if !encrypts {
		errs = append(errs, errors.Errorf("All encryptions only decrypt, at least one has to encrypt"))
	}

	return errors.Errors(errs...)
}

// Encrypt returns the secret encrypted with all the Encryptions, except the ones which only decrypt. It fails if any of
// them fails.
func (s Set) Encrypt(ctx context.Context, secret []byte) (*pbMetaV1.EncryptedStoreObjectEncryption, error) {
	if len(secret) == 0 {
		return nil, errors.Errorf("Secret is empty")
	}

	if len(s) > maxSets {
		return nil, errors.Errorf("%d encryptions are defined, at most %d are allowed", len(s), maxSets)
	}

	sets := make([]*pbMetaV1.EncryptedStoreObjectEncryptionSet, 0, len(s))

	for i, encryption := range s {
		if encryption == nil {
			return nil, errors.Errorf("Encryption %d is not set", i)
		}

		set, err := encryption.Encrypt(ctx, secret)
		if err != nil {
			if IsDecryptOnlyError(err) {
				continue
			}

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

// Decrypt returns the secret from the first set which can be decrypted. The Encryptions are used in their order, so the
// first one which has a set of the object decrypts it, and not the first set the object was saved with. The sets which do
// not match any of the Encryptions are skipped. If the matching set cannot be decrypted, the next ones are tried.
func (s Set) Decrypt(ctx context.Context, in *pbMetaV1.EncryptedStoreObjectEncryption) ([]byte, error) {
	if n := len(in.GetSets()); n > maxSets {
		return nil, errors.Errorf("Object has %d sets, at most %d are allowed", n, maxSets)
	}

	var errs []error

	for _, encryption := range s {
		if encryption == nil {
			continue
		}

		for _, set := range in.GetSets() {
			if set.GetId() != encryption.ID() || set.GetType() != encryption.Type() {
				continue
			}

			if err := ctx.Err(); err != nil {
				return nil, err
			}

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
