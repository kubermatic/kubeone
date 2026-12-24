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

package vsphere

import (
	"encoding/json"
	"testing"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/provisioner"
	"k8c.io/kubeone/pkg/state"
	clusterv1alpha1 "k8c.io/machine-controller/sdk/apis/cluster/v1alpha1"
	vspheretypes "k8c.io/machine-controller/sdk/cloudprovider/vsphere"
	"k8c.io/machine-controller/sdk/providerconfig"
)

const validSpec = `{"templateVMName":"ubuntu-template","datacenter":"dc1","datastore":"ds1","cpus":2,"memoryMB":4096}`

func testNodeSets(spec string, replicas int) []kubeoneapi.NodeSet {
	return []kubeoneapi.NodeSet{
		{
			Name:              "cp",
			Replicas:          replicas,
			OperatingSystem:   kubeoneapi.OperatingSystemNameUbuntu,
			SSH:               kubeoneapi.SSHSpec{PublicKeys: []string{"ssh-ed25519 AAAA test"}},
			CloudProviderSpec: json.RawMessage(spec),
		},
	}
}

func TestGenerateMachines(t *testing.T) {
	machines, err := (&Provider{}).GenerateMachines("demo", testNodeSets(validSpec, 3), "v1.36.0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(machines) != 3 {
		t.Fatalf("expected 3 machines, got %d", len(machines))
	}

	for i, m := range machines {
		want := []string{"demo-cp-0", "demo-cp-1", "demo-cp-2"}[i]
		if m.Name != want || m.Spec.Name != want || string(m.UID) != want {
			t.Errorf("machine %d: expected name/UID %q, got name=%q spec.name=%q uid=%q", i, want, m.Name, m.Spec.Name, m.UID)
		}
		if m.Spec.Versions.Kubelet != "v1.36.0" {
			t.Errorf("machine %d: expected kubelet v1.36.0, got %q", i, m.Spec.Versions.Kubelet)
		}
		if m.Spec.Labels["kubeone_cluster_name"] != "demo" || m.Spec.Labels["kubeone_role"] != "control-plane" {
			t.Errorf("machine %d: missing control plane labels: %v", i, m.Spec.Labels)
		}

		var pc providerconfig.Config
		if err := json.Unmarshal(m.Spec.ProviderSpec.Value.Raw, &pc); err != nil {
			t.Fatalf("decoding providerSpec: %v", err)
		}
		if pc.CloudProvider != providerconfig.CloudProviderVsphere {
			t.Errorf("machine %d: expected cloud provider vsphere, got %q", i, pc.CloudProvider)
		}
		if pc.OperatingSystem != providerconfig.OperatingSystemUbuntu {
			t.Errorf("machine %d: expected ubuntu, got %q", i, pc.OperatingSystem)
		}
		if len(pc.SSHPublicKeys) != 1 {
			t.Errorf("machine %d: expected SSH public keys to be set, got %v", i, pc.SSHPublicKeys)
		}

		var raw vspheretypes.RawConfig
		if err := json.Unmarshal(pc.CloudProviderSpec.Raw, &raw); err != nil {
			t.Fatalf("decoding cloudProviderSpec: %v", err)
		}
		if raw.TemplateVMName.Value != "ubuntu-template" || raw.Datacenter.Value != "dc1" || raw.MemoryMB != 4096 {
			t.Errorf("machine %d: cloudProviderSpec not preserved: %+v", i, raw)
		}
	}
}

func TestGenerateMachinesInvalidSpec(t *testing.T) {
	if _, err := (&Provider{}).GenerateMachines("demo", testNodeSets(`{"templateVMName":"t","unknown":true}`, 1), "v1.36.0"); err == nil {
		t.Fatal("expected an error for an unknown cloudProviderSpec field")
	}
}

func TestEnabled(t *testing.T) {
	tests := []struct {
		name        string
		cluster     kubeoneapi.KubeOneCluster
		wantEnabled bool
		wantMatches bool
	}{
		{
			name: "vsphere with nodeSets",
			cluster: kubeoneapi.KubeOneCluster{
				CloudProvider: kubeoneapi.CloudProviderSpec{Vsphere: &kubeoneapi.VsphereSpec{}},
				ControlPlane:  kubeoneapi.ControlPlaneConfig{NodeSets: testNodeSets(validSpec, 1)},
			},
			wantEnabled: true,
			wantMatches: true,
		},
		{
			name: "vsphere without nodeSets",
			cluster: kubeoneapi.KubeOneCluster{
				CloudProvider: kubeoneapi.CloudProviderSpec{Vsphere: &kubeoneapi.VsphereSpec{}},
			},
			wantMatches: true,
		},
		{
			name: "other provider",
			cluster: kubeoneapi.KubeOneCluster{
				CloudProvider: kubeoneapi.CloudProviderSpec{Hetzner: &kubeoneapi.HetznerSpec{}},
				ControlPlane:  kubeoneapi.ControlPlaneConfig{NodeSets: testNodeSets(validSpec, 1)},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := &Provider{}
			s := &state.State{Cluster: &tc.cluster}
			if got := p.Enabled(s); got != tc.wantEnabled {
				t.Errorf("Enabled() = %v, want %v", got, tc.wantEnabled)
			}
			if got := p.MatchesConfig(&tc.cluster); got != tc.wantMatches {
				t.Errorf("MatchesConfig() = %v, want %v", got, tc.wantMatches)
			}
		})
	}
}

func TestHostConfigsFromMachines(t *testing.T) {
	nodeSets := testNodeSets(validSpec, 2)
	capimachines := []clusterv1alpha1.Machine{}
	for _, name := range []string{"demo-cp-0", "demo-cp-1"} {
		m := clusterv1alpha1.Machine{}
		m.Spec.Name = name
		capimachines = append(capimachines, m)
	}

	machines := []provisioner.Machine{
		{PrivateAddress: "10.0.0.10", Hostname: "localhost"},
		{PublicAddress: "192.0.2.11", PrivateAddress: "10.0.0.11"},
	}

	hosts := hostConfigsFromMachines(machines, capimachines, nodeSets)
	if len(hosts) != 2 {
		t.Fatalf("expected 2 hosts, got %d", len(hosts))
	}

	if hosts[0].PublicAddress != "10.0.0.10" || hosts[0].PrivateAddress != "10.0.0.10" {
		t.Errorf("expected private address to be used as public address, got public=%q private=%q", hosts[0].PublicAddress, hosts[0].PrivateAddress)
	}
	if hosts[1].PublicAddress != "192.0.2.11" || hosts[1].PrivateAddress != "10.0.0.11" {
		t.Errorf("expected addresses to be kept, got public=%q private=%q", hosts[1].PublicAddress, hosts[1].PrivateAddress)
	}

	for i, want := range []string{"demo-cp-0", "demo-cp-1"} {
		if hosts[i].Hostname != want {
			t.Errorf("host %d: expected hostname %q, got %q", i, want, hosts[i].Hostname)
		}
	}
}
