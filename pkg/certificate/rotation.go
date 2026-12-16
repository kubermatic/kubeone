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
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math"
	"math/big"
	"path"
	"strings"
	"time"

	kubeadmv1beta4 "k8c.io/kubeone/pkg/apis/kubeadm/v1beta4"
	"k8c.io/kubeone/pkg/fail"

	"k8s.io/client-go/tools/clientcmd"
	certutil "k8s.io/client-go/util/cert"
	"k8s.io/client-go/util/keyutil"
)

// RotationTrack is a piece of trust material that the PKI rotation can replace.
type RotationTrack string

const (
	RotationTrackCA           RotationTrack = "ca"
	RotationTrackFrontProxyCA RotationTrack = "front-proxy-ca"
	RotationTrackEtcdCA       RotationTrack = "etcd-ca"
	RotationTrackSAKey        RotationTrack = "sa-key"
)

// RotationStage describes which material is trusted and which is used for signing.
type RotationStage int

const (
	// RotationStageTrustBoth trusts old and new material and keeps signing with the old one.
	RotationStageTrustBoth RotationStage = iota
	// RotationStageSwitched trusts old and new material and signs with the new one.
	RotationStageSwitched
	// RotationStageFinal trusts and signs with the new material only.
	RotationStageFinal
	// RotationStageReverted trusts and signs with the old material only (abort).
	RotationStageReverted
)

const (
	kubernetesPKIDir = "/etc/kubernetes/pki"

	// RotationDir holds the old and new trust material while a rotation is in progress.
	RotationDir = kubernetesPKIDir + "/rotation"

	defaultCAValidity = duration365d * 10
)

// AllRotationTracks returns every rotation track in a stable order.
func AllRotationTracks() []RotationTrack {
	return []RotationTrack{
		RotationTrackCA,
		RotationTrackFrontProxyCA,
		RotationTrackEtcdCA,
		RotationTrackSAKey,
	}
}

// ParseRotationTrack validates a track name.
func ParseRotationTrack(name string) (RotationTrack, error) {
	for _, t := range AllRotationTracks() {
		if string(t) == name {
			return t, nil
		}
	}

	return "", fail.ConfigValidation(fmt.Errorf("unknown PKI rotation track %q", name))
}

// IsCA reports whether the track is a certificate authority (as opposed to the SA key pair).
func (t RotationTrack) IsCA() bool {
	return t != RotationTrackSAKey
}

// TrustFile is the file that carries the trusted material of the track: a CA certificate (bundle) or the SA public
// key(s).
func (t RotationTrack) TrustFile() string {
	switch t {
	case RotationTrackCA:
		return KubernetesCACertPath
	case RotationTrackFrontProxyCA:
		return kubernetesPKIDir + "/front-proxy-ca.crt"
	case RotationTrackEtcdCA:
		return kubernetesPKIDir + "/etcd/ca.crt"
	case RotationTrackSAKey:
		return kubernetesPKIDir + "/sa.pub"
	}

	return ""
}

// SigningFile is the private key of the track.
func (t RotationTrack) SigningFile() string {
	switch t {
	case RotationTrackCA:
		return KubernetesCAKeyPath
	case RotationTrackFrontProxyCA:
		return kubernetesPKIDir + "/front-proxy-ca.key"
	case RotationTrackEtcdCA:
		return kubernetesPKIDir + "/etcd/ca.key"
	case RotationTrackSAKey:
		return kubernetesPKIDir + "/sa.key"
	}

	return ""
}

// Files returns the trust and signing file of the track.
func (t RotationTrack) Files() []string {
	return []string{t.TrustFile(), t.SigningFile()}
}

// RotationOldPath returns where the old copy of a PKI file is kept during the rotation.
func RotationOldPath(pkiFile string) string {
	return rotationPath("old", pkiFile)
}

// RotationNewPath returns where the new copy of a PKI file is kept during the rotation.
func RotationNewPath(pkiFile string) string {
	return rotationPath("new", pkiFile)
}

