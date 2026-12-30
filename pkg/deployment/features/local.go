//
// DISCLAIMER
//
// Copyright 2016-2026 ArangoDB GmbH, Cologne, Germany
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

package features

import (
	"fmt"
	"os"
	goStrings "strings"
	"sync"

	"github.com/spf13/cobra"
	core "k8s.io/api/core/v1"

	"github.com/arangodb/kube-arangodb/pkg/util"
)

const prefixArg = "deployment.feature"

const MinSupportedArangoDBVersion = "3.8.0"

var features Features
var featuresLock sync.Mutex
var enableAll = false

func registerFeature(f Feature) {
	featuresLock.Lock()
	defer featuresLock.Unlock()

	if _, ok := features.Get(f.Name()); ok {
		panic("Feature already registered")
	}

	features = append(features, f)

	features.Sort()
}

var internalCMD = &cobra.Command{
	Use:   "features",
	Short: "Describe all operator features",
	Run:   cmdRun,
}

// Iterator defines feature definition iterator
type Iterator func(name string, feature Feature)

// Iterate allows to iterate over all registered functions
func Iterate(iterator Iterator) {
	featuresLock.Lock()
	defer featuresLock.Unlock()

	for _, feature := range features {
		iterator(feature.Name(), feature)
	}
}

// Init initializes all registered features.
// If a feature is not provided via process's argument, then it is taken from environment variable
// or from enabled by default setting.
// Init registers the full feature tooling on cmd: the `features` describe subcommand, the
// `--deployment.feature.*` flags (seeded from the environment), and the features ConfigMap flag.
// Use it for the main operator command. A command that only needs to honor the feature gates (e.g. an
// integration/sidecar process) should use BindFlags instead, so the shared `features` subcommand is not
// re-parented onto it.
func Init(cmd *cobra.Command) error {
	cmd.AddCommand(internalCMD)

	if err := BindFlags(cmd); err != nil {
		return err
	}

	cmd.Flags().StringVar(&configMapName, "features-config-map-name", DefaultFeaturesConfigMap, "Name of the Feature Map ConfigMap")

	return nil
}

// BindFlags binds the operator feature-gate flags (`--deployment.feature.*`, plus `.all`) to cmd and
// seeds their defaults from the environment, WITHOUT registering the `features` describe subcommand or
// the features ConfigMap flag. This lets a process (e.g. a sidecar) read the gates without mutating the
// shared `internalCMD` (which Init's AddCommand would re-parent).
func BindFlags(cmd *cobra.Command) error {
	featuresLock.Lock()
	defer featuresLock.Unlock()

	f := cmd.Flags()

	featureArgName := GetFeatureArgName("all")
	f.BoolVar(&enableAll, featureArgName, isEnabledFeatureFromEnv(featureArgName), "Enable ALL Features")

	for _, feature := range features {
		z := ""

		versionDesc := string(withMinimumSupportedVersion(feature.Version()))

		if feature.EnterpriseRequired() {
			z = fmt.Sprintf("%s - Required ArangoDB EE %s", feature.Description(), versionDesc)
		} else {
			z = fmt.Sprintf("%s - Required ArangoDB %s", feature.Description(), versionDesc)
		}

		featureArgName = GetFeatureArgName(feature.Name())
		// The environment variable wins over the default, so a feature which is enabled by default can be disabled in
		// a child process, e.g. in a sidecar which gets the features of the operator from the features ConfigMap.
		enabled := feature.EnabledByDefault()
		if v, ok := featureFromEnv(featureArgName); ok {
			enabled = v
		}
		f.BoolVar(feature.EnabledPointer(), featureArgName, enabled, z)

		if ok, reason := feature.Deprecated(); ok {
			if err := f.MarkDeprecated(featureArgName, reason); err != nil {
				return err
			}
		}

		if feature.Hidden() {
			if err := f.MarkHidden(featureArgName); err != nil {
				return err
			}
		}
	}

	return nil
}

func cmdRun(_ *cobra.Command, _ []string) {
	featuresLock.Lock()
	defer featuresLock.Unlock()

	for _, feature := range features {
		println(fmt.Sprintf("Feature: %s", feature.Name()))
		println(fmt.Sprintf("Description: %s", feature.Description()))
		if deps := feature.Dependencies(); len(deps) > 0 {
			names := make([]string, len(deps))
			for id := range names {
				names[id] = deps[id].Name()
			}
			println(fmt.Sprintf("Dependencies: %s", goStrings.Join(names, ", ")))
		}
		if feature.EnabledByDefault() {
			println("Enabled: true")
		} else {
			println("Enabled: false")
		}
		if c := withMinimumSupportedVersion(feature.Version()); c != "" {
			println(fmt.Sprintf("ArangoDB Version Required: %s", c))
		}

		if c := feature.KubernetesVersion(); !c.Empty() {
			println(fmt.Sprintf("Kubernetes Version Required: %s", c))
		}

		if feature.EnterpriseRequired() {
			println("ArangoDB Edition Required: Enterprise")
		} else {
			println("ArangoDB Edition Required: Community, Enterprise")
		}

		if deps := feature.GetDependencies(); len(deps) > 0 {
			println(fmt.Sprintf("Dependencies: %v", deps))
		}

		if ok, reason := feature.Deprecated(); ok {
			println(fmt.Sprintf("Deprecated: %s", reason))
		}

		println()
	}
}

