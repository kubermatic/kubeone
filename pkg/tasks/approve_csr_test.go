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
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"net"
	"slices"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/state"

	certificatesv1 "k8s.io/api/certificates/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func Test_approveNodeCSRs(t *testing.T) {
	const (
		validIP = "10.0.0.2"
		staleIP = "10.0.0.1"
	)

	approved := certificatesv1.CertificateSigningRequestCondition{
		Type:   certificatesv1.CertificateApproved,
		Status: corev1.ConditionTrue,
	}

	tests := []struct {
		name             string
		csrs             []client.Object
		expectedApproved []string
		expectedErrs     []string
	}{
		{
			name: "no CSRs",
		},
		{
			name: "stale CSR doesn't block the valid one",
			csrs: []client.Object{
				newKubeletServingCSR(t, "csr-a", staleIP),
				newKubeletServingCSR(t, "csr-b", validIP),
			},
			expectedApproved: []string{"csr-b"},
		},
		{
			name: "stale CSR with an already approved one",
			csrs: []client.Object{
				newKubeletServingCSR(t, "csr-a", staleIP),
				newKubeletServingCSR(t, "csr-b", validIP, approved),
			},
		},
		{
			name: "only invalid CSRs",
			csrs: []client.Object{
				newKubeletServingCSR(t, "csr-a", staleIP),
				newKubeletServingCSR(t, "csr-b", staleIP),
			},
			expectedErrs: []string{"csr-a", "csr-b"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scheme := runtime.NewScheme()
			if err := certificatesv1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}

			var approvedCSRs []string
			fakeClient := fake.NewClientBuilder().
				WithScheme(scheme).
				WithObjects(tt.csrs...).
				WithInterceptorFuncs(interceptor.Funcs{
					SubResourceUpdate: func(_ context.Context, _ client.Client, subResource string, obj client.Object, _ ...client.SubResourceUpdateOption) error {
						if subResource != "approval" {
							t.Errorf("unexpected update of subresource %q", subResource)
						}
						approvedCSRs = append(approvedCSRs, obj.GetName())

						return nil
					},
				}).
				Build()

			logger := logrus.New()
			logger.SetOutput(io.Discard)

			node := kubeoneapi.HostConfig{Hostname: "node-1", PrivateAddress: validIP}
			s := &state.State{
				Context:       t.Context(),
				Logger:        logger,
				DynamicClient: fakeClient,
				Cluster: &kubeoneapi.KubeOneCluster{
					StaticWorkers: kubeoneapi.StaticWorkersConfig{Hosts: []kubeoneapi.HostConfig{node}},
				},
			}

			err := approveNodeCSRs(s, &node)
			if (err != nil) != (len(tt.expectedErrs) > 0) {
				t.Fatalf("expected errors %q, got: %v", tt.expectedErrs, err)
			}
			for _, expected := range tt.expectedErrs {
				if !strings.Contains(err.Error(), expected) {
					t.Errorf("expected error containing %q, got: %v", expected, err)
				}
			}

			if !slices.Equal(approvedCSRs, tt.expectedApproved) {
				t.Errorf("expected approved CSRs %q, got %q", tt.expectedApproved, approvedCSRs)
			}
		})
	}
}

func newKubeletServingCSR(
	t *testing.T,
	name string,
	ip string,
	conditions ...certificatesv1.CertificateSigningRequestCondition,
) *certificatesv1.CertificateSigningRequest {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	const username = "system:node:node-1"

	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject:     pkix.Name{CommonName: username, Organization: []string{"system:nodes"}},
		DNSNames:    []string{"node-1"},
		IPAddresses: []net.IP{net.ParseIP(ip)},
	}, key)
	if err != nil {
		t.Fatal(err)
	}

	return &certificatesv1.CertificateSigningRequest{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: certificatesv1.CertificateSigningRequestSpec{
			SignerName: certificatesv1.KubeletServingSignerName,
			Username:   username,
			Groups:     []string{"system:nodes", "system:authenticated"},
			Usages:     []certificatesv1.KeyUsage{certificatesv1.UsageDigitalSignature, certificatesv1.UsageServerAuth},
			Request:    pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der}),
		},
		Status: certificatesv1.CertificateSigningRequestStatus{Conditions: conditions},
	}
}
