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
	"reflect"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes/scheme"
	configv1alpha1 "k8s.io/component-base/config/v1alpha1"
	"k8s.io/utils/ptr"

	operatorv1 "sigs.k8s.io/cluster-api-operator/api/v1alpha2"
)

func TestCustomizeDeployment(t *testing.T) {
	sevenHours, _ := time.ParseDuration("7h")
	memTestQuantity, _ := resource.ParseQuantity("16Gi")
	managerDepl := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "manager",
			Namespace: metav1.NamespaceSystem,
		},
		Spec: appsv1.DeploymentSpec{
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Name: "manager",
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{
							Name:  "kube-rbac-proxy",
							Image: "registry.k8s.io/a-kube-rbac-proxy:v0.13.1",
						},
						{
							Name:  "manager",
							Image: "registry.k8s.io/a-manager:1.6.2",
							Env: []corev1.EnvVar{
								{
									Name:  "test1",
									Value: "value1",
								},
							},
							Args: []string{"--webhook-port=2345"},
							LivenessProbe: &corev1.Probe{
								ProbeHandler: corev1.ProbeHandler{
									HTTPGet: &corev1.HTTPGetAction{
										Path: "/healthz",
										Port: intstr.FromString("healthz"),
									},
								},
							},
							ReadinessProbe: &corev1.Probe{
								ProbeHandler: corev1.ProbeHandler{
									HTTPGet: &corev1.HTTPGetAction{
										Path: "/readyz",
										Port: intstr.FromString("healthz"),
									},
								},
							},
						},
					},
				},
			},
		},
	}
	tests := []struct {
		name                   string
		inputDeploymentSpec    *operatorv1.DeploymentSpec
		inputManagerSpec       *operatorv1.ManagerSpec
		expectedDeploymentSpec func(*appsv1.DeploymentSpec) (*appsv1.DeploymentSpec, bool)
		expectedError          bool
	}{
		{
			name:                "empty",
			inputDeploymentSpec: &operatorv1.DeploymentSpec{},
			expectedDeploymentSpec: func(inputDS *appsv1.DeploymentSpec) (*appsv1.DeploymentSpec, bool) {
				if !reflect.DeepEqual(inputDS.Replicas, managerDepl.Spec.Replicas) {
					return &managerDepl.Spec, false
				}

				if !reflect.DeepEqual(inputDS.Template.Spec.NodeSelector, managerDepl.Spec.Template.Spec.NodeSelector) {
					return &managerDepl.Spec, false
				}

				if !reflect.DeepEqual(inputDS.Template.Spec.Tolerations, managerDepl.Spec.Template.Spec.Tolerations) {
					return &managerDepl.Spec, false
				}

				if !reflect.DeepEqual(inputDS.Template.Spec.Affinity, managerDepl.Spec.Template.Spec.Affinity) {
					return &managerDepl.Spec, false
				}

				if !reflect.DeepEqual(inputDS.Template.Spec.Containers, managerDepl.Spec.Template.Spec.Containers) {
					return &managerDepl.Spec, false
				}

				return &managerDepl.Spec, true
			},
		},
		{
			name: "only replicas modified",
			inputDeploymentSpec: &operatorv1.DeploymentSpec{
				Replicas: ptr.To(3),
			},
			expectedDeploymentSpec: func(inputDS *appsv1.DeploymentSpec) (*appsv1.DeploymentSpec, bool) {
				expectedDS := &appsv1.DeploymentSpec{
					Replicas: ptr.To(int32(3)),
				}

				return expectedDS, reflect.DeepEqual(inputDS.Replicas, expectedDS.Replicas)
			},
		},
		{
			name: "only node selector modified",
			inputDeploymentSpec: &operatorv1.DeploymentSpec{
				NodeSelector: map[string]string{"a": "b"},
			},
			expectedDeploymentSpec: func(inputDS *appsv1.DeploymentSpec) (*appsv1.DeploymentSpec, bool) {
				expectedDS := &appsv1.DeploymentSpec{
					Template: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							NodeSelector: map[string]string{"a": "b"},
						},
					},
				}

				return expectedDS, reflect.DeepEqual(inputDS.Template.Spec.NodeSelector, expectedDS.Template.Spec.NodeSelector)
			},
		},
		{
			name: "only tolerations modified",
			inputDeploymentSpec: &operatorv1.DeploymentSpec{
				Tolerations: ptr.To([]corev1.Toleration{
					{
						Key:    "node-role.kubernetes.io/master",
						Effect: corev1.TaintEffectNoSchedule,
					},
				}),
			},
			expectedDeploymentSpec: func(inputDS *appsv1.DeploymentSpec) (*appsv1.DeploymentSpec, bool) {
				expectedDS := &appsv1.DeploymentSpec{
					Template: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							Tolerations: []corev1.Toleration{
								{
									Key:    "node-role.kubernetes.io/master",
									Effect: corev1.TaintEffectNoSchedule,
								},
							},
						},
					},
				}

				return expectedDS, reflect.DeepEqual(inputDS.Template.Spec.Tolerations, expectedDS.Template.Spec.Tolerations)
			},
		},
		{
			name: "only affinity modified",
			inputDeploymentSpec: &operatorv1.DeploymentSpec{
				Affinity: &corev1.Affinity{
					NodeAffinity: &corev1.NodeAffinity{
						RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
							NodeSelectorTerms: []corev1.NodeSelectorTerm{
								{
									MatchExpressions: []corev1.NodeSelectorRequirement{},
								},
							},
						},
					},
				},
			},
			expectedDeploymentSpec: func(inputDS *appsv1.DeploymentSpec) (*appsv1.DeploymentSpec, bool) {
				expectedDS := &appsv1.DeploymentSpec{
					Template: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							Affinity: &corev1.Affinity{
								NodeAffinity: &corev1.NodeAffinity{
									RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
										NodeSelectorTerms: []corev1.NodeSelectorTerm{
											{
												MatchExpressions: []corev1.NodeSelectorRequirement{},
											},
										},
									},
								},
							},
						},
					},
				}

				return expectedDS, reflect.DeepEqual(inputDS.Template.Spec.Affinity, expectedDS.Template.Spec.Affinity)
			},
		},
		{
			name: "only serviceAccountName modified",
			inputDeploymentSpec: &operatorv1.DeploymentSpec{
				ServiceAccountName: "foo-service-account",
			},
			expectedDeploymentSpec: func(inputDS *appsv1.DeploymentSpec) (*appsv1.DeploymentSpec, bool) {
				expectedDS := &appsv1.DeploymentSpec{
					Template: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							ServiceAccountName: "foo-service-account",
						},
					},
				}

				return expectedDS, reflect.DeepEqual(inputDS.Template.Spec.ServiceAccountName, expectedDS.Template.Spec.ServiceAccountName)
			},
		},
		{
			name: "only image pull secrets modified",
			inputDeploymentSpec: &operatorv1.DeploymentSpec{
				ImagePullSecrets: []corev1.LocalObjectReference{
					{
						Name: "test",
					},
				},
			},
			expectedDeploymentSpec: func(inputDS *appsv1.DeploymentSpec) (*appsv1.DeploymentSpec, bool) {
				expectedDS := &appsv1.DeploymentSpec{
					Template: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							ImagePullSecrets: []corev1.LocalObjectReference{
								{
									Name: "test",
								},
							},
						},
					},
				}

				return expectedDS, reflect.DeepEqual(inputDS.Template.Spec.ImagePullSecrets, expectedDS.Template.Spec.ImagePullSecrets)
			},
		},
		{
			name: "only containers modified",
			inputDeploymentSpec: &operatorv1.DeploymentSpec{
				Containers: []operatorv1.ContainerSpec{
					{
						Name:     "manager",
						ImageURL: ptr.To("quay.io/dev/mydns:v3.4.2"),
						Env: []corev1.EnvVar{
							{
								Name:  "test1",
								Value: "value2",
							},
							{
								Name:  "new1",
								Value: "value22",
							},
						},
						Args: map[string]string{
							"--webhook-port": "3456",
							"--log_dir":      "/var/log",
						},
						Resources: &corev1.ResourceRequirements{
							Requests: corev1.ResourceList{corev1.ResourceMemory: memTestQuantity},
						},
					},
				},
			},
			expectedDeploymentSpec: func(inputDS *appsv1.DeploymentSpec) (*appsv1.DeploymentSpec, bool) {
				expectedDS := &appsv1.DeploymentSpec{
					Template: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							Containers: []corev1.Container{
								{
									Name:  "kube-rbac-proxy",
									Image: "registry.k8s.io/a-kube-rbac-proxy:v0.13.1",
								},
								{
									Name:  "manager",
									Image: "quay.io/dev/mydns:v3.4.2",
									Env: []corev1.EnvVar{
										{
											Name:  "test1",
											Value: "value2",
										},
										{
											Name:  "new1",
											Value: "value22",
										},
									},
									Args: []string{
										"--webhook-port=3456",
										"--log_dir=/var/log",
									},
									Resources: corev1.ResourceRequirements{
										Requests: corev1.ResourceList{corev1.ResourceMemory: memTestQuantity},
									},
								},
							},
						},
					},
				}
				if !reflect.DeepEqual(inputDS.Template.Spec.Containers[0].Name, expectedDS.Template.Spec.Containers[0].Name) {
					return expectedDS, false
				}

				if !reflect.DeepEqual(inputDS.Template.Spec.Containers[0].Image, expectedDS.Template.Spec.Containers[0].Image) {
					return expectedDS, false
				}

				if !reflect.DeepEqual(inputDS.Template.Spec.Containers[0].Env, expectedDS.Template.Spec.Containers[0].Env) {
					return expectedDS, false
				}

				if !reflect.DeepEqual(inputDS.Template.Spec.Containers[0].Args, expectedDS.Template.Spec.Containers[0].Args) {
					return expectedDS, false
				}

				if !reflect.DeepEqual(inputDS.Template.Spec.Containers[0].Resources, expectedDS.Template.Spec.Containers[0].Resources) {
					return expectedDS, false
				}

				return expectedDS, true
			},
		},
		{
			name: "all deployment options",
			inputDeploymentSpec: &operatorv1.DeploymentSpec{
				Replicas:     ptr.To(3),
				NodeSelector: map[string]string{"a": "b"},
				Tolerations: ptr.To([]corev1.Toleration{
					{
						Key:    "node-role.kubernetes.io/master",
						Effect: corev1.TaintEffectNoSchedule,
					},
				}),
				Affinity: &corev1.Affinity{
					NodeAffinity: &corev1.NodeAffinity{
						RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
							NodeSelectorTerms: []corev1.NodeSelectorTerm{
								{
									MatchExpressions: []corev1.NodeSelectorRequirement{},
								},
							},
						},
					},
				},
				ImagePullSecrets: []corev1.LocalObjectReference{
					{
						Name: "test",
					},
				},
				Containers: []operatorv1.ContainerSpec{
					{
						Name:     "manager",
						ImageURL: ptr.To("quay.io/dev/mydns:v3.4.2"),
						Env: []corev1.EnvVar{
							{
								Name:  "test1",
								Value: "value2",
							},
							{
								Name:  "new1",
								Value: "value22",
							},
						},
						Args: map[string]string{
							"--webhook-port": "3456",
							"--log_dir":      "/var/log",
						},
						Resources: &corev1.ResourceRequirements{
							Requests: corev1.ResourceList{corev1.ResourceMemory: memTestQuantity},
						},
						Command: []string{"/expected"},
					},
				},
			},
			expectedDeploymentSpec: func(inputDS *appsv1.DeploymentSpec) (*appsv1.DeploymentSpec, bool) {
				expectedDS := &appsv1.DeploymentSpec{
					Replicas: ptr.To(int32(3)),
					Template: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							NodeSelector: map[string]string{"a": "b"},
							Tolerations: []corev1.Toleration{
								{
									Key:    "node-role.kubernetes.io/master",
									Effect: corev1.TaintEffectNoSchedule,
								},
							},
							Affinity: &corev1.Affinity{
								NodeAffinity: &corev1.NodeAffinity{
									RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
										NodeSelectorTerms: []corev1.NodeSelectorTerm{
											{
												MatchExpressions: []corev1.NodeSelectorRequirement{},
											},
										},
									},
								},
							},
							ImagePullSecrets: []corev1.LocalObjectReference{
								{
									Name: "test",
								},
							},
							Containers: []corev1.Container{
								{
									Name:  "kube-rbac-proxy",
									Image: "registry.k8s.io/a-kube-rbac-proxy:v0.13.1",
								},
								{
									Name:  "manager",
									Image: "quay.io/dev/mydns:v3.4.2",
									Env: []corev1.EnvVar{
										{
											Name:  "test1",
											Value: "value2",
										},
										{
											Name:  "new1",
											Value: "value22",
										},
									},
									Args: []string{
										"--webhook-port=3456",
										"--log_dir=/var/log",
									},
									Resources: corev1.ResourceRequirements{
										Requests: corev1.ResourceList{corev1.ResourceMemory: memTestQuantity},
									},
									Command: []string{"/expected"},
								},
							},
						},
					},
				}

				if !reflect.DeepEqual(inputDS.Replicas, expectedDS.Replicas) {
					return expectedDS, false
				}

				if !reflect.DeepEqual(inputDS.Template.Spec.NodeSelector, expectedDS.Template.Spec.NodeSelector) {
					return expectedDS, false
				}

				if !reflect.DeepEqual(inputDS.Template.Spec.Tolerations, expectedDS.Template.Spec.Tolerations) {
					return expectedDS, false
				}

				if !reflect.DeepEqual(inputDS.Template.Spec.Affinity, expectedDS.Template.Spec.Affinity) {
					return expectedDS, false
				}

				if !reflect.DeepEqual(inputDS.Template.Spec.Containers[0].Name, expectedDS.Template.Spec.Containers[0].Name) {
					return expectedDS, false
				}

				if !reflect.DeepEqual(inputDS.Template.Spec.Containers[0].Image, expectedDS.Template.Spec.Containers[0].Image) {
					return expectedDS, false
				}

				if !reflect.DeepEqual(inputDS.Template.Spec.Containers[0].Env, expectedDS.Template.Spec.Containers[0].Env) {
					return expectedDS, false
				}

				if !reflect.DeepEqual(inputDS.Template.Spec.Containers[0].Args, expectedDS.Template.Spec.Containers[0].Args) {
					return expectedDS, false
				}

				if !reflect.DeepEqual(inputDS.Template.Spec.Containers[0].Resources, expectedDS.Template.Spec.Containers[0].Resources) {
					return expectedDS, false
				}

				if !reflect.DeepEqual(inputDS.Template.Spec.Containers[0].Command, expectedDS.Template.Spec.Containers[0].Command) {
					return expectedDS, false
				}

				return expectedDS, true
			},
		},
		{
			name: "all manager options",
			inputManagerSpec: &operatorv1.ManagerSpec{
				FeatureGates:    map[string]bool{"TEST": true, "ANOTHER": false},
				ProfilerAddress: "localhost:1234",
				Verbosity:       5,
				ControllerManagerConfiguration: operatorv1.ControllerManagerConfiguration{
					CacheNamespace: "testNS",
					SyncPeriod:     &metav1.Duration{Duration: sevenHours},
					Controller:     &operatorv1.ControllerConfigurationSpec{GroupKindConcurrency: map[string]int{"machine": 3}},
					Metrics:        operatorv1.ControllerMetrics{BindAddress: ":4567"},
					Health: operatorv1.ControllerHealth{
						HealthProbeBindAddress: ":6789",
						ReadinessEndpointName:  "readyish",
						LivenessEndpointName:   "mostly",
					},
					Webhook: operatorv1.ControllerWebhook{
						Port:    ptr.To(3579),
						CertDir: "/tmp/certs",
					},
					LeaderElection: &configv1alpha1.LeaderElectionConfiguration{
						LeaderElect:       ptr.To(true),
						ResourceName:      "foo",
						ResourceNamespace: "here",
						LeaseDuration:     metav1.Duration{Duration: sevenHours},
						RenewDeadline:     metav1.Duration{Duration: sevenHours},
						RetryPeriod:       metav1.Duration{Duration: sevenHours},
					},
				},
				AdditionalArgs: map[string]string{
					"--test-option":    "test-value",
					"--another-option": "another-value",
				},
			},
			expectedDeploymentSpec: func(inputDS *appsv1.DeploymentSpec) (*appsv1.DeploymentSpec, bool) {
				expectedDS := &appsv1.DeploymentSpec{
					Template: corev1.PodTemplateSpec{
						ObjectMeta: metav1.ObjectMeta{
							Name: "manager",
						},
						Spec: corev1.PodSpec{
							Containers: []corev1.Container{
								{
									Name:  "kube-rbac-proxy",
									Image: "registry.k8s.io/a-kube-rbac-proxy:v0.13.1",
								},
								{
									Name:  "manager",
									Image: "registry.k8s.io/a-manager:1.6.2",
									Env: []corev1.EnvVar{
										{
											Name:  "test1",
											Value: "value1",
										},
									},
									Args: []string{
										"--webhook-port=3579",
										"--machine-concurrency=3",
										"--namespace=testNS",
										"--health-addr=:6789",
										"--leader-elect=true",
										"--leader-election-id=here/foo",
										"--leader-elect-lease-duration=25200s",
										"--leader-elect-renew-deadline=25200s",
										"--leader-elect-retry-period=25200s",
										"--metrics-bind-addr=:4567",
										"--webhook-cert-dir=/tmp/certs",
										"--sync-period=25200s",
										"--profiler-address=localhost:1234",
										"--v=5",
										"--feature-gates=ANOTHER=false,TEST=true",
										"--test-option=test-value",
										"--another-option=another-value",
									},
									LivenessProbe: &corev1.Probe{
										ProbeHandler: corev1.ProbeHandler{
											HTTPGet: &corev1.HTTPGetAction{
												Path: "/mostly",
												Port: intstr.FromString("healthz"),
											},
										},
									},
									ReadinessProbe: &corev1.Probe{
										ProbeHandler: corev1.ProbeHandler{
											HTTPGet: &corev1.HTTPGetAction{
												Path: "/readyish",
												Port: intstr.FromString("healthz"),
											},
										},
									},
								},
							},
						},
					},
				}

				return expectedDS, reflect.DeepEqual(inputDS.Template.Spec.Containers[0], expectedDS.Template.Spec.Containers[0])
			},
		},
		{
			name: "additional arg already in args list with different value",
			inputManagerSpec: &operatorv1.ManagerSpec{
				ControllerManagerConfiguration: operatorv1.ControllerManagerConfiguration{
					Webhook: operatorv1.ControllerWebhook{
						Port:    ptr.To(3579),
						CertDir: "/tmp/certs",
					},
				},
				AdditionalArgs: map[string]string{
					"--test-option":    "test-value",
					"--webhook-port":   "0000",
					"--another-option": "another-value",
				},
			},
			expectedError: true,
		},
		{
			name: "additional arg already in args list with same value",
			inputManagerSpec: &operatorv1.ManagerSpec{
				ControllerManagerConfiguration: operatorv1.ControllerManagerConfiguration{
					Webhook: operatorv1.ControllerWebhook{
						Port:    ptr.To(3579),
						CertDir: "/tmp/certs",
					},
				},
				AdditionalArgs: map[string]string{
					"--test-option":    "test-value",
					"--webhook-port":   "3579",
					"--another-option": "another-value",
				},
			},
			expectedError: true,
		},
		{
			name: "container customization for non-existent container",
			inputDeploymentSpec: &operatorv1.DeploymentSpec{
				Containers: []operatorv1.ContainerSpec{
					{
						Name:     "NON-EXISTENT",
						ImageURL: ptr.To("quay.io/dev/mydns:v3.4.2"),
					},
				},
			},
			expectedError: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			deployment := managerDepl.DeepCopy()
			if err := customizeDeployment(tc.inputDeploymentSpec, tc.inputManagerSpec, deployment); err != nil {
				if tc.expectedError {
					return
				}

				t.Error(err)
			}

			if ds, expected := tc.expectedDeploymentSpec(&deployment.Spec); !expected {
				t.Error(cmp.Diff(ds, deployment.Spec))
			}
		})
	}
}

