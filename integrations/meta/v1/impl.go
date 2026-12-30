//
// DISCLAIMER
//
// Copyright 2025-2027 ArangoDB GmbH, Cologne, Germany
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
	"fmt"
	"io"
	"time"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	adbDriverV2Shared "github.com/arangodb/go-driver/v2/arangodb/shared"

	metaCache "github.com/arangodb/kube-arangodb/integrations/meta/v1/cache"
	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	"github.com/arangodb/kube-arangodb/integrations/meta/v1/encryption"
	pbSharedV1 "github.com/arangodb/kube-arangodb/integrations/shared/v1/definition"
	integrationsShared "github.com/arangodb/kube-arangodb/pkg/integrations/shared"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/arangod/db"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	utilConstantsContext "github.com/arangodb/kube-arangodb/pkg/util/constants/context"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/svc"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
)

func New(ctx context.Context, cfg Configuration) (Interface, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	c, err := NewRemoteCache(ctx, cfg.TTL)
	if err != nil {
		return nil, err
	}

	return newInternal(cfg, c), nil
}

// NewRemoteCache returns the cache of the objects which are saved in the Meta Store. The objects are kept in the local
// cache at most for the TTL, if it is set.
func NewRemoteCache(ctx context.Context, ttl time.Duration) (cache.RemoteCache[*Object], error) {
	client, ok := utilConstantsContext.ArangoDBClientCache.Get(ctx)
	if !ok {
		return nil, errors.Errorf("Unable to get arangodb client")
	}

	dbname, ok := integrationsShared.DatabaseNameContext.Get(ctx)
	if !ok {
		return nil, errors.Errorf("Unable to get DBName")
	}

	source, ok := integrationsShared.DatabaseSourceContext.Get(ctx)
	if !ok {
		return nil, errors.Errorf("Unable to get Source DB")
	}

	col := db.NewClient(client).Database(dbname).
		CreateCollection("_meta_store", source).
		WithTTLIndex("system_meta_store_object_ttl", 0, "ttl").
		Get()

	return cache.NewRemoteCacheWithTTL[*Object](col, ttl), nil
}

// newInternal returns the implementation which saves the objects in the cache. A cache which does not encrypt gets the
// encryption, which is disabled by default.
func newInternal(cfg Configuration, c cache.RemoteCache[*Object]) *implementation {
	encrypted, ok := c.(metaCache.EncryptedRemoteCache)
	if !ok {
		encrypted = metaCache.NewEncryptedRemoteCache(c, encryption.NewUnencrypted())
	}

	return &implementation{
		cfg:   cfg,
		cache: encrypted,
	}
}

// storeError returns the error of the cache for the client. The reason why an object can not be encrypted or decrypted is
// logged only, as it can name the keys of the encryption and the account they belong to.
func storeError(ctx context.Context, key string, err error) error {
	if metaCache.IsNotAllowedError(err) {
		return status.Errorf(codes.InvalidArgument, "Key %s cannot be updated: %s", key, errors.Cause(err).Error())
	}

	if !metaCache.IsEncryptionError(err) {
		return err
	}

	logger.Err(err).Str("key", key).Warn("Encryption of the object failed")

	switch {
	case ctx.Err() != nil:
		return status.FromContextError(ctx.Err()).Err()
	case encryption.IsNoEncryptionError(err):
		return status.Errorf(codes.FailedPrecondition, "Key %s cannot be used: no matching encryption is configured", key)
	case encryption.IsNotEncryptedError(err):
		return status.Errorf(codes.FailedPrecondition, "Key %s cannot be used: it is not encrypted", key)
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return status.Errorf(codes.Unavailable, "Key %s cannot be used: the encryption is not available", key)
	default:
		return status.Errorf(codes.Internal, "Key %s cannot be used: the encryption failed", key)
	}
}

var _ Interface = &implementation{}

type implementation struct {
	pbMetaV1.UnimplementedMetaV1Server

	cfg Configuration

	cache metaCache.EncryptedRemoteCache
}

