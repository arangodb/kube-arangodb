//
// DISCLAIMER
//
// Copyright 2024-2026 ArangoDB GmbH, Cologne, Germany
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

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// RESTClientOption is a function that can be used to set the RESTClientOptions of a HelmClient.
type RESTClientOption func(*rest.Config)

// RESTClientGetter defines the values of a helm REST client.
type RESTClientGetter struct {
	namespace  string
	kubeConfig []byte
	restConfig *rest.Config

	opts []RESTClientOption

	lock      sync.Mutex
	discovery *cachedDiscovery
}

// NewRESTClientGetter returns a RESTClientGetter using the provided 'namespace', 'kubeConfig' and 'restConfig'.
//
// source: https://github.com/helm/helm/issues/6910#issuecomment-601277026
func NewRESTClientGetter(namespace string, kubeConfig []byte, restConfig *rest.Config, opts ...RESTClientOption) *RESTClientGetter {
	return &RESTClientGetter{
		namespace:  namespace,
		kubeConfig: kubeConfig,
		restConfig: restConfig,
		opts:       opts,
	}
}

// ToRESTConfig returns a REST config build from a given kubeconfig.
//
// The result is always a config owned by the caller: helm (through kubectl's
// ClientForMapping) writes the API path and group version of the resource it is
// about to call into it, so handing out the provided restConfig itself lets
// concurrent helm actions send requests to each other's API group.
func (c *RESTClientGetter) ToRESTConfig() (*rest.Config, error) {
	if c.restConfig != nil {
		return rest.CopyConfig(c.restConfig), nil
	}

	return clientcmd.RESTConfigFromKubeConfig(c.kubeConfig)

}

// ToDiscoveryClient returns a CachedDiscoveryInterface that can be used as a discovery client.
//
// The cache is shared by all the getters created from the same rest config, as reading the list of the API types
// takes multiple requests and helm asks for the client in every action. Getters with their own options or
// kubeconfig keep a separate one.
func (c *RESTClientGetter) ToDiscoveryClient() (discovery.CachedDiscoveryInterface, error) {
	client, err := c.discoveryClient()
	if err != nil {
		return nil, err
	}

	client.expire()

	return client, nil
}

func (c *RESTClientGetter) discoveryClient() (*cachedDiscovery, error) {
	if c.restConfig != nil && len(c.opts) == 0 {
		return getCachedDiscovery(c.restConfig)
	}

	c.lock.Lock()
	defer c.lock.Unlock()

	if c.discovery != nil {
		return c.discovery, nil
	}

	config, err := c.ToRESTConfig()
	if err != nil {
		return nil, err
	}

	client, err := newCachedDiscovery(config, DiscoveryCacheTTL, c.opts...)
	if err != nil {
		return nil, err
	}

	c.discovery = client

	return client, nil
}

func (c *RESTClientGetter) ToRESTMapper() (meta.RESTMapper, error) {
	client, err := c.ToDiscoveryClient()
	if err != nil {
		return nil, err
	}

	return newRESTMapper(client), nil
}

func (c *RESTClientGetter) ToRawKubeConfigLoader() clientcmd.ClientConfig {
	loadingRules := clientcmd.NewDefaultClientConfigLoadingRules()
	// use the standard defaults for this client command
	// DEPRECATED: remove and replace with something more accurate
	loadingRules.DefaultClientConfig = &clientcmd.DefaultClientConfig

	overrides := &clientcmd.ConfigOverrides{ClusterDefaults: clientcmd.ClusterDefaults}
	overrides.Context.Namespace = c.namespace

	return clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loadingRules, overrides)
}
