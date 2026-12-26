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

package state

import (
	"testing"
	"time"

	kubeadmv1beta4 "k8c.io/kubeone/pkg/apis/kubeadm/v1beta4"
	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
)

func TestCluster_CertsToExpireInLessThen90Days(t *testing.T) {
	tests := []struct {
		name  string
		hosts []Host
		want  bool
	}{
		{
			name:  "expired now",
			hosts: []Host{{EarliestCertExpiry: time.Now()}},
			want:  true,
		},
		{
			name:  "expire soon",
			hosts: []Host{{EarliestCertExpiry: time.Now().Add(time.Hour * 24)}},
			want:  true,
		},
		{
			name:  "expire after 91 days",
			hosts: []Host{{EarliestCertExpiry: time.Now().Add(time.Hour * 24 * 91)}},
			want:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Cluster{
				ControlPlane: tt.hosts,
			}

			if got := c.CertsToExpireInLessThen90Days(); got != tt.want {
				t.Errorf("Cluster.CertsToExpireInLessThen90Days() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAuthenticationConfigOutdated(t *testing.T) {
	initialized := func(checksum string) Host {
		return Host{
			ContainerRuntimeContainerd:   ComponentStatus{Status: ComponentInstalled},
			Kubelet:                      ComponentStatus{Status: ComponentInstalled | KubeletInitialized},
			AuthenticationConfigChecksum: checksum,
		}
	}

	tests := []struct {
		name         string
		controlPlane []Host
		want         bool
	}{
		{
			name:         "all up to date",
			controlPlane: []Host{initialized("abc"), initialized("abc")},
		},
		{
			name:         "one node differs",
			controlPlane: []Host{initialized("abc"), initialized("def")},
			want:         true,
		},
		{
			name:         "file missing on a node",
			controlPlane: []Host{initialized("abc"), initialized("")},
			want:         true,
		},
		{
			name:         "uninitialized node is ignored",
			controlPlane: []Host{initialized("abc"), {}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Cluster{ControlPlane: tt.controlPlane}
			if got := c.AuthenticationConfigOutdated("abc"); got != tt.want {
				t.Errorf("AuthenticationConfigOutdated() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestClusterEncryptionAlgorithm(t *testing.T) {
	host := func(initialized, leader bool, alg kubeadmv1beta4.EncryptionAlgorithmType) Host {
		h := Host{
			Config:                     &kubeoneapi.HostConfig{IsLeader: leader},
			ContainerRuntimeContainerd: ComponentStatus{Status: ComponentInstalled},
			Kubelet:                    ComponentStatus{Status: ComponentInstalled},
			CAEncryptionAlgorithm:      alg,
		}
		if initialized {
			h.Kubelet.Status |= KubeletInitialized
		}

		return h
	}

	tests := []struct {
		name         string
		controlPlane []Host
		want         kubeadmv1beta4.EncryptionAlgorithmType
	}{
		{
			name: "new cluster",
			want: DefaultEncryptionAlgorithm,
		},
		{
			name:         "no initialized control plane node",
			controlPlane: []Host{host(false, true, ""), host(false, false, "")},
			want:         DefaultEncryptionAlgorithm,
		},
		{
			name:         "existing RSA cluster",
			controlPlane: []Host{host(true, true, kubeadmv1beta4.EncryptionAlgorithmRSA2048), host(false, false, "")},
			want:         kubeadmv1beta4.EncryptionAlgorithmRSA2048,
		},
		{
			name: "leader wins over first initialized node",
			controlPlane: []Host{
				host(true, false, kubeadmv1beta4.EncryptionAlgorithmRSA2048),
				host(true, true, kubeadmv1beta4.EncryptionAlgorithmECDSAP384),
			},
			want: kubeadmv1beta4.EncryptionAlgorithmECDSAP384,
		},
		{
			name:         "first initialized node without a leader",
			controlPlane: []Host{host(false, false, ""), host(true, false, kubeadmv1beta4.EncryptionAlgorithmRSA4096)},
			want:         kubeadmv1beta4.EncryptionAlgorithmRSA4096,
		},
		{
			name:         "unknown CA key type",
			controlPlane: []Host{host(true, true, "")},
			want:         "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := &Cluster{ControlPlane: tc.controlPlane}
			if got := c.EncryptionAlgorithm(); got != tc.want {
				t.Errorf("EncryptionAlgorithm() = %q, want %q", got, tc.want)
			}
		})
	}
}
