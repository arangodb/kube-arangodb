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

import (
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/arangodb/kube-arangodb/pkg/util"
)

// Revision defines an object which provides its own revision, nil if there is none
type Revision interface {
	Revision() *int64
}

var _ Revision = RevisionFunction(nil)

// RevisionFunction implements the Revision with a function
type RevisionFunction func() *int64

// Revision returns the result of the function
func (r RevisionFunction) Revision() *int64 {
	return r()
}

// NewRevisionFunction returns the Revision which is provided by the function
func NewRevisionFunction(in func() *int64) Revision {
	return RevisionFunction(in)
}

// NewRevision returns the Revision with the static value
func NewRevision(in int64) Revision {
	return NewRevisionFunction(func() *int64 {
		return util.NewType(in)
	})
}

// NewObjectRevision returns the Revision with the generation from the metadata of the object
func NewObjectRevision(in meta.Object) Revision {
	return NewRevision(in.GetGeneration())
}

// NewDefaultRevision returns the Revision without a value
func NewDefaultRevision() Revision {
	return NewRevisionFunction(func() *int64 {
		return nil
	})
}