func TestCustomizeDeployment_ClearsTolerationsWhenExplicitlyEmpty(t *testing.T) {
	deployment := &appsv1.Deployment{
		Spec: appsv1.DeploymentSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					Tolerations: []corev1.Toleration{{
						Key:    "node-role.kubernetes.io/control-plane",
						Effect: corev1.TaintEffectNoSchedule,
					}},
				},
			},
		},
	}

	if err := customizeDeploymentSpec(operatorv1.DeploymentSpec{
		Tolerations: ptr.To([]corev1.Toleration{}),
	}, deployment); err != nil {
		t.Fatalf("customizeDeploymentSpec() error = %v", err)
	}

	if len(deployment.Spec.Template.Spec.Tolerations) != 0 {
		t.Fatalf("expected tolerations to be cleared, got %#v", deployment.Spec.Template.Spec.Tolerations)
	}
}

func TestCustomizeMultipleDeployment(t *testing.T) {
	tests := []struct {
		name                     string
		nonManagerDeploymentName string
		shouldCustomize          bool
	}{
		{
			name:                     "name without suffix and prefix",
			nonManagerDeploymentName: "non-manager",
		},
		{
			name:                     "name with prefix",
			nonManagerDeploymentName: "ca-non-manager",
		},
		{
			name:                     "name with suffix",
			nonManagerDeploymentName: "non-manager-controller-manager",
		},
		{
			name:                     "name with azureserviceoperator controller-manager",
			nonManagerDeploymentName: "azureserviceoperator-controller-manager",
			shouldCustomize:          true,
		},
		{
			name:                     "empty name",
			nonManagerDeploymentName: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			managerDepl := &appsv1.Deployment{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "cap-controller-manager",
					Namespace: metav1.NamespaceSystem,
				},
				Spec: appsv1.DeploymentSpec{
					Replicas: ptr.To(int32(3)),
					Template: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							Containers: []corev1.Container{
								{
									Name:  "manager",
									Image: "registry.k8s.io/a-manager:1.6.2",
									Args:  []string{},
								},
							},
						},
					},
				},
			}

			nonManagerDepl := managerDepl.DeepCopy()
			nonManagerDepl.Name = tc.nonManagerDeploymentName

			var managerDeplRaw, nonManagerDeplRaw unstructured.Unstructured

			if err := scheme.Scheme.Convert(managerDepl, &managerDeplRaw, nil); err != nil {
				t.Error(err)
			}

			if err := scheme.Scheme.Convert(nonManagerDepl, &nonManagerDeplRaw, nil); err != nil {
				t.Error(err)
			}

			objs := []unstructured.Unstructured{managerDeplRaw, nonManagerDeplRaw}

			// We want to customize the manager deployment and leave the non-manager deployment alone.
			// Replicas number will be set to 10 for the manager deployment and 3 for the non-manager deployment.
			provider := operatorv1.CoreProvider{
				Spec: operatorv1.CoreProviderSpec{
					ProviderSpec: operatorv1.ProviderSpec{
						Deployment: &operatorv1.DeploymentSpec{
							Replicas: ptr.To(10),
						},
						AdditionalDeployments: map[string]operatorv1.AdditionalDeployments{
							"azureserviceoperator-controller-manager": {
								Deployment: &operatorv1.DeploymentSpec{
									Containers: []operatorv1.ContainerSpec{
										{
											Name: "manager",
											Args: map[string]string{
												"--crd-pattern": ".*",
											},
										},
									},
								},
								Manager: &operatorv1.ManagerSpec{
									Verbosity: 1,
								},
							},
						},
					},
				},
			}

			customizationFunc := customizeObjectsFn(&provider)

			objs, err := customizationFunc(objs)
			if err != nil {
				t.Error(err)
			}

			if len(objs) != 2 {
				t.Errorf("expected 2 objects, got %d", len(objs))
			}

			if err := scheme.Scheme.Convert(&objs[0], managerDepl, nil); err != nil {
				t.Error(err)
			}

			if err := scheme.Scheme.Convert(&objs[1], nonManagerDepl, nil); err != nil {
				t.Error(err)
			}

			// manager deployment should have been customized
			if *managerDepl.Spec.Replicas != 10 {
				t.Errorf("expected 10 replicas, got %d", *managerDepl.Spec.Replicas)
			}

			if tc.shouldCustomize {
				// non-manager container should have been customized
				container := findManagerContainer(&nonManagerDepl.Spec)
				if container == nil {
					t.Error("expected container to be found")
				} else if container.Args != nil && container.Args[0] != "--crd-pattern=.*" {
					t.Errorf("expected --crd-pattern=.*, got %s", container.Args[0])
				}
			}

			// non-manager deployment should not have been customized
			if *nonManagerDepl.Spec.Replicas != 3 && !tc.shouldCustomize {
				t.Errorf("expected 3 replicas, got %d", *nonManagerDepl.Spec.Replicas)
			}
		})
	}
}

