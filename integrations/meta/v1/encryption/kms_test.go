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
	"encoding/json"
	"encoding/pem"
	goHttp "net/http"
	"net/http/httptest"
	goStrings "strings"
	"testing"

	"github.com/aws/aws-sdk-go/service/kms"
	"github.com/stretchr/testify/require"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	utilAws "github.com/arangodb/kube-arangodb/pkg/util/aws"
	"github.com/arangodb/kube-arangodb/pkg/util/crypto"
	"github.com/arangodb/kube-arangodb/pkg/util/fips"
)

// testKMS is the KMS server which encrypts the data with the ID of the key.
type testKMS struct {
	// denied is the KMS action which is refused
	denied string

	// keys are the IDs of the keys of the calls, by the action
	keys map[string][]string
}

func (k *testKMS) ServeHTTP(w goHttp.ResponseWriter, r *goHttp.Request) {
	var in struct {
		KeyID          string `json:"KeyId"`
		Plaintext      []byte `json:"Plaintext"`
		CiphertextBlob []byte `json:"CiphertextBlob"`
	}

	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		w.WriteHeader(goHttp.StatusBadRequest)
		return
	}

	action := goStrings.TrimPrefix(r.Header.Get("X-Amz-Target"), "TrentService.")

	if k.keys == nil {
		k.keys = map[string][]string{}
	}
	k.keys[action] = append(k.keys[action], in.KeyID)

	if action == k.denied {
		w.WriteHeader(goHttp.StatusBadRequest)
		_, _ = w.Write([]byte(`{"__type":"AccessDeniedException","message":"not authorized"}`))
		return
	}

	out := map[string]any{}

	switch action {
	case "Encrypt":
		data, err := crypto.EncryptionKey(in.KeyID).Encrypt(in.Plaintext)
		if err != nil {
			w.WriteHeader(goHttp.StatusBadRequest)
			return
		}
		out["CiphertextBlob"] = data
	case "Decrypt":
		data, err := crypto.EncryptionKey(in.KeyID).Decrypt(in.CiphertextBlob)
		if err != nil {
			w.WriteHeader(goHttp.StatusBadRequest)
			_, _ = w.Write([]byte(`{"__type":"InvalidCiphertextException","message":"invalid ciphertext"}`))
			return
		}
		out["Plaintext"] = data
	default:
		w.WriteHeader(goHttp.StatusBadRequest)
		return
	}

	_ = json.NewEncoder(w).Encode(out)
}

func testKMSConfig(endpoint string, ca ...[]byte) utilAws.Config {
	return utilAws.Config{
		Endpoint: endpoint,
		Region:   "eu-central-1",
		TLS:      utilAws.TLS{CABytes: ca},
		Provider: utilAws.Provider{
			Type: utilAws.ProviderTypeStatic,
			Static: utilAws.ProviderConfigStatic{
				AccessKeyID:     "test",
				SecretAccessKey: goStrings.Repeat("x", 40),
			},
		},
	}
}

func newTestKMS(t *testing.T, key string) (Encryption, *testKMS) {
	server := &testKMS{}

	// The KMS is called with TLS only, with the certificate of the server as the trusted one
	s := httptest.NewTLSServer(server)
	t.Cleanup(s.Close)

	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw})

	e, err := NewKMS(key, testKMSConfig(s.URL, ca))
	require.NoError(t, err)

	return e, server
}

