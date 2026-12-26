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
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"testing"

	kubeadmv1beta4 "k8c.io/kubeone/pkg/apis/kubeadm/v1beta4"
)

func TestNewPrivateKeyWithAlgorithmRoundTrip(t *testing.T) {
	for _, alg := range EncryptionAlgorithms() {
		t.Run(string(alg), func(t *testing.T) {
			key, err := NewPrivateKeyWithAlgorithm(alg)
			if err != nil {
				t.Fatalf("NewPrivateKeyWithAlgorithm() error = %v", err)
			}

			got, err := EncryptionAlgorithmFromPublicKey(key.Public())
			if err != nil {
				t.Fatalf("EncryptionAlgorithmFromPublicKey() error = %v", err)
			}
			if got != alg {
				t.Errorf("EncryptionAlgorithmFromPublicKey() = %q, want %q", got, alg)
			}

			// the CA certificate of the key maps to the same algorithm
			got, err = EncryptionAlgorithmFromCertPEM(mustCA(t, "kubernetes", key))
			if err != nil || got != alg {
				t.Errorf("EncryptionAlgorithmFromCertPEM() = %q, %v, want %q", got, err, alg)
			}
		})
	}
}

func TestNewPrivateKeyWithAlgorithmDefault(t *testing.T) {
	key, err := NewPrivateKeyWithAlgorithm("")
	if err != nil {
		t.Fatal(err)
	}

	if got, _ := EncryptionAlgorithmFromPublicKey(key.Public()); got != kubeadmv1beta4.EncryptionAlgorithmRSA2048 {
		t.Errorf("empty algorithm must generate RSA-2048 like kubeadm, got %q", got)
	}

	if _, err := NewPrivateKeyWithAlgorithm("ECDSA-P521"); err == nil {
		t.Error("NewPrivateKeyWithAlgorithm() must reject unknown algorithms")
	}
}

func TestEncryptionAlgorithmFromPublicKeyUnsupported(t *testing.T) {
	rsa1024, err := rsa.GenerateKey(rand.Reader, 1024) //nolint:gosec // testing an unsupported size
	if err != nil {
		t.Fatal(err)
	}
	p521, err := ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	edPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	for name, pub := range map[string]crypto.PublicKey{
		"RSA-1024":   rsa1024.Public(),
		"ECDSA-P521": p521.Public(),
		"Ed25519":    edPub,
	} {
		if alg, err := EncryptionAlgorithmFromPublicKey(pub); err == nil {
			t.Errorf("%s: EncryptionAlgorithmFromPublicKey() = %q, want an error", name, alg)
		}
	}
}
