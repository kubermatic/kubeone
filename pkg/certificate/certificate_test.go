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

package certificate

import (
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"net"
	"slices"
	"strings"
	"testing"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"

	certificatesv1 "k8s.io/api/certificates/v1"
	certutil "k8s.io/client-go/util/cert"
)

func TestValidateCSR(t *testing.T) {
	key := mustECKey(t)

	defaultNode := kubeoneapi.HostConfig{
		Hostname:       "node-1",
		PublicAddress:  "192.0.2.1",
		PrivateAddress: "10.0.0.1",
		IPv6Addresses:  []string{"2001:0db8:0::1", "2001:db8::11"},
	}
	noExternalNode := defaultNode
	noExternalNode.NoExternal = true
	worker := kubeoneapi.HostConfig{
		Hostname:       "worker-1",
		PrivateAddress: "10.0.0.3",
		IPv6Addresses:  []string{"2001:db8::3"},
	}

	const (
		errNotRequested = "is not requested"
		errForeign      = "belong to another host"
		errUnknown      = "are not known"
		errWildcard     = "is not allowed"
		errAPIServer    = "belong to the Kubernetes API server or services"
	)

	tests := []struct {
		name            string
		node            *kubeoneapi.HostConfig
		external        bool
		ipFamily        kubeoneapi.IPFamily
		username        string
		commonName      string
		dnsNames        []string
		ips             []string
		expectedUnknown []string
		expectedErr     string
	}{
		{
			name:     "hostname and private address",
			dnsNames: []string{"node-1"},
			ips:      []string{"10.0.0.1"},
		},
		{
			name:     "all known addresses, different spelling",
			dnsNames: []string{"NODE-1"},
			ips:      []string{"10.0.0.1", "192.0.2.1", "2001:db8::1", "2001:db8::11"},
		},
		{
			name:        "hostname only",
			dnsNames:    []string{"node-1"},
			expectedErr: errNotRequested,
		},
		{
			name:        "public address without the private one",
			ips:         []string{"192.0.2.1"},
			expectedErr: errNotRequested,
		},
		{
			name:        "hostname only with CCM",
			external:    true,
			dnsNames:    []string{"node-1"},
			expectedErr: errNotRequested,
		},
		{
			name:     "hostname only on dualstack with CCM",
			external: true,
			ipFamily: kubeoneapi.IPFamilyIPv4IPv6,
			dnsNames: []string{"node-1"},
		},
		{
			name:        "hostname only on dualstack without CCM",
			ipFamily:    kubeoneapi.IPFamilyIPv4IPv6,
			dnsNames:    []string{"node-1"},
			expectedErr: errNotRequested,
		},
		{
			name: "no private address, public address requested",
			node: &kubeoneapi.HostConfig{Hostname: "node-1", PublicAddress: "192.0.2.1"},
			ips:  []string{"192.0.2.1"},
		},
		{
			name:        "address of another control plane host",
			ips:         []string{"10.0.0.1", "10.0.0.2"},
			expectedErr: errForeign,
		},
		{
			name:        "address of another control plane host with CCM",
			external:    true,
			ips:         []string{"10.0.0.1", "10.0.0.2"},
			expectedErr: errForeign,
		},
		{
			name:        "IPv6 address of a static worker with CCM",
			external:    true,
			ips:         []string{"10.0.0.1", "2001:db8::3"},
			expectedErr: errForeign,
		},
		{
			name:        "hostname of another host with CCM",
			external:    true,
			dnsNames:    []string{"node-1", "Node-2"},
			ips:         []string{"10.0.0.1"},
			expectedErr: errForeign,
		},
		{
			name:     "public address shared with another host",
			node:     &kubeoneapi.HostConfig{Hostname: "node-1", PublicAddress: "192.0.2.2", PrivateAddress: "10.0.0.1"},
			dnsNames: []string{"node-1"},
			ips:      []string{"10.0.0.1", "192.0.2.2"},
		},
		{
			name:        "unknown address without CCM",
			ips:         []string{"10.0.0.1", "198.51.100.7"},
			expectedErr: errUnknown,
		},
		{
			name:        "unknown DNS name without CCM",
			dnsNames:    []string{"node-1", "example.com"},
			ips:         []string{"10.0.0.1"},
			expectedErr: errUnknown,
		},
		{
			name:        "unknown address of a noExternal host",
			node:        &noExternalNode,
			external:    true,
			ips:         []string{"10.0.0.1", "198.51.100.7"},
			expectedErr: errUnknown,
		},
		{
			name:            "unknown name and address with CCM",
			external:        true,
			dnsNames:        []string{"node-1", "ec2.example.com"},
			ips:             []string{"10.0.0.1", "198.51.100.7"},
			expectedUnknown: []string{"198.51.100.7", "ec2.example.com"},
		},
		{
			name:        "wildcard DNS name with CCM",
			external:    true,
			dnsNames:    []string{"node-1", "*.ec2.internal"},
			ips:         []string{"10.0.0.1"},
			expectedErr: errWildcard,
		},
		{
			name:        "wildcard DNS name without CCM",
			dnsNames:    []string{"node-1", "*.example.com"},
			ips:         []string{"10.0.0.1"},
			expectedErr: errWildcard,
		},
		{
			name:        "API endpoint requested by a worker",
			external:    true,
			node:        &worker,
			username:    "system:node:worker-1",
			dnsNames:    []string{"API.example.com"},
			ips:         []string{"10.0.0.3"},
			expectedErr: errAPIServer,
		},
		{
			name:        "API endpoint with a trailing dot requested by a worker",
			external:    true,
			node:        &worker,
			username:    "system:node:worker-1",
			dnsNames:    []string{"api.example.com."},
			ips:         []string{"10.0.0.3"},
			expectedErr: errAPIServer,
		},
		{
			name:        "API alternative name requested by a worker",
			external:    true,
			node:        &worker,
			username:    "system:node:worker-1",
			dnsNames:    []string{"api-alt.example.com"},
			ips:         []string{"10.0.0.3"},
			expectedErr: errAPIServer,
		},
		{
			name:        "API alternative address requested by a worker",
			external:    true,
			node:        &worker,
			username:    "system:node:worker-1",
			ips:         []string{"10.0.0.3", "203.0.113.10"},
			expectedErr: errAPIServer,
		},
		{
			name:            "API endpoint assigned to a control plane node by the CCM",
			external:        true,
			dnsNames:        []string{"api.example.com"},
			ips:             []string{"10.0.0.1", "203.0.113.10"},
			expectedUnknown: []string{"203.0.113.10", "api.example.com"},
		},
		{
			name:        "kubernetes requested by a control plane node",
			external:    true,
			dnsNames:    []string{"kubernetes"},
			ips:         []string{"10.0.0.1"},
			expectedErr: errAPIServer,
		},
		{
			name:        "kubernetes.default requested by a control plane node",
			external:    true,
			dnsNames:    []string{"kubernetes.default"},
			ips:         []string{"10.0.0.1"},
			expectedErr: errAPIServer,
		},
		{
			name:        "kubernetes.default.svc.cluster.local requested by a control plane node",
			external:    true,
			dnsNames:    []string{"kubernetes.default.svc.cluster.local"},
			ips:         []string{"10.0.0.1"},
			expectedErr: errAPIServer,
		},
		{
			name:        "IPv4 service address",
			external:    true,
			node:        &worker,
			username:    "system:node:worker-1",
			ips:         []string{"10.0.0.3", "10.96.0.1"},
			expectedErr: errAPIServer,
		},
		{
			name:        "IPv6 service address",
			external:    true,
			node:        &worker,
			username:    "system:node:worker-1",
			ips:         []string{"10.0.0.3", "fd02::1"},
			expectedErr: errAPIServer,
		},
		{
			name:            "name similar to the API service",
			external:        true,
			node:            &worker,
			username:        "system:node:worker-1",
			dnsNames:        []string{"kubernetes.example.com"},
			ips:             []string{"10.0.0.3"},
			expectedUnknown: []string{"kubernetes.example.com"},
		},
		{
			name:            "node address is a DNS name",
			node:            &kubeoneapi.HostConfig{Hostname: "node-1", PrivateAddress: "node-1.example.com"},
			dnsNames:        []string{"node-1"},
			ips:             []string{"10.0.0.1"},
			expectedUnknown: []string{"10.0.0.1"},
		},
		{
			name:     "node address is a DNS name and is requested",
			node:     &kubeoneapi.HostConfig{Hostname: "node-1", PrivateAddress: "node-1.example.com"},
			dnsNames: []string{"node-1", "node-1.example.com"},
		},
		{
			name:        "node address is a DNS name, unknown DNS name without CCM",
			node:        &kubeoneapi.HostConfig{Hostname: "node-1", PrivateAddress: "node-1.example.com"},
			dnsNames:    []string{"node-1", "registry.example.com"},
			ips:         []string{"10.0.0.1"},
			expectedErr: `["registry.example.com"] requested by the node "node-1" are not known`,
		},
		{
			name:            "node address is a DNS name, unknown DNS name with CCM",
			node:            &kubeoneapi.HostConfig{Hostname: "node-1", PrivateAddress: "node-1.example.com"},
			external:        true,
			dnsNames:        []string{"node-1", "ec2.example.com"},
			ips:             []string{"10.0.0.1"},
			expectedUnknown: []string{"10.0.0.1", "ec2.example.com"},
		},
		{
			name:        "no SANs",
			expectedErr: "at least one DNS name or IP address is required",
		},
		{
			name:        "requested by another node",
			username:    "system:node:node-2",
			ips:         []string{"10.0.0.1"},
			expectedErr: "doesn't match the expected node user",
		},
		{
			name:        "common name of another node",
			commonName:  "system:node:node-2",
			ips:         []string{"10.0.0.1"},
			expectedErr: "is different then CSR username",
		},
		{
			name:        "unknown hostname",
			node:        &kubeoneapi.HostConfig{PrivateAddress: "10.0.0.1"},
			username:    "system:node:",
			ips:         []string{"10.0.0.1"},
			expectedErr: "node hostname is unknown",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			node := tt.node
			if node == nil {
				node = &defaultNode
			}

			controlPlaneNode := *node
			if node == &worker {
				controlPlaneNode = defaultNode
			}

			cluster := &kubeoneapi.KubeOneCluster{
				APIEndpoint: kubeoneapi.APIEndpoint{
					Host:             "api.example.com",
					AlternativeNames: []string{"api-alt.example.com", "203.0.113.10"},
				},
				CloudProvider: kubeoneapi.CloudProviderSpec{External: tt.external},
				ClusterNetwork: kubeoneapi.ClusterNetworkConfig{
					IPFamily:          tt.ipFamily,
					ServiceSubnet:     "10.96.0.0/12",
					ServiceSubnetIPv6: "fd02::/120",
				},
				ControlPlane: kubeoneapi.ControlPlaneConfig{Hosts: []kubeoneapi.HostConfig{
					controlPlaneNode,
					{Hostname: "node-2", PublicAddress: "192.0.2.2", PrivateAddress: "10.0.0.2"},
				}},
				StaticWorkers: kubeoneapi.StaticWorkersConfig{Hosts: []kubeoneapi.HostConfig{
					worker,
				}},
			}

			username := tt.username
			if username == "" {
				username = "system:node:node-1"
			}

			commonName := tt.commonName
			if commonName == "" {
				commonName = username
			}

			template := &x509.CertificateRequest{
				Subject:  pkix.Name{CommonName: commonName, Organization: []string{groupNodes}},
				DNSNames: tt.dnsNames,
			}
			for _, ip := range tt.ips {
				template.IPAddresses = append(template.IPAddresses, net.ParseIP(ip))
			}

			der, err := x509.CreateCertificateRequest(rand.Reader, template, key)
			if err != nil {
				t.Fatal(err)
			}

			unknown, err := ValidateCSR(certificatesv1.CertificateSigningRequestSpec{
				Username: username,
				Groups:   []string{groupNodes, groupAuthenticated},
				Usages:   requiredUsages,
				Request:  pem.EncodeToMemory(&pem.Block{Type: certutil.CertificateRequestBlockType, Bytes: der}),
			}, node, cluster)

			switch {
			case tt.expectedErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tt.expectedErr != "" && (err == nil || !strings.Contains(err.Error(), tt.expectedErr)):
				t.Fatalf("expected error containing %q, got: %v", tt.expectedErr, err)
			case !slices.Equal(unknown, tt.expectedUnknown):
				t.Fatalf("expected unknown SANs %q, got %q", tt.expectedUnknown, unknown)
			}
		})
	}
}
