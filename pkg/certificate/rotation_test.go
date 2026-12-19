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
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"testing"
	"time"

	kubeadmv1beta4 "k8c.io/kubeone/pkg/apis/kubeadm/v1beta4"
	"k8c.io/kubeone/pkg/configupload"

	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
	certutil "k8s.io/client-go/util/cert"
	"k8s.io/client-go/util/keyutil"
)

func publicKeyEqual(a, b crypto.PublicKey) bool {
	eq, ok := a.(interface{ Equal(crypto.PublicKey) bool })

	return ok && eq.Equal(b)
}

func mustRSAKey(t *testing.T) crypto.Signer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	return key
}

func mustECKey(t *testing.T) crypto.Signer {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	return key
}

func mustKeyPEM(t *testing.T, key crypto.Signer) []byte {
	t.Helper()
	buf, err := keyutil.MarshalPrivateKeyToPEM(key)
	if err != nil {
		t.Fatal(err)
	}

	return buf
}

func mustCA(t *testing.T, cn string, key crypto.Signer) []byte {
	t.Helper()
	cert, err := newSelfSignedCA(&x509.Certificate{Subject: pkix.Name{CommonName: cn}}, key, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	return encodeCertPEM(cert)
}

// oldPKI returns PKI files for all tracks, with keys created by newKey.
func oldPKI(t *testing.T, newKey func(*testing.T) crypto.Signer) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}

	for _, track := range AllRotationTracks() {
		key := newKey(t)
		files[track.SigningFile()] = mustKeyPEM(t, key)

		if track.IsCA() {
			files[track.TrustFile()] = mustCA(t, string(track), key)

			continue
		}

		pub, err := encodePublicKeyPEM(key.Public())
		if err != nil {
			t.Fatal(err)
		}
		files[track.TrustFile()] = pub
	}

	return files
}

func TestGenerateRotationMaterial(t *testing.T) {
	tests := []struct {
		name   string
		newKey func(*testing.T) crypto.Signer
	}{
		{name: "rsa", newKey: mustRSAKey},
		{name: "ecdsa", newKey: mustECKey},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			old := oldPKI(t, tc.newKey)

			generated, err := GenerateRotationMaterial(old, AllRotationTracks(), 48*time.Hour, "")
			if err != nil {
				t.Fatalf("GenerateRotationMaterial() error = %v", err)
			}

			for _, track := range AllRotationTracks() {
				oldKey, _ := keyutil.ParsePrivateKeyPEM(old[track.SigningFile()])
				newKeyAny, err := keyutil.ParsePrivateKeyPEM(generated[track.SigningFile()])
				if err != nil {
					t.Fatalf("%s: parsing new key: %v", track, err)
				}
				newKey, ok := newKeyAny.(crypto.Signer)
				if !ok {
					t.Fatalf("%s: new key is not a crypto.Signer", track)
				}

				switch typed := oldKey.(type) {
				case *rsa.PrivateKey:
					nk, isRSA := newKey.(*rsa.PrivateKey)
					if !isRSA || nk.N.BitLen() != typed.N.BitLen() {
						t.Errorf("%s: new key is %T, want RSA %d bits", track, newKey, typed.N.BitLen())
					}
				case *ecdsa.PrivateKey:
					nk, isEC := newKey.(*ecdsa.PrivateKey)
					if !isEC || nk.Curve != typed.Curve {
						t.Errorf("%s: new key is %T, want ECDSA %s", track, newKey, typed.Curve.Params().Name)
					}
				}

				if bytes.Equal(old[track.TrustFile()], generated[track.TrustFile()]) {
					t.Errorf("%s: trust file was not replaced", track)
				}

				if !track.IsCA() {
					keys, parseErr := keyutil.ParsePublicKeysPEM(generated[track.TrustFile()])
					if parseErr != nil || len(keys) != 1 {
						t.Fatalf("%s: parsing public key: %v", track, parseErr)
					}
					if !publicKeyEqual(newKey.Public(), keys[0]) {
						t.Errorf("%s: public key does not match the private key", track)
					}

					continue
				}

				certs, err := certutil.ParseCertsPEM(generated[track.TrustFile()])
				if err != nil {
					t.Fatalf("%s: parsing CA: %v", track, err)
				}
				ca := certs[0]
				if !ca.IsCA || ca.Subject.CommonName != string(track) {
					t.Errorf("%s: unexpected CA IsCA=%v CN=%q", track, ca.IsCA, ca.Subject.CommonName)
				}
				if validity := ca.NotAfter.Sub(ca.NotBefore); validity < 48*time.Hour || validity > 49*time.Hour {
					t.Errorf("%s: unexpected validity %s", track, validity)
				}
				if err := ca.CheckSignatureFrom(ca); err != nil {
					t.Errorf("%s: CA is not self-signed: %v", track, err)
				}
				if !publicKeyEqual(newKey.Public(), ca.PublicKey) {
					t.Errorf("%s: CA certificate does not match the private key", track)
				}
			}
		})
	}
}