func TestInsecureDiagnostics(t *testing.T) {
	baseContainer := func() corev1.Container {
		return corev1.Container{
			Name:  "manager",
			Image: "registry.k8s.io/a-manager:1.6.2",
			Args:  []string{},
		}
	}

	t.Run("not set when false (default)", func(t *testing.T) {
		c := baseContainer()
		mSpec := &operatorv1.ManagerSpec{
			ControllerManagerConfiguration: operatorv1.ControllerManagerConfiguration{
				Metrics: operatorv1.ControllerMetrics{InsecureDiagnostics: false},
			},
		}

		if err := customizeManagerContainer(mSpec, &c); err != nil {
			t.Fatalf("customizeManagerContainer failed: %v", err)
		}

		for _, arg := range c.Args {
			if len(arg) >= 21 && arg[:21] == "--insecure-diagnostics" {
				t.Errorf("expected --insecure-diagnostics to be absent when false, but got %q", arg)
			}
		}
	})

	t.Run("set to true when enabled", func(t *testing.T) {
		c := baseContainer()
		mSpec := &operatorv1.ManagerSpec{
			ControllerManagerConfiguration: operatorv1.ControllerManagerConfiguration{
				Metrics: operatorv1.ControllerMetrics{InsecureDiagnostics: true},
			},
		}

		if err := customizeManagerContainer(mSpec, &c); err != nil {
			t.Fatalf("customizeManagerContainer failed: %v", err)
		}

		found := false

		for _, arg := range c.Args {
			if arg == "--insecure-diagnostics=true" {
				found = true
				break
			}
		}

		if !found {
			t.Errorf("expected --insecure-diagnostics=true in args, got %v", c.Args)
		}
	})
}