func rotationPath(kind, pkiFile string) string {
	return path.Join(RotationDir, kind, strings.TrimPrefix(pkiFile, kubernetesPKIDir+"/"))
}

// GenerateRotationMaterial creates new trust material for the given tracks. old holds the current PKI files, keyed by
// their path (see RotationTrack.Files). The new keys use alg, or the same key algorithm and size as the old ones when
// alg is empty. The new CAs copy the subject of the old CAs. The result is keyed the same way as old.
func GenerateRotationMaterial(old map[string][]byte, tracks []RotationTrack, caValidity time.Duration, alg kubeadmv1beta4.EncryptionAlgorithmType) (map[string][]byte, error) {
	if caValidity <= 0 {
		caValidity = defaultCAValidity
	}

	result := map[string][]byte{}

	for _, track := range tracks {
		oldKeyPEM, ok := old[track.SigningFile()]
		if !ok {
			return nil, fail.RuntimeError{Op: "generating new PKI material", Err: fmt.Errorf("%s not found", track.SigningFile())}
		}

		oldKey, err := keyutil.ParsePrivateKeyPEM(oldKeyPEM)
		if err != nil {
			return nil, fail.Runtime(err, "parsing %s", track.SigningFile())
		}

		var newKey crypto.Signer
		if alg == "" {
			newKey, err = newKeyLike(oldKey)
		} else {
			newKey, err = NewPrivateKeyWithAlgorithm(alg)
		}
		if err != nil {
			return nil, fail.Runtime(err, "generating key for %s", track)
		}

		newKeyPEM, err := keyutil.MarshalPrivateKeyToPEM(newKey)
		if err != nil {
			return nil, fail.Runtime(err, "encoding key for %s", track)
		}

		result[track.SigningFile()] = newKeyPEM

		if !track.IsCA() {
			pubPEM, pubErr := encodePublicKeyPEM(newKey.Public())
			if pubErr != nil {
				return nil, fail.Runtime(pubErr, "encoding public key for %s", track)
			}
			result[track.TrustFile()] = pubPEM

			continue
		}

		oldCerts, err := certutil.ParseCertsPEM(old[track.TrustFile()])
		if err != nil {
			return nil, fail.Runtime(err, "parsing %s", track.TrustFile())
		}

		caCert, err := newSelfSignedCA(oldCerts[0], newKey, caValidity)
		if err != nil {
			return nil, fail.Runtime(err, "generating CA certificate for %s", track)
		}
		result[track.TrustFile()] = encodeCertPEM(caCert)
	}

	return result, nil
}

func newKeyLike(key any) (crypto.Signer, error) {
	switch k := key.(type) {
	case *rsa.PrivateKey:
		return rsa.GenerateKey(rand.Reader, k.N.BitLen())
	case *ecdsa.PrivateKey:
		return ecdsa.GenerateKey(k.Curve, rand.Reader)
	default:
		return nil, fmt.Errorf("unsupported private key type %T", key)
	}
}

func newSelfSignedCA(template *x509.Certificate, key crypto.Signer, validity time.Duration) (*x509.Certificate, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).SetInt64(math.MaxInt64))
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	tmpl := x509.Certificate{
		SerialNumber:          serial,
		Subject:               template.Subject,
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.Add(validity),
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}

	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, key.Public(), key)
	if err != nil {
		return nil, err
	}

	return x509.ParseCertificate(der)
}

func encodePublicKeyPEM(pub crypto.PublicKey) ([]byte, error) {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return nil, err
	}

	return pem.EncodeToMemory(&pem.Block{Type: PublicKeyBlockType, Bytes: der}), nil
}

