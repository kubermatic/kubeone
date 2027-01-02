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
	"testing"

	"github.com/sirupsen/logrus"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/state"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestPatchCoreDNS(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := appsv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}

	defaultToleration := corev1.Toleration{
		Key:    "node.cloudprovider.kubernetes.io/uninitialized",
		Value:  "true",
		Effect: corev1.TaintEffectNoSchedule,
	}
	defaultAffinity := &corev1.Affinity{PodAntiAffinity: &corev1.PodAntiAffinity{
		PreferredDuringSchedulingIgnoredDuringExecution: []corev1.WeightedPodAffinityTerm{{Weight: 10, PodAffinityTerm: corev1.PodAffinityTerm{
			TopologyKey: corev1.LabelHostname, LabelSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"k8s-app": "kube-dns"}},
		}}},
	}}
	existing := corev1.PodSpec{
		NodeSelector:              map[string]string{"existing": "true"},
		TopologySpreadConstraints: []corev1.TopologySpreadConstraint{{MaxSkew: 1, TopologyKey: corev1.LabelHostname, WhenUnsatisfiable: corev1.ScheduleAnyway}},
		Tolerations:               []corev1.Toleration{defaultToleration, defaultToleration},
	}
	defaults := existing.DeepCopy()
	defaults.Affinity = defaultAffinity
	defaults.Tolerations = []corev1.Toleration{defaultToleration}
	custom := kubeoneapi.CoreDNS{
		Affinity:                  &corev1.Affinity{NodeAffinity: &corev1.NodeAffinity{}},
		NodeSelector:              map[string]string{"role": "dns"},
		TopologySpreadConstraints: []corev1.TopologySpreadConstraint{{MaxSkew: 2, TopologyKey: corev1.LabelTopologyZone, WhenUnsatisfiable: corev1.DoNotSchedule}},
		Tolerations:               []corev1.Toleration{{Key: "dns", Operator: corev1.TolerationOpExists}},
	}
	for _, tc := range []struct {
		name   string
		config kubeoneapi.CoreDNS
		want   corev1.PodSpec
	}{
		{name: "defaults", want: *defaults},
		{
			name:   "custom",
			config: custom,
			want: corev1.PodSpec{
				Affinity:                  custom.Affinity,
				NodeSelector:              custom.NodeSelector,
				TopologySpreadConstraints: custom.TopologySpreadConstraints,
				Tolerations:               custom.Tolerations,
			},
		},
		{
			name: "empty",
			config: kubeoneapi.CoreDNS{
				Affinity:                  &corev1.Affinity{},
				NodeSelector:              map[string]string{},
				TopologySpreadConstraints: []corev1.TopologySpreadConstraint{},
				Tolerations:               []corev1.Toleration{},
			},
			want: corev1.PodSpec{Affinity: &corev1.Affinity{}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dep := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: metav1.NamespaceSystem, Name: "coredns"}}
			dep.Spec.Template.Spec = *existing.DeepCopy()
			cl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(dep).Build()
			s := &state.State{
				DynamicClient: cl,
				Logger:        logrus.New(),
				Cluster:       &kubeoneapi.KubeOneCluster{Features: kubeoneapi.Features{CoreDNS: &tc.config}},
			}
			if err := patchCoreDNS(s); err != nil {
				t.Fatal(err)
			}
			got := &appsv1.Deployment{}
			if err := cl.Get(t.Context(), client.ObjectKeyFromObject(dep), got); err != nil {
				t.Fatal(err)
			}
			if !equality.Semantic.DeepEqual(got.Spec.Template.Spec, tc.want) {
				t.Errorf("pod spec = %+v, want %+v", got.Spec.Template.Spec, tc.want)
			}
		})
	}
}
