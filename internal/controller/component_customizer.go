/*
Copyright 2022 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/kubernetes/scheme"
	configv1alpha1 "k8s.io/component-base/config/v1alpha1"
	"k8s.io/utils/ptr"
	operatorv1 "sigs.k8s.io/cluster-api-operator/api/v1alpha2"
	"sigs.k8s.io/cluster-api/util"
)

const (
	managerContainerName = "manager"
	defaultVerbosity     = 1
)

// customizeObjectsFn apply provider specific customization to a list of manifests.
func customizeObjectsFn(provider operatorv1.GenericProvider) func(objs []unstructured.Unstructured) ([]unstructured.Unstructured, error) {
	return func(objs []unstructured.Unstructured) ([]unstructured.Unstructured, error) {
		results := []unstructured.Unstructured{}

		isMultipleDeployments := isMultipleDeployments(objs)

		for i := range objs {
			o := objs[i]

			if o.GetKind() == namespaceKind {
				// filter out namespaces as the targetNamespace already exists as the provider object is in it.
				continue
			}

			if o.GetNamespace() != "" {
				// only set the ownership on namespaced objects.
				ownerReferences := o.GetOwnerReferences()
				if ownerReferences == nil {
					ownerReferences = []metav1.OwnerReference{}
				}

				o.SetOwnerReferences(util.EnsureOwnerRef(ownerReferences,
					metav1.OwnerReference{
						APIVersion: provider.GetObjectKind().GroupVersionKind().GroupVersion().String(),
						Kind:       provider.GetObjectKind().GroupVersionKind().Kind,
						Name:       provider.GetName(),
						UID:        provider.GetUID(),
					}))
			}

			//nolint:nestif
			if o.GetKind() == deploymentKind {
				d := &appsv1.Deployment{}
				if err := scheme.Scheme.Convert(&o, d, nil); err != nil {
					return nil, err
				}

				providerDeployment := provider.GetSpec().Deployment
				providerManager := provider.GetSpec().Manager

				// If there are multiple deployments, check if we specify customizations for those deployments.
				// We need to skip the deployment customization if there are several deployments available
				// and the deployment name doesn't follow "ca*-controller-manager" pattern, or the provider
				// doesn't specify customizations for the deployment.
				// This is a temporary fix until CAPI provides a contract to distinguish provider deployments.
				// TODO: replace this check and just compare labels when CAPI provides the contract for that.
				if isMultipleDeployments && !isProviderManagerDeploymentName(o.GetName()) {
					additionalDeployments := provider.GetSpec().AdditionalDeployments
					// Skip the deployment if there are no additional deployments specified.
					if additionalDeployments == nil {
						results = append(results, o)
						continue
					}

					additionalProviderCustomization, ok := additionalDeployments[o.GetName()]
					if !ok {
						results = append(results, o)
						continue
					}

					providerDeployment = additionalProviderCustomization.Deployment
					providerManager = additionalProviderCustomization.Manager
				}

				if err := customizeDeployment(providerDeployment, providerManager, d); err != nil {
					return nil, err
				}

				if err := scheme.Scheme.Convert(d, &o, nil); err != nil {
					return nil, err
				}
			}

			results = append(results, o)
		}

		return results, nil
	}
}

// customizeDeployment customize provider deployment base on provider spec input.
func customizeDeployment(dSpec *operatorv1.DeploymentSpec, mSpec *operatorv1.ManagerSpec, d *appsv1.Deployment) error {
	// Customize deployment spec first.
	if dSpec != nil {
		if err := customizeDeploymentSpec(*dSpec, d); err != nil {
			return err
		}
	}

	// Run the customizeManagerContainer after, so it overrides anything in the deploymentSpec.
	if mSpec != nil {
		container := findManagerContainer(&d.Spec)
		if container == nil {
			return fmt.Errorf("cannot find %q container in deployment %q", managerContainerName, d.Name)
		}

		if err := customizeManagerContainer(mSpec, container); err != nil {
			return fmt.Errorf("failed to customize manager container: %w", err)
		}
	}

	return nil
}

func customizeDeploymentSpec(dSpec operatorv1.DeploymentSpec, d *appsv1.Deployment) error {
	if dSpec.Replicas != nil {
		replicas := int32(*dSpec.Replicas) //nolint:gosec
		d.Spec.Replicas = ptr.To(replicas)
	}

	if dSpec.Affinity != nil {
		d.Spec.Template.Spec.Affinity = dSpec.Affinity
	}

	if dSpec.NodeSelector != nil {
		d.Spec.Template.Spec.NodeSelector = dSpec.NodeSelector
	}

	if dSpec.Tolerations != nil {
		d.Spec.Template.Spec.Tolerations = *dSpec.Tolerations
	}

	if dSpec.ServiceAccountName != "" {
		d.Spec.Template.Spec.ServiceAccountName = dSpec.ServiceAccountName
	}

	if dSpec.ImagePullSecrets != nil {
		d.Spec.Template.Spec.ImagePullSecrets = dSpec.ImagePullSecrets
	}

	for _, pc := range dSpec.Containers {
		if err := customizeContainer(pc, d); err != nil {
			return err
		}
	}

	return nil
}

// findManagerContainer finds manager container in the provider deployment.
func findManagerContainer(dSpec *appsv1.DeploymentSpec) *corev1.Container {
	for ic := range dSpec.Template.Spec.Containers {
		if dSpec.Template.Spec.Containers[ic].Name == managerContainerName {
			return &dSpec.Template.Spec.Containers[ic]
		}
	}

	// This is for backward compatibility before fixing the issue https://github.com/kubernetes-sigs/cluster-api-operator/issues/787
	if len(dSpec.Template.Spec.Containers) > 0 {
		return &dSpec.Template.Spec.Containers[0]
	}

	return nil
}

// customizeManagerContainer customize manager container base on provider spec input.
func customizeManagerContainer(mSpec *operatorv1.ManagerSpec, c *corev1.Container) error {
	// ControllerManagerConfigurationSpec fields
	if mSpec.Controller != nil {
		// TODO can't find an arg for CacheSyncTimeout
		// Provider managers register concurrency flags by Kind, while keys may be a
		// bare Kind or a GroupKind.String() value such as "Cluster.cluster.x-k8s.io".
		for k, v := range mSpec.Controller.GroupKindConcurrency {
			kind, _, _ := strings.Cut(k, ".")
			c.Args = setArgs(c.Args, "--"+strings.ToLower(kind)+"-concurrency", fmt.Sprint(v))
		}
	}

	if mSpec.MaxConcurrentReconciles != 0 {
		c.Args = setArgs(c.Args, "--max-concurrent-reconciles", fmt.Sprint(mSpec.MaxConcurrentReconciles))
	}

	// Data-driven string field → CLI arg mappings.
	// NOTE: CacheNamespace maps to --namespace, which may conflict with the operator's
	// deployment model where providers watch all namespaces. The ContainerSpec.Args
	// will ignore the key "namespace" for this reason.
	stringArgMappings := []struct {
		arg, value string
	}{
		{"--namespace", mSpec.CacheNamespace},
		{"--health-addr", mSpec.Health.HealthProbeBindAddress},
		{"--metrics-bind-addr", mSpec.Metrics.BindAddress},
		{"--diagnostics-address", mSpec.Metrics.DiagnosticsAddress},
		{"--webhook-host", mSpec.Webhook.Host},
		{"--webhook-cert-dir", mSpec.Webhook.CertDir},
		{"--profiler-address", mSpec.ProfilerAddress},
	}

	for _, m := range stringArgMappings {
		if m.value != "" {
			c.Args = setArgs(c.Args, m.arg, m.value)
		}
	}

	// TODO can't find an arg for GracefulShutdownTimeout

	// Health probe endpoints
	if mSpec.Health.LivenessEndpointName != "" && c.LivenessProbe != nil && c.LivenessProbe.HTTPGet != nil {
		c.LivenessProbe.HTTPGet.Path = "/" + mSpec.Health.LivenessEndpointName
	}

	if mSpec.Health.ReadinessEndpointName != "" && c.ReadinessProbe != nil && c.ReadinessProbe.HTTPGet != nil {
		c.ReadinessProbe.HTTPGet.Path = "/" + mSpec.Health.ReadinessEndpointName
	}

	// Leader election
	if mSpec.LeaderElection != nil && mSpec.LeaderElection.LeaderElect != nil {
		c.Args = leaderElectionArgs(mSpec.LeaderElection, c.Args)
	}

	// Only pass --insecure-diagnostics when true. Some providers (e.g. CAPO) do not
	// register this flag via AddManagerOptions, and passing it unconditionally causes
	// those providers to fail on startup.
	if mSpec.Metrics.InsecureDiagnostics {
		c.Args = setArgs(c.Args, "--insecure-diagnostics", "true")
	}

	// Webhook port (pointer field requires separate handling)
	if mSpec.Webhook.Port != nil {
		c.Args = setArgs(c.Args, "--webhook-port", fmt.Sprint(*mSpec.Webhook.Port))
	}

	// Sync period (duration conversion)
	if mSpec.SyncPeriod != nil {
		syncPeriod := int(mSpec.SyncPeriod.Duration.Round(time.Second).Seconds())
		if syncPeriod > 0 {
			c.Args = setArgs(c.Args, "--sync-period", fmt.Sprintf("%ds", syncPeriod))
		}
	}

	// Verbosity (only override when non-default)
	if mSpec.Verbosity != defaultVerbosity {
		c.Args = setArgs(c.Args, "--v", fmt.Sprint(mSpec.Verbosity))
	}

	if len(mSpec.FeatureGates) > 0 {
		// Start with existing feature gates from the manifest (defaults from upstream)
		mergedGates := parseFeatureGates(c.Args)

		// Merge user-specified feature gates (user values override defaults)
		for fg, val := range mSpec.FeatureGates {
			mergedGates[fg] = val
		}

		fgValue := make([]string, 0, len(mergedGates))
		for fg, val := range mergedGates {
			fgValue = append(fgValue, fg+"="+strconv.FormatBool(val))
		}

		sort.Strings(fgValue)
		c.Args = setArgs(c.Args, "--feature-gates", strings.Join(fgValue, ","))
	}

	for k, v := range mSpec.AdditionalArgs {
		// Make sure the key is not already in the args
		for _, arg := range c.Args {
			if strings.HasPrefix(arg, k+"=") {
				return fmt.Errorf("arg %q already exists", k)
			}
		}

		c.Args = setArgs(c.Args, k, v)
	}

	return nil
}

// customizeContainer customize provider container base on provider spec input.
func customizeContainer(cSpec operatorv1.ContainerSpec, d *appsv1.Deployment) error {
	for j, c := range d.Spec.Template.Spec.Containers {
		if c.Name == cSpec.Name {
			for an, av := range cSpec.Args {
				c.Args = setArgs(c.Args, an, av)
			}

			for _, se := range cSpec.Env {
				c.Env = removeEnv(c.Env, se.Name)
				c.Env = append(c.Env, se)
			}

			if cSpec.Resources != nil {
				c.Resources = *cSpec.Resources
			}

			if cSpec.ImageURL != nil {
				c.Image = *cSpec.ImageURL
			}

			if cSpec.Command != nil {
				c.Command = cSpec.Command
			}

			d.Spec.Template.Spec.Containers[j] = c

			return nil
		}
	}

	return fmt.Errorf("cannot find container %q in deployment %q", cSpec.Name, d.Name)
}

// parseFeatureGates parses existing --feature-gates argument and returns a map of feature gates.
// This allows user-specified feature gates to be merged with defaults instead of replacing them entirely.
func parseFeatureGates(args []string) map[string]bool {
	gates := make(map[string]bool)

	for _, arg := range args {
		if !strings.HasPrefix(arg, "--feature-gates=") {
			continue
		}

		value := strings.TrimPrefix(arg, "--feature-gates=")

		for _, gate := range strings.Split(value, ",") {
			parts := strings.SplitN(gate, "=", 2)
			if len(parts) == 2 {
				gates[parts[0]] = parts[1] == operatorv1.TrueValue
			}
		}

		break
	}

	return gates
}

// setArg set container arguments.
func setArgs(args []string, name, value string) []string {
	for i, a := range args {
		if strings.HasPrefix(a, name+"=") {
			args[i] = name + "=" + value

			return args
		}
	}

	return append(args, name+"="+value)
}

// removeEnv remove container environment.
func removeEnv(envs []corev1.EnvVar, name string) []corev1.EnvVar {
	for i, a := range envs {
		if a.Name == name {
			copy(envs[i:], envs[i+1:])

			return envs[:len(envs)-1]
		}
	}

	return envs
}

// leaderElectionArgs set leader election flags.
func leaderElectionArgs(lec *configv1alpha1.LeaderElectionConfiguration, args []string) []string {
	args = setArgs(args, "--leader-elect", strconv.FormatBool(*lec.LeaderElect))

	if *lec.LeaderElect {
		if lec.ResourceName != "" && lec.ResourceNamespace != "" {
			args = setArgs(args, "--leader-election-id", lec.ResourceNamespace+"/"+lec.ResourceName)
		}

		leaseDuration := int(lec.LeaseDuration.Duration.Round(time.Second).Seconds())

		if leaseDuration > 0 {
			args = setArgs(args, "--leader-elect-lease-duration", fmt.Sprintf("%ds", leaseDuration))
		}

		renewDuration := int(lec.RenewDeadline.Duration.Round(time.Second).Seconds())

		if renewDuration > 0 {
			args = setArgs(args, "--leader-elect-renew-deadline", fmt.Sprintf("%ds", renewDuration))
		}

		retryDuration := int(lec.RetryPeriod.Duration.Round(time.Second).Seconds())

		if retryDuration > 0 {
			args = setArgs(args, "--leader-elect-retry-period", fmt.Sprintf("%ds", retryDuration))
		}
	}

	return args
}

// isMultipleDeployments check if there are multiple deployments in the manifests.
func isMultipleDeployments(objs []unstructured.Unstructured) bool {
	var numberOfDeployments int

	for i := range objs {
		o := objs[i]

		if o.GetKind() == deploymentKind {
			numberOfDeployments++
		}
	}

	return numberOfDeployments > 1
}

// isProviderManagerDeploymentName checks that the provided follows the provider manager deployment name pattern: "ca*-controller-manager".
func isProviderManagerDeploymentName(name string) bool {
	return strings.HasPrefix(name, "ca") && strings.HasSuffix(name, "-controller-manager")
}