// DesiredRotationFiles returns the contents of the PKI files of the given tracks for a rotation stage. Signing files
// hold a single key; trust files hold the trusted certificates or public keys, the active signer first. kubeadm signs
// with the first certificate of a CA file, so the order matters. kube-controller-manager rejects a signing
// certificate file with more than one certificate, so its signer must point at the single-certificate copies in
// RotationDir while ca.crt is a bundle.
func DesiredRotationFiles(old, current map[string][]byte, tracks []RotationTrack, stage RotationStage) (map[string][]byte, error) {
	result := map[string][]byte{}

	for _, track := range tracks {
		oldTrust, newTrust := old[track.TrustFile()], current[track.TrustFile()]
		oldKey, newKey := old[track.SigningFile()], current[track.SigningFile()]

		for _, f := range [][]byte{oldTrust, newTrust, oldKey, newKey} {
			if len(f) == 0 {
				return nil, fail.RuntimeError{Op: "computing PKI files", Err: fmt.Errorf("missing material for %s", track)}
			}
		}

		var (
			trust [][]byte
			key   []byte
		)

		switch stage {
		case RotationStageTrustBoth:
			trust, key = [][]byte{oldTrust, newTrust}, oldKey
		case RotationStageSwitched:
			trust, key = [][]byte{newTrust, oldTrust}, newKey
		case RotationStageFinal:
			trust, key = [][]byte{newTrust}, newKey
		case RotationStageReverted:
			trust, key = [][]byte{oldTrust}, oldKey
		default:
			return nil, fail.RuntimeError{Op: "computing PKI files", Err: fmt.Errorf("unknown stage %d", stage)}
		}

		var (
			trustFile []byte
			err       error
		)
		if track.IsCA() {
			trustFile, err = BundleCertificates(trust...)
		} else {
			trustFile, err = BundlePublicKeys(trust...)
		}
		if err != nil {
			return nil, fail.Runtime(err, "bundling %s", track.TrustFile())
		}

		result[track.TrustFile()] = trustFile
		result[track.SigningFile()] = key
	}

	return result, nil
}

// BundleCertificates concatenates the certificates from the given PEM files, keeping the order and dropping
// duplicates.
func BundleCertificates(pems ...[]byte) ([]byte, error) {
	var (
		buf  bytes.Buffer
		seen = map[string]bool{}
	)

	for _, p := range pems {
		certs, err := certutil.ParseCertsPEM(p)
		if err != nil {
			return nil, err
		}

		for _, c := range certs {
			if seen[string(c.Raw)] {
				continue
			}
			seen[string(c.Raw)] = true
			buf.Write(encodeCertPEM(c))
		}
	}

	return buf.Bytes(), nil
}

// BundlePublicKeys concatenates the public keys from the given PEM files, keeping the order and dropping duplicates.
func BundlePublicKeys(pems ...[]byte) ([]byte, error) {
	var (
		buf  bytes.Buffer
		seen = map[string]bool{}
	)

	for _, p := range pems {
		keys, err := keyutil.ParsePublicKeysPEM(p)
		if err != nil {
			return nil, err
		}

		for _, k := range keys {
			der, err := x509.MarshalPKIXPublicKey(k)
			if err != nil {
				return nil, err
			}
			if seen[string(der)] {
				continue
			}
			seen[string(der)] = true
			buf.Write(pem.EncodeToMemory(&pem.Block{Type: PublicKeyBlockType, Bytes: der}))
		}
	}

	return buf.Bytes(), nil
}

// SameCertificates reports whether both PEM inputs contain the same set of certificates, ignoring order.
func SameCertificates(a, b []byte) bool {
	ac, err := certutil.ParseCertsPEM(a)
	if err != nil {
		return false
	}
	bc, err := certutil.ParseCertsPEM(b)
	if err != nil {
		return false
	}

	set := map[string]bool{}
	for _, c := range ac {
		set[string(c.Raw)] = true
	}

	other := map[string]bool{}
	for _, c := range bc {
		if !set[string(c.Raw)] {
			return false
		}
		other[string(c.Raw)] = true
	}

	return len(set) == len(other)
}

// Fingerprint returns the SHA-256 fingerprint of the first certificate (or public key) in the PEM input.
func Fingerprint(pemData []byte) string {
	block, _ := pem.Decode(pemData)
	if block == nil {
		return ""
	}
	sum := sha256.Sum256(block.Bytes)

	return hex.EncodeToString(sum[:])
}

