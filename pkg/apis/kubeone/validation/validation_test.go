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

package validation

import (
	"strings"
	"testing"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/google/go-cmp/cmp"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/validation/field"
)

func TestValidateKubeOneCluster(t *testing.T) {
	tests := []struct {
		name          string
		cluster       kubeoneapi.KubeOneCluster
		expectedError bool
	}{
		{
			name: "valid KubeOneCluster config",
			cluster: kubeoneapi.KubeOneCluster{
				Name: "test",
				ControlPlane: kubeoneapi.ControlPlaneConfig{
					Hosts: []kubeoneapi.HostConfig{
						{
							PublicAddress:  "1.1.1.1",
							PrivateAddress: "10.0.0.1",
							SSHAgentSocket: "env:SSH_AUTH_SOCK",
							SSHUsername:    "ubuntu",
						},
						{
							PublicAddress:  "1.1.1.2",
							PrivateAddress: "10.0.0.2",
							SSHAgentSocket: "env:SSH_AUTH_SOCK",
							SSHUsername:    "ubuntu",
						},
					},
				},
				APIEndpoint: kubeoneapi.APIEndpoint{
					Host: "localhost",
					Port: 6443,
				},
				CloudProvider: kubeoneapi.CloudProviderSpec{
					AWS:      &kubeoneapi.AWSSpec{},
					External: true,
				},
				Versions: kubeoneapi.VersionConfig{
					Kubernetes: "1.36.0",
				},
				MachineController: &kubeoneapi.MachineControllerConfig{
					Deploy: true,
				},
				OperatingSystemManager: &kubeoneapi.OperatingSystemManagerConfig{
					Deploy: true,
				},
				DynamicWorkers: []kubeoneapi.DynamicWorkerConfig{
					{
						Name:     "test-1",
						Replicas: new(3),
					},
					{
						Name:     "test-2",
						Replicas: new(5),
					},
					{
						Name:     "test-3",
						Replicas: new(0),
					},
				},
			},
			expectedError: false,
		},
		{
			name: "MachineDeployment provided without machine-controller deployed",
			cluster: kubeoneapi.KubeOneCluster{
				Name: "test",
				ControlPlane: kubeoneapi.ControlPlaneConfig{
					Hosts: []kubeoneapi.HostConfig{
						{
							PublicAddress:  "1.1.1.1",
							PrivateAddress: "10.0.0.1",
							SSHAgentSocket: "env:SSH_AUTH_SOCK",
							SSHUsername:    "ubuntu",
						},
						{
							PublicAddress:  "1.1.1.2",
							PrivateAddress: "10.0.0.2",
							SSHAgentSocket: "env:SSH_AUTH_SOCK",
							SSHUsername:    "ubuntu",
						},
					},
				},
				APIEndpoint: kubeoneapi.APIEndpoint{
					Host: "localhost",
					Port: 6443,
				},
				CloudProvider: kubeoneapi.CloudProviderSpec{
					AWS: &kubeoneapi.AWSSpec{},
				},
				Versions: kubeoneapi.VersionConfig{
					Kubernetes: "1.36.0",
				},
				MachineController: &kubeoneapi.MachineControllerConfig{
					Deploy: false,
				},
				OperatingSystemManager: &kubeoneapi.OperatingSystemManagerConfig{
					Deploy: false,
				},
				DynamicWorkers: []kubeoneapi.DynamicWorkerConfig{
					{
						Name:     "test-1",
						Replicas: new(3),
					},
					{
						Name:     "test-2",
						Replicas: new(5),
					},
					{
						Name:     "test-3",
						Replicas: new(0),
					},
				},
			},
			expectedError: true,
		},
		{
			name: "cluster name missing",
			cluster: kubeoneapi.KubeOneCluster{
				Name: "",
				ControlPlane: kubeoneapi.ControlPlaneConfig{
					Hosts: []kubeoneapi.HostConfig{
						{
							PublicAddress:  "1.1.1.1",
							PrivateAddress: "10.0.0.1",
							SSHAgentSocket: "env:SSH_AUTH_SOCK",
							SSHUsername:    "ubuntu",
						},
						{
							PublicAddress:  "1.1.1.2",
							PrivateAddress: "10.0.0.2",
							SSHAgentSocket: "env:SSH_AUTH_SOCK",
							SSHUsername:    "ubuntu",
						},
					},
				},
				APIEndpoint: kubeoneapi.APIEndpoint{
					Host: "localhost",
					Port: 6443,
				},
				CloudProvider: kubeoneapi.CloudProviderSpec{
					AWS: &kubeoneapi.AWSSpec{},
				},
				Versions: kubeoneapi.VersionConfig{
					Kubernetes: "1.36.0",
				},
				MachineController: &kubeoneapi.MachineControllerConfig{
					Deploy: true,
				},
				OperatingSystemManager: &kubeoneapi.OperatingSystemManagerConfig{
					Deploy: true,
				},
				DynamicWorkers: []kubeoneapi.DynamicWorkerConfig{
					{
						Name:     "test-1",
						Replicas: new(3),
					},
					{
						Name:     "test-2",
						Replicas: new(5),
					},
					{
						Name:     "test-3",
						Replicas: new(0),
					},
				},
			},
			expectedError: true,
		},
		{
			name: "vSphere 1.29.2 cluster",
			cluster: kubeoneapi.KubeOneCluster{
				Name: "test",
				ControlPlane: kubeoneapi.ControlPlaneConfig{
					Hosts: []kubeoneapi.HostConfig{
						{
							PublicAddress:  "1.1.1.1",
							PrivateAddress: "10.0.0.1",
							SSHAgentSocket: "env:SSH_AUTH_SOCK",
							SSHUsername:    "ubuntu",
						},
						{
							PublicAddress:  "1.1.1.2",
							PrivateAddress: "10.0.0.2",
							SSHAgentSocket: "env:SSH_AUTH_SOCK",
							SSHUsername:    "ubuntu",
						},
					},
				},
				APIEndpoint: kubeoneapi.APIEndpoint{
					Host: "localhost",
					Port: 6443,
				},
				CloudProvider: kubeoneapi.CloudProviderSpec{
					Vsphere: &kubeoneapi.VsphereSpec{},
				},
				Versions: kubeoneapi.VersionConfig{
					Kubernetes: "1.36.0",
				},
				MachineController: &kubeoneapi.MachineControllerConfig{
					Deploy: true,
				},
				OperatingSystemManager: &kubeoneapi.OperatingSystemManagerConfig{
					Deploy: true,
				},
				DynamicWorkers: []kubeoneapi.DynamicWorkerConfig{
					{
						Name:     "test-1",
						Replicas: new(3),
					},
					{
						Name:     "test-2",
						Replicas: new(5),
					},
					{
						Name:     "test-3",
						Replicas: new(0),
					},
				},
			},
			expectedError: true,
		},
	}

	twentyFour := 24
	for _, tc := range tests {
		tc.cluster.ClusterNetwork = kubeoneapi.ClusterNetworkConfig{
			IPFamily:             kubeoneapi.IPFamilyIPv4,
			PodSubnet:            "10.20.30.40/16",
			ServiceSubnet:        "10.30.30.40/16",
			NodeCIDRMaskSizeIPv4: &twentyFour,
		}
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateKubeOneCluster(tc.cluster)
			if (len(errs) == 0) == tc.expectedError {
				t.Log(errs)
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValdiateName(t *testing.T) {
	tests := []struct {
		name          string
		clusterName   string
		expectedError bool
	}{
		{
			name:          "valid cluster name",
			clusterName:   "test",
			expectedError: false,
		},
		{
			name:          "valid cluster name (with periods)",
			clusterName:   "test-1",
			expectedError: false,
		},
		{
			name:          "valid cluster name (with dots)",
			clusterName:   "test.example.com",
			expectedError: false,
		},
		{
			name:          "valid cluster name (with periods and dots)",
			clusterName:   "test-1.example.com",
			expectedError: false,
		},
		{
			name:          "valid cluster name (starts with number)",
			clusterName:   "1test",
			expectedError: false,
		},
		{
			name:          "invalid cluster name (empty)",
			clusterName:   "",
			expectedError: true,
		},
		{
			name:          "invalid cluster name (underscore)",
			clusterName:   "test_1.example.com",
			expectedError: true,
		},
		{
			name:          "invalid cluster name (uppercase)",
			clusterName:   "Test",
			expectedError: true,
		},
		{
			name:          "invalid cluster name (starts with dot)",
			clusterName:   ".test",
			expectedError: true,
		},
		{
			name:          "invalid cluster name (ends with dot)",
			clusterName:   "test.",
			expectedError: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateName(tc.clusterName, nil)
			if (len(errs) == 0) == tc.expectedError {
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValidateControlPlaneConfig(t *testing.T) {
	tests := []struct {
		name               string
		controlPlaneConfig kubeoneapi.ControlPlaneConfig
		networkConfig      kubeoneapi.ClusterNetworkConfig
		expectedError      bool
	}{
		{
			name: "valid ControlPlane config",
			controlPlaneConfig: kubeoneapi.ControlPlaneConfig{
				Hosts: []kubeoneapi.HostConfig{
					{
						PublicAddress:  "1.1.1.1",
						PrivateAddress: "10.0.0.1",
						SSHAgentSocket: "env:SSH_AUTH_SOCK",
						SSHUsername:    "ubuntu",
					},
					{
						PublicAddress:  "1.1.1.2",
						PrivateAddress: "10.0.0.2",
						SSHAgentSocket: "env:SSH_AUTH_SOCK",
						SSHUsername:    "ubuntu",
					},
				},
			},
			expectedError: false,
		},
		{
			name: "invalid host config",
			controlPlaneConfig: kubeoneapi.ControlPlaneConfig{
				Hosts: []kubeoneapi.HostConfig{
					{
						PublicAddress:  "1.1.1.1",
						PrivateAddress: "10.0.0.1",
						SSHAgentSocket: "env:SSH_AUTH_SOCK",
						SSHUsername:    "ubuntu",
					},
					{
						PublicAddress:  "1.1.1.2",
						PrivateAddress: "10.0.0.2",
						SSHAgentSocket: "env:SSH_AUTH_SOCK",
						SSHUsername:    "",
					},
				},
			},
			expectedError: true,
		},
		{
			name: "no hosts provided",
			controlPlaneConfig: kubeoneapi.ControlPlaneConfig{
				Hosts: []kubeoneapi.HostConfig{},
			},
			expectedError: true,
		},
		{
			name:               "no hosts field present",
			controlPlaneConfig: kubeoneapi.ControlPlaneConfig{},
			expectedError:      true,
		},
		{
			name: "valid NodeSets config (1 node set)",
			controlPlaneConfig: kubeoneapi.ControlPlaneConfig{
				NodeSets: []kubeoneapi.NodeSet{
					{Name: "control-plane", Replicas: 3},
				},
			},
			expectedError: false,
		},
		{
			name: "invalid NodeSets config (2 node sets / even count)",
			controlPlaneConfig: kubeoneapi.ControlPlaneConfig{
				NodeSets: []kubeoneapi.NodeSet{
					{Name: "control-plane-a", Replicas: 3},
					{Name: "control-plane-b", Replicas: 2},
				},
			},
			expectedError: true,
		},
		{
			name: "valid NodeSets config (3 node sets / odd count)",
			controlPlaneConfig: kubeoneapi.ControlPlaneConfig{
				NodeSets: []kubeoneapi.NodeSet{
					{Name: "control-plane-a", Replicas: 1},
					{Name: "control-plane-b", Replicas: 1},
					{Name: "control-plane-c", Replicas: 1},
				},
			},
			expectedError: false,
		},
		{
			name: "noExternal is not supported on control plane hosts",
			controlPlaneConfig: kubeoneapi.ControlPlaneConfig{
				Hosts: []kubeoneapi.HostConfig{
					{
						PublicAddress:  "1.1.1.1",
						PrivateAddress: "10.0.0.1",
						SSHAgentSocket: "env:SSH_AUTH_SOCK",
						SSHUsername:    "ubuntu",
						NoExternal:     true,
					},
				},
			},
			expectedError: true,
		},
		{
			name: "multiple leaders",
			controlPlaneConfig: kubeoneapi.ControlPlaneConfig{
				Hosts: []kubeoneapi.HostConfig{
					{
						PublicAddress:  "1.1.1.1",
						PrivateAddress: "10.0.0.1",
						SSHAgentSocket: "env:SSH_AUTH_SOCK",
						SSHUsername:    "ubuntu",
						IsLeader:       true,
					},
					{
						PublicAddress:  "1.1.1.2",
						PrivateAddress: "10.0.0.2",
						SSHAgentSocket: "env:SSH_AUTH_SOCK",
						SSHUsername:    "ubuntu",
						IsLeader:       true,
					},
				},
			},
			expectedError: true,
		},
		{
			name: "single explicit leader",
			controlPlaneConfig: kubeoneapi.ControlPlaneConfig{
				Hosts: []kubeoneapi.HostConfig{
					{
						PublicAddress:  "1.1.1.1",
						PrivateAddress: "10.0.0.1",
						SSHAgentSocket: "env:SSH_AUTH_SOCK",
						SSHUsername:    "ubuntu",
						IsLeader:       true,
					},
					{
						PublicAddress:  "1.1.1.2",
						PrivateAddress: "10.0.0.2",
						SSHAgentSocket: "env:SSH_AUTH_SOCK",
						SSHUsername:    "ubuntu",
					},
				},
			},
			expectedError: false,
		},
		{
			name: "no SSH private key or agent socket",
			controlPlaneConfig: kubeoneapi.ControlPlaneConfig{
				Hosts: []kubeoneapi.HostConfig{
					{
						PublicAddress:  "1.1.1.1",
						PrivateAddress: "10.0.0.1",
						SSHUsername:    "ubuntu",
					},
				},
			},
			expectedError: true,
		},
		{
			name: "IPv6-only network without IPv6 addresses",
			controlPlaneConfig: kubeoneapi.ControlPlaneConfig{
				Hosts: []kubeoneapi.HostConfig{
					{
						PublicAddress:  "1.1.1.1",
						PrivateAddress: "10.0.0.1",
						SSHAgentSocket: "env:SSH_AUTH_SOCK",
						SSHUsername:    "ubuntu",
					},
				},
			},
			networkConfig: kubeoneapi.ClusterNetworkConfig{
				IPFamily: kubeoneapi.IPFamilyIPv6,
			},
			expectedError: true,
		},
		{
			name: "IPv6-only network with IPv6 addresses",
			controlPlaneConfig: kubeoneapi.ControlPlaneConfig{
				Hosts: []kubeoneapi.HostConfig{
					{
						PublicAddress:  "1.1.1.1",
						PrivateAddress: "10.0.0.1",
						IPv6Addresses:  []string{"2001:db8::1"},
						SSHAgentSocket: "env:SSH_AUTH_SOCK",
						SSHUsername:    "ubuntu",
					},
				},
			},
			networkConfig: kubeoneapi.ClusterNetworkConfig{
				IPFamily: kubeoneapi.IPFamilyIPv6,
			},
			expectedError: false,
		},
		{
			name: "host with forbidden master taint",
			controlPlaneConfig: kubeoneapi.ControlPlaneConfig{
				Hosts: []kubeoneapi.HostConfig{
					{
						PublicAddress:  "1.1.1.1",
						PrivateAddress: "10.0.0.1",
						SSHAgentSocket: "env:SSH_AUTH_SOCK",
						SSHUsername:    "ubuntu",
						Taints: []corev1.Taint{
							{Key: "node-role.kubernetes.io/master", Effect: corev1.TaintEffectNoSchedule},
						},
					},
				},
			},
			expectedError: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateControlPlaneConfig(tc.controlPlaneConfig, tc.networkConfig, nil)
			if (len(errs) == 0) == tc.expectedError {
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValidateAPIEndpoint(t *testing.T) {
	tests := []struct {
		name          string
		apiEndpoint   kubeoneapi.APIEndpoint
		expectedError bool
	}{
		{
			name: "valid apiEndpoint config (localhost:6443)",
			apiEndpoint: kubeoneapi.APIEndpoint{
				Host: "localhost",
				Port: 6443,
			},
			expectedError: false,
		},
		{
			name: "valid apiEndpoint config (example.com:443)",
			apiEndpoint: kubeoneapi.APIEndpoint{
				Host: "example.com",
				Port: 443,
			},
			expectedError: false,
		},
		{
			name: "no host specified",
			apiEndpoint: kubeoneapi.APIEndpoint{
				Port: 6443,
			},
			expectedError: true,
		},
		{
			name: "no port specified",
			apiEndpoint: kubeoneapi.APIEndpoint{
				Host: "localhost",
			},
			expectedError: true,
		},
		{
			name: "port lower than 0",
			apiEndpoint: kubeoneapi.APIEndpoint{
				Host: "localhost",
				Port: -1,
			},
			expectedError: true,
		},
		{
			name: "port greater than 65535",
			apiEndpoint: kubeoneapi.APIEndpoint{
				Host: "localhost",
				Port: 65536,
			},
			expectedError: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateAPIEndpoint(tc.apiEndpoint, nil, nil)
			if (len(errs) == 0) == tc.expectedError {
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValidateCloudProviderSpec(t *testing.T) {
	tests := []struct {
		name           string
		providerConfig kubeoneapi.CloudProviderSpec
		networkConfig  kubeoneapi.ClusterNetworkConfig
		mc             *kubeoneapi.MachineControllerConfig
		osm            *kubeoneapi.OperatingSystemManagerConfig
		expectedError  bool
	}{
		{
			name: "valid AWS provider config",
			providerConfig: kubeoneapi.CloudProviderSpec{
				AWS: &kubeoneapi.AWSSpec{},
			},
			expectedError: false,
		},
		{
			name: "valid Azure provider config",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Azure:       &kubeoneapi.AzureSpec{},
				CloudConfig: "cloud-config",
			},
			expectedError: false,
		},
		{
			name: "valid DigitalOcean provider config",
			providerConfig: kubeoneapi.CloudProviderSpec{
				DigitalOcean: &kubeoneapi.DigitalOceanSpec{},
			},
			expectedError: false,
		},
		{
			name: "valid GCE provider config",
			providerConfig: kubeoneapi.CloudProviderSpec{
				GCE: &kubeoneapi.GCESpec{},
			},
			expectedError: false,
		},
		{
			name: "valid Hetzner provider config",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Hetzner: &kubeoneapi.HetznerSpec{},
			},
			expectedError: false,
		},
		{
			name: "valid Kubevirt provider config",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Kubevirt: &kubeoneapi.KubevirtSpec{
					InfraNamespace: "tenant-xyz",
				},
			},
			expectedError: false,
		},
		{
			name: "Kubevirt storageClasses with disableBundledCSIDrivers",
			providerConfig: kubeoneapi.CloudProviderSpec{
				DisableBundledCSIDrivers: true,
				Kubevirt: &kubeoneapi.KubevirtSpec{
					InfraNamespace: "tenant-xyz",
					StorageClasses: []kubeoneapi.KubevirtStorageClass{{InfraStorageClassName: "standard"}},
				},
			},
			expectedError: true,
		},
		{
			name: "Kubevirt volumeSnapshotClasses with disableBundledCSIDrivers",
			providerConfig: kubeoneapi.CloudProviderSpec{
				DisableBundledCSIDrivers: true,
				Kubevirt: &kubeoneapi.KubevirtSpec{
					InfraNamespace:        "tenant-xyz",
					VolumeSnapshotClasses: []kubeoneapi.KubevirtVolumeSnapshotClass{{InfraVolumeSnapshotClass: "snap"}},
				},
			},
			expectedError: true,
		},
		{
			name: "Kubevirt provider config missing InfraNamespace",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Kubevirt: &kubeoneapi.KubevirtSpec{},
			},
			expectedError: true,
		},
		{
			name: "valid Nutanix provider config",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Nutanix: &kubeoneapi.NutanixSpec{},
			},
			expectedError: false,
		},
		{
			name: "valid OpenStack provider config",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Openstack:   &kubeoneapi.OpenstackSpec{},
				CloudConfig: "cloud-config",
			},
			expectedError: false,
		},
		{
			name: "valid Equinix Metal provider config",
			providerConfig: kubeoneapi.CloudProviderSpec{
				EquinixMetal: &kubeoneapi.EquinixMetalSpec{},
			},
			expectedError: false,
		},
		{
			name: "valid VMware Cloud Director provider config",
			providerConfig: kubeoneapi.CloudProviderSpec{
				VMwareCloudDirector: &kubeoneapi.VMwareCloudDirectorSpec{},
			},
			expectedError: false,
		},
		{
			name: "valid vSphere provider config",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Vsphere:     &kubeoneapi.VsphereSpec{},
				CloudConfig: "cloud-config",
			},
			expectedError: false,
		},
		{
			name: "valid None provider config",
			providerConfig: kubeoneapi.CloudProviderSpec{
				None: &kubeoneapi.NoneSpec{},
			},
			expectedError: false,
		},
		{
			name: "valid OpenStack provider config with external CCM and cloudConfig",
			providerConfig: kubeoneapi.CloudProviderSpec{
				AWS:         &kubeoneapi.AWSSpec{},
				CloudConfig: "cloud-config",
				External:    true,
			},
			expectedError: false,
		},
		{
			name: "valid DigitalOcean provider config with external CCM",
			providerConfig: kubeoneapi.CloudProviderSpec{
				AWS:      &kubeoneapi.AWSSpec{},
				External: true,
			},
			expectedError: false,
		},
		{
			name: "AWS and Azure specified at the same time",
			providerConfig: kubeoneapi.CloudProviderSpec{
				AWS:   &kubeoneapi.AWSSpec{},
				Azure: &kubeoneapi.AzureSpec{},
			},
			expectedError: true,
		},
		{
			name: "AWS and DigitalOcean specified at the same time",
			providerConfig: kubeoneapi.CloudProviderSpec{
				AWS:          &kubeoneapi.AWSSpec{},
				DigitalOcean: &kubeoneapi.DigitalOceanSpec{},
			},
			expectedError: true,
		},
		{
			name: "AWS and GCE specified at the same time",
			providerConfig: kubeoneapi.CloudProviderSpec{
				AWS: &kubeoneapi.AWSSpec{},
				GCE: &kubeoneapi.GCESpec{},
			},
			expectedError: true,
		},
		{
			name: "AWS and Hetzner specified at the same time",
			providerConfig: kubeoneapi.CloudProviderSpec{
				AWS:     &kubeoneapi.AWSSpec{},
				Hetzner: &kubeoneapi.HetznerSpec{},
			},
			expectedError: true,
		},
		{
			name: "AWS and OpenStack specified at the same time",
			providerConfig: kubeoneapi.CloudProviderSpec{
				AWS:       &kubeoneapi.AWSSpec{},
				Openstack: &kubeoneapi.OpenstackSpec{},
			},
			expectedError: true,
		},
		{
			name: "AWS and Equinix Metal specified at the same time",
			providerConfig: kubeoneapi.CloudProviderSpec{
				AWS:          &kubeoneapi.AWSSpec{},
				EquinixMetal: &kubeoneapi.EquinixMetalSpec{},
			},
			expectedError: true,
		},
		{
			name: "AWS and vSphere specified at the same time",
			providerConfig: kubeoneapi.CloudProviderSpec{
				AWS:     &kubeoneapi.AWSSpec{},
				Vsphere: &kubeoneapi.VsphereSpec{},
			},
			expectedError: true,
		},
		{
			name: "AWS and None specified at the same time",
			providerConfig: kubeoneapi.CloudProviderSpec{
				AWS:  &kubeoneapi.AWSSpec{},
				None: &kubeoneapi.NoneSpec{},
			},
			expectedError: true,
		},
		{
			name: "AWS, Azure, and DigitalOcean specified at the same time",
			providerConfig: kubeoneapi.CloudProviderSpec{
				AWS:          &kubeoneapi.AWSSpec{},
				Azure:        &kubeoneapi.AzureSpec{},
				DigitalOcean: &kubeoneapi.DigitalOceanSpec{},
			},
			expectedError: true,
		},
		{
			name: "Azure provider config without cloudConfig",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Azure: &kubeoneapi.AzureSpec{},
			},
			expectedError: true,
		},
		{
			name: "Nutanix provider config with external enabled",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Nutanix:  &kubeoneapi.NutanixSpec{},
				External: true,
			},
			expectedError: false,
		},
		{
			name: "OpenStack provider config without cloudConfig",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Openstack: &kubeoneapi.OpenstackSpec{},
			},
			expectedError: true,
		},
		{
			name: "vSphere provider config without cloudConfig",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Vsphere: &kubeoneapi.VsphereSpec{},
			},
			expectedError: true,
		},
		{
			name: "vSphere provider config without csiConfig (external disabled)",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Vsphere:     &kubeoneapi.VsphereSpec{},
				CloudConfig: "test",
			},
			expectedError: false,
		},
		{
			name: "vSphere provider config without csiConfig (external enabled)",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Vsphere:     &kubeoneapi.VsphereSpec{},
				External:    true,
				CloudConfig: "test",
			},
			expectedError: true,
		},
		{
			name: "vSphere provider config without csiConfig (external enabled & bundled CSI disabled)",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Vsphere:                  &kubeoneapi.VsphereSpec{},
				External:                 true,
				DisableBundledCSIDrivers: true,
				CloudConfig:              "test",
			},
			expectedError: false,
		},
		{
			name: "provider config with csiConfig CSI bundle disabled",
			providerConfig: kubeoneapi.CloudProviderSpec{
				AWS:                      &kubeoneapi.AWSSpec{},
				External:                 true,
				DisableBundledCSIDrivers: true,
				CSIConfig:                "dummy CSI config",
				CloudConfig:              "test",
			},
			expectedError: true,
		},
		{
			name: "vSphere provider config with csiConfig",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Vsphere:     &kubeoneapi.VsphereSpec{},
				External:    true,
				CloudConfig: "test",
				CSIConfig:   "test",
			},
			expectedError: false,
		},
		{
			name: "vSphere provider config with csiConfig (external disabled)",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Vsphere:     &kubeoneapi.VsphereSpec{},
				External:    false,
				CloudConfig: "test",
				CSIConfig:   "test",
			},
			expectedError: false,
		},
		{
			name: "OpenStack provider config without csiConfig",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Openstack:   &kubeoneapi.OpenstackSpec{},
				CloudConfig: "test",
			},
			expectedError: false,
		},
		{
			name: "OpenStack provider config with csiConfig",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Openstack:   &kubeoneapi.OpenstackSpec{},
				CloudConfig: "test",
				CSIConfig:   "test",
			},
			expectedError: true,
		},
		{
			name:           "no provider specified",
			providerConfig: kubeoneapi.CloudProviderSpec{},
			expectedError:  true,
		},
		{
			name: "AWS IPv6+IPv4 external CCM ",
			providerConfig: kubeoneapi.CloudProviderSpec{
				AWS:      &kubeoneapi.AWSSpec{},
				External: true,
			},
			networkConfig: kubeoneapi.ClusterNetworkConfig{
				IPFamily: kubeoneapi.IPFamilyIPv6IPv4,
			},
			expectedError: true,
		},
		{
			name: "AWS IPv4",
			providerConfig: kubeoneapi.CloudProviderSpec{
				AWS:      &kubeoneapi.AWSSpec{},
				External: true,
			},
			networkConfig: kubeoneapi.ClusterNetworkConfig{
				IPFamily: kubeoneapi.IPFamilyIPv4,
			},
			expectedError: false,
		},
		{
			name: "cloudProvider.none and machine-controller is mutually exclusive",
			providerConfig: kubeoneapi.CloudProviderSpec{
				None: &kubeoneapi.NoneSpec{},
			},
			mc: &kubeoneapi.MachineControllerConfig{
				Deploy: true,
			},
			expectedError: true,
		},
		{
			name: "cloudProvider.none and OSM is mutually exclusive",
			providerConfig: kubeoneapi.CloudProviderSpec{
				None: &kubeoneapi.NoneSpec{},
			},
			osm: &kubeoneapi.OperatingSystemManagerConfig{
				Deploy: true,
			},
			expectedError: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cluster := kubeoneapi.KubeOneCluster{
				CloudProvider:          tc.providerConfig,
				ClusterNetwork:         tc.networkConfig,
				MachineController:      tc.mc,
				OperatingSystemManager: tc.osm,
			}
			errs := ValidateCloudProviderSpec(cluster, nil)
			if (len(errs) == 0) == tc.expectedError {
				t.Errorf("test case failed: expected %v, but got %v, %v", tc.expectedError, (len(errs) != 0), errs)
			}
		})
	}
}