// Supported returns false when:
// - feature is disabled.
// - any feature dependency is disabled.
// - a given version is lower than minimum feature version.
// - feature expects enterprise but a given enterprise arg is not true.
func Supported(f Feature, v util.Version, enterprise bool) bool {
	if !f.Enabled() {
		return false
	}

	if f.EnterpriseRequired() && !enterprise {
		// This feature requires enterprise version but current version is not enterprise.
		return false
	}

	for _, dependency := range f.Dependencies() {
		if !Supported(dependency, v, enterprise) {
			return false
		}
	}

	if ok, err := f.Version().Validate(v); err != nil || !ok {
		return false
	}

	return true
}

// SupportedKubernetesVersion reports whether the feature's declared Kubernetes version constraint is
// satisfied by the given discovered cluster Kubernetes version. It defaults to any: a feature that
// declares no Kubernetes version constraint (the empty constraint, almost every feature) is supported
// on every Kubernetes version, so the (possibly not-yet-discovered) zero version is accepted. When a
// feature does declare a constraint, an unknown (zero) Kubernetes version fails closed.
func SupportedKubernetesVersion(f Feature, kubernetes util.Version) bool {
	c := f.KubernetesVersion()
	if c.Empty() {
		return true
	}

	ok, err := c.Validate(kubernetes)
	return err == nil && ok
}

// GetFeatureMap returns all features' arguments names.
func GetFeatureMap() map[string]bool {
	args := make(map[string]bool, len(features))
	for _, f := range features {
		args[util.NormalizeEnv(GetFeatureArgName(f.Name()))] = f.Enabled()
	}

	return args
}

// GetFeatureArgName returns feature process argument name.
func GetFeatureArgName(featureName string) string {
	return fmt.Sprintf("%s.%s", prefixArg, featureName)
}

// EnabledEnvs returns the environment variables which enable the features in a child process. A feature which is
// enabled by default, but disabled here, is disabled explicitly, as the default of the child process would enable it.
// Any other feature which is not enabled is skipped.
func EnabledEnvs(features ...Feature) []core.EnvVar {
	var envs []core.EnvVar

	for _, f := range features {
		switch {
		case f.Enabled():
			envs = append(envs, core.EnvVar{
				Name:  util.NormalizeEnv(GetFeatureArgName(f.Name())),
				Value: Enabled,
			})
		case f.EnabledByDefault():
			envs = append(envs, core.EnvVar{
				Name:  util.NormalizeEnv(GetFeatureArgName(f.Name())),
				Value: Disabled,
			})
		}
	}

	return envs
}

// isEnabledFeatureFromEnv returns true if argument is enabled as an environment variable.
func isEnabledFeatureFromEnv(arg string) bool {
	return os.Getenv(util.NormalizeEnv(arg)) == Enabled
}

// featureFromEnv returns the value of the argument if it is enabled or disabled as an environment variable. Any other
// value is ignored.
func featureFromEnv(arg string) (bool, bool) {
	switch os.Getenv(util.NormalizeEnv(arg)) {
	case Enabled:
		return true, true
	case Disabled:
		return false, true
	default:
		return false, false
	}
}

// EnableDependencies enables dependencies for features if it is required.
func EnableDependencies() {
	for {
		var changed bool

		for _, f := range features {
			if !f.Enabled() {
				continue
			}

			for _, depName := range f.GetDependencies() {
				// Don't use `dependency.Enabled` here because `constValue` is involved here, and it can not be changed.
				if enableDependencyByName(depName) {
					// Dependency is changed so list of features must be iterated once again, because this
					// dependency can turn on other dependencies.
					changed = true
				}
			}
		}

		if !changed {
			return
		}
	}
}

// enableDependencyByName enables dependency by name of a feature.
func enableDependencyByName(name string) bool {
	for _, f := range features {
		if name != f.Name() {
			continue
		}

		if ep := f.EnabledPointer(); !*ep {
			*ep = true
			return true
		}
	}

	return false
}

// Reset resets the values of the features
func Reset() {
	featuresLock.Lock()
	defer featuresLock.Unlock()

	for _, f := range features {
		f.Reset()
	}
}