func (i *implementation) Name() string {
	return pbMetaV1.Name
}

func (i *implementation) Key(parts ...string) string {
	return i.cfg.Key(parts...)
}

func (i *implementation) Health(ctx context.Context) svc.HealthState {
	return svc.Healthy
}

func (i *implementation) Register(registrar *grpc.Server) {
	pbMetaV1.RegisterMetaV1Server(registrar, i)
}

func (i *implementation) Background(ctx context.Context) {
	i.init(ctx)
}

func (i *implementation) init(ctx context.Context) {
	time.Sleep(time.Second)

	timerT := time.NewTicker(time.Second)
	defer timerT.Stop()

	for {
		err := i.cache.Init(ctx)
		if err == nil {
			return
		}

		logger.Err(err).Warn("Unable to init collection")

		select {
		case <-timerT.C:
			continue
		case <-ctx.Done():
			return
		}
	}
}

func (i *implementation) Gateway(ctx context.Context, mux *runtime.ServeMux, conn *grpc.ClientConn) error {
	return nil
}

func (i *implementation) Get(ctx context.Context, req *pbMetaV1.ObjectRequest) (_ *pbMetaV1.ObjectResponse, err error) {
	defer authenticator.LogDataAccess(ctx, "meta", "Get", req.GetKey())(&err)

	key := i.cfg.Key(req.GetKey())

	object, exists, err := i.cache.Get(ctx, key)
	if err != nil {
		return nil, storeError(ctx, key, err)
	}

	if !exists {
		return nil, status.Errorf(codes.NotFound, "Key %s not found", key)
	}

	obj := object.AsResponse()

	nobj, err := req.GetSecret().Decrypt(obj.GetObject())
	if err != nil {
		return nil, status.Errorf(codes.FailedPrecondition, "Decryption failed: %v", err)
	}

	obj.Object = nobj

	return obj, nil
}

func (i *implementation) GetBatch(ctx context.Context, request *pbMetaV1.ObjectBatchRequest) (*pbMetaV1.ObjectBatchResponse, error) {
	resp, err := util.ParallelProcessOutputErr(func(in *pbMetaV1.ObjectRequest) (*pbMetaV1.ObjectResponse, error) {
		return i.Get(ctx, in)
	}, 4, request.Items)
	if err != nil {
		return nil, err
	}

	return &pbMetaV1.ObjectBatchResponse{Items: resp}, nil
}

func (i *implementation) Set(ctx context.Context, req *pbMetaV1.SetRequest) (_ *pbMetaV1.ObjectResponse, err error) {
	defer authenticator.LogDataAccess(ctx, "meta", "Set", req.GetKey())(&err)

	key := i.cfg.Key(req.GetKey())

	if req.GetCreate() && req.Revision != nil {
		return nil, status.Errorf(codes.InvalidArgument, "Key %s cannot be created with revision %s", key, req.GetRevision())
	}

	var objMeta ObjectMeta

	objMeta.Updated = meta.Now()

	if v := req.GetTtl(); v != nil {
		objMeta.Expires = util.NewType(meta.NewTime(time.Now().Add(v.AsDuration())))
	}

	var obj Object

	obj.Meta = &objMeta
	obj.Key = key
	obj.Rev = req.Revision

	if obj.Meta.Expires != nil {
		obj.TTL = obj.Meta.Expires
	}

	obj.Object.Object = req.GetObject()

	nobj, err := req.GetSecret().Encrypt(obj.Object.Object)
	if err != nil {
		return nil, status.Errorf(codes.FailedPrecondition, "Encryption failed: %v", err)
	}

	obj.Object.Object = nobj

	if req.GetCreate() {
		created, err := i.cache.Create(ctx, key, &obj)
		if err != nil {
			return nil, storeError(ctx, key, err)
		}

		if !created {
			return nil, status.Errorf(codes.AlreadyExists, "Key %s already exists", key)
		}
	} else if err := i.cache.Put(ctx, key, &obj); err != nil {
		if adbDriverV2Shared.IsPreconditionFailed(err) {
			logger.Err(err).Str("key", key).Warn("Precondition failed")
			return nil, status.Errorf(codes.FailedPrecondition, "Key %s cannot be updated with revision %s", key, req.GetRevision())
		}

		return nil, storeError(ctx, key, err)
	}

	nObj, exists, err := i.cache.Get(ctx, key)
	if metaCache.IsEncryptionError(err) {
		// The object is saved, and its content is known. The call does not fail if it can not be decrypted right now, e.g.
		// if the encryption is not available.
		logger.Err(err).Str("key", key).Warn("Saved object cannot be decrypted, its content is returned as it was saved")

		if nObj, exists, err = i.cache.Stored(ctx, key); err == nil && exists {
			resp := nObj.AsResponse()
			resp.Object = nobj

			return resp, nil
		}
	}
	if err != nil {
		return nil, storeError(ctx, key, err)
	}

	if !exists {
		return nil, status.Errorf(codes.NotFound, "Key %s not found", key)
	}

	return nObj.AsResponse(), nil
}

