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

package v1

import (
	"crypto/aes"
	"crypto/cipher"
	"os"
	"path/filepath"
	goStrings "strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

const (
	sealFormat    = "arangodb.com/meta-store/sealed/v1"
	sealKeyLength = 32

	// SealActive is the entry of the Secret that names the key for new objects. An empty one keeps the old format.
	SealActive = "active"
)

// SealKeys are the platform keys. An empty Active only reads: the Operator sets it once every sidecar can open sealed objects.
type SealKeys struct {
	Active string
	Keys   map[string][]byte

	// marker tells a Secret that is not switched on yet from one without the active entry, which refuses objects with a secret.
	marker bool
}

// LoadSealKeys reads the mounted Secret: one file per raw key, named by its id, plus the active marker.
func LoadSealKeys(dir string) (SealKeys, error) {
	for i := 0; ; i++ {
		before, _ := os.Readlink(filepath.Join(dir, "..data"))
		content, err := readSealKeys(dir)
		after, _ := os.Readlink(filepath.Join(dir, "..data"))

		// The kubelet deletes the files of the previous version one by one, right after it switched ..data
		if before == after || i == 2 {
			return NewSealKeys(content), err
		}
	}
}

func readSealKeys(dir string) (map[string][]byte, error) {
	// All files of one Secret version are behind ..data, the links next to it are updated one by one
	if v, err := filepath.EvalSymlinks(filepath.Join(dir, "..data")); err == nil {
		dir = v
	}

	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	content := map[string][]byte{}

	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			return nil, err
		}

		content[f.Name()] = data
	}

	return content, nil
}

// NewSealKeys takes the content of the Secret.
func NewSealKeys(content map[string][]byte) SealKeys {
	s := SealKeys{Keys: map[string][]byte{}}

	for name, data := range content {
		if name == SealActive {
			s.Active = goStrings.TrimSpace(string(data))
			s.marker = true
			continue
		}

		s.Keys[name] = data
	}

	return s
}

// Newest returns the key to use for new objects, the last one by name. It fails if that key cannot be used.
func (s SealKeys) Newest() (string, error) {
	var newest string

	for id := range s.Keys {
		newest = max(newest, id)
	}

	_, err := s.aead(newest)

	return newest, err
}

func (s SealKeys) aead(id string) (cipher.AEAD, error) {
	key, ok := s.Keys[id]
	if !ok {
		return nil, errors.Errorf("Platform key %q is not available", id)
	}

	if len(key) != sealKeyLength {
		return nil, errors.Errorf("Platform key %q has %d bytes, expected %d", id, len(key), sealKeyLength)
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	return cipher.NewGCMWithRandomNonce(block)
}

func sealAAD(id, key string) []byte {
	return []byte(goStrings.Join([]string{sealFormat, id, key}, "\x00"))
}

func IsSealed(in *anypb.Any) bool {
	return in.MessageIs(&pbMetaV1.SealedObject{})
}

// Seal wraps the object under the active key and binds it to the document key.
func (s SealKeys) Seal(key string, in *anypb.Any) (*anypb.Any, error) {
	if s.Active == "" {
		if !s.marker {
			return nil, errors.Errorf("No active platform key")
		}

		return in, nil
	}

	aead, err := s.aead(s.Active)
	if err != nil {
		return nil, err
	}

	data, err := proto.Marshal(in)
	if err != nil {
		return nil, err
	}

	return anypb.New(&pbMetaV1.SealedObject{KeyId: s.Active, Data: aead.Seal(nil, nil, data, sealAAD(s.Active, key))})
}

// Open removes the platform layer. Objects written before sealing pass through unchanged.
func (s SealKeys) Open(key string, in *anypb.Any) (*anypb.Any, error) {
	if !IsSealed(in) {
		return in, nil
	}

	var o pbMetaV1.SealedObject
	if err := in.UnmarshalTo(&o); err != nil {
		return nil, err
	}

	aead, err := s.aead(o.GetKeyId())
	if err != nil {
		return nil, err
	}

	data, err := aead.Open(nil, nil, o.GetData(), sealAAD(o.GetKeyId(), key))
	if err != nil {
		return nil, err
	}

	var out anypb.Any
	if err := proto.Unmarshal(data, &out); err != nil {
		return nil, err
	}

	return &out, nil
}
