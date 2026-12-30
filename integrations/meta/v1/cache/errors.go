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

package cache

import (
	"fmt"

	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

// newEncryptionError returns the EncryptionError of the object, unless the error tells that the object is not allowed.
func newEncryptionError(key string, decrypt bool, err error) error {
	if IsNotAllowedError(err) {
		return err
	}

	return EncryptionError{
		Key:     key,
		Decrypt: decrypt,
		Err:     err,
	}
}

// EncryptionError is returned when an object can not be encrypted or decrypted. Its message has the reason, which can name
// the keys of the encryption, and the account they belong to. It is meant for the logs, not for the clients.
type EncryptionError struct {
	// Key is the key of the object
	Key string

	// Decrypt tells if the object was decrypted, or encrypted
	Decrypt bool

	// Err is the reason
	Err error
}

func (e EncryptionError) Error() string {
	action := "encrypt"
	if e.Decrypt {
		action = "decrypt"
	}

	return fmt.Sprintf("Unable to %s object %s: %s", action, e.Key, e.Err.Error())
}

func (e EncryptionError) Unwrap() error {
	return e.Err
}

// IsEncryptionError returns true if an object can not be encrypted or decrypted.
func IsEncryptionError(err error) bool {
	return errors.IsType[EncryptionError](err)
}

func newNotAllowedError(objectType string) error {
	return errors.WithStack(NotAllowedError{Type: objectType})
}

// NotAllowedError is returned when an object of a type is saved which only the cache creates.
type NotAllowedError struct {
	// Type is the type of the object
	Type string
}

func (n NotAllowedError) Error() string {
	return fmt.Sprintf("Object of type %q is not allowed", n.Type)
}

// IsNotAllowedError returns true if the type of the object is not allowed.
func IsNotAllowedError(err error) bool {
	return errors.IsType[NotAllowedError](err)
}
