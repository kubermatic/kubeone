/*
Copyright 2021 The KubeOne Authors.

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

package kubeone

import (
	"reflect"
	"testing"
)

func TestNodeSet_MachineName(t *testing.T) {
	tests := []struct {
		name        string
		clusterName string
		nodeSetName string
		idx         int
		want        string
	}{
		{
			name:        "first replica",
			clusterName: "cluster",
			nodeSetName: "cp",
			idx:         0,
			want:        "cluster-cp-0",
		},
		{
			name:        "two digit index",
			clusterName: "cluster",
			nodeSetName: "cp",
			idx:         12,
			want:        "cluster-cp-12",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ns := NodeSet{Name: tt.nodeSetName}
			if got := ns.MachineName(tt.clusterName, tt.idx); got != tt.want {
				t.Errorf("NodeSet.MachineName() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestContainerRuntimeConfig_MachineControllerFlags(t *testing.T) {
	type fields struct {
		Containerd *ContainerRuntimeContainerd
	}
	tests := []struct {
		name   string
		fields fields
		want   []string
	}{
		{
			name: "containerd empty",
			fields: fields{
				Containerd: &ContainerRuntimeContainerd{},
			},
		},
		{
			name: "containerd with mirrors",
			fields: fields{
				Containerd: &ContainerRuntimeContainerd{
					Registries: map[string]ContainerdRegistry{
						"docker.io": {
							Mirrors: []string{
								"http://registry1",
								"https://registry2",
								"registry3",
							},
						},
						"registry.k8s.io": {
							Mirrors: []string{
								"https://insecure.registry",
							},
							TLSConfig: &ContainerdTLSConfig{
								InsecureSkipVerify: true,
							},
						},
					},
				},
			},
			want: []string{
				"-node-containerd-registry-mirrors=docker.io=http://registry1",
				"-node-containerd-registry-mirrors=docker.io=https://registry2",
				"-node-containerd-registry-mirrors=docker.io=registry3",
				"-node-containerd-registry-mirrors=registry.k8s.io=https://insecure.registry",
				"-node-insecure-registries=registry.k8s.io",
			},
		},
		{
			name: "overridePath",
			fields: fields{
				Containerd: &ContainerRuntimeContainerd{
					Registries: map[string]ContainerdRegistry{
						"docker.io": {
							Mirrors:      []string{"https://internal/v2/repo"},
							OverridePath: true,
						},
					},
				},
			},
			want: []string{
				"-node-containerd-registry-mirrors=docker.io=https://internal/v2/repo?kubermatic=override_path%3Dtrue",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			crc := ContainerRuntimeConfig{Containerd: tt.fields.Containerd}

			if got := crc.MachineControllerFlags(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ContainerRuntimeConfig.MachineControllerFlags() = \n%v, \nwant\n%v", got, tt.want)
			}
		})
	}
}

func TestMapStringStringToString(t *testing.T) {
	tests := []struct {
		name string
		m1   map[string]string
		want string
	}{
		{
			m1: map[string]string{
				"k2": "v2",
				"k3": "v3",
				"k1": "v1",
			},
			want: "k1=v1,k2=v2,k3=v3",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := MapStringStringToString(tt.m1, "="); got != tt.want {
				t.Errorf("MapStringStringToString() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDefaultAssetConfiguration(t *testing.T) {
	tests := []struct {
		name                       string
		cluster                    *KubeOneCluster
		expectedAssetConfiguration AssetConfiguration
	}{
		{
			name:                       "default options",
			cluster:                    &KubeOneCluster{},
			expectedAssetConfiguration: AssetConfiguration{},
		},
		{
			name: "overwriteRegistry",
			cluster: &KubeOneCluster{
				RegistryConfiguration: &RegistryConfiguration{
					OverwriteRegistry: "my.corp",
				},
			},
			expectedAssetConfiguration: AssetConfiguration{
				Kubernetes: ImageAsset{
					ImageRepository: "my.corp",
				},
				CoreDNS: ImageAsset{
					ImageRepository: "my.corp",
				},
				Etcd: ImageAsset{
					ImageRepository: "my.corp",
				},
				MetricsServer: ImageAsset{
					ImageRepository: "my.corp",
				},
			},
		},
		{
			name: "coredns over assetConfiguration (v1beta1)",
			cluster: &KubeOneCluster{
				RegistryConfiguration: &RegistryConfiguration{
					OverwriteRegistry: "my.corp",
				},
				AssetConfiguration: AssetConfiguration{
					CoreDNS: ImageAsset{
						ImageRepository: "my.corp/coredns",
					},
				},
			},
			expectedAssetConfiguration: AssetConfiguration{
				Kubernetes: ImageAsset{
					ImageRepository: "my.corp",
				},
				CoreDNS: ImageAsset{
					ImageRepository: "my.corp/coredns",
				},
				Etcd: ImageAsset{
					ImageRepository: "my.corp",
				},
				MetricsServer: ImageAsset{
					ImageRepository: "my.corp",
				},
			},
		},
		{
			name: "coredns over coreDNS Feature (v1beta2)",
			cluster: &KubeOneCluster{
				RegistryConfiguration: &RegistryConfiguration{
					OverwriteRegistry: "my.corp",
				},
				Features: Features{
					CoreDNS: &CoreDNS{
						ImageRepository: "my.corp/coredns",
					},
				},
			},
			expectedAssetConfiguration: AssetConfiguration{
				Kubernetes: ImageAsset{
					ImageRepository: "my.corp",
				},
				CoreDNS: ImageAsset{
					ImageRepository: "my.corp/coredns",
				},
				Etcd: ImageAsset{
					ImageRepository: "my.corp",
				},
				MetricsServer: ImageAsset{
					ImageRepository: "my.corp",
				},
			},
		},
		{
			name: "coredns over coreDNS Feature without overwriteRegistry (v1beta2)",
			cluster: &KubeOneCluster{
				Features: Features{
					CoreDNS: &CoreDNS{
						ImageRepository: "my.corp/coredns",
					},
				},
			},
			expectedAssetConfiguration: AssetConfiguration{
				CoreDNS: ImageAsset{
					ImageRepository: "my.corp/coredns",
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.cluster.DefaultAssetConfiguration()
			if !reflect.DeepEqual(tt.cluster.AssetConfiguration, tt.expectedAssetConfiguration) {
				t.Errorf("Expected AssetConfiguration=%v, but got=%v", tt.expectedAssetConfiguration, tt.cluster.AssetConfiguration)
			}
		})
	}
}

func TestAddons_Enabled(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		addons *Addons
		want   bool
	}{
		{
			name:   "nil addons",
			addons: nil,
			want:   false,
		},
		{
			name:   "empty addons struct",
			addons: &Addons{},
			want:   false,
		},
		{
			name: "only path set",
			addons: &Addons{
				Path: "addons/",
			},
			want: true,
		},
		{
			name: "one addon reference (Addon)",
			addons: &Addons{
				Addons: []AddonRef{
					{Addon: &Addon{}},
				},
			},
			want: true,
		},
		{
			name: "one addon reference (HelmRelease)",
			addons: &Addons{
				Addons: []AddonRef{
					{HelmRelease: &HelmRelease{}},
				},
			},
			want: true,
		},
		{
			name: "path + addon ref",
			addons: &Addons{
				Path: "addons/",
				Addons: []AddonRef{
					{Addon: &Addon{Name: "addon1"}},
				},
			},
			want: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := tc.addons.Enabled()
			if got != tc.want {
				t.Errorf("Enabled() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSandboxImage(t *testing.T) {
	tests := []struct {
		name        string
		version     string
		registry    string
		want        string
		expectError bool
	}{
		{
			name:     "version 1.36 returns pause:3.10.2",
			version:  "v1.36.0",
			registry: "my.registry",
			want:     "my.registry/pause:3.10.2",
		},
		{
			name:     "version 1.37 returns pause:3.10.2",
			version:  "v1.37.0",
			registry: "my.registry",
			want:     "my.registry/pause:3.10.2",
		},
		{
			name:     "version 1.38 returns pause:3.10.2",
			version:  "1.38.0",
			registry: "example.com",
			want:     "example.com/pause:3.10.2",
		},
		{
			name:        "invalid version returns error",
			version:     "not-a-version",
			registry:    "reg",
			expectError: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SandboxImage(tc.version, tc.registry)

			if tc.expectError {
				if err == nil {
					t.Errorf("SandboxImage() error = nil, want error for version %q", tc.version)
				}

				return
			}

			if err != nil {
				t.Errorf("SandboxImage() unexpected error: %v", err)

				return
			}

			if got != tc.want {
				t.Errorf("SandboxImage() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestKubeOneCluster_IsExternal(t *testing.T) {
	tests := []struct {
		name     string
		external bool
		noExt    bool
		want     bool
	}{
		{name: "external cloud provider enabled", external: true, want: true},
		{name: "external cloud provider enabled, host opts out", external: true, noExt: true, want: false},
		{name: "external cloud provider disabled", external: false, want: false},
		{name: "external cloud provider disabled, host opts out", external: false, noExt: true, want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cluster := &KubeOneCluster{CloudProvider: CloudProviderSpec{External: tc.external}}

			if got := cluster.IsExternal(HostConfig{NoExternal: tc.noExt}); got != tc.want {
				t.Errorf("IsExternal() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCloudProviderSpec_StackitRegion(t *testing.T) {
	tests := []struct {
		name        string
		cloudConfig string
		want        string
		wantErr     bool
	}{
		{
			name:        "region set",
			cloudConfig: "global:\n  projectId: test\n  region: eu01\nloadBalancer:\n  networkId: net\n",
			want:        "eu01",
		},
		{
			name:        "region missing",
			cloudConfig: "global:\n  projectId: test\n",
			wantErr:     true,
		},
		{
			name:        "empty cloudConfig",
			cloudConfig: "",
			wantErr:     true,
		},
		{
			name:        "invalid YAML",
			cloudConfig: "global: [",
			wantErr:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := CloudProviderSpec{Stackit: &StackitSpec{}, CloudConfig: tt.cloudConfig}

			got, err := p.StackitRegion()
			if (err != nil) != tt.wantErr {
				t.Fatalf("StackitRegion() error = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("StackitRegion() = %q, want %q", got, tt.want)
			}
		})
	}
}
