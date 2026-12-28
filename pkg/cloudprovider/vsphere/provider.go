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
	"maps"
	"os"
	"strconv"
	"time"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/cloudprovider"
	"k8c.io/kubeone/pkg/credentials"
	"k8c.io/kubeone/pkg/fail"
	"k8c.io/kubeone/pkg/provisioner"
	"k8c.io/kubeone/pkg/state"
	clusterv1alpha1 "k8c.io/machine-controller/sdk/apis/cluster/v1alpha1"
	vspheretypes "k8c.io/machine-controller/sdk/cloudprovider/vsphere"
	"k8c.io/machine-controller/sdk/jsonutil"
	"k8c.io/machine-controller/sdk/providerconfig"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
)

var (
	_ cloudprovider.ControlPlaneCloudProvider = &Provider{}
	_ cloudprovider.CleanupPreparer           = &Provider{}
)

func init() {
	cloudprovider.Register(&Provider{})
}

// Provider manages vSphere control plane VMs. vSphere has no native load
// balancer, so the API endpoint (.apiEndpoint.host) is always provided by the
// user and the provider doesn't implement cloudprovider.LoadBalancerProvider.
type Provider struct{}

func (p *Provider) Name() string { return "vSphere" }

func (p *Provider) Enabled(s *state.State) bool {
	return s.Cluster.CloudProvider.Vsphere != nil && len(s.Cluster.ControlPlane.NodeSets) > 0
}

func (p *Provider) MatchesConfig(cluster *kubeoneapi.KubeOneCluster) bool {
	return cluster.CloudProvider.Vsphere != nil
}

func (p *Provider) GenerateMachines(clusterName string, nodeSets []kubeoneapi.NodeSet, kubeletVersion string) ([]clusterv1alpha1.Machine, error) {
	return generateVsphereControlPlaneMachines(clusterName, nodeSets, kubeletVersion)
}

func (p *Provider) EnsureVM(s *state.State, nodeSet kubeoneapi.NodeSet, capimachine clusterv1alpha1.Machine) error {
	if err := exportCredentials(s); err != nil {
		return err
	}

	capimachines := []clusterv1alpha1.Machine{capimachine}
	provMachines, err := provisioner.FindOrCreateMachines(s.Context, capimachines, s.Logger)
	if err != nil {
		return err
	}

	s.Cluster.ControlPlane.Hosts = append(s.Cluster.ControlPlane.Hosts, hostConfigsFromMachines(provMachines, capimachines, []kubeoneapi.NodeSet{nodeSet})...)

	return nil
}

func (p *Provider) LookupVMs(s *state.State) error {
	if err := exportCredentials(s); err != nil {
		return err
	}

	capimachines, err := p.GenerateMachines(
		s.Cluster.Name,
		s.Cluster.ControlPlane.NodeSets,
		s.Cluster.Versions.Kubernetes,
	)
	if err != nil {
		return err
	}

	provMachines, err := provisioner.FindMachines(s.Context, capimachines, s.Logger)
	if err != nil {
		return err
	}

	s.Cluster.ControlPlane.Hosts = append(s.Cluster.ControlPlane.Hosts, hostConfigsFromMachines(provMachines, capimachines, s.Cluster.ControlPlane.NodeSets)...)

	return nil
}

func (p *Provider) PrepareCleanup(s *state.State) error {
	return exportCredentials(s)
}

// exportCredentials exports the vSphere credentials for the in-process
// machine-controller driver, which reads them from the VSPHERE_ADDRESS,
// VSPHERE_USERNAME and VSPHERE_PASSWORD environment variables.
func exportCredentials(s *state.State) error {
	providerCreds, err := credentials.ProviderCredentials(s.Cluster.CloudProvider, s.CredentialsFilePath, credentials.TypeUniversal)
	if err != nil {
		return err
	}

	for _, key := range []string{credentials.VSphereAddressMC, credentials.VSphereUsernameMC, credentials.VSpherePassword} {
		if err := os.Setenv(key, providerCreds[key]); err != nil {
			return fail.Runtime(err, "setting %s", key)
		}
	}

	return nil
}

