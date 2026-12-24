//
// DISCLAIMER
//
// Copyright 2025-2026 ArangoDB GmbH, Cologne, Germany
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
	"io"
	"time"

	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	adbDriverV2Shared "github.com/arangodb/go-driver/v2/arangodb/shared"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	pbSharedV1 "github.com/arangodb/kube-arangodb/integrations/shared/v1/definition"
	integrationsShared "github.com/arangodb/kube-arangodb/pkg/integrations/shared"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/arangod/db"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	utilConstantsContext "github.com/arangodb/kube-arangodb/pkg/util/constants/context"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/svc"
)

func New(ctx context.Context, cfg Configuration) (Interface, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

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

	return newInternal(cfg, cache.NewRemoteCacheWithTTL[*Object](col, cfg.TTL)), nil
}

func newInternal(cfg Configuration, c cache.RemoteCache[*Object]) *implementation {
	return &implementation{
		cfg:   cfg,
		cache: c,
	}
}

var _ Interface = &implementation{}

type implementation struct {
	pbMetaV1.UnimplementedMetaV1Server

	cfg Configuration

	cache cache.RemoteCache[*Object]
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

func (i *implementation) Get(ctx context.Context, req *pbMetaV1.ObjectRequest) (*pbMetaV1.ObjectResponse, error) {
	key := i.cfg.Key(req.GetKey())

	object, exists, err := i.cache.Get(ctx, key)
	if err != nil {
		return nil, err
	}

	if !exists {
		return nil, status.Errorf(codes.NotFound, "Key %s not found", key)
	}

	obj, err := i.response(object)
	if err != nil {
		// The copy in memory can still need a key that is gone, the next call reads the stored object
		i.cache.Invalidate(ctx, key)

		return nil, err
	}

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

func (i *implementation) Set(ctx context.Context, req *pbMetaV1.SetRequest) (*pbMetaV1.ObjectResponse, error) {
	key := i.cfg.Key(req.GetKey())

	plain := req.GetSecret().GetToken() == nil

	if plain {
		if IsSealed(req.GetObject()) {
			return nil, status.Errorf(codes.InvalidArgument, "Object is already sealed")
		}

		if _, err := i.getPlain(ctx, req.GetKey()); err != nil && status.Code(err) != codes.NotFound {
			return nil, err
		}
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

	if !plain {
		keys, err := i.cfg.sealKeys()
		if err == nil {
			nobj, err = keys.Seal(key, nobj)
		}
		if err != nil {
			// Callers take FailedPrecondition for a wrong revision and do not try again.
			return nil, status.Errorf(codes.Unavailable, "Sealing failed: %v", err)
		}
	}

	obj.Object.Object = nobj

	if err := i.cache.Put(ctx, key, &obj); err != nil {
		if adbDriverV2Shared.IsPreconditionFailed(err) {
			logger.Err(err).Str("key", key).Warn("Precondition failed")
			return nil, status.Errorf(codes.FailedPrecondition, "Key %s cannot be updated with revision %s", key, req.GetRevision())
		}

		return nil, err
	}

	if plain {
		return i.getPlain(ctx, req.GetKey())
	}

	nObj, exists, err := i.cache.Get(ctx, key)
	if err != nil {
		return nil, err
	}

	if !exists {
		return nil, status.Errorf(codes.NotFound, "Key %s not found", key)
	}

	return i.response(nObj)
}

// response removes the platform layer, so callers see the same object as before sealing.
func (i *implementation) response(object *Object) (*pbMetaV1.ObjectResponse, error) {
	resp := object.AsResponse()

	// Only sealed objects depend on the keys
	if !IsSealed(resp.GetObject()) {
		return resp, nil
	}

	keys, err := i.cfg.sealKeys()
	if err != nil {
		return nil, status.Errorf(codes.Unavailable, "Unsealing failed: %v", err)
	}

	obj, err := keys.Open(object.GetKey(), resp.GetObject())
	if err != nil {
		return nil, status.Errorf(codes.Unavailable, "Unsealing failed: %v", err)
	}

	resp.Object = obj

	return resp, nil
}

func (i *implementation) Delete(ctx context.Context, req *pbMetaV1.ObjectRequest) (*pbSharedV1.Empty, error) {
	key := i.cfg.Key(req.GetKey())

	if req.GetSecret().GetToken() == nil {
		if _, err := i.getPlain(ctx, req.GetKey()); err != nil {
			return nil, err
		}
	}

	removed, err := i.cache.Remove(ctx, key)
	if err != nil {
		return nil, err
	}

	if !removed {
		return nil, status.Errorf(codes.NotFound, "Key %s not found", key)
	}

	return &pbSharedV1.Empty{}, nil
}

func (i *implementation) Move(ctx context.Context, req *pbMetaV1.MoveRequest) (*pbMetaV1.ObjectResponse, error) {
	from := i.cfg.Key(req.GetSource())
	to := i.cfg.Key(req.GetDestination())

	source, err := i.getPlain(ctx, req.GetSource())
	if err != nil {
		return nil, err
	}

	// Move only what was checked, a sealed object cannot be opened under another key
	rev := util.FirstNotDefault(req.GetRevision(), source.GetRevision())

	result, err := i.cache.Move(ctx, from, to, rev)
	if err != nil {
		return nil, err
	}

	switch result {
	case cache.MoveResultSourceNotFound:
		return nil, status.Errorf(codes.NotFound, "Key %s not found", from)
	case cache.MoveResultRevisionConflict:
		return nil, status.Errorf(codes.FailedPrecondition, "Key %s cannot be moved with revision %s", from, rev)
	case cache.MoveResultDestinationExists:
		return nil, status.Errorf(codes.AlreadyExists, "Key %s already exists", to)
	}

	return i.getPlain(ctx, req.GetDestination())
}

// getPlain reads an object for a request without a secret. Get refuses an encrypted one, so such a request
// cannot change, delete or move it either.
func (i *implementation) getPlain(ctx context.Context, key string) (*pbMetaV1.ObjectResponse, error) {
	// An object with a TTL can be cached
	i.cache.Invalidate(ctx, i.cfg.Key(key))

	return i.Get(ctx, &pbMetaV1.ObjectRequest{Key: key})
}

func (i *implementation) List(req *pbMetaV1.ListRequest, server pbMetaV1.MetaV1_ListServer) error {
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