func (i *implementation) Delete(ctx context.Context, req *pbMetaV1.ObjectRequest) (_ *pbSharedV1.Empty, err error) {
	defer authenticator.LogDataAccess(ctx, "meta", "Delete", req.GetKey())(&err)

	key := i.cfg.Key(req.GetKey())

	removed, err := i.cache.Remove(ctx, key)
	if err != nil {
		return nil, err
	}

	if !removed {
		return nil, status.Errorf(codes.NotFound, "Key %s not found", key)
	}

	return &pbSharedV1.Empty{}, nil
}

func (i *implementation) Move(ctx context.Context, req *pbMetaV1.MoveRequest) (_ *pbMetaV1.ObjectResponse, err error) {
	defer authenticator.LogDataAccess(ctx, "meta", "Move", fmt.Sprintf("%s -> %s", req.GetSource(), req.GetDestination()))(&err)

	from := i.cfg.Key(req.GetSource())
	to := i.cfg.Key(req.GetDestination())

	// The cache decrypts the object before it moves it, so an object which can not be read is not moved
	result, err := i.cache.Move(ctx, from, to, util.OptionalType(req.Revision, ""))
	if err != nil {
		return nil, storeError(ctx, from, err)
	}

	switch result {
	case cache.MoveResultSourceNotFound:
		return nil, status.Errorf(codes.NotFound, "Key %s not found", from)
	case cache.MoveResultRevisionConflict:
		return nil, status.Errorf(codes.FailedPrecondition, "Key %s cannot be moved with revision %s", from, req.GetRevision())
	case cache.MoveResultDestinationExists:
		return nil, status.Errorf(codes.AlreadyExists, "Key %s already exists", to)
	}

	nObj, exists, err := i.cache.Get(ctx, to)
	if err != nil {
		return nil, storeError(ctx, to, err)
	}

	if !exists {
		return nil, status.Errorf(codes.NotFound, "Key %s not found", to)
	}

	return nObj.AsResponse(), nil
}

func (i *implementation) List(req *pbMetaV1.ListRequest, server pbMetaV1.MetaV1_ListServer) (err error) {
	defer authenticator.LogDataAccess(server.Context(), "meta", "List", req.GetPrefix())(&err)

	log := logger.Str("func", "List")

	size := int(util.OptionalType(req.Batch, 128))

	if size <= 0 {
		return status.Errorf(codes.InvalidArgument, "batch cannot be smaller than 0")
	}

	resp, err := i.cache.List(server.Context(), size, util.OptionalType(req.Prefix, ""))
	if err != nil {
		log.Err(err).Debug("Failed to list objects")
		return err
	}
	defer resp.Close()

	for {
		keys, err := resp.Next(server.Context())
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}

		if err := server.Send(&pbMetaV1.ListResponseChunk{Keys: keys}); err != nil {
			log.Err(err).Debug("Failed to send ListResponseChunk")
			return err
		}
	}
}