// hostConfigsFromMachines maps the provisioned VMs to KubeOne hosts.
//
// The vSphere driver reports guest IPs (from VMware Tools) without an address
// type, so VMs on a private network only get a private address, which is then
// also used as the public (SSH) address. The driver doesn't report a hostname
// either, so the VM name is used: it's set as the hostname by the cloud-init
// NoCloud datasource, and the vSphere CCM matches nodes by VM name.
func hostConfigsFromMachines(machines []provisioner.Machine, capimachines []clusterv1alpha1.Machine, nodeSets []kubeoneapi.NodeSet) []kubeoneapi.HostConfig {
	hosts := cloudprovider.HostConfigsFromMachines(machines, nodeSets)

	for i := range hosts {
		if hosts[i].PublicAddress == "" {
			hosts[i].PublicAddress = hosts[i].PrivateAddress
		}
		if i < len(capimachines) {
			hosts[i].Hostname = capimachines[i].Spec.Name
		}
	}

	return hosts
}

// ControlPlaneLabels returns the labels set on the control plane nodes.
func ControlPlaneLabels(clusterName string) map[string]string {
	return map[string]string{
		"kubeone_cluster_name": clusterName,
		"kubeone_role":         "control-plane",
	}
}

func generateVsphereControlPlaneMachines(clusterName string, nodeSets []kubeoneapi.NodeSet, kubeletVersion string) ([]clusterv1alpha1.Machine, error) {
	var machines []clusterv1alpha1.Machine

	for _, node := range nodeSets {
		timestamp := strconv.FormatInt(time.Now().UTC().Unix(), 10)
		labels := map[string]string{
			"kubeone_own_since_timestamp": timestamp,
		}
		maps.Copy(labels, ControlPlaneLabels(clusterName))

		if node.NodeSettings.Labels == nil {
			node.NodeSettings.Labels = map[string]string{}
		}
		maps.Copy(node.NodeSettings.Labels, labels)

		osSpecRaw, err := json.Marshal(node.OperatingSystemSpec)
		if err != nil {
			return nil, fail.Config(err, "marshaling operating system spec")
		}

		var vsphereConfig vspheretypes.RawConfig
		if err = jsonutil.StrictUnmarshal(node.CloudProviderSpec, &vsphereConfig); err != nil {
			return nil, fail.Config(err, "decode vsphere config")
		}

		vsphereSpec, err := json.Marshal(vsphereConfig)
		if err != nil {
			return nil, fail.Config(err, "marshaling cloud provider spec")
		}

		providerConfig := providerconfig.Config{
			SSHPublicKeys: node.SSH.PublicKeys,
			CloudProvider: providerconfig.CloudProviderVsphere,
			CloudProviderSpec: runtime.RawExtension{
				Raw: vsphereSpec,
			},
			OperatingSystem: providerconfig.OperatingSystem(node.OperatingSystem),
			OperatingSystemSpec: runtime.RawExtension{
				Raw: osSpecRaw,
			},
		}

		providerSpecRaw, err := json.Marshal(providerConfig)
		if err != nil {
			return nil, fail.Config(err, "marshaling vsphere provider config")
		}

		for idx := range node.Replicas {
			name := node.MachineName(clusterName, idx)
			machines = append(machines, clusterv1alpha1.Machine{
				ObjectMeta: metav1.ObjectMeta{
					Name: name,
					UID:  types.UID(name),
				},
				Spec: clusterv1alpha1.MachineSpec{
					ObjectMeta: metav1.ObjectMeta{
						Name:        name,
						Labels:      node.NodeSettings.Labels,
						Annotations: node.NodeSettings.Annotations,
					},
					Taints: node.NodeSettings.Taints,
					Versions: clusterv1alpha1.MachineVersionInfo{
						Kubelet: kubeletVersion,
					},
					ProviderSpec: clusterv1alpha1.ProviderSpec{
						Value: &runtime.RawExtension{
							Raw: providerSpecRaw,
						},
					},
				},
			})
		}
	}

	return machines, nil
}
