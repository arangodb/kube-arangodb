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
	"testing"

	"github.com/stretchr/testify/require"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

func Test_Errors(t *testing.T) {
	mismatch := NewSetMismatchError(kmsEncryption{key: "key"}, &pbMetaV1.EncryptedStoreObjectEncryptionSet{
		Id:   "other",
		Type: pbMetaV1.EncryptedStoreObjectEncryptionType_token,
	})
	require.EqualError(t, mismatch, `Set "other" of type token does not match the encryption "key" of type kms`)

	for name, tc := range map[string]struct {
		err                    error
		mismatch, noEncryption bool
	}{
		"Nil":                   {},
		"Other":                 {err: errors.Errorf("other")},
		"Mismatch":              {err: mismatch, mismatch: true},
		"Wrapped mismatch":      {err: errors.Wrapf(mismatch, "wrapped"), mismatch: true},
		"No encryption":         {err: NewNoEncryptionError(), noEncryption: true},
		"Not encrypted":         {err: NewNotEncryptedError()},
		"Decrypt only":          {err: NewDecryptOnlyError(kmsEncryption{key: "key"})},
		"Wrapped no encryption": {err: errors.Wrapf(NewNoEncryptionError(), "wrapped"), noEncryption: true},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.mismatch, IsSetMismatchError(tc.err))
			require.Equal(t, tc.noEncryption, IsNoEncryptionError(tc.err))
		})
	}
}

func Test_Errors_Types(t *testing.T) {
	notEncrypted := NewNotEncryptedError()
	require.EqualError(t, notEncrypted, "Object is not encrypted")
	require.True(t, IsNotEncryptedError(errors.Wrapf(notEncrypted, "wrapped")))
	require.False(t, IsNotEncryptedError(NewNoEncryptionError()))

	decryptOnly := NewDecryptOnlyError(kmsEncryption{key: "key"})
	require.EqualError(t, decryptOnly, `Encryption "key" of type kms only decrypts`)
	require.True(t, IsDecryptOnlyError(errors.Wrapf(decryptOnly, "wrapped")))
	require.False(t, IsDecryptOnlyError(notEncrypted))

	require.EqualError(t, NewNoEncryptionError(), "No matching encryption is configured")
}
