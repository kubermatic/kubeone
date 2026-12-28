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

// Upstream PR https://github.com/kubernetes/kubernetes/pull/73198 moved few
// functions from "k8s.io/client-go/util/cert" to
// "k8s.io/kubernetes/cmd/kubeadm/app/util/pkiutil".
//
// to avoid importing "k8s.io/kubernetes" those functions are copied over here.

package certificate

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math"
	"math/big"
	"time"

	"github.com/pkg/errors"

	kubeadmv1beta4 "k8c.io/kubeone/pkg/apis/kubeadm/v1beta4"
	"k8c.io/kubeone/pkg/fail"

	certutil "k8s.io/client-go/util/cert"
)

const (
	// PrivateKeyBlockType is a possible value for pem.Block.Type.
	PrivateKeyBlockType = "PRIVATE KEY"
	// PublicKeyBlockType is a possible value for pem.Block.Type.
	PublicKeyBlockType = "PUBLIC KEY"
	// CertificateBlockType is a possible value for pem.Block.Type.
	CertificateBlockType = "CERTIFICATE"
	// RSAPrivateKeyBlockType is a possible value for pem.Block.Type.
	RSAPrivateKeyBlockType = "RSA PRIVATE KEY"
	// ECPrivateKeyBlockType is a possible value for pem.Block.Type.
	ECPrivateKeyBlockType = "EC PRIVATE KEY"
	duration365d          = time.Hour * 24 * 365
)

// encodeCertPEM returns PEM-encoded certificate data
func encodeCertPEM(cert *x509.Certificate) []byte {
	block := pem.Block{
		Type:  CertificateBlockType,
		Bytes: cert.Raw,
	}

	return pem.EncodeToMemory(&block)
}

// EncodePublicKeyPEM returns PEM-encoded public data
func EncodePublicKeyPEM(key crypto.PublicKey) ([]byte, error) {
	der, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		return []byte{}, err
	}
	block := pem.Block{
		Type:  PublicKeyBlockType,
		Bytes: der,
	}

	return pem.EncodeToMemory(&block), nil
}

// encodePrivateKeyPEM returns PEM-encoded private key data
func encodePrivateKeyPEM(key *ecdsa.PrivateKey) ([]byte, error) {
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, fail.Runtime(err, "marshalling ECDSA private key")
	}

	block := pem.Block{
		Type:  ECPrivateKeyBlockType,
		Bytes: der,
	}

	return pem.EncodeToMemory(&block), nil
}

// NewPrivateKey creates an ECDSA private key on the NIST P-384 curve
func NewPrivateKey() (*ecdsa.PrivateKey, error) {
	key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)

	return key, fail.Runtime(err, "generating ECDSA P-384 private key")
}

// EncryptionAlgorithms returns every encryption algorithm kubeadm supports.
func EncryptionAlgorithms() []kubeadmv1beta4.EncryptionAlgorithmType {
	return []kubeadmv1beta4.EncryptionAlgorithmType{
		kubeadmv1beta4.EncryptionAlgorithmRSA2048,
		kubeadmv1beta4.EncryptionAlgorithmRSA3072,
		kubeadmv1beta4.EncryptionAlgorithmRSA4096,
		kubeadmv1beta4.EncryptionAlgorithmECDSAP256,
		kubeadmv1beta4.EncryptionAlgorithmECDSAP384,
	}
}

// EncryptionAlgorithmFromPublicKey returns the kubeadm encryption algorithm of the given public key. It fails for keys
// that kubeadm can't generate.
func EncryptionAlgorithmFromPublicKey(pub crypto.PublicKey) (kubeadmv1beta4.EncryptionAlgorithmType, error) {
	switch k := pub.(type) {
	case *rsa.PublicKey:
		switch k.N.BitLen() {
		case 2048:
			return kubeadmv1beta4.EncryptionAlgorithmRSA2048, nil
		case 3072:
			return kubeadmv1beta4.EncryptionAlgorithmRSA3072, nil
		case 4096:
			return kubeadmv1beta4.EncryptionAlgorithmRSA4096, nil
		}

		return "", fmt.Errorf("unsupported RSA key size %d", k.N.BitLen())
	case *ecdsa.PublicKey:
		switch k.Curve {
		case elliptic.P256():
			return kubeadmv1beta4.EncryptionAlgorithmECDSAP256, nil
		case elliptic.P384():
			return kubeadmv1beta4.EncryptionAlgorithmECDSAP384, nil
		}

		return "", fmt.Errorf("unsupported ECDSA curve %s", k.Curve.Params().Name)
	default:
		return "", fmt.Errorf("unsupported public key type %T", pub)
	}
}

