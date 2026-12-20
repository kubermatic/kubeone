/*
Copyright 2026 The KubeOne Authors.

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

package addons

import (
	"slices"
	"strings"
	"testing"

	embeddedaddons "k8c.io/kubeone/addons"
	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/templates/images"
	"k8c.io/kubeone/pkg/templates/resources"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/yaml"
)

const stackitTestCloudConfig = `global:
  projectId: "test-project"
  region: eu01
`

func renderStackitAddon(t *testing.T, addonName string) []runtime.RawExtension {
	t.Helper()

	cluster := &kubeoneapi.KubeOneCluster{
		Name: "stackit-test",
		CloudProvider: kubeoneapi.CloudProviderSpec{
			Stackit:     &kubeoneapi.StackitSpec{},
			External:    true,
			CloudConfig: stackitTestCloudConfig,
		},
		RegistryConfiguration: &kubeoneapi.RegistryConfiguration{},
	}

	resolver := images.NewResolver(images.WithKubernetesVersionGetter(func() string { return "1.36.0" }))

	applier := &applier{
		TemplateData: templateData{
			Config:             cluster,
			CCMClusterName:     cluster.Name,
			CredentialsCCMHash: "test-hash",
			InternalImages: &internalImages{
				resolver: resolver.Get,
			},
		},
	}

	manifests, err := applier.loadAddonsManifests(embeddedaddons.FS, addonName, nil, nil, false, cluster, false)
	if err != nil {
		t.Fatalf("unable to render %s addon: %v", addonName, err)
	}
	if len(manifests) == 0 {
		t.Fatalf("%s addon rendered no manifests", addonName)
	}

	for _, m := range manifests {
		if strings.Contains(string(m.Raw), "<no value>") {
			t.Errorf("%s addon contains unresolved template values:\n%s", addonName, m.Raw)
		}
	}

	return manifests
}

func findStackitObject[T any](t *testing.T, manifests []runtime.RawExtension, kind, name string) *T {
	t.Helper()

	for _, m := range manifests {
		var meta struct {
			Kind     string `json:"kind"`
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
		}
		if err := yaml.Unmarshal(m.Raw, &meta); err != nil {
			t.Fatalf("unable to unmarshal manifest: %v", err)
		}
		if meta.Kind != kind || meta.Metadata.Name != name {
			continue
		}

		obj := new(T)
		if err := yaml.Unmarshal(m.Raw, obj); err != nil {
			t.Fatalf("unable to unmarshal %s %s: %v", kind, name, err)
		}

		return obj
	}

	t.Fatalf("%s %s not found", kind, name)

	return nil
}

func checkStackitPodSpec(t *testing.T, name string, podTpl corev1.PodTemplateSpec, wantSecrets ...string) {
	t.Helper()

	if podTpl.Annotations["kubeone.k8c.io/cloudconfig-hash"] == "" {
		t.Errorf("%s: cloudconfig-hash annotation is missing", name)
	}

	for _, c := range podTpl.Spec.Containers {
		if c.Image == "" {
			t.Errorf("%s: container %s has no image", name, c.Name)
		}
	}

	var secrets []string
	for _, v := range podTpl.Spec.Volumes {
		if v.Secret != nil {
			secrets = append(secrets, v.Secret.SecretName)
		}
	}
	for _, want := range wantSecrets {
		if !slices.Contains(secrets, want) {
			t.Errorf("%s: secret volume %s not found, got %v", name, want, secrets)
		}
	}
}

func containerEnv(c corev1.Container, name string) string {
	for _, env := range c.Env {
		if env.Name == name {
			return env.Value
		}
	}

	return ""
}

func TestStackitCCMAddon(t *testing.T) {
	manifests := renderStackitAddon(t, resources.AddonCCMStackit)

	deploy := findStackitObject[appsv1.Deployment](t, manifests, "Deployment", "stackit-cloud-controller-manager")
	checkStackitPodSpec(t, "ccm", deploy.Spec.Template, "cloud-config", "kubeone-ccm-credentials")

	ccm := deploy.Spec.Template.Spec.Containers[0]
	if !strings.Contains(ccm.Image, "cloud-provider-stackit/cloud-controller-manager:v1.36.") {
		t.Errorf("unexpected CCM image %q", ccm.Image)
	}
	if got := containerEnv(ccm, "CLUSTER_NAME"); got != "stackit-test" {
		t.Errorf("CLUSTER_NAME = %q, want %q", got, "stackit-test")
	}
	if !slices.Contains(ccm.Args, "--cloud-config=$(CLOUD_CONFIG)") {
		t.Errorf("CCM args don't use the cloud-config Secret: %v", ccm.Args)
	}
	if !slices.Contains(ccm.Args, "--controllers=cloud-node-controller,cloud-node-lifecycle-controller,service-lb-controller") {
		t.Errorf("CCM args don't contain the default controllers: %v", ccm.Args)
	}
}

func TestStackitCSIAddon(t *testing.T) {
	manifests := renderStackitAddon(t, resources.AddonCSIStackit)

	controller := findStackitObject[appsv1.Deployment](t, manifests, "Deployment", "csi-stackit-controllerplugin")
	checkStackitPodSpec(t, "csi controller", controller.Spec.Template, "cloud-config", "kubeone-ccm-credentials")

	for _, c := range controller.Spec.Template.Spec.Containers {
		if c.Name == "stackit-csi-plugin" {
			if got := containerEnv(c, "CLUSTER_NAME"); got != "stackit-test" {
				t.Errorf("CSI CLUSTER_NAME = %q, want %q", got, "stackit-test")
			}
			if got := containerEnv(c, "STACKIT_REGION"); got != "eu01" {
				t.Errorf("CSI STACKIT_REGION = %q, want %q (from cloudConfig)", got, "eu01")
			}
		}
	}

	node := findStackitObject[appsv1.DaemonSet](t, manifests, "DaemonSet", "csi-stackit-nodeplugin")
	checkStackitPodSpec(t, "csi node", node.Spec.Template, "cloud-config")

	findStackitObject[storagev1.CSIDriver](t, manifests, "CSIDriver", "block-storage.csi.stackit.cloud")
}

func TestStackitDefaultStorageClass(t *testing.T) {
	manifests := renderStackitAddon(t, "default-storage-class")

	sc := findStackitObject[storagev1.StorageClass](t, manifests, "StorageClass", "premium-perf4-stackit")
	if sc.Provisioner != "block-storage.csi.stackit.cloud" {
		t.Errorf("unexpected provisioner %q", sc.Provisioner)
	}
	if sc.Annotations["storageclass.kubernetes.io/is-default-class"] != "true" {
		t.Error("STACKIT StorageClass is not the default StorageClass")
	}
}
