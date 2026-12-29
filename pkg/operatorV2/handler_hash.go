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

package operator

// Hash defines an object which provides its own hash, empty if there is none
type Hash interface {
	Checksum() string
}

var _ Hash = HashFunction(nil)

// HashFunction implements the Hash with a function
type HashFunction func() string

// Checksum returns the result of the function
func (h HashFunction) Checksum() string {
	return h()
}

// NewHashFunction returns the Hash which is provided by the function
func NewHashFunction(in func() string) Hash {
	return HashFunction(in)
}

// NewHash returns the Hash with the static value
func NewHash(in string) Hash {
	return NewHashFunction(func() string {
		return in
	})
}

// NewDefaultHash returns the Hash with the empty value
func NewDefaultHash() Hash {
	return NewHash("")
}
