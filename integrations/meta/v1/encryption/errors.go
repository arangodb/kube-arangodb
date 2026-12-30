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
	"fmt"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

// NewSetMismatchError returns the SetMismatchError for the encryption and the set.
func NewSetMismatchError(e Encryption, set *pbMetaV1.EncryptedStoreObjectEncryptionSet) error {
	return errors.WithStack(SetMismatchError{
		ExpectedID:   e.ID(),
		ExpectedType: e.Type(),
		ID:           set.GetId(),
		Type:         set.GetType(),
	})
}

// SetMismatchError is returned when the set was not created by the encryption, so it cannot be decrypted by it.
type SetMismatchError struct {
	// ExpectedID and ExpectedType define the encryption
	ExpectedID   string
	ExpectedType pbMetaV1.EncryptedStoreObjectEncryptionType

	// ID and Type define the set
	ID   string
	Type pbMetaV1.EncryptedStoreObjectEncryptionType
}

func (s SetMismatchError) Error() string {
	return fmt.Sprintf("Set %q of type %s does not match the encryption %q of type %s", s.ID, s.Type, s.ExpectedID, s.ExpectedType)
}

// IsSetMismatchError returns true if the set does not match the encryption and should be skipped.
func IsSetMismatchError(err error) bool {
	return errors.IsType[SetMismatchError](err)
}

// NewNoEncryptionError returns the NoEncryptionError.
func NewNoEncryptionError() error {
	return errors.WithStack(NoEncryptionError{})
}

// NoEncryptionError is returned when there is no Encryption which can be used: none is configured, or none matches the object.
type NoEncryptionError struct{}

func (n NoEncryptionError) Error() string {
	return "No matching encryption is configured"
}

// IsNoEncryptionError returns true if there is no Encryption which can be used.
func IsNoEncryptionError(err error) bool {
	return errors.IsType[NoEncryptionError](err)
}

// NewNotEncryptedError returns the NotEncryptedError.
func NewNotEncryptedError() error {
	return errors.WithStack(NotEncryptedError{})
}

// NotEncryptedError is returned when an object is not encrypted, although the encryption is required.
type NotEncryptedError struct{}

func (n NotEncryptedError) Error() string {
	return "Object is not encrypted"
}

// IsNotEncryptedError returns true if the object is not encrypted, although the encryption is required.
func IsNotEncryptedError(err error) bool {
	return errors.IsType[NotEncryptedError](err)
}

// NewDecryptOnlyError returns the DecryptOnlyError for the encryption.
func NewDecryptOnlyError(e Encryption) error {
	return errors.WithStack(DecryptOnlyError{
		ID:   e.ID(),
		Type: e.Type(),
	})
}

// DecryptOnlyError is returned by the Encrypt of an Encryption which only decrypts, see NewDecryptOnly.
type DecryptOnlyError struct {
	// ID and Type define the encryption
	ID   string
	Type pbMetaV1.EncryptedStoreObjectEncryptionType
}

func (d DecryptOnlyError) Error() string {
	return fmt.Sprintf("Encryption %q of type %s only decrypts", d.ID, d.Type)
}

// IsDecryptOnlyError returns true if the encryption only decrypts, and is skipped when a secret is encrypted.
func IsDecryptOnlyError(err error) bool {
	return errors.IsType[DecryptOnlyError](err)
}
