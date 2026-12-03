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

package openstack

import (
	"testing"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/provisioner"
)

func TestHostConfigsFromMachinesUseInstanceNames(t *testing.T) {
	nodeSets := []kubeoneapi.NodeSet{
		{
			Name:              "cp-a",
			Replicas:          2,
			CloudProviderSpec: []byte(`{"flavor":"m1.medium","image":"rocky-9"}`),
			NodeSettings:      kubeoneapi.NodeSettingsSpec{Labels: map[string]string{"user": "label"}},
		},
		{
			Name:              "cp-b",
			Replicas:          1,
			CloudProviderSpec: []byte(`{"flavor":"m1.medium","image":"rocky-9"}`),
		},
	}

	capimachines, err := generateOpenstackControlPlaneMachines("demo", nodeSets, "1.36.0")
	if err != nil {
		t.Fatalf("generating machines: %v", err)
	}

	// The machine-controller OpenStack driver reports only IP addresses, so
	// the provisioner leaves the hostname empty.
	machines := []provisioner.Machine{
		{PublicAddress: "1.2.3.4", PrivateAddress: "10.0.0.2"},
		{PublicAddress: "1.2.3.5", PrivateAddress: "10.0.0.3"},
		{PublicAddress: "1.2.3.6", PrivateAddress: "10.0.0.4"},
	}

	hosts := hostConfigsFromMachines(machines, capimachines, nodeSets)
	if len(hosts) != 3 {
		t.Fatalf("got %d hosts, want 3", len(hosts))
	}

	for i, want := range []string{"demo-cp-a-0", "demo-cp-a-1", "demo-cp-b-0"} {
		if hosts[i].Hostname != want {
			t.Errorf("host %s has hostname %q, want the instance name %q", hosts[i].PrivateAddress, hosts[i].Hostname, want)
		}
		if hosts[i].Hostname != capimachines[i].Spec.Name {
			t.Errorf("host %s hostname %q differs from the Nova instance name %q", hosts[i].PrivateAddress, hosts[i].Hostname, capimachines[i].Spec.Name)
		}
	}

	if hosts[0].Labels["user"] != "label" {
		t.Errorf("nodeSet labels not kept: %v", hosts[0].Labels)
	}
}