func TestParseFeatureGates(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		expected map[string]bool
	}{
		{
			name:     "no feature gates",
			args:     []string{"--webhook-port=2345"},
			expected: map[string]bool{},
		},
		{
			name:     "single feature gate",
			args:     []string{"--feature-gates=MachinePool=true"},
			expected: map[string]bool{"MachinePool": true},
		},
		{
			name:     "multiple feature gates",
			args:     []string{"--feature-gates=MachinePool=true,ClusterTopology=false,RuntimeSDK=true"},
			expected: map[string]bool{"MachinePool": true, "ClusterTopology": false, "RuntimeSDK": true},
		},
		{
			name:     "feature gates among other args",
			args:     []string{"--webhook-port=2345", "--feature-gates=MachinePool=true,ClusterTopology=false", "--v=5"},
			expected: map[string]bool{"MachinePool": true, "ClusterTopology": false},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parseFeatureGates(tt.args)
			if !reflect.DeepEqual(result, tt.expected) {
				t.Errorf("parseFeatureGates() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestAdditiveFeatureGates(t *testing.T) {
	deplWithExistingGates := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "manager",
			Namespace: metav1.NamespaceSystem,
		},
		Spec: appsv1.DeploymentSpec{
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Name: "manager",
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{
							Name:  "manager",
							Image: "registry.k8s.io/a-manager:1.6.2",
							Args: []string{
								"--webhook-port=2345",
								"--feature-gates=MachinePool=true,MachineSetPreflightChecks=true,PriorityQueue=false",
							},
						},
					},
				},
			},
		},
	}

	managerSpec := &operatorv1.ManagerSpec{
		FeatureGates: map[string]bool{
			"ClusterTopology":           true,
			"MachineSetPreflightChecks": false,
		},
	}

	container := findManagerContainer(&deplWithExistingGates.Spec)
	if container == nil {
		t.Fatal("expected container to be found")

		return
	}

	if err := customizeManagerContainer(managerSpec, container); err != nil {
		t.Fatalf("customizeManagerContainer failed: %v", err)
	}

	featureGatesArg := ""

	for _, arg := range container.Args {
		if len(arg) > 16 && arg[:16] == "--feature-gates=" {
			featureGatesArg = arg[16:]
			break
		}
	}

	if featureGatesArg == "" {
		t.Fatal("expected --feature-gates arg to be present")
	}

	actualGates := parseFeatureGates([]string{"--feature-gates=" + featureGatesArg})
	expectedGates := map[string]bool{
		"MachinePool":               true,
		"ClusterTopology":           true,
		"MachineSetPreflightChecks": false,
		"PriorityQueue":             false,
	}

	if !reflect.DeepEqual(actualGates, expectedGates) {
		t.Errorf("Feature gates not merged correctly.\nGot: %v\nWant: %v", actualGates, expectedGates)
	}
}