func TestValidateVersionConfig(t *testing.T) {
	tests := []struct {
		name          string
		versionConfig kubeoneapi.VersionConfig
		expectedError bool
	}{
		{
			name: "valid version config (1.36.0)",
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.36.0",
			},
			expectedError: false,
		},
		{
			name: "valid version config (1.37.0)",
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.37.0",
			},
			expectedError: false,
		},
		{
			name: "valid version config (1.38.0)",
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.38.0",
			},
			expectedError: false,
		},
		{
			name: "invalid version config (1.39.0)",
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.39.0",
			},
			expectedError: true,
		},
		{
			name: "invalid version config (1.35.0)",
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.35.0",
			},
			expectedError: true,
		},
		{
			name: "invalid version config (1.34.0)",
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.34.0",
			},
			expectedError: true,
		},
		{
			name: "invalid version config (1.33.0)",
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.33.0",
			},
			expectedError: true,
		},
		{
			name: "invalid version config (1.32.0)",
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.32.0",
			},
			expectedError: true,
		},
		{
			name: "invalid version config (1.31.0)",
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.31.0",
			},
			expectedError: true,
		},
		{
			name: "invalid version config (1.30.0)",
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.30.0",
			},
			expectedError: true,
		},
		{
			name: "invalid version config (1.29.0)",
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.29.0",
			},
			expectedError: true,
		},
		{
			name: "invalid version config (1.28.0)",
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.28.0",
			},
			expectedError: true,
		},
		{
			name: "invalid kubernetes version (1.99.0)",
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.99.0",
			},
			expectedError: true,
		},
		{
			name: "invalid kubernetes version (2.0.0)",
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "2.0.0",
			},
			expectedError: true,
		},
		{
			name: "kubernetes version with a leading 'v'",
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "v1.29.0",
			},
			expectedError: true,
		},
		{
			name: "invalid semver kubernetes version",
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "version-1.29.0",
			},
			expectedError: true,
		},
		{
			name: "not supported eks-d cluster",
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "v1.19.9-eks-1-18-1",
			},
			expectedError: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateVersionConfig(tc.versionConfig, nil)
			if (len(errs) == 0) == tc.expectedError {
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValidateEtcdConfig(t *testing.T) {
	twoGB := int64(2 * 1024 * 1024 * 1024)

	tests := []struct {
		name          string
		etcdConf      *kubeoneapi.EtcdConfig
		existingErrs  field.ErrorList
		expectedError bool
	}{
		{
			name:          "nil etcd config returns existing errors unchanged (no error)",
			etcdConf:      nil,
			existingErrs:  field.ErrorList{},
			expectedError: false,
		},
		{
			name:          "nil etcd config preserves pre-existing errors",
			etcdConf:      nil,
			existingErrs:  field.ErrorList{field.Invalid(field.NewPath("test"), "val", "pre-existing error")},
			expectedError: true,
		},
		{
			name:          "empty etcd config (zero values) is valid",
			etcdConf:      &kubeoneapi.EtcdConfig{},
			existingErrs:  field.ErrorList{},
			expectedError: false,
		},
		{
			name: "quotaBackendBytes = 0 is valid (disabled)",
			etcdConf: &kubeoneapi.EtcdConfig{
				QuotaBackendBytes: 0,
			},
			existingErrs:  field.ErrorList{},
			expectedError: false,
		},
		{
			name: "quotaBackendBytes exactly 2GB is invalid (must be greater than 2GB)",
			etcdConf: &kubeoneapi.EtcdConfig{
				QuotaBackendBytes: twoGB,
			},
			existingErrs:  field.ErrorList{},
			expectedError: false,
		},
		{
			name: "quotaBackendBytes less than 2GB (1GB) is invalid",
			etcdConf: &kubeoneapi.EtcdConfig{
				QuotaBackendBytes: 1 * 1024 * 1024 * 1024,
			},
			existingErrs:  field.ErrorList{},
			expectedError: true,
		},
		{
			name: "quotaBackendBytes greater than 2GB is valid",
			etcdConf: &kubeoneapi.EtcdConfig{
				QuotaBackendBytes: twoGB + 1,
			},
			existingErrs:  field.ErrorList{},
			expectedError: false,
		},
		{
			name: "quotaBackendBytes of 8GB is valid",
			etcdConf: &kubeoneapi.EtcdConfig{
				QuotaBackendBytes: 8 * 1024 * 1024 * 1024,
			},
			existingErrs:  field.ErrorList{},
			expectedError: false,
		},
		{
			name: "autoCompactionMode empty string is valid",
			etcdConf: &kubeoneapi.EtcdConfig{
				AutoCompactionMode: "",
			},
			existingErrs:  field.ErrorList{},
			expectedError: false,
		},
		{
			name: "autoCompactionMode periodic with empty retention is valid",
			etcdConf: &kubeoneapi.EtcdConfig{
				AutoCompactionMode:      kubeoneapi.EtcdAutoCompactionModePeriodic,
				AutoCompactionRetention: "",
			},
			existingErrs:  field.ErrorList{},
			expectedError: false,
		},
		{
			name: "autoCompactionMode revision with empty retention is valid",
			etcdConf: &kubeoneapi.EtcdConfig{
				AutoCompactionMode:      kubeoneapi.EtcdAutoCompactionModeRevision,
				AutoCompactionRetention: "",
			},
			existingErrs:  field.ErrorList{},
			expectedError: false,
		},
		{
			name: "autoCompactionMode periodic with valid duration retention (1h) is valid",
			etcdConf: &kubeoneapi.EtcdConfig{
				AutoCompactionMode:      kubeoneapi.EtcdAutoCompactionModePeriodic,
				AutoCompactionRetention: "1h",
			},
			existingErrs:  field.ErrorList{},
			expectedError: false,
		},
		{
			name: "autoCompactionMode periodic with valid duration retention (30m) is valid",
			etcdConf: &kubeoneapi.EtcdConfig{
				AutoCompactionMode:      kubeoneapi.EtcdAutoCompactionModePeriodic,
				AutoCompactionRetention: "30m",
			},
			existingErrs:  field.ErrorList{},
			expectedError: false,
		},
		{
			name: "autoCompactionMode revision with valid integer retention is valid",
			etcdConf: &kubeoneapi.EtcdConfig{
				AutoCompactionMode:      kubeoneapi.EtcdAutoCompactionModeRevision,
				AutoCompactionRetention: "1000",
			},
			existingErrs:  field.ErrorList{},
			expectedError: false,
		},
		{
			name: "autoCompactionMode periodic with valid integer retention is valid",
			etcdConf: &kubeoneapi.EtcdConfig{
				AutoCompactionMode:      kubeoneapi.EtcdAutoCompactionModePeriodic,
				AutoCompactionRetention: "5",
			},
			existingErrs:  field.ErrorList{},
			expectedError: false,
		},
		{
			name: "autoCompactionMode periodic with invalid retention is invalid",
			etcdConf: &kubeoneapi.EtcdConfig{
				AutoCompactionMode:      kubeoneapi.EtcdAutoCompactionModePeriodic,
				AutoCompactionRetention: "not-a-duration",
			},
			existingErrs:  field.ErrorList{},
			expectedError: true,
		},
		{
			name: "autoCompactionMode revision with invalid retention is invalid",
			etcdConf: &kubeoneapi.EtcdConfig{
				AutoCompactionMode:      kubeoneapi.EtcdAutoCompactionModeRevision,
				AutoCompactionRetention: "not-a-number",
			},
			existingErrs:  field.ErrorList{},
			expectedError: true,
		},
		{
			name: "unknown autoCompactionMode is invalid",
			etcdConf: &kubeoneapi.EtcdConfig{
				AutoCompactionMode: "unknown-mode",
			},
			existingErrs:  field.ErrorList{},
			expectedError: true,
		},
		{
			name: "valid config with both quotaBackendBytes and autoCompactionMode set",
			etcdConf: &kubeoneapi.EtcdConfig{
				QuotaBackendBytes:       4 * 1024 * 1024 * 1024,
				AutoCompactionMode:      kubeoneapi.EtcdAutoCompactionModePeriodic,
				AutoCompactionRetention: "1h",
			},
			existingErrs:  field.ErrorList{},
			expectedError: false,
		},
		{
			name: "invalid quotaBackendBytes and invalid autoCompactionMode both produce errors",
			etcdConf: &kubeoneapi.EtcdConfig{
				QuotaBackendBytes:  1,
				AutoCompactionMode: "bogus",
			},
			existingErrs:  field.ErrorList{},
			expectedError: true,
		},
		{
			name: "pre-existing errors are preserved alongside new etcd errors",
			etcdConf: &kubeoneapi.EtcdConfig{
				QuotaBackendBytes: 1,
			},
			existingErrs:  field.ErrorList{field.Invalid(field.NewPath("other"), "val", "pre-existing error")},
			expectedError: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateEtcdConfig(tc.etcdConf, field.NewPath("controlPlaneComponents"), tc.existingErrs)
			if (len(errs) == 0) == tc.expectedError {
				t.Errorf("test case failed: expected errors=%v, but got %d error(s): %v", tc.expectedError, len(errs), errs)
			}
		})
	}
}

