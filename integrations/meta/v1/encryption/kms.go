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
	"bytes"
	"context"
	"net/url"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/arn"
	"github.com/aws/aws-sdk-go/aws/endpoints"
	"github.com/aws/aws-sdk-go/service/kms"
	"github.com/aws/aws-sdk-go/service/kms/kmsiface"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util"
	utilAws "github.com/arangodb/kube-arangodb/pkg/util/aws"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/fips"
)

// kmsTimeout limits the time of a single KMS call, including its retries.
const kmsTimeout = 10 * time.Second

// NewKMS returns the Encryption which encrypts the secrets with the symmetric AWS KMS key, defined by its ARN, ID or alias.
// In the FIPS mode the FIPS endpoint of the KMS is used, unless the config defines a custom one. The secrets of the
// objects are sent to the KMS, so the connection has to use TLS with a verified certificate. The region is the one of the
// config, or the one of the ARN of the key: there is no default.
func NewKMS(key string, config utilAws.Config) (Encryption, error) {
	if key == "" {
		return nil, errors.Errorf("KMS key is empty")
	}

	if config.DisableSSL || config.TLS.Insecure {
		return nil, errors.Errorf("KMS key %s requires TLS with a verified certificate", key)
	}

	if config.Endpoint != "" {
		if endpoint, err := url.Parse(config.Endpoint); err != nil || endpoint.Scheme != "https" {
			return nil, errors.Errorf("Endpoint of the KMS key %s has to use https", key)
		}
	}

	region := config.Region
	if region == "" {
		if a, err := arn.Parse(key); err == nil {
			region = a.Region
		}
	}
	if region == "" {
		return nil, errors.Errorf("Region of the KMS key %s is not set", key)
	}

	session, err := config.GetAWSSession()
	if err != nil {
		return nil, errors.Wrapf(err, "Unable to create AWS Session")
	}

	cfg := aws.NewConfig().WithRegion(region)

	if fips.Enabled() {
		cfg.UseFIPSEndpoint = endpoints.FIPSEndpointStateEnabled
	}

	return kmsEncryption{
		key:    key,
		client: kms.New(session, cfg),
	}, nil
}

type kmsEncryption struct {
	key string

	client kmsiface.KMSAPI
}

// ID returns the configured ARN, ID or alias of the KMS key. It is not a secret.
func (k kmsEncryption) ID() string {
	return k.key
}

func (k kmsEncryption) Type() pbMetaV1.EncryptedStoreObjectEncryptionType {
	return pbMetaV1.EncryptedStoreObjectEncryptionType_kms
}

// Validate encrypts and decrypts a test value, so it verifies the access to the KMS and the permissions to the key.
func (k kmsEncryption) Validate(ctx context.Context) error {
	test := []byte("validate")

	set, err := k.Encrypt(ctx, test)
	if err != nil {
		return err
	}

	data, err := k.Decrypt(ctx, set)
	if err != nil {
		return err
	}

	if !bytes.Equal(test, data) {
		return errors.Errorf("KMS key %s returned a different value than the encrypted one", k.key)
	}

	return nil
}

func (k kmsEncryption) Encrypt(ctx context.Context, secret []byte) (*pbMetaV1.EncryptedStoreObjectEncryptionSet, error) {
	ctx, cancel := context.WithTimeout(ctx, kmsTimeout)
	defer cancel()

	resp, err := k.client.EncryptWithContext(ctx, &kms.EncryptInput{
		KeyId:     util.NewType(k.key),
		Plaintext: secret,
	})
	if err != nil {
		return nil, errors.Wrapf(err, "Unable to encrypt with the KMS key %s", k.key)
	}

	return &pbMetaV1.EncryptedStoreObjectEncryptionSet{
		Id:     k.ID(),
		Type:   k.Type(),
		Secret: resp.CiphertextBlob,
	}, nil
}

func (k kmsEncryption) Decrypt(ctx context.Context, set *pbMetaV1.EncryptedStoreObjectEncryptionSet) ([]byte, error) {
	if set.GetId() != k.ID() || set.GetType() != k.Type() {
		return nil, NewSetMismatchError(k, set)
	}

	ctx, cancel := context.WithTimeout(ctx, kmsTimeout)
	defer cancel()

	// The key is set explicitly, so the KMS refuses the secrets encrypted with any other key
	resp, err := k.client.DecryptWithContext(ctx, &kms.DecryptInput{
		KeyId:          util.NewType(k.key),
		CiphertextBlob: set.GetSecret(),
	})
	if err != nil {
		return nil, errors.Wrapf(err, "Unable to decrypt with the KMS key %s", k.key)
	}

	return resp.Plaintext, nil
}
