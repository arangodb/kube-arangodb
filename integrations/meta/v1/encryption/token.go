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
	"fmt"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/crypto"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

// NewToken returns the Encryption which encrypts the secrets with the token. The ID is calculated from the token.
func NewToken(token string) (Encryption, error) {
	t := tokenEncryption{
		key: crypto.EncryptionKey(token),
	}

	if err := t.Validate(context.Background()); err != nil {
		return nil, err
	}

	// The SHA256 checksum of the AES key. The checksum of the token must never be used here: it is the AES key itself,
	// and the ID is saved in plain text together with the object.
	t.id = util.SHA256(t.key.Key())

	return t, nil
}

type tokenEncryption struct {
	id  string
	key crypto.EncryptionKey
}

// ID returns the SHA256 checksum of the AES key, which is calculated once.
func (t tokenEncryption) ID() string {
	return t.id
}

// String returns the ID only, so the token is not printed with the encryption, e.g. in a log or in an error.
func (t tokenEncryption) String() string {
	return fmt.Sprintf("token:%s", t.id)
}

// GoString returns the same as String, for the %#v format.
func (t tokenEncryption) GoString() string {
	return t.String()
}

func (t tokenEncryption) Type() pbMetaV1.EncryptedStoreObjectEncryptionType {
	return pbMetaV1.EncryptedStoreObjectEncryptionType_token
}

func (t tokenEncryption) Validate(_ context.Context) error {
	if t.key == "" {
		return errors.Errorf("Token is empty")
	}

	return nil
}

func (t tokenEncryption) Encrypt(_ context.Context, secret []byte) (*pbMetaV1.EncryptedStoreObjectEncryptionSet, error) {
	encrypted, err := t.key.Encrypt(secret)
	if err != nil {
		return nil, err
	}

	return &pbMetaV1.EncryptedStoreObjectEncryptionSet{
		Id:     t.ID(),
		Type:   t.Type(),
		Secret: encrypted,
	}, nil
}

func (t tokenEncryption) Decrypt(_ context.Context, set *pbMetaV1.EncryptedStoreObjectEncryptionSet) ([]byte, error) {
	if set.GetId() != t.ID() || set.GetType() != t.Type() {
		return nil, NewSetMismatchError(t, set)
	}

	return t.key.Decrypt(set.GetSecret())
}
