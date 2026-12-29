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

package kconfig

import (
	"sync"
	"time"

	apiMeta "k8s.io/apimachinery/pkg/api/meta"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/discovery/cached/memory"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/restmapper"
)

// DiscoveryCacheTTL defines how long the list of the Kubernetes API types is used before it is read again
const DiscoveryCacheTTL = 5 * time.Minute

var (
	discoveryCacheLock sync.Mutex
	discoveryCache     = map[*rest.Config]*cachedDiscovery{}
)

// GetCachedDiscovery returns the discovery client shared by all the users of the given config.
//
// The cache is kept per config object, so connections with different credentials never share it.
func GetCachedDiscovery(config *rest.Config) (discovery.CachedDiscoveryInterface, error) {
	client, err := getCachedDiscovery(config)
	if err != nil {
		return nil, err
	}

	return client, nil
}

func getCachedDiscovery(config *rest.Config) (*cachedDiscovery, error) {
	discoveryCacheLock.Lock()
	defer discoveryCacheLock.Unlock()

	if c, ok := discoveryCache[config]; ok {
		return c, nil
	}

	c, err := newCachedDiscovery(rest.CopyConfig(config), DiscoveryCacheTTL)
	if err != nil {
		return nil, err
	}

	discoveryCache[config] = c

	return c, nil
}

func newCachedDiscovery(config *rest.Config, ttl time.Duration, opts ...RESTClientOption) (*cachedDiscovery, error) {
	// The more API groups exist, the more discovery requests need to be made.
	// Given 25 API groups with about one version each, discovery needs to make 50 requests.
	// This setting is only used for discovery.
	config.Burst = 100

	for _, opt := range opts {
		opt(config)
	}

	client, err := discovery.NewDiscoveryClientForConfig(config)
	if err != nil {
		return nil, err
	}

	return &cachedDiscovery{
		CachedDiscoveryInterface: memory.NewMemCacheClient(client),
		ttl:                      ttl,
		invalidated:              time.Now(),
	}, nil
}

// cachedDiscovery is the in-memory discovery cache which can be shared, as it drops its content after the TTL
type cachedDiscovery struct {
	discovery.CachedDiscoveryInterface

	ttl time.Duration

	lock        sync.Mutex
	invalidated time.Time
}

func (c *cachedDiscovery) Invalidate() {
	c.lock.Lock()
	defer c.lock.Unlock()

	c.invalidate()
}

func (c *cachedDiscovery) invalidate() {
	c.CachedDiscoveryInterface.Invalidate()
	c.invalidated = time.Now()
}

// ServerResourcesForGroupVersion returns the resources of the group and version, without the expired content
func (c *cachedDiscovery) ServerResourcesForGroupVersion(groupVersion string) (*meta.APIResourceList, error) {
	c.expire()

	return c.CachedDiscoveryInterface.ServerResourcesForGroupVersion(groupVersion)
}

// expire drops the content if it is older than the TTL
func (c *cachedDiscovery) expire() {
	c.lock.Lock()
	defer c.lock.Unlock()

	if time.Since(c.invalidated) >= c.ttl {
		c.invalidate()
	}
}

// newRESTMapper returns the mapper on top of the shared cache.
//
// The mapper reads the API types again when a type is not found, unless the cache is fresh. The in-memory cache is
// fresh once it is filled, so a CRD installed later would never be found. Every mapper gets its own view instead,
// which is fresh only after this mapper refreshed it: a missing type causes exactly one refresh per mapper.
func newRESTMapper(client discovery.CachedDiscoveryInterface) apiMeta.RESTMapper {
	view := &discoveryView{CachedDiscoveryInterface: client}

	return restmapper.NewShortcutExpander(restmapper.NewDeferredDiscoveryRESTMapper(view), view, nil)
}

type discoveryView struct {
	discovery.CachedDiscoveryInterface

	lock      sync.Mutex
	refreshed bool
}

func (d *discoveryView) Fresh() bool {
	d.lock.Lock()
	defer d.lock.Unlock()

	return d.refreshed
}

func (d *discoveryView) Invalidate() {
	d.lock.Lock()
	defer d.lock.Unlock()

	d.CachedDiscoveryInterface.Invalidate()
	d.refreshed = true
}