// PatchKubeconfigCA replaces the embedded CA data of every cluster in the kubeconfig that embeds one. Clusters that
// reference a CA file are left alone. It reports whether the kubeconfig changed.
func PatchKubeconfigCA(kubeconfig, caPEM []byte) ([]byte, bool, error) {
	cfg, err := clientcmd.Load(kubeconfig)
	if err != nil {
		return nil, false, fail.Runtime(err, "parsing kubeconfig")
	}

	changed := false
	for _, cluster := range cfg.Clusters {
		if len(cluster.CertificateAuthorityData) == 0 || bytes.Equal(cluster.CertificateAuthorityData, caPEM) {
			continue
		}
		cluster.CertificateAuthorityData = caPEM
		changed = true
	}

	if !changed {
		return kubeconfig, false, nil
	}

	out, err := clientcmd.Write(*cfg)
	if err != nil {
		return nil, false, fail.Runtime(err, "encoding kubeconfig")
	}

	return out, true, nil
}

// SetKubeconfigClientCertFile makes every user of the kubeconfig read its client certificate and key from the given
// file. It reports whether the kubeconfig changed.
func SetKubeconfigClientCertFile(kubeconfig []byte, certFile string) ([]byte, bool, error) {
	cfg, err := clientcmd.Load(kubeconfig)
	if err != nil {
		return nil, false, fail.Runtime(err, "parsing kubeconfig")
	}

	changed := false
	for _, authInfo := range cfg.AuthInfos {
		if authInfo.ClientCertificate == certFile && authInfo.ClientKey == certFile &&
			len(authInfo.ClientCertificateData) == 0 && len(authInfo.ClientKeyData) == 0 {
			continue
		}
		authInfo.ClientCertificate = certFile
		authInfo.ClientKey = certFile
		authInfo.ClientCertificateData = nil
		authInfo.ClientKeyData = nil
		changed = true
	}

	if !changed {
		return kubeconfig, false, nil
	}

	out, err := clientcmd.Write(*cfg)
	if err != nil {
		return nil, false, fail.Runtime(err, "encoding kubeconfig")
	}

	return out, true, nil
}

// NewKubeletClientCertificate issues a kubelet client certificate for the node, signed by the first certificate in
// caPEM. It returns the certificate and the private key in one PEM file, the format kubelet uses for
// kubelet-client-current.pem.
func NewKubeletClientCertificate(caPEM, caKeyPEM []byte, nodeName string, validity time.Duration) ([]byte, error) {
	caCerts, err := certutil.ParseCertsPEM(caPEM)
	if err != nil {
		return nil, fail.Runtime(err, "parsing CA certificate")
	}

	caKeyAny, err := keyutil.ParsePrivateKeyPEM(caKeyPEM)
	if err != nil {
		return nil, fail.Runtime(err, "parsing CA key")
	}

	caKey, ok := caKeyAny.(crypto.Signer)
	if !ok {
		return nil, fail.RuntimeError{Op: "parsing CA key", Err: fmt.Errorf("unsupported key type %T", caKeyAny)}
	}

	// the kubelet client key uses the same algorithm as the CA that signs it
	key, err := newKeyLike(caKey)
	if err != nil {
		return nil, fail.Runtime(err, "generating kubelet client key")
	}

	if validity <= 0 {
		validity = duration365d
	}

	cert, err := NewSignedCert(&certutil.Config{
		CommonName:   "system:node:" + nodeName,
		Organization: []string{"system:nodes"},
		Usages:       []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}, key, caCerts[0], caKey, time.Now().Add(validity))
	if err != nil {
		return nil, err
	}

	keyPEM, err := keyutil.MarshalPrivateKeyToPEM(key)
	if err != nil {
		return nil, fail.Runtime(err, "encoding kubelet client key")
	}

	return append(encodeCertPEM(cert), keyPEM...), nil
}