func TestGenerateRotationMaterialMissingKey(t *testing.T) {
	old := oldPKI(t, mustECKey)
	delete(old, RotationTrackCA.SigningFile())

	if _, err := GenerateRotationMaterial(old, []RotationTrack{RotationTrackCA}, 0, ""); err == nil {
		t.Fatal("expected an error for a missing CA key")
	}
}

func TestDesiredRotationFiles(t *testing.T) {
	old := oldPKI(t, mustECKey)
	current, err := GenerateRotationMaterial(old, AllRotationTracks(), 0, "")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		stage     RotationStage
		wantTrust func(track RotationTrack) [][]byte
		wantNewKy bool
	}{
		{
			stage:     RotationStageTrustBoth,
			wantTrust: func(tr RotationTrack) [][]byte { return [][]byte{old[tr.TrustFile()], current[tr.TrustFile()]} },
		},
		{
			stage:     RotationStageSwitched,
			wantTrust: func(tr RotationTrack) [][]byte { return [][]byte{current[tr.TrustFile()], old[tr.TrustFile()]} },
			wantNewKy: true,
		},
		{
			stage:     RotationStageFinal,
			wantTrust: func(tr RotationTrack) [][]byte { return [][]byte{current[tr.TrustFile()]} },
			wantNewKy: true,
		},
		{
			stage:     RotationStageReverted,
			wantTrust: func(tr RotationTrack) [][]byte { return [][]byte{old[tr.TrustFile()]} },
		},
	}

	for _, tc := range tests {
		files, err := DesiredRotationFiles(old, current, AllRotationTracks(), tc.stage)
		if err != nil {
			t.Fatalf("stage %d: %v", tc.stage, err)
		}

		if len(files) != 2*len(AllRotationTracks()) {
			t.Errorf("stage %d: got %d files, want %d", tc.stage, len(files), 2*len(AllRotationTracks()))
		}

		for _, track := range AllRotationTracks() {
			want := bytes.Join(tc.wantTrust(track), nil)
			if !bytes.Equal(files[track.TrustFile()], want) {
				t.Errorf("stage %d, %s: trust file has unexpected content or order", tc.stage, track)
			}

			wantKey := old[track.SigningFile()]
			if tc.wantNewKy {
				wantKey = current[track.SigningFile()]
			}
			if !bytes.Equal(files[track.SigningFile()], wantKey) {
				t.Errorf("stage %d, %s: unexpected signing key", tc.stage, track)
			}
		}
	}
}

func TestDesiredRotationFilesSigningCertComesFirst(t *testing.T) {
	old := oldPKI(t, mustRSAKey)
	current, err := GenerateRotationMaterial(old, []RotationTrack{RotationTrackCA}, 0, "")
	if err != nil {
		t.Fatal(err)
	}

	for _, stage := range []RotationStage{RotationStageTrustBoth, RotationStageSwitched, RotationStageFinal, RotationStageReverted} {
		files, err := DesiredRotationFiles(old, current, []RotationTrack{RotationTrackCA}, stage)
		if err != nil {
			t.Fatal(err)
		}

		// CAKeyPair, kubeadm and kube-controller-manager use the first certificate with the key
		cfg := configupload.NewConfiguration()
		cfg.KubernetesPKI = files
		key, cert, err := CAKeyPair(cfg)
		if err != nil {
			t.Fatalf("stage %d: %v", stage, err)
		}
		if !publicKeyEqual(key.Public(), cert.PublicKey) {
			t.Errorf("stage %d: the first certificate does not belong to the signing key", stage)
		}
	}
}

