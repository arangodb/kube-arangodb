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
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util"
	utilConstantsContext "github.com/arangodb/kube-arangodb/pkg/util/constants/context"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
)

// Permissive mode: the ordinary evaluator allows everything, the strict one denies.
func Test_WithRBAC_StrictForSecret(t *testing.T) {
	parent := &fakeMeta{}
	permissive := utilConstantsContext.AuthZClientPlugin.Set(t.Context(), allowAll(nil))

	_, err := WithRBAC(permissive, parent)
	require.EqualError(t, err, "Unable to get AuthZ Client Strict Plugin")

	denied, err := WithRBAC(utilConstantsContext.AuthZClientStrictPlugin.Set(permissive, denyAll()), parent)
	require.NoError(t, err)
	allowed, err := WithRBAC(utilConstantsContext.AuthZClientStrictPlugin.Set(permissive, allowAll(nil)), parent)
	require.NoError(t, err)

	anonymous := authenticator.WithIdentity(t.Context(), &authenticator.Identity{User: util.NewType(authenticator.AnonymousUser)})

	for name, call := range map[string]func(r Interface, ctx context.Context, s *pbMetaV1.ObjectSecret) error{
		"Get": func(r Interface, ctx context.Context, s *pbMetaV1.ObjectSecret) error {
			_, err := r.Get(ctx, &pbMetaV1.ObjectRequest{Key: "k", Secret: s})
			return err
		},
		"GetBatch": func(r Interface, ctx context.Context, s *pbMetaV1.ObjectSecret) error {
			_, err := r.GetBatch(ctx, &pbMetaV1.ObjectBatchRequest{Items: []*pbMetaV1.ObjectRequest{{Key: "a"}, {Key: "k", Secret: s}}})
			return err
		},
		"Set": func(r Interface, ctx context.Context, s *pbMetaV1.ObjectSecret) error {
			_, err := r.Set(ctx, &pbMetaV1.SetRequest{Key: "k", Secret: s})
			return err
		},
		"Delete": func(r Interface, ctx context.Context, s *pbMetaV1.ObjectSecret) error {
			_, err := r.Delete(ctx, &pbMetaV1.ObjectRequest{Key: "k", Secret: s})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, call(denied, anonymous, nil), "a call without a secret follows the configured mode")
			require.NoError(t, call(allowed, caller(), tokenSecret()))

			gets, sets, deletes := parent.getCount(), parent.setCount(), parent.deleteCount()
			require.Equal(t, codes.PermissionDenied, status.Code(call(denied, caller(), tokenSecret())))
			require.Equal(t, codes.Unauthenticated, status.Code(call(allowed, anonymous, tokenSecret())))
			require.Equal(t, []int{gets, sets, deletes}, []int{parent.getCount(), parent.setCount(), parent.deleteCount()})
		})
	}
}