func Test_KMS_New(t *testing.T) {
	_, err := NewKMS("", testKMSConfig(""))
	require.EqualError(t, err, "KMS key is empty")

	e, err := NewKMS("key", testKMSConfig(""))
	require.NoError(t, err)

	k, ok := e.(kmsEncryption)
	require.True(t, ok)

	client, ok := k.client.(*kms.KMS)
	require.True(t, ok)

	if fips.Enabled() {
		require.Equal(t, "https://kms-fips.eu-central-1.amazonaws.com", client.Endpoint)
	} else {
		require.Equal(t, "https://kms.eu-central-1.amazonaws.com", client.Endpoint)
	}

	t.Run("The secrets are sent with a verified TLS connection only", func(t *testing.T) {
		for name, mod := range map[string]func(in *utilAws.Config){
			"Plain HTTP endpoint":    func(in *utilAws.Config) { in.Endpoint = "http://127.0.0.1:8080" },
			"Endpoint without https": func(in *utilAws.Config) { in.Endpoint = "127.0.0.1:8080" },
			"SSL is disabled":        func(in *utilAws.Config) { in.DisableSSL = true },
			"Certificate is not verified": func(in *utilAws.Config) {
				in.TLS.Insecure = true
			},
		} {
			t.Run(name, func(t *testing.T) {
				cfg := testKMSConfig("")
				mod(&cfg)

				_, err := NewKMS("key", cfg)
				require.Error(t, err)
			})
		}
	})

	t.Run("The region has no default", func(t *testing.T) {
		cfg := testKMSConfig("")
		cfg.Region = ""

		_, err := NewKMS("key", cfg)
		require.EqualError(t, err, "Region of the KMS key key is not set")

		// The ARN of the key has the region
		e, err := NewKMS("arn:aws:kms:eu-west-1:111122223333:key/1234abcd-12ab-34cd-56ef-1234567890ab", cfg)
		require.NoError(t, err)

		require.Contains(t, e.(kmsEncryption).client.(*kms.KMS).Endpoint, ".eu-west-1.amazonaws.com")
	})
}

func Test_KMS_Validate(t *testing.T) {
	e, server := newTestKMS(t, "key")

	require.NoError(t, e.Validate(t.Context()))

	for _, action := range []string{"Encrypt", "Decrypt"} {
		t.Run(action+" denied", func(t *testing.T) {
			server.denied = action
			require.ErrorContains(t, e.Validate(t.Context()), "not authorized")
		})
	}
}

func Test_KMS_Encrypt(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")

	e, server := newTestKMS(t, "key")

	set, err := e.Encrypt(t.Context(), secret)
	require.NoError(t, err)

	require.Equal(t, "key", set.GetId())
	require.Equal(t, pbMetaV1.EncryptedStoreObjectEncryptionType_kms, set.GetType())
	require.NotContains(t, string(set.GetSecret()), string(secret))

	t.Run("Same key", func(t *testing.T) {
		data, err := e.Decrypt(t.Context(), set)
		require.NoError(t, err)
		require.Equal(t, secret, data)

		// Both calls name the configured key, so the KMS refuses a secret which another key encrypted
		require.Equal(t, map[string][]string{"Encrypt": {"key"}, "Decrypt": {"key"}}, server.keys)
	})

	t.Run("Different key", func(t *testing.T) {
		other, _ := newTestKMS(t, "other")

		_, err := other.Decrypt(t.Context(), set)
		require.True(t, IsSetMismatchError(err))
	})

	t.Run("Different type", func(t *testing.T) {
		_, err := e.Decrypt(t.Context(), &pbMetaV1.EncryptedStoreObjectEncryptionSet{
			Id:     set.GetId(),
			Type:   pbMetaV1.EncryptedStoreObjectEncryptionType_token,
			Secret: set.GetSecret(),
		})
		require.True(t, IsSetMismatchError(err))
	})

	t.Run("Changed secret", func(t *testing.T) {
		changed := append([]byte{}, set.GetSecret()...)
		changed[len(changed)-1] ^= 1

		_, err := e.Decrypt(t.Context(), &pbMetaV1.EncryptedStoreObjectEncryptionSet{
			Id:     set.GetId(),
			Type:   set.GetType(),
			Secret: changed,
		})
		require.ErrorContains(t, err, "invalid ciphertext")
		require.False(t, IsSetMismatchError(err))
	})

	t.Run("Canceled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, err := e.Encrypt(ctx, secret)
		require.Error(t, err)

		_, err = e.Decrypt(ctx, set)
		require.Error(t, err)
	})
}