func TestBundles(t *testing.T) {
	a := mustCA(t, "a", mustECKey(t))
	b := mustCA(t, "b", mustECKey(t))

	bundle, err := BundleCertificates(a, b, a)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bundle, append(append([]byte{}, a...), b...)) {
		t.Error("BundleCertificates() did not keep order or drop duplicates")
	}

	if !SameCertificates(bundle, append(append([]byte{}, b...), a...)) {
		t.Error("SameCertificates() should ignore order")
	}
	if SameCertificates(bundle, a) {
		t.Error("SameCertificates() should detect a missing certificate")
	}
	if SameCertificates(a, bundle) {
		t.Error("SameCertificates() should detect an additional certificate")
	}

	pubA, _ := encodePublicKeyPEM(mustRSAKey(t).Public())
	pubB, _ := encodePublicKeyPEM(mustECKey(t).Public())
	keys, err := BundlePublicKeys(pubA, pubB, pubA)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := keyutil.ParsePublicKeysPEM(keys)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed) != 2 {
		t.Errorf("BundlePublicKeys() returned %d keys, want 2", len(parsed))
	}
}

func testKubeconfig(t *testing.T, caData []byte, caFile string) []byte {
	t.Helper()
	cfg := clientcmdapi.NewConfig()
	cfg.Clusters["c"] = &clientcmdapi.Cluster{Server: "https://example.com", CertificateAuthorityData: caData, CertificateAuthority: caFile}
	cfg.AuthInfos["u"] = &clientcmdapi.AuthInfo{ClientCertificateData: []byte("cert"), ClientKeyData: []byte("key")}
	cfg.Contexts["ctx"] = &clientcmdapi.Context{Cluster: "c", AuthInfo: "u"}
	cfg.CurrentContext = "ctx"

	buf, err := clientcmd.Write(*cfg)
	if err != nil {
		t.Fatal(err)
	}

	return buf
}

func TestPatchKubeconfigCA(t *testing.T) {
	oldCA := mustCA(t, "old", mustECKey(t))
	newCA := mustCA(t, "new", mustECKey(t))

	patched, changed, err := PatchKubeconfigCA(testKubeconfig(t, oldCA, ""), newCA)
	if err != nil || !changed {
		t.Fatalf("PatchKubeconfigCA() changed=%v err=%v", changed, err)
	}
	cfg, _ := clientcmd.Load(patched)
	if !bytes.Equal(cfg.Clusters["c"].CertificateAuthorityData, newCA) {
		t.Error("CA data was not replaced")
	}
	if !bytes.Equal(cfg.AuthInfos["u"].ClientCertificateData, []byte("cert")) {
		t.Error("client certificate must be kept")
	}

	if _, changed, _ := PatchKubeconfigCA(patched, newCA); changed {
		t.Error("patching twice must be a no-op")
	}

	if _, changed, _ := PatchKubeconfigCA(testKubeconfig(t, nil, "/etc/kubernetes/pki/ca.crt"), newCA); changed {
		t.Error("a kubeconfig referencing a CA file must be left alone")
	}
}

func TestSetKubeconfigClientCertFile(t *testing.T) {
	const file = "/var/lib/kubelet/pki/kubelet-client-current.pem"

	patched, changed, err := SetKubeconfigClientCertFile(testKubeconfig(t, []byte("ca"), ""), file)
	if err != nil || !changed {
		t.Fatalf("SetKubeconfigClientCertFile() changed=%v err=%v", changed, err)
	}

	cfg, _ := clientcmd.Load(patched)
	u := cfg.AuthInfos["u"]
	if u.ClientCertificate != file || u.ClientKey != file || len(u.ClientCertificateData) != 0 || len(u.ClientKeyData) != 0 {
		t.Errorf("unexpected auth info: %+v", u)
	}

	if _, changed, _ := SetKubeconfigClientCertFile(patched, file); changed {
		t.Error("patching twice must be a no-op")
	}
}