func TestCustomizeManagerContainerGroupKindConcurrency(t *testing.T) {
	tests := []struct {
		name        string
		key         string
		concurrency int
		want        string
	}{
		{
			name:        "bare kind",
			key:         "machine",
			concurrency: 2,
			want:        "--machine-concurrency=2",
		},
		{
			name:        "kind with core API group",
			key:         "Cluster.cluster.x-k8s.io",
			concurrency: 5,
			want:        "--cluster-concurrency=5",
		},
		{
			name:        "kind with built-in API group",
			key:         "ReplicaSet.apps",
			concurrency: 3,
			want:        "--replicaset-concurrency=3",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			container := &corev1.Container{}
			managerSpec := &operatorv1.ManagerSpec{
				Verbosity: defaultVerbosity,
				ControllerManagerConfiguration: operatorv1.ControllerManagerConfiguration{
					Controller: &operatorv1.ControllerConfigurationSpec{
						GroupKindConcurrency: map[string]int{tt.key: tt.concurrency},
					},
				},
			}

			if err := customizeManagerContainer(managerSpec, container); err != nil {
				t.Fatalf("customizeManagerContainer() error = %v", err)
			}

			if diff := cmp.Diff([]string{tt.want}, container.Args); diff != "" {
				t.Errorf("unexpected container args (-want +got):\n%s", diff)
			}
		})
	}
}
