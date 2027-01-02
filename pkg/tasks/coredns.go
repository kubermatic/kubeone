/*
Copyright 2019 The KubeOne Authors.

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

package tasks

import (
	"context"
	"slices"

	"k8c.io/kubeone/pkg/fail"
	"k8c.io/kubeone/pkg/state"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func patchCoreDNS(s *state.State) error {
	s.Logger.Infoln("Patching CoreDNS...")

	if s.DynamicClient == nil {
		return fail.NoKubeClient()
	}

	ctx := context.Background()
	dep := appsv1.Deployment{}
	key := client.ObjectKey{
		Name:      "coredns",
		Namespace: metav1.NamespaceSystem,
	}

	err := s.DynamicClient.Get(ctx, key, &dep)
	if err != nil {
		return fail.KubeClient(err, "getting %T %s", dep, key)
	}

	config := s.Cluster.Features.CoreDNS
	podSpec := &dep.Spec.Template.Spec
	if config.Tolerations != nil {
		podSpec.Tolerations = config.Tolerations
	} else {
		toleration := corev1.Toleration{
			Key:    "node.cloudprovider.kubernetes.io/uninitialized",
			Value:  "true",
			Effect: corev1.TaintEffectNoSchedule,
		}

		// older KubeOne releases accidentally put multiple identical tolerations
		// on the Deployment; clean them all up
		podSpec.Tolerations = slices.DeleteFunc(podSpec.Tolerations, func(t corev1.Toleration) bool {
			return t.Key == toleration.Key
		})

		podSpec.Tolerations = append(podSpec.Tolerations, toleration)
	}
	if config.Replicas != nil {
		dep.Spec.Replicas = config.Replicas
	}

	if config.Affinity != nil {
		podSpec.Affinity = config.Affinity
	} else {
		podSpec.Affinity = &corev1.Affinity{
			PodAntiAffinity: &corev1.PodAntiAffinity{
				PreferredDuringSchedulingIgnoredDuringExecution: []corev1.WeightedPodAffinityTerm{
					{
						Weight: 10,
						PodAffinityTerm: corev1.PodAffinityTerm{
							LabelSelector: &metav1.LabelSelector{
								MatchLabels: map[string]string{"k8s-app": "kube-dns"},
							},
							TopologyKey: corev1.LabelHostname,
						},
					},
				},
			},
		}
	}
	if config.TopologySpreadConstraints != nil {
		podSpec.TopologySpreadConstraints = config.TopologySpreadConstraints
	}
	if config.NodeSelector != nil {
		podSpec.NodeSelector = config.NodeSelector
	}

	err = s.DynamicClient.Update(ctx, &dep)

	return fail.KubeClient(err, "updating %T %s", dep, key)
}