func TestGenerateRotationMaterialMigratesAlgorithm(t *testing.T) {
	old := oldPKI(t, mustRSAKey)

	generated, err := GenerateRotationMaterial(old, AllRotationTracks(), 0, kubeadmv1beta4.EncryptionAlgorithmECDSAP384)
	if err != nil {
		t.Fatalf("GenerateRotationMaterial() error = %v", err)
	}

	for _, track := range AllRotationTracks() {
		keyAny, err := keyutil.ParsePrivateKeyPEM(generated[track.SigningFile()])
		if err != nil {
			t.Fatalf("%s: parsing new key: %v", track, err)
		}
		key, ok := keyAny.(*ecdsa.PrivateKey)
		if !ok || key.Curve != elliptic.P384() {
			t.Errorf("%s: new key is %T, want an ECDSA P-384 key", track, keyAny)

			continue
		}

		if !track.IsCA() {
			pubs, pubErr := keyutil.ParsePublicKeysPEM(generated[track.TrustFile()])
			if pubErr != nil || len(pubs) != 1 || !publicKeyEqual(pubs[0], key.Public()) {
				t.Errorf("%s: public key must match the new private key (err %v)", track, pubErr)
			}

			continue
		}

		alg, err := EncryptionAlgorithmFromCertPEM(generated[track.TrustFile()])
		if err != nil || alg != kubeadmv1beta4.EncryptionAlgorithmECDSAP384 {
			t.Errorf("%s: CA algorithm = %q, %v, want ECDSA-P384", track, alg, err)
		}

		oldCerts, _ := certutil.ParseCertsPEM(old[track.TrustFile()])
		newCerts, _ := certutil.ParseCertsPEM(generated[track.TrustFile()])
		if newCerts[0].Subject.String() != oldCerts[0].Subject.String() {
			t.Errorf("%s: new CA subject %q, want %q", track, newCerts[0].Subject, oldCerts[0].Subject)
		}
	}
}

func TestNewKubeletClientCertificateKeyMatchesCA(t *testing.T) {
	for name, newKey := range map[string]func(*testing.T) crypto.Signer{"rsa": mustRSAKey, "ecdsa": mustECKey} {
		t.Run(name, func(t *testing.T) {
			caKey := newKey(t)
			ca := mustCA(t, "kubernetes", caKey)

			out, err := NewKubeletClientCertificate(ca, mustKeyPEM(t, caKey), "node-1", 0)
			if err != nil {
				t.Fatal(err)
			}

			certs, err := certutil.ParseCertsPEM(out)
			if err != nil {
				t.Fatal(err)
			}

			want, _ := EncryptionAlgorithmFromPublicKey(caKey.Public())
			if got, err := EncryptionAlgorithmFromPublicKey(certs[0].PublicKey); err != nil || got != want {
				t.Errorf("kubelet client key algorithm = %q, %v, want %q", got, err, want)
			}
		})
	}
}

func TestNewKubeletClientCertificate(t *testing.T) {
	oldKey, newKey := mustRSAKey(t), mustRSAKey(t)
	oldCA, newCA := mustCA(t, "kubernetes", oldKey), mustCA(t, "kubernetes", newKey)

	// signed by the first certificate, as during the switched stage
	bundle, err := BundleCertificates(newCA, oldCA)
	if err != nil {
		t.Fatal(err)
	}

	out, err := NewKubeletClientCertificate(bundle, mustKeyPEM(t, newKey), "node-1", 0)
	if err != nil {
		t.Fatal(err)
	}

	certs, err := certutil.ParseCertsPEM(out)
	if err != nil || len(certs) != 1 {
		t.Fatalf("parsing certificate: %v", err)
	}
	if _, err := keyutil.ParsePrivateKeyPEM(out); err != nil {
		t.Fatalf("the output must contain the private key: %v", err)
	}

	cert := certs[0]
	if cert.Subject.CommonName != "system:node:node-1" || len(cert.Subject.Organization) != 1 || cert.Subject.Organization[0] != "system:nodes" {
		t.Errorf("unexpected subject %v", cert.Subject)
	}

	verify := func(caPEM []byte) error {
		pool := x509.NewCertPool()
		pool.AppendCertsFromPEM(caPEM)
		_, err := cert.Verify(x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})

		return err
	}

	if err := verify(newCA); err != nil {
		t.Errorf("certificate must verify against the new CA: %v", err)
	}
	if err := verify(bundle); err != nil {
		t.Errorf("certificate must verify against the bundle: %v", err)
	}
	if err := verify(oldCA); err == nil {
		t.Error("certificate must not verify against the old CA")
	}
}

func TestRotationPaths(t *testing.T) {
	if got := RotationOldPath("/etc/kubernetes/pki/etcd/ca.key"); got != "/etc/kubernetes/pki/rotation/old/etcd/ca.key" {
		t.Errorf("RotationOldPath() = %q", got)
	}
	if got := RotationNewPath(KubernetesCACertPath); got != "/etc/kubernetes/pki/rotation/new/ca.crt" {
		t.Errorf("RotationNewPath() = %q", got)
	}
	if _, err := ParseRotationTrack("bogus"); err == nil {
		t.Error("ParseRotationTrack() must reject unknown tracks")
	}
}
