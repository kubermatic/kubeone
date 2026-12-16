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

package tasks

import (
	"testing"

	kubeadmv1beta4 "k8c.io/kubeone/pkg/apis/kubeadm/v1beta4"

	"sigs.k8s.io/yaml"
)

const testClusterConfiguration = `apiVersion: kubeadm.k8s.io/v1beta4
kind: ClusterConfiguration
clusterName: test
kubernetesVersion: v1.36.2
apiServer:
  extraArgs:
  - name: some-future-flag
    value: "true"
etcd:
  local:
    dataDir: /var/lib/etcd
someFieldUnknownToKubeOne:
  nested: 42
`

func TestSetClusterConfigurationEncryptionAlgorithm(t *testing.T) {
	updated, changed, err := setClusterConfigurationEncryptionAlgorithm(testClusterConfiguration, kubeadmv1beta4.EncryptionAlgorithmECDSAP384)
	if err != nil {
		t.Fatalf("setClusterConfigurationEncryptionAlgorithm() error = %v", err)
	}
	if !changed {
		t.Fatal("setting a new algorithm must report a change")
	}

	var before, after map[string]any
	if err = yaml.Unmarshal([]byte(testClusterConfiguration), &before); err != nil {
		t.Fatal(err)
	}
	if err = yaml.Unmarshal([]byte(updated), &after); err != nil {
		t.Fatal(err)
	}

	if after["encryptionAlgorithm"] != "ECDSA-P384" {
		t.Errorf("encryptionAlgorithm = %v, want ECDSA-P384", after["encryptionAlgorithm"])
	}

	delete(after, "encryptionAlgorithm")
	beforeYAML, _ := yaml.Marshal(before)
	afterYAML, _ := yaml.Marshal(after)
	if string(beforeYAML) != string(afterYAML) {
		t.Errorf("other fields must be kept\nbefore:\n%s\nafter:\n%s", beforeYAML, afterYAML)
	}

	again, changed, err := setClusterConfigurationEncryptionAlgorithm(updated, kubeadmv1beta4.EncryptionAlgorithmECDSAP384)
	if err != nil || changed || again != updated {
		t.Errorf("setting the same algorithm twice must be a no-op (changed %v, err %v)", changed, err)
	}
}

func TestSetClusterConfigurationEncryptionAlgorithmEmpty(t *testing.T) {
	if _, _, err := setClusterConfigurationEncryptionAlgorithm("", kubeadmv1beta4.EncryptionAlgorithmECDSAP384); err == nil {
		t.Error("an empty ClusterConfiguration must be rejected")
	}
}