// EncryptionAlgorithmFromCertPEM returns the kubeadm encryption algorithm of the first certificate in the PEM data,
// which is the active signer of a CA bundle.
func EncryptionAlgorithmFromCertPEM(pemData []byte) (kubeadmv1beta4.EncryptionAlgorithmType, error) {
	certs, err := certutil.ParseCertsPEM(pemData)
	if err != nil {
		return "", err
	}

	return EncryptionAlgorithmFromPublicKey(certs[0].PublicKey)
}

// NewPrivateKeyWithAlgorithm creates a private key for the given kubeadm encryption algorithm. An empty algorithm
// means RSA-2048, the kubeadm default.
func NewPrivateKeyWithAlgorithm(alg kubeadmv1beta4.EncryptionAlgorithmType) (crypto.Signer, error) {
	var (
		key crypto.Signer
		err error
	)

	switch alg {
	case "", kubeadmv1beta4.EncryptionAlgorithmRSA2048:
		key, err = rsa.GenerateKey(rand.Reader, 2048)
	case kubeadmv1beta4.EncryptionAlgorithmRSA3072:
		key, err = rsa.GenerateKey(rand.Reader, 3072)
	case kubeadmv1beta4.EncryptionAlgorithmRSA4096:
		key, err = rsa.GenerateKey(rand.Reader, 4096)
	case kubeadmv1beta4.EncryptionAlgorithmECDSAP256:
		key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	case kubeadmv1beta4.EncryptionAlgorithmECDSAP384:
		key, err = ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	default:
		return nil, fail.RuntimeError{Op: "generating private key", Err: fmt.Errorf("unsupported encryption algorithm %q", alg)}
	}

	if err != nil {
		return nil, fail.Runtime(err, "generating %s private key", alg)
	}

	return key, nil
}

// NewSignedCert creates a signed certificate using the given CA certificate and key
func NewSignedCert(cfg *certutil.Config, key crypto.Signer, caCert *x509.Certificate, caKey crypto.Signer, notAfter time.Time) (*x509.Certificate, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).SetInt64(math.MaxInt64))
	if err != nil {
		return nil, fail.Runtime(err, "generating random int")
	}

	if len(cfg.CommonName) == 0 {
		return nil, fail.RuntimeError{
			Op:  "checking requested CommonName",
			Err: errors.New("must specify a CommonName"),
		}
	}

	if len(cfg.Usages) == 0 {
		return nil, fail.RuntimeError{
			Op:  "checking certificate ExtKeyUsage",
			Err: errors.New("must specify at least one ExtKeyUsage"),
		}
	}

	notBefore := cfg.NotBefore.UTC()
	if notBefore.IsZero() {
		notBefore = time.Now().UTC()
	}

	// KeyEncipherment only makes sense for RSA keys, ECDSA keys can only sign.
	keyUsage := x509.KeyUsageDigitalSignature
	if _, isRSA := key.Public().(*rsa.PublicKey); isRSA {
		keyUsage |= x509.KeyUsageKeyEncipherment
	}

	certTmpl := x509.Certificate{
		Subject: pkix.Name{
			CommonName:   cfg.CommonName,
			Organization: cfg.Organization,
		},
		DNSNames:     cfg.AltNames.DNSNames,
		IPAddresses:  cfg.AltNames.IPs,
		SerialNumber: serial,
		NotBefore:    notBefore,
		NotAfter:     notAfter.UTC(),
		KeyUsage:     keyUsage,
		ExtKeyUsage:  cfg.Usages,
	}

	certDERBytes, err := x509.CreateCertificate(rand.Reader, &certTmpl, caCert, key.Public(), caKey)
	if err != nil {
		return nil, fail.Runtime(err, "creating ASN.1 DER x509 certificate")
	}

	cert, err := x509.ParseCertificate(certDERBytes)

	return cert, fail.Runtime(err, "parsing ASN.1 DEP x509 certificate")
}