func TestValidateKubernetesSupport(t *testing.T) {
	tests := []struct {
		name           string
		providerConfig kubeoneapi.CloudProviderSpec
		networkConfig  kubeoneapi.ClusterNetworkConfig
		versionConfig  kubeoneapi.VersionConfig
		addonsConfig   *kubeoneapi.Addons
		expectedError  bool
	}{
		{
			name: "AWS 1.25.4 cluster",
			providerConfig: kubeoneapi.CloudProviderSpec{
				AWS: &kubeoneapi.AWSSpec{},
			},
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.25.4",
			},
			expectedError: false,
		},
		{
			name: "AWS 1.25.4 cluster",
			providerConfig: kubeoneapi.CloudProviderSpec{
				AWS: &kubeoneapi.AWSSpec{},
			},
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.25.4",
			},
			expectedError: false,
		},
		{
			name: "vSphere 1.24.0 cluster without external CCM/CSI",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Vsphere:  &kubeoneapi.VsphereSpec{},
				External: false,
			},
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.24.0",
			},
			expectedError: false,
		},
		{
			name: "vSphere 1.24.0 cluster with external CCM/CSI",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Vsphere:  &kubeoneapi.VsphereSpec{},
				External: true,
			},
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.24.0",
			},
			expectedError: false,
		},
		{
			name: "vSphere 1.25.0 cluster without external CCM/CSI",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Vsphere:  &kubeoneapi.VsphereSpec{},
				External: false,
			},
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.25.0",
			},
			expectedError: true,
		},
		{
			name: "vSphere 1.25.0 cluster with external CCM/CSI",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Vsphere:  &kubeoneapi.VsphereSpec{},
				External: true,
			},
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.25.0",
			},
			expectedError: false,
		},
		{
			name: "vSphere 1.26.0 cluster without external CCM/CSI",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Vsphere:  &kubeoneapi.VsphereSpec{},
				External: false,
			},
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.26.0",
			},
			expectedError: true,
		},
		{
			name: "vSphere 1.26.0 cluster with external CCM/CSI",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Vsphere:  &kubeoneapi.VsphereSpec{},
				External: true,
			},
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.26.0",
			},
			expectedError: false,
		},
		{
			name: "vSphere 1.27.0 cluster",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Vsphere:  &kubeoneapi.VsphereSpec{},
				External: true,
			},
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.27.0",
			},
			expectedError: false,
		},
		{
			name: "OpenStack 1.25.5 cluster with in-tree cloud provider",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Openstack: &kubeoneapi.OpenstackSpec{},
				External:  false,
			},
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.25.5",
			},
			expectedError: false,
		},
		{
			name: "OpenStack 1.25.5 cluster with external cloud provider",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Openstack: &kubeoneapi.OpenstackSpec{},
				External:  true,
			},
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.25.5",
			},
			expectedError: false,
		},
		{
			name: "OpenStack 1.26.0 cluster with in-tree cloud provider",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Openstack: &kubeoneapi.OpenstackSpec{},
				External:  false,
			},
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.26.0",
			},
			expectedError: true,
		},
		{
			name: "OpenStack 1.26.0 cluster with external cloud provider",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Openstack: &kubeoneapi.OpenstackSpec{},
				External:  true,
			},
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.26.0",
			},
			expectedError: false,
		},
		{
			name: "OpenStack 1.27.0 cluster with in-tree cloud provider",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Openstack: &kubeoneapi.OpenstackSpec{},
				External:  false,
			},
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.27.0",
			},
			expectedError: true,
		},
		{
			name: "OpenStack 1.27.0 cluster with external cloud provider",
			providerConfig: kubeoneapi.CloudProviderSpec{
				Openstack: &kubeoneapi.OpenstackSpec{},
				External:  true,
			},
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.27.0",
			},
			expectedError: false,
		},
		{
			name: "AWS 1.26.0 cluster with in-tree cloud provider",
			providerConfig: kubeoneapi.CloudProviderSpec{
				AWS:      &kubeoneapi.AWSSpec{},
				External: false,
			},
			versionConfig: kubeoneapi.VersionConfig{
				Kubernetes: "1.26.0",
			},
			expectedError: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := kubeoneapi.KubeOneCluster{
				CloudProvider:  tc.providerConfig,
				Versions:       tc.versionConfig,
				ClusterNetwork: tc.networkConfig,
				Addons:         tc.addonsConfig,
			}

			errs := ValidateKubernetesSupport(c, nil)
			if (len(errs) == 0) == tc.expectedError {
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValidateClusterNetworkConfig(t *testing.T) {
	tests := []struct {
		name                 string
		clusterNetworkConfig kubeoneapi.ClusterNetworkConfig
		provider             kubeoneapi.CloudProviderSpec
		expectedError        bool
	}{
		{
			name: "valid network config",
			clusterNetworkConfig: kubeoneapi.ClusterNetworkConfig{
				PodSubnet:            "192.168.1.0/16",
				ServiceSubnet:        "192.168.0.0/16",
				IPFamily:             kubeoneapi.IPFamilyIPv4,
				NodeCIDRMaskSizeIPv4: new(24),
			},
			provider: kubeoneapi.CloudProviderSpec{
				None: &kubeoneapi.NoneSpec{},
			},
			expectedError: false,
		},
		{
			name: "valid network config with cni config",
			clusterNetworkConfig: kubeoneapi.ClusterNetworkConfig{
				PodSubnet:            "192.168.1.0/16",
				ServiceSubnet:        "192.168.0.0/16",
				IPFamily:             kubeoneapi.IPFamilyIPv4,
				NodeCIDRMaskSizeIPv4: new(24),
				CNI: &kubeoneapi.CNI{
					Canal: &kubeoneapi.CanalSpec{MTU: 1500},
				},
			},
			provider: kubeoneapi.CloudProviderSpec{
				None: &kubeoneapi.NoneSpec{},
			},
			expectedError: false,
		},
		{
			name:                 "empty network config",
			clusterNetworkConfig: kubeoneapi.ClusterNetworkConfig{},
			provider: kubeoneapi.CloudProviderSpec{
				None: &kubeoneapi.NoneSpec{},
			},
			expectedError: true,
		},
		{
			name: "invalid pod subnet",
			clusterNetworkConfig: kubeoneapi.ClusterNetworkConfig{
				PodSubnet:     "192.168.1.0",
				ServiceSubnet: "192.168.0.0/24",
				IPFamily:      kubeoneapi.IPFamilyIPv4,
			},
			provider: kubeoneapi.CloudProviderSpec{
				None: &kubeoneapi.NoneSpec{},
			},
			expectedError: true,
		},
		{
			name: "invalid service subnet (non-CIDR)",
			clusterNetworkConfig: kubeoneapi.ClusterNetworkConfig{
				PodSubnet:     "192.168.1.0/24",
				ServiceSubnet: "192.168.0.0",
				IPFamily:      kubeoneapi.IPFamilyIPv4,
			},
			provider: kubeoneapi.CloudProviderSpec{
				None: &kubeoneapi.NoneSpec{},
			},
			expectedError: true,
		},
		{
			name: "invalid cni config",
			clusterNetworkConfig: kubeoneapi.ClusterNetworkConfig{
				IPFamily: kubeoneapi.IPFamilyIPv4,
				CNI: &kubeoneapi.CNI{
					Canal:    &kubeoneapi.CanalSpec{},
					WeaveNet: &kubeoneapi.WeaveNetSpec{},
				},
			},
			provider: kubeoneapi.CloudProviderSpec{
				None: &kubeoneapi.NoneSpec{},
			},
			expectedError: true,
		},
		{
			name: "valid ipv6 config (currently forbidden)",
			clusterNetworkConfig: kubeoneapi.ClusterNetworkConfig{
				IPFamily:             kubeoneapi.IPFamilyIPv6,
				PodSubnetIPv6:        "fd01::/48",
				ServiceSubnetIPv6:    "fd02::/120",
				NodeCIDRMaskSizeIPv6: new(64),
			},
			provider: kubeoneapi.CloudProviderSpec{
				None: &kubeoneapi.NoneSpec{},
			},
			expectedError: true,
		},
		{
			name: "valid ipv4+ipv6 config",
			clusterNetworkConfig: kubeoneapi.ClusterNetworkConfig{
				IPFamily:             kubeoneapi.IPFamilyIPv4IPv6,
				PodSubnet:            "10.244.0.0/16",
				PodSubnetIPv6:        "fd01::/48",
				ServiceSubnet:        "10.96.0.0/12",
				ServiceSubnetIPv6:    "fd02::/120",
				NodeCIDRMaskSizeIPv4: new(24),
				NodeCIDRMaskSizeIPv6: new(64),
			},
			provider: kubeoneapi.CloudProviderSpec{
				None: &kubeoneapi.NoneSpec{},
			},
		},
		{
			name: "valid ipv4+ipv6 config (aws)",
			clusterNetworkConfig: kubeoneapi.ClusterNetworkConfig{
				IPFamily:             kubeoneapi.IPFamilyIPv4IPv6,
				PodSubnet:            "10.244.0.0/16",
				PodSubnetIPv6:        "fd01::/48",
				ServiceSubnet:        "10.96.0.0/12",
				ServiceSubnetIPv6:    "fd02::/120",
				NodeCIDRMaskSizeIPv4: new(24),
				NodeCIDRMaskSizeIPv6: new(64),
			},
			provider: kubeoneapi.CloudProviderSpec{
				AWS: &kubeoneapi.AWSSpec{},
			},
		},
		{
			name: "valid ipv6+ipv4 config (currently forbidden)",
			clusterNetworkConfig: kubeoneapi.ClusterNetworkConfig{
				IPFamily:             kubeoneapi.IPFamilyIPv6IPv4,
				PodSubnet:            "10.244.0.0/16",
				PodSubnetIPv6:        "fd01::/48",
				ServiceSubnet:        "10.96.0.0/12",
				ServiceSubnetIPv6:    "fd02::/120",
				NodeCIDRMaskSizeIPv4: new(24),
				NodeCIDRMaskSizeIPv6: new(64),
			},
			provider: kubeoneapi.CloudProviderSpec{
				None: &kubeoneapi.NoneSpec{},
			},
			expectedError: true,
		},
		{
			name: "invalid ipv6+ipv4 config",
			clusterNetworkConfig: kubeoneapi.ClusterNetworkConfig{
				IPFamily:             kubeoneapi.IPFamilyIPv6IPv4,
				PodSubnet:            "10.244.0.0/16,fd01::/48",
				ServiceSubnet:        "10.96.0.0/12,fd02::/120",
				NodeCIDRMaskSizeIPv4: new(24),
				NodeCIDRMaskSizeIPv6: new(64),
			},
			provider: kubeoneapi.CloudProviderSpec{
				None: &kubeoneapi.NoneSpec{},
			},
			expectedError: true,
		},
		{
			name: "invalid nod cidr mask size",
			clusterNetworkConfig: kubeoneapi.ClusterNetworkConfig{
				IPFamily:             kubeoneapi.IPFamilyIPv4IPv6,
				PodSubnet:            "10.244.0.0/16,fd01::/48",
				ServiceSubnet:        "10.96.0.0/12,fd02::/120",
				NodeCIDRMaskSizeIPv4: new(16),
				NodeCIDRMaskSizeIPv6: new(48),
			},
			provider: kubeoneapi.CloudProviderSpec{
				None: &kubeoneapi.NoneSpec{},
			},
			expectedError: true,
		},
		{
			name: "invalid number of cidrs",
			clusterNetworkConfig: kubeoneapi.ClusterNetworkConfig{
				IPFamily:             kubeoneapi.IPFamilyIPv4IPv6,
				PodSubnet:            "10.244.0.0/16",
				ServiceSubnet:        "10.96.0.0/12,fd02::/120",
				NodeCIDRMaskSizeIPv4: new(16),
				NodeCIDRMaskSizeIPv6: new(48),
			},
			provider: kubeoneapi.CloudProviderSpec{
				None: &kubeoneapi.NoneSpec{},
			},
			expectedError: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateClusterNetworkConfig(tc.clusterNetworkConfig, tc.provider, nil)
			if (len(errs) == 0) == tc.expectedError {
				t.Log(errs)
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValidateCNIConfig(t *testing.T) {
	tests := []struct {
		name          string
		cniConfig     *kubeoneapi.CNI
		expectedError bool
	}{
		{
			name: "valid Canal CNI config",
			cniConfig: &kubeoneapi.CNI{
				Canal: &kubeoneapi.CanalSpec{MTU: 1500},
			},
			expectedError: false,
		},
		{
			name: "valid WeaveNet CNI config",
			cniConfig: &kubeoneapi.CNI{
				WeaveNet: &kubeoneapi.WeaveNetSpec{},
			},
			expectedError: false,
		},
		{
			name: "valid WeaveNet CNI config with encryption enabled",
			cniConfig: &kubeoneapi.CNI{
				WeaveNet: &kubeoneapi.WeaveNetSpec{
					Encrypted: true,
				},
			},
			expectedError: false,
		},
		{
			name: "valid External CNI config",
			cniConfig: &kubeoneapi.CNI{
				External: &kubeoneapi.ExternalCNISpec{},
			},
			expectedError: false,
		},
		{
			name: "Canal and WeaveNet specified at the same time",
			cniConfig: &kubeoneapi.CNI{
				Canal:    &kubeoneapi.CanalSpec{},
				WeaveNet: &kubeoneapi.WeaveNetSpec{},
			},
			expectedError: true,
		},
		{
			name: "Canal and External specified at the same time",
			cniConfig: &kubeoneapi.CNI{
				Canal:    &kubeoneapi.CanalSpec{},
				External: &kubeoneapi.ExternalCNISpec{},
			},
			expectedError: true,
		},
		{
			name: "WeaveNet and External specified at the same time",
			cniConfig: &kubeoneapi.CNI{
				WeaveNet: &kubeoneapi.WeaveNetSpec{},
				External: &kubeoneapi.ExternalCNISpec{},
			},
			expectedError: true,
		},
		{
			name:          "no CNI config specified",
			cniConfig:     &kubeoneapi.CNI{},
			expectedError: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateCNI(tc.cniConfig, nil)
			if (len(errs) == 0) == tc.expectedError {
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValidateStaticWorkersConfig(t *testing.T) {
	tests := []struct {
		name                string
		staticWorkersConfig kubeoneapi.StaticWorkersConfig
		controlPlane        kubeoneapi.ControlPlaneConfig
		networkConfig       kubeoneapi.ClusterNetworkConfig
		expectedError       bool
	}{
		{
			name: "valid StaticWorkers config",
			staticWorkersConfig: kubeoneapi.StaticWorkersConfig{
				Hosts: []kubeoneapi.HostConfig{
					{
						PublicAddress:  "1.1.1.1",
						PrivateAddress: "10.0.0.1",
						SSHAgentSocket: "env:SSH_AUTH_SOCK",
						SSHUsername:    "ubuntu",
					},
					{
						PublicAddress:  "1.1.1.2",
						PrivateAddress: "10.0.0.2",
						SSHAgentSocket: "env:SSH_AUTH_SOCK",
						SSHUsername:    "ubuntu",
					},
				},
			},
			expectedError: false,
		},
		{
			name: "valid StaticWorkers config with noExternal",
			staticWorkersConfig: kubeoneapi.StaticWorkersConfig{
				Hosts: []kubeoneapi.HostConfig{
					{
						PublicAddress:  "1.1.1.1",
						PrivateAddress: "10.0.0.1",
						SSHAgentSocket: "env:SSH_AUTH_SOCK",
						SSHUsername:    "ubuntu",
						NoExternal:     true,
					},
				},
			},
			expectedError: false,
		},
		{
			name: "no hosts provided",
			staticWorkersConfig: kubeoneapi.StaticWorkersConfig{
				Hosts: []kubeoneapi.HostConfig{},
			},
			expectedError: false,
		},
		{
			name:                "no hosts field present",
			staticWorkersConfig: kubeoneapi.StaticWorkersConfig{},
			expectedError:       false,
		},
		{
			name: "invalid host config",
			staticWorkersConfig: kubeoneapi.StaticWorkersConfig{
				Hosts: []kubeoneapi.HostConfig{
					{
						PublicAddress:  "1.1.1.1",
						PrivateAddress: "10.0.0.1",
						SSHAgentSocket: "env:SSH_AUTH_SOCK",
						SSHUsername:    "ubuntu",
					},
					{
						PublicAddress:  "1.1.1.2",
						PrivateAddress: "10.0.0.2",
						SSHAgentSocket: "env:SSH_AUTH_SOCK",
						SSHUsername:    "",
					},
				},
			},
			expectedError: true,
		},
		{
			name: "duplicate IP addresses between static workers and control-plane",
			staticWorkersConfig: kubeoneapi.StaticWorkersConfig{
				Hosts: []kubeoneapi.HostConfig{
					{
						PublicAddress:  "1.1.1.1",
						PrivateAddress: "10.0.0.1",
						SSHAgentSocket: "env:SSH_AUTH_SOCK",
						SSHUsername:    "ubuntu",
					},
				},
			},
			controlPlane: kubeoneapi.ControlPlaneConfig{
				Hosts: []kubeoneapi.HostConfig{
					{
						PublicAddress:  "1.1.1.1",
						PrivateAddress: "10.0.0.1",
						SSHAgentSocket: "env:SSH_AUTH_SOCK",
						SSHUsername:    "ubuntu",
					},
				},
			},
			expectedError: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateStaticWorkersConfig(tc.staticWorkersConfig, tc.controlPlane, tc.networkConfig, nil)
			if (len(errs) == 0) == tc.expectedError {
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValidateDynamicWorkerConfig(t *testing.T) {
	tests := []struct {
		name                string
		dynamicWorkerConfig []kubeoneapi.DynamicWorkerConfig
		provider            kubeoneapi.CloudProviderSpec
		expectedError       bool
	}{
		{
			name: "valid worker config",
			dynamicWorkerConfig: []kubeoneapi.DynamicWorkerConfig{
				{
					Name:     "test-1",
					Replicas: new(3),
				},
				{
					Name:     "test-2",
					Replicas: new(5),
				},
				{
					Name:     "test-3",
					Replicas: new(0),
				},
			},
			provider: kubeoneapi.CloudProviderSpec{
				AWS: &kubeoneapi.AWSSpec{},
			},
			expectedError: false,
		},
		{
			name:                "valid worker config (no worker defined)",
			dynamicWorkerConfig: []kubeoneapi.DynamicWorkerConfig{},
			provider: kubeoneapi.CloudProviderSpec{
				AWS: &kubeoneapi.AWSSpec{},
			},
			expectedError: false,
		},
		{
			name: "invalid worker config (replicas not provided)",
			dynamicWorkerConfig: []kubeoneapi.DynamicWorkerConfig{
				{
					Name:     "test-1",
					Replicas: new(3),
				},
				{
					Name: "test-2",
				},
			},
			provider: kubeoneapi.CloudProviderSpec{
				AWS: &kubeoneapi.AWSSpec{},
			},
			expectedError: true,
		},
		{
			name: "invalid worker config (no name given)",
			dynamicWorkerConfig: []kubeoneapi.DynamicWorkerConfig{
				{
					Replicas: new(3),
				},
			},
			provider: kubeoneapi.CloudProviderSpec{
				AWS: &kubeoneapi.AWSSpec{},
			},
			expectedError: true,
		},
		{
			name: "only nodeAnnotations set",
			dynamicWorkerConfig: []kubeoneapi.DynamicWorkerConfig{
				{
					Name:     "test-1",
					Replicas: new(3),
					Config: kubeoneapi.ProviderSpec{
						NodeAnnotations: map[string]string{"test": "test"},
					},
				},
			},
			provider: kubeoneapi.CloudProviderSpec{
				AWS: &kubeoneapi.AWSSpec{},
			},
			expectedError: false,
		},
		{
			name: "ipv4 family (aws)",
			dynamicWorkerConfig: []kubeoneapi.DynamicWorkerConfig{
				{
					Name:     "test-1",
					Replicas: new(3),
					Config: kubeoneapi.ProviderSpec{
						Network: &kubeoneapi.ProviderStaticNetworkConfig{
							IPFamily: kubeoneapi.IPFamilyIPv4,
						},
					},
				},
			},
			provider: kubeoneapi.CloudProviderSpec{
				AWS: &kubeoneapi.AWSSpec{},
			},
			expectedError: false,
		},
		{
			name: "ipv4+ipv6 family (aws)",
			dynamicWorkerConfig: []kubeoneapi.DynamicWorkerConfig{
				{
					Name:     "test-1",
					Replicas: new(3),
					Config: kubeoneapi.ProviderSpec{
						Network: &kubeoneapi.ProviderStaticNetworkConfig{
							IPFamily: kubeoneapi.IPFamilyIPv4IPv6,
						},
					},
				},
			},
			provider: kubeoneapi.CloudProviderSpec{
				AWS: &kubeoneapi.AWSSpec{},
			},
			expectedError: false,
		},
		{
			name: "ipv4+ipv6 family (azure)",
			dynamicWorkerConfig: []kubeoneapi.DynamicWorkerConfig{
				{
					Name:     "test-1",
					Replicas: new(3),
					Config: kubeoneapi.ProviderSpec{
						Network: &kubeoneapi.ProviderStaticNetworkConfig{
							IPFamily: kubeoneapi.IPFamilyIPv4IPv6,
						},
					},
				},
			},
			provider: kubeoneapi.CloudProviderSpec{
				Azure: &kubeoneapi.AzureSpec{},
			},
			expectedError: true,
		},
		{
			name: "ipv6+ipv4 family (aws)",
			dynamicWorkerConfig: []kubeoneapi.DynamicWorkerConfig{
				{
					Name:     "test-1",
					Replicas: new(3),
					Config: kubeoneapi.ProviderSpec{
						Network: &kubeoneapi.ProviderStaticNetworkConfig{
							IPFamily: kubeoneapi.IPFamilyIPv6IPv4,
						},
					},
				},
			},
			provider: kubeoneapi.CloudProviderSpec{
				AWS: &kubeoneapi.AWSSpec{},
			},
			expectedError: true,
		},
		{
			name: "ipv6+ipv4 family (azure)",
			dynamicWorkerConfig: []kubeoneapi.DynamicWorkerConfig{
				{
					Name:     "test-1",
					Replicas: new(3),
					Config: kubeoneapi.ProviderSpec{
						Network: &kubeoneapi.ProviderStaticNetworkConfig{
							IPFamily: kubeoneapi.IPFamilyIPv6IPv4,
						},
					},
				},
			},
			provider: kubeoneapi.CloudProviderSpec{
				Azure: &kubeoneapi.AzureSpec{},
			},
			expectedError: true,
		},
		{
			name: "ipv6 family (aws)",
			dynamicWorkerConfig: []kubeoneapi.DynamicWorkerConfig{
				{
					Name:     "test-1",
					Replicas: new(3),
					Config: kubeoneapi.ProviderSpec{
						Network: &kubeoneapi.ProviderStaticNetworkConfig{
							IPFamily: kubeoneapi.IPFamilyIPv6,
						},
					},
				},
			},
			provider: kubeoneapi.CloudProviderSpec{
				AWS: &kubeoneapi.AWSSpec{},
			},
			expectedError: true,
		},
		{
			name: "ipv6 family (azure)",
			dynamicWorkerConfig: []kubeoneapi.DynamicWorkerConfig{
				{
					Name:     "test-1",
					Replicas: new(3),
					Config: kubeoneapi.ProviderSpec{
						Network: &kubeoneapi.ProviderStaticNetworkConfig{
							IPFamily: kubeoneapi.IPFamilyIPv6,
						},
					},
				},
			},
			provider: kubeoneapi.CloudProviderSpec{
				Azure: &kubeoneapi.AzureSpec{},
			},
			expectedError: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateDynamicWorkerConfig(tc.dynamicWorkerConfig, tc.provider, nil)
			if (len(errs) == 0) == tc.expectedError {
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValidateCABundle(t *testing.T) {
	tests := []struct {
		name          string
		caBundle      string
		expectedError bool
	}{
		{
			name:          "empty",
			caBundle:      "",
			expectedError: false,
		},
		{
			name: "correct",
			caBundle: heredoc.Doc(`
				## some comments

				GlobalSign Root CA
				==================
				-----BEGIN CERTIFICATE-----
				MIIDdTCCAl2gAwIBAgILBAAAAAABFUtaw5QwDQYJKoZIhvcNAQEFBQAwVzELMAkGA1UEBhMCQkUx
				GTAXBgNVBAoTEEdsb2JhbFNpZ24gbnYtc2ExEDAOBgNVBAsTB1Jvb3QgQ0ExGzAZBgNVBAMTEkds
				b2JhbFNpZ24gUm9vdCBDQTAeFw05ODA5MDExMjAwMDBaFw0yODAxMjgxMjAwMDBaMFcxCzAJBgNV
				BAYTAkJFMRkwFwYDVQQKExBHbG9iYWxTaWduIG52LXNhMRAwDgYDVQQLEwdSb290IENBMRswGQYD
				VQQDExJHbG9iYWxTaWduIFJvb3QgQ0EwggEiMA0GCSqGSIb3DQEBAQUAA4IBDwAwggEKAoIBAQDa
				DuaZjc6j40+Kfvvxi4Mla+pIH/EqsLmVEQS98GPR4mdmzxzdzxtIK+6NiY6arymAZavpxy0Sy6sc
				THAHoT0KMM0VjU/43dSMUBUc71DuxC73/OlS8pF94G3VNTCOXkNz8kHp1Wrjsok6Vjk4bwY8iGlb
				Kk3Fp1S4bInMm/k8yuX9ifUSPJJ4ltbcdG6TRGHRjcdGsnUOhugZitVtbNV4FpWi6cgKOOvyJBNP
				c1STE4U6G7weNLWLBYy5d4ux2x8gkasJU26Qzns3dLlwR5EiUWMWea6xrkEmCMgZK9FGqkjWZCrX
				gzT/LCrBbBlDSgeF59N89iFo7+ryUp9/k5DPAgMBAAGjQjBAMA4GA1UdDwEB/wQEAwIBBjAPBgNV
				HRMBAf8EBTADAQH/MB0GA1UdDgQWBBRge2YaRQ2XyolQL30EzTSo//z9SzANBgkqhkiG9w0BAQUF
				AAOCAQEA1nPnfE920I2/7LqivjTFKDK1fPxsnCwrvQmeU79rXqoRSLblCKOzyj1hTdNGCbM+w6Dj
				Y1Ub8rrvrTnhQ7k4o+YviiY776BQVvnGCv04zcQLcFGUl5gE38NflNUVyRRBnMRddWQVDf9VMOyG
				j/8N7yy5Y0b2qvzfvGn9LhJIZJrglfCm7ymPAbEVtQwdpf5pLGkkeB6zpxxxYu7KyJesF12KwvhH
				hm4qxFYxldBniYUr+WymXUadDKqC5JlR3XC321Y9YeRq4VzW9v493kHMB65jUr9TU/Qr6cf9tveC
				X4XSQRjbgbMEHMUfpIBvFSDJ3gyICh3WZlXi/EjJKSZp4A==
				-----END CERTIFICATE-----
			`),
			expectedError: false,
		},
		{
			name: "no certs but with comments",
			caBundle: heredoc.Doc(`
				# leading comment
				## additional comment
			`),
			expectedError: true,
		},
		{
			name:          "incorrect",
			caBundle:      "garbage",
			expectedError: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateCABundle(tc.caBundle, field.NewPath("caBundle"))
			if (len(errs) == 0) == tc.expectedError {
				t.Logf("failed value:\n%q", tc.caBundle)
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValidateFeatures(t *testing.T) {
	tests := []struct {
		name          string
		features      kubeoneapi.Features
		versions      kubeoneapi.VersionConfig
		expectedError bool
	}{
		{
			name: "metrics server disabled",
			features: kubeoneapi.Features{
				MetricsServer: &kubeoneapi.MetricsServer{
					Enable: false,
				},
			},
			expectedError: false,
		},
		{
			name:          "no feature configured",
			features:      kubeoneapi.Features{},
			expectedError: false,
		},
		{
			name: "oidc enabled",
			features: kubeoneapi.Features{
				OpenIDConnect: &kubeoneapi.OpenIDConnect{
					Enable: true,
					Config: kubeoneapi.OpenIDConnectConfig{
						IssuerURL:     "test.cluster.local",
						ClientID:      "123",
						RequiredClaim: "test",
					},
				},
			},
			expectedError: false,
		},
		{
			name: "invalid staticAudit config",
			features: kubeoneapi.Features{
				StaticAuditLog: &kubeoneapi.StaticAuditLog{
					Enable: true,
					Config: kubeoneapi.StaticAuditLogConfig{},
				},
			},
			expectedError: true,
		},
		{
			name: "invalid webHookAudit config",
			features: kubeoneapi.Features{
				WebhookAuditLog: &kubeoneapi.WebhookAuditLog{
					Enable: true,
					Config: kubeoneapi.WebhookAuditLogConfig{},
				},
			},
			versions: kubeoneapi.VersionConfig{
				Kubernetes: "1.20.2",
			},
			expectedError: true,
		},
		{
			name: "invalid oidc config",
			features: kubeoneapi.Features{
				OpenIDConnect: &kubeoneapi.OpenIDConnect{
					Enable: true,
					Config: kubeoneapi.OpenIDConnectConfig{},
				},
			},
			expectedError: true,
		},
		{
			name: "authenticationConfiguration enabled",
			features: kubeoneapi.Features{
				AuthenticationConfiguration: &kubeoneapi.AuthenticationConfiguration{
					Enable:         true,
					ConfigFilePath: "auth.yaml",
				},
			},
			expectedError: false,
		},
		{
			name: "authenticationConfiguration without configFilePath",
			features: kubeoneapi.Features{
				AuthenticationConfiguration: &kubeoneapi.AuthenticationConfiguration{
					Enable: true,
				},
			},
			expectedError: true,
		},
		{
			name: "authenticationConfiguration disabled without configFilePath",
			features: kubeoneapi.Features{
				AuthenticationConfiguration: &kubeoneapi.AuthenticationConfiguration{},
			},
			expectedError: false,
		},
		{
			name: "authenticationConfiguration together with oidc",
			features: kubeoneapi.Features{
				AuthenticationConfiguration: &kubeoneapi.AuthenticationConfiguration{
					Enable:         true,
					ConfigFilePath: "auth.yaml",
				},
				OpenIDConnect: &kubeoneapi.OpenIDConnect{
					Enable: true,
					Config: kubeoneapi.OpenIDConnectConfig{
						IssuerURL: "test.cluster.local",
						ClientID:  "123",
					},
				},
			},
			expectedError: true,
		},
		{
			name: "invalid eventRateLimit config",
			features: kubeoneapi.Features{
				EventRateLimit: &kubeoneapi.EventRateLimit{
					Enable: true,
					Config: kubeoneapi.EventRateLimitConfig{},
				},
			},
			expectedError: true,
		},
		{
			name: "invalid podNodeSelector config",
			features: kubeoneapi.Features{
				PodNodeSelector: &kubeoneapi.PodNodeSelector{
					Enable: true,
					Config: kubeoneapi.PodNodeSelectorConfig{},
				},
			},
			expectedError: true,
		},
		{
			name: "coredns replicas > 0",
			features: kubeoneapi.Features{
				CoreDNS: &kubeoneapi.CoreDNS{
					Replicas: new(int32(2)),
				},
			},
			expectedError: false,
		},
		{
			name: "coredns replicas = 0",
			features: kubeoneapi.Features{
				CoreDNS: &kubeoneapi.CoreDNS{
					Replicas: new(int32(0)),
				},
			},
			expectedError: false,
		},
		{
			name: "coredns replicas < 0",
			features: kubeoneapi.Features{
				CoreDNS: &kubeoneapi.CoreDNS{
					Replicas: new(int32(-1)),
				},
			},
			expectedError: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateFeatures(tc.features, nil)
			if (len(errs) == 0) == tc.expectedError {
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValidateEventRateLimitConfig(t *testing.T) {
	tests := []struct {
		name                 string
		eventRateLimitConfig kubeoneapi.EventRateLimitConfig
		expectedError        bool
	}{
		{
			name: "valid eventRateLimit config",
			eventRateLimitConfig: kubeoneapi.EventRateLimitConfig{
				ConfigFilePath: "./eventratelimit.yaml",
			},
			expectedError: false,
		},
		{
			name:                 "invalid eventRateLimit config",
			eventRateLimitConfig: kubeoneapi.EventRateLimitConfig{},
			expectedError:        true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateEventRateLimitConfig(tc.eventRateLimitConfig, nil)
			if (len(errs) == 0) == tc.expectedError {
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValidatePodNodeSelectorConfig(t *testing.T) {
	tests := []struct {
		name                  string
		podNodeSelectorConfig kubeoneapi.PodNodeSelectorConfig
		expectedError         bool
	}{
		{
			name: "valid podNodeSelector config",
			podNodeSelectorConfig: kubeoneapi.PodNodeSelectorConfig{
				ConfigFilePath: "./podnodeselector.yaml",
			},
			expectedError: false,
		},
		{
			name:                  "invalid podNodeSelector config",
			podNodeSelectorConfig: kubeoneapi.PodNodeSelectorConfig{},
			expectedError:         true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidatePodNodeSelectorConfig(tc.podNodeSelectorConfig, nil)
			if (len(errs) == 0) == tc.expectedError {
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValidateStaticAuditLogConfig(t *testing.T) {
	tests := []struct {
		name                 string
		staticAuditLogConfig kubeoneapi.StaticAuditLogConfig
		expectedError        bool
	}{
		{
			name: "valid staticAuditLog config",
			staticAuditLogConfig: kubeoneapi.StaticAuditLogConfig{
				PolicyFilePath: "/etc/kubernetes/policy.yaml",
				LogPath:        "/var/log/kubernetes",
				LogMaxAge:      10,
				LogMaxBackup:   10,
				LogMaxSize:     100,
			},
			expectedError: false,
		},
		{
			name: "policy file path missing",
			staticAuditLogConfig: kubeoneapi.StaticAuditLogConfig{
				LogPath:      "/var/log/kubernetes",
				LogMaxAge:    10,
				LogMaxBackup: 10,
				LogMaxSize:   100,
			},
			expectedError: true,
		},
		{
			name: "log file path missing",
			staticAuditLogConfig: kubeoneapi.StaticAuditLogConfig{
				PolicyFilePath: "/etc/kubernetes/policy.yaml",
				LogMaxAge:      10,
				LogMaxBackup:   10,
				LogMaxSize:     100,
			},
			expectedError: true,
		},
		{
			name: "log max age set to 0",
			staticAuditLogConfig: kubeoneapi.StaticAuditLogConfig{
				PolicyFilePath: "/etc/kubernetes/policy.yaml",
				LogPath:        "/var/log/kubernetes",
				LogMaxAge:      0,
				LogMaxBackup:   10,
				LogMaxSize:     100,
			},
			expectedError: true,
		},
		{
			name: "log max backup set to 0",
			staticAuditLogConfig: kubeoneapi.StaticAuditLogConfig{
				PolicyFilePath: "/etc/kubernetes/policy.yaml",
				LogPath:        "/var/log/kubernetes",
				LogMaxAge:      10,
				LogMaxBackup:   0,
				LogMaxSize:     100,
			},
			expectedError: true,
		},
		{
			name: "log max size set to 0",
			staticAuditLogConfig: kubeoneapi.StaticAuditLogConfig{
				PolicyFilePath: "/etc/kubernetes/policy.yaml",
				LogPath:        "/var/log/kubernetes",
				LogMaxAge:      10,
				LogMaxBackup:   10,
				LogMaxSize:     0,
			},
			expectedError: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateStaticAuditLogConfig(tc.staticAuditLogConfig, nil)
			if (len(errs) == 0) == tc.expectedError {
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValidateOIDCConfig(t *testing.T) {
	tests := []struct {
		name          string
		oidcConfig    kubeoneapi.OpenIDConnectConfig
		expectedError bool
	}{
		{
			name: "valid oidc config",
			oidcConfig: kubeoneapi.OpenIDConnectConfig{
				IssuerURL: "test.cluster.local",
				ClientID:  "test",
			},
			expectedError: false,
		},
		{
			name: "no issuer url",
			oidcConfig: kubeoneapi.OpenIDConnectConfig{
				ClientID: "test",
			},
			expectedError: true,
		},
		{
			name: "no client id",
			oidcConfig: kubeoneapi.OpenIDConnectConfig{
				IssuerURL: "test.cluster.local",
			},
			expectedError: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateOIDCConfig(tc.oidcConfig, nil)
			if (len(errs) == 0) == tc.expectedError {
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValidateAddons(t *testing.T) {
	tests := []struct {
		name          string
		addons        *kubeoneapi.Addons
		expectedError bool
	}{
		{
			name: "valid addons config (enabled)",
			addons: &kubeoneapi.Addons{
				Path: "./addons",
			},
			expectedError: false,
		},
		{
			name:          "no path set and no embedded addons specified",
			addons:        &kubeoneapi.Addons{},
			expectedError: false,
		},
		{
			name:          "valid addons config (empty)",
			addons:        &kubeoneapi.Addons{},
			expectedError: false,
		},
		{
			name:          "valid addons config (nil)",
			addons:        nil,
			expectedError: false,
		},
		{
			name: "oci helm release",
			addons: &kubeoneapi.Addons{
				Addons: []kubeoneapi.AddonRef{
					{
						HelmRelease: &kubeoneapi.HelmRelease{
							Namespace:   "ns1",
							ChartURL:    "oci://something.tld/chart:version",
							ReleaseName: "chart1",
						},
					},
				},
			},
			expectedError: false,
		},
		{
			name: "oci helm release without releaseName",
			addons: &kubeoneapi.Addons{
				Addons: []kubeoneapi.AddonRef{
					{
						HelmRelease: &kubeoneapi.HelmRelease{
							Namespace: "ns1",
							ChartURL:  "oci://something.tld/chart:version",
						},
					},
				},
			},
			expectedError: true,
		},
		{
			name: "helm release authentication: without password",
			addons: &kubeoneapi.Addons{
				Addons: []kubeoneapi.AddonRef{
					{
						HelmRelease: &kubeoneapi.HelmRelease{
							Namespace: "ns1",
							Chart:     "chart",
							RepoURL:   "https://repo.localhost/chart-repo",
							Auth: &kubeoneapi.HelmAuth{
								Username: "user1",
							},
						},
					},
				},
			},
			expectedError: true,
		},

		{
			name: "helm release authentication: without username",
			addons: &kubeoneapi.Addons{
				Addons: []kubeoneapi.AddonRef{
					{
						HelmRelease: &kubeoneapi.HelmRelease{
							Namespace: "ns1",
							Chart:     "chart",
							RepoURL:   "https://repo.localhost/chart-repo",
							Auth: &kubeoneapi.HelmAuth{
								Password: "1234589",
							},
						},
					},
				},
			},
			expectedError: true,
		},

		{
			name: "helm release authentication: empty credentials",
			addons: &kubeoneapi.Addons{
				Addons: []kubeoneapi.AddonRef{
					{
						HelmRelease: &kubeoneapi.HelmRelease{
							Namespace: "ns1",
							Chart:     "chart",
							RepoURL:   "https://repo.localhost/chart-repo",
							Auth:      &kubeoneapi.HelmAuth{},
						},
					},
				},
			},
			expectedError: false,
		},

		{
			name: "helm release",
			addons: &kubeoneapi.Addons{
				Addons: []kubeoneapi.AddonRef{
					{
						HelmRelease: &kubeoneapi.HelmRelease{
							Namespace: "ns1",
							Chart:     "chart",
							RepoURL:   "https://repo.localhost/chart-repo",
						},
					},
				},
			},
			expectedError: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateAddons(tc.addons, nil)
			if (len(errs) == 0) == tc.expectedError {
				t.Log(errs)
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValidateHostConfig(t *testing.T) {
	tests := []struct {
		name          string
		hostConfig    []kubeoneapi.HostConfig
		networkConfig kubeoneapi.ClusterNetworkConfig
		expectedError bool
	}{
		{
			name: "host config with ip addresses",
			hostConfig: []kubeoneapi.HostConfig{
				{
					PublicAddress:     "192.168.1.1",
					PrivateAddress:    "192.168.0.1",
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "root",
				},
			},
			expectedError: false,
		},
		{
			name: "host config with dns domain",
			hostConfig: []kubeoneapi.HostConfig{
				{
					PublicAddress:     "cluster-test.public.local",
					PrivateAddress:    "cluster-test.private.local",
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "root",
				},
			},
			expectedError: false,
		},
		{
			name: "no public address provided",
			hostConfig: []kubeoneapi.HostConfig{
				{
					PublicAddress:     "",
					PrivateAddress:    "cluster-test.private.local",
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "root",
				},
			},
			expectedError: true,
		},
		{
			name: "no private address provided",
			hostConfig: []kubeoneapi.HostConfig{
				{
					PublicAddress:     "cluster-test.public.local",
					PrivateAddress:    "",
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "root",
				},
			},
			expectedError: true,
		},
		{
			name: "no private key file and agent provided",
			hostConfig: []kubeoneapi.HostConfig{
				{
					PublicAddress:     "cluster-test.public.local",
					PrivateAddress:    "cluster-test.private.local",
					SSHPrivateKeyFile: "",
					SSHAgentSocket:    "",
					SSHUsername:       "root",
				},
			},
			expectedError: true,
		},
		{
			name: "no username provided",
			hostConfig: []kubeoneapi.HostConfig{
				{
					PublicAddress:     "cluster-test.public.local",
					PrivateAddress:    "cluster-test.private.local",
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "",
				},
			},
			expectedError: true,
		},
		{
			name: "one valid host config and one invalid host config (no username)",
			hostConfig: []kubeoneapi.HostConfig{
				{
					PublicAddress:     "192.168.1.1",
					PrivateAddress:    "192.168.0.1",
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "root",
				},
				{
					PublicAddress:     "cluster-test.public.local",
					PrivateAddress:    "cluster-test.private.local",
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "",
				},
			},
			expectedError: true,
		},
		{
			name: "two leaders at the same time",
			hostConfig: []kubeoneapi.HostConfig{
				{
					PublicAddress:     "192.168.1.1",
					PrivateAddress:    "192.168.0.1",
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "root",
					IsLeader:          true,
				},
				{
					PublicAddress:     "cluster-test.public.local",
					PrivateAddress:    "cluster-test.private.local",
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "root",
					IsLeader:          true,
				},
			},
			expectedError: true,
		},
		{
			name: "valid OS",
			hostConfig: []kubeoneapi.HostConfig{
				{
					PublicAddress:     "192.168.1.1",
					PrivateAddress:    "192.168.0.1",
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "root",
					OperatingSystem:   kubeoneapi.OperatingSystemNameCentOS,
				},
			},
			expectedError: false,
		},
		{
			name: "invalid OS",
			hostConfig: []kubeoneapi.HostConfig{
				{
					PublicAddress:     "192.168.1.1",
					PrivateAddress:    "192.168.0.1",
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "root",
					OperatingSystem:   kubeoneapi.OperatingSystemName("non-existing"),
				},
			},
			expectedError: true,
		},
		{
			name: "kubelet.maxPods valid",
			hostConfig: []kubeoneapi.HostConfig{
				{
					PublicAddress:     "192.168.1.1",
					PrivateAddress:    "192.168.0.1",
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "root",
					Kubelet: kubeoneapi.KubeletConfig{
						MaxPods: new(int32(110)),
					},
				},
			},
			expectedError: false,
		},
		{
			name: "kubelet.maxPods zero (invalid)",
			hostConfig: []kubeoneapi.HostConfig{
				{
					PublicAddress:     "192.168.1.1",
					PrivateAddress:    "192.168.0.1",
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "root",
					Kubelet: kubeoneapi.KubeletConfig{
						MaxPods: new(int32(0)),
					},
				},
			},
			expectedError: true,
		},
		{
			name: "kubelet.maxPods negative (invalid)",
			hostConfig: []kubeoneapi.HostConfig{
				{
					PublicAddress:     "192.168.1.1",
					PrivateAddress:    "192.168.0.1",
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "root",
					Kubelet: kubeoneapi.KubeletConfig{
						MaxPods: new(int32(-10)),
					},
				},
			},
			expectedError: true,
		},
		{
			name: "incorrect label marked to remove",
			hostConfig: []kubeoneapi.HostConfig{
				{
					PublicAddress:     "192.168.1.1",
					PrivateAddress:    "192.168.0.1",
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "root",
					Labels: map[string]string{
						"label-to-remove-": "this values has to be empty",
					},
				},
			},
			expectedError: true,
		},
		{
			name: "correct label marked to remove",
			hostConfig: []kubeoneapi.HostConfig{
				{
					PublicAddress:     "192.168.1.1",
					PrivateAddress:    "192.168.0.1",
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "root",
					Labels: map[string]string{
						"label-to-remove-": "",
					},
				},
			},
			expectedError: false,
		},
		{
			name: "private address outside of pod and service subnets",
			hostConfig: []kubeoneapi.HostConfig{
				{
					PublicAddress:     "192.168.1.1",
					PrivateAddress:    "10.200.0.5",
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "root",
				},
			},
			networkConfig: kubeoneapi.ClusterNetworkConfig{
				PodSubnet:     "10.244.0.0/16",
				ServiceSubnet: "10.96.0.0/12",
			},
			expectedError: false,
		},
		{
			name: "private address overlaps with service subnet",
			hostConfig: []kubeoneapi.HostConfig{
				{
					PublicAddress:     "192.168.1.1",
					PrivateAddress:    "10.100.0.5",
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "root",
				},
			},
			networkConfig: kubeoneapi.ClusterNetworkConfig{
				PodSubnet:     "10.244.0.0/16",
				ServiceSubnet: "10.96.0.0/12",
			},
			expectedError: true,
		},
		{
			name: "private address overlaps with pod subnet",
			hostConfig: []kubeoneapi.HostConfig{
				{
					PublicAddress:     "192.168.1.1",
					PrivateAddress:    "10.244.3.5",
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "root",
				},
			},
			networkConfig: kubeoneapi.ClusterNetworkConfig{
				PodSubnet:     "10.244.0.0/16",
				ServiceSubnet: "10.96.0.0/12",
			},
			expectedError: true,
		},
		{
			name: "IPv6 address overlaps with IPv6 service subnet",
			hostConfig: []kubeoneapi.HostConfig{
				{
					PublicAddress:     "192.168.1.1",
					PrivateAddress:    "192.168.0.1",
					IPv6Addresses:     []string{"fd00::5"},
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "root",
				},
			},
			networkConfig: kubeoneapi.ClusterNetworkConfig{
				IPFamily:          kubeoneapi.IPFamilyIPv4IPv6,
				PodSubnet:         "10.244.0.0/16",
				ServiceSubnet:     "10.96.0.0/12",
				PodSubnetIPv6:     "fd01::/48",
				ServiceSubnetIPv6: "fd00::/108",
			},
			expectedError: true,
		},
		{
			name: "DNS private address is not checked against subnets",
			hostConfig: []kubeoneapi.HostConfig{
				{
					PublicAddress:     "192.168.1.1",
					PrivateAddress:    "cluster-test.private.local",
					SSHPrivateKeyFile: "test",
					SSHAgentSocket:    "test",
					SSHUsername:       "root",
				},
			},
			networkConfig: kubeoneapi.ClusterNetworkConfig{
				PodSubnet:     "10.244.0.0/16",
				ServiceSubnet: "10.96.0.0/12",
			},
			expectedError: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateHostConfig(tc.hostConfig, tc.networkConfig, nil)
			if (len(errs) == 0) == tc.expectedError {
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValidateContainerRuntimeConfig(t *testing.T) {
	tests := []struct {
		name          string
		cr            kubeoneapi.ContainerRuntimeConfig
		expectedError bool
	}{
		{
			name: "valid: wildcard registry",
			cr: kubeoneapi.ContainerRuntimeConfig{
				Containerd: &kubeoneapi.ContainerRuntimeContainerd{
					Registries: map[string]kubeoneapi.ContainerdRegistry{
						"*": {
							Mirrors: []string{"https://mirror.example.com"},
						},
					},
				},
			},
			expectedError: false,
		},
		{
			name: "valid: specific registry",
			cr: kubeoneapi.ContainerRuntimeConfig{
				Containerd: &kubeoneapi.ContainerRuntimeContainerd{
					Registries: map[string]kubeoneapi.ContainerdRegistry{
						"docker.io": {
							Mirrors: []string{"https://mirror.example.com"},
						},
					},
				},
			},
			expectedError: false,
		},
		{
			name: "invalid: _default registry",
			cr: kubeoneapi.ContainerRuntimeConfig{
				Containerd: &kubeoneapi.ContainerRuntimeContainerd{
					Registries: map[string]kubeoneapi.ContainerdRegistry{
						"_default": {
							Mirrors: []string{"https://mirror.example.com"},
						},
					},
				},
			},
			expectedError: true,
		},
		{
			name: "valid: single subpath registry",
			cr: kubeoneapi.ContainerRuntimeConfig{
				Containerd: &kubeoneapi.ContainerRuntimeContainerd{
					Registries: map[string]kubeoneapi.ContainerdRegistry{
						"gitlab.com/org1/repo1": {
							Mirrors: []string{"https://mirror.example.com"},
						},
					},
				},
			},
			expectedError: false,
		},
		{
			name: "invalid: conflicting subpath registries",
			cr: kubeoneapi.ContainerRuntimeConfig{
				Containerd: &kubeoneapi.ContainerRuntimeContainerd{
					Registries: map[string]kubeoneapi.ContainerdRegistry{
						"gitlab.com/org1": {
							Mirrors: []string{"https://mirror1.example.com"},
						},
						"gitlab.com/org2": {
							Mirrors: []string{"https://mirror2.example.com"},
						},
					},
				},
			},
			expectedError: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateContainerRuntimeConfig(tc.cr, kubeoneapi.VersionConfig{}, field.NewPath("containerRuntime"))
			if (len(errs) == 0) == tc.expectedError {
				t.Errorf("test case failed: expected error=%v, but got %v", tc.expectedError, errs)
			}
		})
	}
}

func TestValidateRegistryConfiguration(t *testing.T) {
	tests := []struct {
		name                  string
		registryConfiguration *kubeoneapi.RegistryConfiguration
		expectedError         bool
	}{
		{
			name: "valid registry config (overwrite registry)",
			registryConfiguration: &kubeoneapi.RegistryConfiguration{
				OverwriteRegistry: "127.0.0.1:5000",
			},
			expectedError: false,
		},
		{
			name: "valid registry config (overwrite registry and insecure)",
			registryConfiguration: &kubeoneapi.RegistryConfiguration{
				OverwriteRegistry: "127.0.0.1:5000",
				InsecureRegistry:  true,
			},
			expectedError: false,
		},
		{
			name:                  "valid registry config (empty)",
			registryConfiguration: &kubeoneapi.RegistryConfiguration{},
			expectedError:         false,
		},
		{
			name:                  "valid registry config (nil)",
			registryConfiguration: nil,
			expectedError:         false,
		},
		{
			name: "invalid registry config (insecure registry without overwrite registry)",
			registryConfiguration: &kubeoneapi.RegistryConfiguration{
				InsecureRegistry: true,
			},
			expectedError: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateRegistryConfiguration(tc.registryConfiguration, nil)
			if (len(errs) == 0) == tc.expectedError {
				t.Log(errs[0])
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValidateJournaldConfig(t *testing.T) {
	tests := []struct {
		name          string
		journald      kubeoneapi.JournaldConfig
		expectedError bool
	}{
		{
			name:          "valid journald config (empty)",
			journald:      kubeoneapi.JournaldConfig{},
			expectedError: false,
		},
		{
			name:          "valid journald systemMaxUse with suffix",
			journald:      kubeoneapi.JournaldConfig{SystemMaxUse: "500M"},
			expectedError: false,
		},
		{
			name:          "valid journald systemMaxUse without suffix",
			journald:      kubeoneapi.JournaldConfig{SystemMaxUse: "1073741824"},
			expectedError: false,
		},
		{
			name:          "invalid journald systemMaxUse (unsupported suffix)",
			journald:      kubeoneapi.JournaldConfig{SystemMaxUse: "5GB"},
			expectedError: true,
		},
		{
			name:          "invalid journald systemMaxUse (lowercase suffix)",
			journald:      kubeoneapi.JournaldConfig{SystemMaxUse: "5g"},
			expectedError: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateJournaldConfig(tc.journald, field.NewPath("journald"))
			if (len(errs) == 0) == tc.expectedError {
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValidateAssetConfiguration(t *testing.T) {
	tests := []struct {
		name               string
		assetConfiguration *kubeoneapi.AssetConfiguration
		expectedError      bool
	}{
		{
			name:               "empty asset configuration",
			assetConfiguration: &kubeoneapi.AssetConfiguration{},
			expectedError:      false,
		},
		{
			name: "kubernetes image configured",
			assetConfiguration: &kubeoneapi.AssetConfiguration{
				Kubernetes: kubeoneapi.ImageAsset{
					ImageRepository: "127.0.0.1:5000",
				},
			},
			expectedError: false,
		},
		{
			name: "kubernetes image and tag configured",
			assetConfiguration: &kubeoneapi.AssetConfiguration{
				Kubernetes: kubeoneapi.ImageAsset{
					ImageRepository: "127.0.0.1:5000",
					ImageTag:        "test",
				},
			},
			expectedError: true,
		},
		{
			name: "kubernetes tag configured",
			assetConfiguration: &kubeoneapi.AssetConfiguration{
				Kubernetes: kubeoneapi.ImageAsset{
					ImageTag: "test",
				},
			},
			expectedError: true,
		},
		{
			name: "pause image configured",
			assetConfiguration: &kubeoneapi.AssetConfiguration{
				Pause: kubeoneapi.ImageAsset{
					ImageRepository: "127.0.0.1:5000",
					ImageTag:        "3.2",
				},
			},
			expectedError: false,
		},
		{
			name: "pause image configured (repository missing)",
			assetConfiguration: &kubeoneapi.AssetConfiguration{
				Pause: kubeoneapi.ImageAsset{
					ImageTag: "3.2",
				},
			},
			expectedError: true,
		},
		{
			name: "pause image configured (tag missing)",
			assetConfiguration: &kubeoneapi.AssetConfiguration{
				Pause: kubeoneapi.ImageAsset{
					ImageRepository: "127.0.0.1:5000",
				},
			},
			expectedError: true,
		},
		{
			name: "coredns image and tag configured",
			assetConfiguration: &kubeoneapi.AssetConfiguration{
				CoreDNS: kubeoneapi.ImageAsset{
					ImageRepository: "127.0.0.1:5000",
					ImageTag:        "test",
				},
			},
			expectedError: false,
		},
		{
			name: "coredns image configured",
			assetConfiguration: &kubeoneapi.AssetConfiguration{
				CoreDNS: kubeoneapi.ImageAsset{
					ImageRepository: "127.0.0.1:5000",
				},
			},
			expectedError: false,
		},
		{
			name: "coredns tag configured",
			assetConfiguration: &kubeoneapi.AssetConfiguration{
				CoreDNS: kubeoneapi.ImageAsset{
					ImageTag: "test",
				},
			},
			expectedError: false,
		},
		{
			name: "etcd image and tag configured",
			assetConfiguration: &kubeoneapi.AssetConfiguration{
				Etcd: kubeoneapi.ImageAsset{
					ImageRepository: "127.0.0.1:5000",
					ImageTag:        "test",
				},
			},
			expectedError: false,
		},
		{
			name: "etcd image configured",
			assetConfiguration: &kubeoneapi.AssetConfiguration{
				Etcd: kubeoneapi.ImageAsset{
					ImageRepository: "127.0.0.1:5000",
				},
			},
			expectedError: false,
		},
		{
			name: "etcd tag configured",
			assetConfiguration: &kubeoneapi.AssetConfiguration{
				Etcd: kubeoneapi.ImageAsset{
					ImageTag: "test",
				},
			},
			expectedError: false,
		},
		{
			name: "metrics-server image and tag configured",
			assetConfiguration: &kubeoneapi.AssetConfiguration{
				MetricsServer: kubeoneapi.ImageAsset{
					ImageRepository: "127.0.0.1:5000",
					ImageTag:        "test",
				},
			},
			expectedError: false,
		},
		{
			name: "metrics-server image configured",
			assetConfiguration: &kubeoneapi.AssetConfiguration{
				MetricsServer: kubeoneapi.ImageAsset{
					ImageRepository: "127.0.0.1:5000",
				},
			},
			expectedError: false,
		},
		{
			name: "metrics-server tag configured",
			assetConfiguration: &kubeoneapi.AssetConfiguration{
				MetricsServer: kubeoneapi.ImageAsset{
					ImageTag: "test",
				},
			},
			expectedError: false,
		},
		{
			name: "cni, node binaries, and kubectl configured",
			assetConfiguration: &kubeoneapi.AssetConfiguration{
				CNI: kubeoneapi.BinaryAsset{
					URL: "https://127.0.0.1/cni",
				},
				NodeBinaries: kubeoneapi.BinaryAsset{
					URL: "https://127.0.0.1/kubernetes-node-linux-amd64.tar.gz",
				},
				Kubectl: kubeoneapi.BinaryAsset{
					URL: "https://127.0.0.1/kubectl",
				},
			},
			expectedError: false,
		},
		{
			name: "binary assets configured (node binaries missing)",
			assetConfiguration: &kubeoneapi.AssetConfiguration{
				CNI: kubeoneapi.BinaryAsset{
					URL: "https://127.0.0.1/cni",
				},
				Kubectl: kubeoneapi.BinaryAsset{
					URL: "https://127.0.0.1/kubectl",
				},
			},
			expectedError: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateAssetConfiguration(tc.assetConfiguration, nil)
			if (len(errs) == 0) == tc.expectedError {
				t.Log(errs[0])
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, (len(errs) != 0))
			}
		})
	}
}

func TestValidateCilium(t *testing.T) {
	cilFld := field.NewPath("clusterNetwork", "cni", "cilium")

	tests := []struct {
		name    string
		cilFld  *field.Path
		cluster kubeoneapi.KubeOneCluster
		want    error
	}{
		{
			name:    "valid minimal config",
			cilFld:  cilFld,
			cluster: getCluster(withCiliumSpec(&kubeoneapi.CiliumSpec{})),
			want:    field.ErrorList{}.ToAggregate(),
		},
		{
			name:   "require kube-proxy replacement",
			cilFld: cilFld,
			cluster: getCluster(
				withCiliumSpec(
					&kubeoneapi.CiliumSpec{
						KubeProxyReplacement: true,
					},
				),
			),
			want: field.ErrorList{
				field.Invalid(
					cilFld.Child("kubeProxyReplacement"),
					true,
					".cilium.kubeProxyReplacement cannot be set with kube-proxy enabled",
				),
			}.ToAggregate(),
		},
		{
			name:   "require kube-proxy replacement for gatewayAPI",
			cilFld: cilFld,
			cluster: getCluster(
				withCiliumSpec(
					&kubeoneapi.CiliumSpec{
						EnableGatewayAPI: true,
					},
				),
			),
			want: field.ErrorList{
				field.Invalid(
					cilFld.Child("enableGatewayAPI"),
					true,
					"enableGatewayAPI requires kubeProxyReplacement to be enabled",
				),
			}.ToAggregate(),
		},
		{
			name:   "require EnableLocalRedirectPolicy to disable nodelocaldns and enable KubeProxyReplacement",
			cilFld: cilFld,
			cluster: getCluster(
				withCiliumSpec(
					&kubeoneapi.CiliumSpec{
						EnableLocalRedirectPolicy: true,
					},
				),
			),
			want: field.ErrorList{
				field.Invalid(
					cilFld.Child("enableLocalRedirectPolicy"),
					true,
					"cannot be used together with features.nodeLocalDNS.deploy; disable nodeLocalDNS when using Cilium Local Redirect Policy",
				),
				field.Invalid(
					cilFld.Child("enableLocalRedirectPolicy"),
					true,
					"enableLocalRedirectPolicy requires kubeProxyReplacement to be enabled",
				),
			}.ToAggregate(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ValidateCilium(tt.cluster.ClusterNetwork.CNI.Cilium, tt.cilFld, tt.cluster).ToAggregate()

			if !cmp.Equal(got, tt.want) {
				t.Errorf("ValidateCilium() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestValidateClusterDNS(t *testing.T) {
	fldPath := field.NewPath("clusterNetwork", "clusterDNS")

	tests := []struct {
		name    string
		cluster kubeoneapi.KubeOneCluster
		want    error
	}{
		{
			name:    "not set",
			cluster: getCluster(),
			want:    field.ErrorList{}.ToAggregate(),
		},
		{
			name:    "valid IPv4 and IPv6 addresses",
			cluster: getCluster(withoutNodeLocalDNS, withClusterDNS("169.254.20.10", "10.96.0.10", "fd02::a")),
			want:    field.ErrorList{}.ToAggregate(),
		},
		{
			name:    "invalid IP address",
			cluster: getCluster(withoutNodeLocalDNS, withClusterDNS("10.96.0.10", "10.96.0.0/12")),
			want: field.ErrorList{
				field.Invalid(fldPath.Index(1), "10.96.0.0/12", "must be a valid IP address"),
			}.ToAggregate(),
		},
		{
			name:    "too many addresses",
			cluster: getCluster(withoutNodeLocalDNS, withClusterDNS("10.0.0.1", "10.0.0.2", "10.0.0.3", "10.0.0.4")),
			want: field.ErrorList{
				field.TooMany(fldPath, 4, 3),
			}.ToAggregate(),
		},
		{
			name:    "conflicts with nodeLocalDNS",
			cluster: getCluster(withClusterDNS("10.96.0.10")),
			want: field.ErrorList{
				field.Invalid(fldPath, []string{"10.96.0.10"}, "cannot be used together with features.nodeLocalDNS.deploy; disable nodeLocalDNS when overriding clusterDNS"),
			}.ToAggregate(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ValidateClusterDNS(tt.cluster, fldPath).ToAggregate()

			if !cmp.Equal(got, tt.want) {
				t.Errorf("ValidateClusterDNS() = %v, want %v", got, tt.want)
			}
		})
	}
}

func withoutNodeLocalDNS(cls *kubeoneapi.KubeOneCluster) {
	cls.Features.NodeLocalDNS.Deploy = false
}

func withClusterDNS(ips ...string) func(*kubeoneapi.KubeOneCluster) {
	return func(cls *kubeoneapi.KubeOneCluster) {
		cls.ClusterNetwork.ClusterDNS = ips
	}
}

func getCluster(opts ...func(*kubeoneapi.KubeOneCluster)) kubeoneapi.KubeOneCluster {
	cls := kubeoneapi.KubeOneCluster{
		ClusterNetwork: kubeoneapi.ClusterNetworkConfig{
			CNI: &kubeoneapi.CNI{},
		},
		Features: kubeoneapi.Features{
			NodeLocalDNS: &kubeoneapi.NodeLocalDNS{
				Deploy: true, // default value
			},
		},
	}

	for _, opt := range opts {
		opt(&cls)
	}

	return cls
}

func withCiliumSpec(ciliumSpec *kubeoneapi.CiliumSpec) func(*kubeoneapi.KubeOneCluster) {
	return func(cls *kubeoneapi.KubeOneCluster) {
		if cls.ClusterNetwork.CNI == nil {
			cls.ClusterNetwork.CNI = &kubeoneapi.CNI{}
		}
		cls.ClusterNetwork.CNI.Cilium = ciliumSpec
	}
}

func TestValidateDigitalOceanSpec(t *testing.T) {
	const validSpec = `{"region":"fra1","size":"s-2vcpu-4gb"}`

	nodeSet := func(os kubeoneapi.OperatingSystemName, spec string) kubeoneapi.NodeSet {
		return kubeoneapi.NodeSet{Name: "cp", Replicas: 3, OperatingSystem: os, CloudProviderSpec: []byte(spec)}
	}

	tests := []struct {
		name          string
		clusterName   string
		lb            *kubeoneapi.DigitalOceanLoadBalancer
		nodeSets      []kubeoneapi.NodeSet
		expectedError bool
	}{
		{
			name: "no nodeSets",
			lb:   &kubeoneapi.DigitalOceanLoadBalancer{SizeUnit: 500},
		},
		{
			// "<50>-cp-2" = 55
			name:        "droplet name within the hostname limit",
			clusterName: strings.Repeat("a", 50),
			nodeSets:    []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameUbuntu, validSpec)},
		},
		{
			// "<58>-cp-2" = 63
			name:        "droplet name at the hostname limit",
			clusterName: strings.Repeat("a", 58),
			nodeSets:    []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameUbuntu, validSpec)},
		},
		{
			// "<59>-cp-2" = 64
			name:          "droplet name over the hostname limit",
			clusterName:   strings.Repeat("a", 59),
			nodeSets:      []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameUbuntu, validSpec)},
			expectedError: true,
		},
		{
			// The highest index of 11 replicas has two digits: "<58>-cp-10" = 64
			name:          "droplet name over the hostname limit with a two digit index",
			clusterName:   strings.Repeat("a", 58),
			nodeSets:      []kubeoneapi.NodeSet{{Name: "cp", Replicas: 11, OperatingSystem: kubeoneapi.OperatingSystemNameUbuntu, CloudProviderSpec: []byte(validSpec)}},
			expectedError: true,
		},
		{
			name:     "valid create mode",
			lb:       &kubeoneapi.DigitalOceanLoadBalancer{Name: "demo-kubeapi", Region: "fra1", SizeUnit: 1},
			nodeSets: []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameUbuntu, validSpec)},
		},
		{
			name:     "valid without controlPlane",
			nodeSets: []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameRockyLinux, validSpec)},
		},
		{
			name:     "valid existing mode",
			lb:       &kubeoneapi.DigitalOceanLoadBalancer{ID: "lb-x"},
			nodeSets: []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameUbuntu, validSpec)},
		},
		{
			name:          "sizeUnit too big",
			lb:            &kubeoneapi.DigitalOceanLoadBalancer{SizeUnit: 101},
			nodeSets:      []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameUbuntu, validSpec)},
			expectedError: true,
		},
		{
			name:          "lb region mismatch",
			lb:            &kubeoneapi.DigitalOceanLoadBalancer{Region: "ams3"},
			nodeSets:      []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameUbuntu, validSpec)},
			expectedError: true,
		},
		{
			name:          "existing mode lb region mismatch",
			lb:            &kubeoneapi.DigitalOceanLoadBalancer{ID: "lb-x", Region: "ams3"},
			nodeSets:      []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameUbuntu, validSpec)},
			expectedError: true,
		},
		{
			name:          "unsupported operating system",
			nodeSets:      []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameFlatcar, validSpec)},
			expectedError: true,
		},
		{
			name:          "missing region",
			nodeSets:      []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameUbuntu, `{"size":"s-2vcpu-4gb"}`)},
			expectedError: true,
		},
		{
			name:          "missing size",
			nodeSets:      []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameUbuntu, `{"region":"fra1"}`)},
			expectedError: true,
		},
		{
			name:          "token in spec",
			nodeSets:      []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameUbuntu, `{"region":"fra1","size":"s-2vcpu-4gb","token":"secret"}`)},
			expectedError: true,
		},
		{
			name:          "private networking disabled",
			nodeSets:      []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameUbuntu, `{"region":"fra1","size":"s-2vcpu-4gb","private_networking":false}`)},
			expectedError: true,
		},
		{
			name:          "unknown field",
			nodeSets:      []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameUbuntu, `{"region":"fra1","size":"s-2vcpu-4gb","image":"x"}`)},
			expectedError: true,
		},
		{
			name: "nodeSets in different regions",
			nodeSets: []kubeoneapi.NodeSet{
				nodeSet(kubeoneapi.OperatingSystemNameUbuntu, validSpec),
				nodeSet(kubeoneapi.OperatingSystemNameUbuntu, `{"region":"ams3","size":"s-2vcpu-4gb"}`),
			},
			expectedError: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			spec := &kubeoneapi.DigitalOceanSpec{}
			if tc.lb != nil {
				spec.ControlPlane = &kubeoneapi.DigitalOceanControlPlane{LoadBalancer: *tc.lb}
			}

			cluster := kubeoneapi.KubeOneCluster{
				Name:          tc.clusterName,
				CloudProvider: kubeoneapi.CloudProviderSpec{DigitalOcean: spec},
				ControlPlane:  kubeoneapi.ControlPlaneConfig{NodeSets: tc.nodeSets},
			}

			errs := ValidateCloudProviderSpec(cluster, field.NewPath("cloudProvider"))
			if (len(errs) != 0) != tc.expectedError {
				t.Errorf("expected error %v, got %v", tc.expectedError, errs)
			}
		})
	}
}

func TestValidateVsphereControlPlane(t *testing.T) {
	const validSpec = `{"templateVMName":"ubuntu-template","datacenter":"dc1","datastore":"ds1","cpus":2,"memoryMB":4096}`

	nodeSet := func(osName kubeoneapi.OperatingSystemName, spec string) kubeoneapi.NodeSet {
		return kubeoneapi.NodeSet{
			Name:              "cp",
			Replicas:          3,
			OperatingSystem:   osName,
			CloudProviderSpec: []byte(spec),
		}
	}

	tests := []struct {
		name          string
		apiHost       string
		nodeSets      []kubeoneapi.NodeSet
		expectedError bool
	}{
		{
			name:     "valid",
			apiHost:  "api.example.com",
			nodeSets: []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameUbuntu, validSpec)},
		},
		{
			name:     "valid with datastoreCluster",
			apiHost:  "api.example.com",
			nodeSets: []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameRockyLinux, `{"templateVMName":"t","datacenter":"dc1","datastoreCluster":"dsc1"}`)},
		},
		{
			name: "no nodeSets and no apiEndpoint",
		},
		{
			name:          "missing apiEndpoint",
			nodeSets:      []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameUbuntu, validSpec)},
			expectedError: true,
		},
		{
			name:          "flatcar",
			apiHost:       "api.example.com",
			nodeSets:      []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameFlatcar, validSpec)},
			expectedError: true,
		},
		{
			name:          "unknown field",
			apiHost:       "api.example.com",
			nodeSets:      []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameUbuntu, `{"templateVMName":"t","datacenter":"dc1","datastore":"ds1","image":"x"}`)},
			expectedError: true,
		},
		{
			name:          "password in spec",
			apiHost:       "api.example.com",
			nodeSets:      []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameUbuntu, `{"templateVMName":"t","datacenter":"dc1","datastore":"ds1","password":"secret"}`)},
			expectedError: true,
		},
		{
			name:          "missing templateVMName",
			apiHost:       "api.example.com",
			nodeSets:      []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameUbuntu, `{"datacenter":"dc1","datastore":"ds1"}`)},
			expectedError: true,
		},
		{
			name:          "missing datacenter",
			apiHost:       "api.example.com",
			nodeSets:      []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameUbuntu, `{"templateVMName":"t","datastore":"ds1"}`)},
			expectedError: true,
		},
		{
			name:          "missing datastore",
			apiHost:       "api.example.com",
			nodeSets:      []kubeoneapi.NodeSet{nodeSet(kubeoneapi.OperatingSystemNameUbuntu, `{"templateVMName":"t","datacenter":"dc1"}`)},
			expectedError: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cluster := kubeoneapi.KubeOneCluster{
				Name: "demo",
				CloudProvider: kubeoneapi.CloudProviderSpec{
					Vsphere:     &kubeoneapi.VsphereSpec{},
					CloudConfig: "cloud-config",
				},
				APIEndpoint:  kubeoneapi.APIEndpoint{Host: tc.apiHost},
				ControlPlane: kubeoneapi.ControlPlaneConfig{NodeSets: tc.nodeSets},
			}

			errs := ValidateCloudProviderSpec(cluster, field.NewPath("cloudProvider"))
			if (len(errs) != 0) != tc.expectedError {
				t.Errorf("expected error %v, got %v", tc.expectedError, errs)
			}
		})
	}
}

func TestValidateAuthenticationConfigurationFlags(t *testing.T) {
	enabled := kubeoneapi.Features{
		AuthenticationConfiguration: &kubeoneapi.AuthenticationConfiguration{Enable: true, ConfigFilePath: "auth.yaml"},
	}
	apiServerFlags := func(flags map[string]string) *kubeoneapi.ControlPlaneComponents {
		return &kubeoneapi.ControlPlaneComponents{APIServer: &kubeoneapi.ControlPlaneComponentConfig{Flags: flags}}
	}

	tests := []struct {
		name          string
		features      kubeoneapi.Features
		components    *kubeoneapi.ControlPlaneComponents
		expectedError bool
	}{
		{
			name:     "no control plane components",
			features: enabled,
		},
		{
			name:       "unrelated flags",
			features:   enabled,
			components: apiServerFlags(map[string]string{"anonymous-auth": "false", "v": "4"}),
		},
		{
			name:          "authentication-config flag",
			features:      enabled,
			components:    apiServerFlags(map[string]string{"authentication-config": "/etc/auth.yaml"}),
			expectedError: true,
		},
		{
			name:          "oidc flag",
			features:      enabled,
			components:    apiServerFlags(map[string]string{"oidc-issuer-url": "https://issuer.example.com"}),
			expectedError: true,
		},
		{
			name:       "feature disabled",
			features:   kubeoneapi.Features{},
			components: apiServerFlags(map[string]string{"authentication-config": "/etc/auth.yaml"}),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateAuthenticationConfigurationFlags(tc.features, tc.components, field.NewPath("controlPlaneComponents", "apiServer", "flags"))
			if (len(errs) != 0) != tc.expectedError {
				t.Errorf("test case failed: expected %v, but got %v", tc.expectedError, errs)
			}
		})
	}
}

func TestValidateGCESpec(t *testing.T) {
	const validSpec = `{"zone":"europe-west3-a","machineType":"e2-standard-2"}`

	nodeSet := func(name, spec string) kubeoneapi.NodeSet {
		return kubeoneapi.NodeSet{Name: name, Replicas: 3, CloudProviderSpec: []byte(spec)}
	}
	defaultLB := kubeoneapi.GCELoadBalancer{Name: "demo-kubeapi", Region: "europe-west3", AllowedSourceRanges: []string{"0.0.0.0/0"}}
	withLB := func(modify func(*kubeoneapi.GCELoadBalancer)) *kubeoneapi.GCELoadBalancer {
		lb := defaultLB
		modify(&lb)

		return &lb
	}

	tests := []struct {
		name          string
		clusterName   string
		lb            *kubeoneapi.GCELoadBalancer
		nodeSets      []kubeoneapi.NodeSet
		expectedError bool
	}{
		{
			name:        "no nodeSets",
			clusterName: "Not_Valid",
		},
		{
			name:        "valid",
			clusterName: "demo",
			lb:          &defaultLB,
			nodeSets:    []kubeoneapi.NodeSet{nodeSet("cp", validSpec)},
		},
		{
			name:        "projectID and region are optional",
			clusterName: "demo",
			lb:          withLB(func(lb *kubeoneapi.GCELoadBalancer) { lb.Region = "" }),
			nodeSets:    []kubeoneapi.NodeSet{nodeSet("cp", validSpec)},
		},
		{
			name:          "uppercase cluster name",
			clusterName:   "Demo",
			lb:            &defaultLB,
			nodeSets:      []kubeoneapi.NodeSet{nodeSet("cp", validSpec)},
			expectedError: true,
		},
		{
			// "<57>-cp-2" = 62, "<57>-control-plane" = 71
			name:          "control plane network tag over the limit",
			clusterName:   strings.Repeat("a", 57),
			lb:            &defaultLB,
			nodeSets:      []kubeoneapi.NodeSet{nodeSet("cp", validSpec)},
			expectedError: true,
		},
		{
			name:          "instance name with invalid characters",
			clusterName:   "demo",
			lb:            &defaultLB,
			nodeSets:      []kubeoneapi.NodeSet{nodeSet("CP_1", validSpec)},
			expectedError: true,
		},
		{
			name:          "invalid load balancer name",
			clusterName:   "demo",
			lb:            withLB(func(lb *kubeoneapi.GCELoadBalancer) { lb.Name = "1-kubeapi" }),
			nodeSets:      []kubeoneapi.NodeSet{nodeSet("cp", validSpec)},
			expectedError: true,
		},
		{
			// "<48>-europe-west3-a" = 63
			name:        "network endpoint group name at the limit",
			clusterName: "demo",
			lb:          withLB(func(lb *kubeoneapi.GCELoadBalancer) { lb.Name = strings.Repeat("a", 48) }),
			nodeSets:    []kubeoneapi.NodeSet{nodeSet("cp", validSpec)},
		},
		{
			name:          "network endpoint group name over the limit",
			clusterName:   "demo",
			lb:            withLB(func(lb *kubeoneapi.GCELoadBalancer) { lb.Name = strings.Repeat("a", 49) }),
			nodeSets:      []kubeoneapi.NodeSet{nodeSet("cp", validSpec)},
			expectedError: true,
		},
		{
			name:          "invalid allowed source range",
			clusterName:   "demo",
			lb:            withLB(func(lb *kubeoneapi.GCELoadBalancer) { lb.AllowedSourceRanges = []string{"10.0.0.0"} }),
			nodeSets:      []kubeoneapi.NodeSet{nodeSet("cp", validSpec)},
			expectedError: true,
		},
		{
			name:          "zone missing",
			clusterName:   "demo",
			lb:            &defaultLB,
			nodeSets:      []kubeoneapi.NodeSet{nodeSet("cp", `{"machineType":"e2-standard-2"}`)},
			expectedError: true,
		},
		{
			name:          "zone outside the load balancer region",
			clusterName:   "demo",
			lb:            &defaultLB,
			nodeSets:      []kubeoneapi.NodeSet{nodeSet("cp-a", validSpec), nodeSet("cp-b", `{"zone":"us-central1-a"}`)},
			expectedError: true,
		},
		{
			name:        "zones in the load balancer region",
			clusterName: "demo",
			lb:          &defaultLB,
			nodeSets:    []kubeoneapi.NodeSet{nodeSet("cp-a", validSpec), nodeSet("cp-b", `{"zone":"europe-west3-b"}`)},
		},
		{
			name:          "nodeSet in another project than the load balancer",
			clusterName:   "demo",
			lb:            withLB(func(lb *kubeoneapi.GCELoadBalancer) { lb.ProjectID = "proj" }),
			nodeSets:      []kubeoneapi.NodeSet{nodeSet("cp", `{"zone":"europe-west3-a","projectID":"other"}`)},
			expectedError: true,
		},
		{
			name:          "IPv6 allowed source range",
			clusterName:   "demo",
			lb:            withLB(func(lb *kubeoneapi.GCELoadBalancer) { lb.AllowedSourceRanges = []string{"0.0.0.0/0", "::/0"} }),
			nodeSets:      []kubeoneapi.NodeSet{nodeSet("cp", validSpec)},
			expectedError: true,
		},
		{
			name:          "inline service account",
			clusterName:   "demo",
			lb:            &defaultLB,
			nodeSets:      []kubeoneapi.NodeSet{nodeSet("cp", `{"zone":"europe-west3-a","serviceAccount":"e30="}`)},
			expectedError: true,
		},
		{
			name:          "service account from a secret",
			clusterName:   "demo",
			lb:            &defaultLB,
			nodeSets:      []kubeoneapi.NodeSet{nodeSet("cp", `{"zone":"europe-west3-a","serviceAccount":{"secretKeyRef":{"name":"sa","namespace":"kube-system","key":"sa"}}}`)},
			expectedError: true,
		},
		{
			name:          "unknown cloudProviderSpec field",
			clusterName:   "demo",
			lb:            &defaultLB,
			nodeSets:      []kubeoneapi.NodeSet{nodeSet("cp", `{"zone":"europe-west3-a","foo":"bar"}`)},
			expectedError: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			spec := &kubeoneapi.GCESpec{}
			if tc.lb != nil {
				spec.ControlPlane = &kubeoneapi.GCEControlPlane{LoadBalancer: *tc.lb}
			}

			cluster := kubeoneapi.KubeOneCluster{
				Name:          tc.clusterName,
				CloudProvider: kubeoneapi.CloudProviderSpec{GCE: spec},
				ControlPlane:  kubeoneapi.ControlPlaneConfig{NodeSets: tc.nodeSets},
			}

			errs := ValidateCloudProviderSpec(cluster, field.NewPath("cloudProvider"))
			if (len(errs) != 0) != tc.expectedError {
				t.Errorf("expected error %v, got %v", tc.expectedError, errs)
			}
		})
	}
}

func TestValidateKubevirtSpec(t *testing.T) {
	tests := []struct {
		name          string
		spec          kubeoneapi.KubevirtSpec
		expectedError bool
	}{
		{
			name: "no classes",
			spec: kubeoneapi.KubevirtSpec{InfraNamespace: "tenant"},
		},
		{
			name: "valid classes",
			spec: kubeoneapi.KubevirtSpec{
				InfraNamespace: "tenant",
				StorageClasses: []kubeoneapi.KubevirtStorageClass{
					{
						InfraStorageClassName: "standard",
						IsDefaultClass:        true,
						VolumeBindingMode:     "WaitForFirstConsumer",
						AllowVolumeExpansion:  true,
						ReclaimPolicy:         "Retain",
						Bus:                   "scsi",
						Zones:                 []string{"a"},
						Regions:               []string{"r"},
						Labels:                map[string]string{"k": "v"},
					},
					{InfraStorageClassName: "fast", Bus: "virtio", VolumeBindingMode: "Immediate", ReclaimPolicy: "Delete"},
					{InfraStorageClassName: "slow", Bus: "sata"},
				},
				VolumeSnapshotClasses: []kubeoneapi.KubevirtVolumeSnapshotClass{
					{InfraVolumeSnapshotClass: "snap", IsDefaultClass: true, DeletionPolicy: "Retain"},
					{InfraVolumeSnapshotClass: "snap2", DeletionPolicy: "Delete"},
				},
			},
		},
		{
			name: "storageClass without infraStorageClassName",
			spec: kubeoneapi.KubevirtSpec{
				InfraNamespace: "tenant",
				StorageClasses: []kubeoneapi.KubevirtStorageClass{{}},
			},
			expectedError: true,
		},
		{
			name: "storageClass with invalid name",
			spec: kubeoneapi.KubevirtSpec{
				InfraNamespace: "tenant",
				StorageClasses: []kubeoneapi.KubevirtStorageClass{{InfraStorageClassName: "Not_Valid"}},
			},
			expectedError: true,
		},
		{
			name: "storageClass name too long with prefix",
			spec: kubeoneapi.KubevirtSpec{
				InfraNamespace: "tenant",
				StorageClasses: []kubeoneapi.KubevirtStorageClass{{InfraStorageClassName: strings.Repeat("a", 245)}},
			},
			expectedError: true,
		},
		{
			name: "duplicate storageClasses",
			spec: kubeoneapi.KubevirtSpec{
				InfraNamespace: "tenant",
				StorageClasses: []kubeoneapi.KubevirtStorageClass{
					{InfraStorageClassName: "standard"},
					{InfraStorageClassName: "standard", Bus: "scsi"},
				},
			},
			expectedError: true,
		},
		{
			name: "two default storageClasses",
			spec: kubeoneapi.KubevirtSpec{
				InfraNamespace: "tenant",
				StorageClasses: []kubeoneapi.KubevirtStorageClass{
					{InfraStorageClassName: "a", IsDefaultClass: true},
					{InfraStorageClassName: "b", IsDefaultClass: true},
				},
			},
			expectedError: true,
		},
		{
			name: "invalid bus",
			spec: kubeoneapi.KubevirtSpec{
				InfraNamespace: "tenant",
				StorageClasses: []kubeoneapi.KubevirtStorageClass{{InfraStorageClassName: "a", Bus: "ide"}},
			},
			expectedError: true,
		},
		{
			name: "invalid volumeBindingMode",
			spec: kubeoneapi.KubevirtSpec{
				InfraNamespace: "tenant",
				StorageClasses: []kubeoneapi.KubevirtStorageClass{{InfraStorageClassName: "a", VolumeBindingMode: "Lazy"}},
			},
			expectedError: true,
		},
		{
			name: "invalid reclaimPolicy",
			spec: kubeoneapi.KubevirtSpec{
				InfraNamespace: "tenant",
				StorageClasses: []kubeoneapi.KubevirtStorageClass{{InfraStorageClassName: "a", ReclaimPolicy: "Recycle"}},
			},
			expectedError: true,
		},
		{
			name: "volumeSnapshotClass without infraVolumeSnapshotClass",
			spec: kubeoneapi.KubevirtSpec{
				InfraNamespace:        "tenant",
				VolumeSnapshotClasses: []kubeoneapi.KubevirtVolumeSnapshotClass{{}},
			},
			expectedError: true,
		},
		{
			name: "duplicate volumeSnapshotClasses",
			spec: kubeoneapi.KubevirtSpec{
				InfraNamespace: "tenant",
				VolumeSnapshotClasses: []kubeoneapi.KubevirtVolumeSnapshotClass{
					{InfraVolumeSnapshotClass: "snap"},
					{InfraVolumeSnapshotClass: "snap"},
				},
			},
			expectedError: true,
		},
		{
			name: "two default volumeSnapshotClasses",
			spec: kubeoneapi.KubevirtSpec{
				InfraNamespace: "tenant",
				VolumeSnapshotClasses: []kubeoneapi.KubevirtVolumeSnapshotClass{
					{InfraVolumeSnapshotClass: "a", IsDefaultClass: true},
					{InfraVolumeSnapshotClass: "b", IsDefaultClass: true},
				},
			},
			expectedError: true,
		},
		{
			name: "invalid deletionPolicy",
			spec: kubeoneapi.KubevirtSpec{
				InfraNamespace:        "tenant",
				VolumeSnapshotClasses: []kubeoneapi.KubevirtVolumeSnapshotClass{{InfraVolumeSnapshotClass: "a", DeletionPolicy: "Keep"}},
			},
			expectedError: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := validateKubevirtSpec(&tc.spec, field.NewPath("kubevirt"))
			if (len(errs) != 0) != tc.expectedError {
				t.Errorf("expected error %v, got %v", tc.expectedError, errs)
			}
		})
	}
}
