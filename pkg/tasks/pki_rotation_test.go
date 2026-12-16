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
	"crypto/tls"
	"encoding/pem"
	"testing"
	"time"

	kubeadmv1beta4 "k8c.io/kubeone/pkg/apis/kubeadm/v1beta4"
	"k8c.io/kubeone/pkg/certificate"
	clusterv1alpha1 "k8c.io/machine-controller/sdk/apis/cluster/v1alpha1"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	certutil "k8s.io/client-go/util/cert"
	"k8s.io/client-go/util/keyutil"
)

func testOldCAMaterial(t *testing.T) map[string][]byte {
	t.Helper()

	old := map[string][]byte{}

	for _, track := range certificate.AllRotationTracks() {
		key, err := certificate.NewPrivateKey()
		if err != nil {
			t.Fatal(err)
		}

		keyPEM, err := keyutil.MarshalPrivateKeyToPEM(key)
		if err != nil {
			t.Fatal(err)
		}
		old[track.SigningFile()] = keyPEM

		if !track.IsCA() {
			pubPEM, pubErr := certificate.EncodePublicKeyPEM(&key.PublicKey)
			if pubErr != nil {
				t.Fatal(pubErr)
			}
			old[track.TrustFile()] = pubPEM

			continue
		}

		cert, err := certutil.NewSelfSignedCACert(certutil.Config{CommonName: string(track)}, key)
		if err != nil {
			t.Fatal(err)
		}
		old[track.TrustFile()] = pem.EncodeToMemory(&pem.Block{Type: certutil.CertificateBlockType, Bytes: cert.Raw})
	}

	return old
}

// kube-controller-manager rejects a --cluster-signing-cert-file with more than one certificate, so the signer files of
// every stage must hold exactly one certificate matching the key that signs in that stage.
func TestControllerManagerSigningFilesHoldSingleCertificate(t *testing.T) {
	old := testOldCAMaterial(t)

	current, err := certificate.GenerateRotationMaterial(old, certificate.AllRotationTracks(), 24*time.Hour, "")
	if err != nil {
		t.Fatal(err)
	}

	// the rotation directory holds the old and new material as written by prepare
	rotationDir := map[string][]byte{}
	for _, f := range []string{certificate.KubernetesCACertPath, certificate.KubernetesCAKeyPath} {
		rotationDir[certificate.RotationOldPath(f)] = old[f]
		rotationDir[certificate.RotationNewPath(f)] = current[f]
	}

	onDisk := func(desired map[string][]byte, file string) []byte {
		if buf, ok := rotationDir[file]; ok {
			return buf
		}

		return desired[file]
	}

	stages := map[string]certificate.RotationStage{
		"trust-both": certificate.RotationStageTrustBoth,
		"switched":   certificate.RotationStageSwitched,
		"final":      certificate.RotationStageFinal,
		"reverted":   certificate.RotationStageReverted,
	}

	for name, stage := range stages {
		t.Run(name, func(t *testing.T) {
			desired, err := certificate.DesiredRotationFiles(old, current, certificate.AllRotationTracks(), stage)
			if err != nil {
				t.Fatal(err)
			}

			certFile, keyFile, _ := controllerManagerSigningFiles(stage)
			certPEM, keyPEM := onDisk(desired, certFile), onDisk(desired, keyFile)

			certs, err := certutil.ParseCertsPEM(certPEM)
			if err != nil {
				t.Fatal(err)
			}
			if len(certs) != 1 {
				t.Fatalf("%s holds %d certificates, want 1", certFile, len(certs))
			}

			if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
				t.Fatalf("%s does not match %s: %v", certFile, keyFile, err)
			}

			if keyFile != certificate.KubernetesCAKeyPath && string(keyPEM) != string(desired[certificate.KubernetesCAKeyPath]) {
				t.Errorf("signer key %s differs from ca.key of the stage", keyFile)
			}
		})
	}
}

func TestPKIRotationStatusRoundTripEncryptionAlgorithm(t *testing.T) {
	for _, alg := range []kubeadmv1beta4.EncryptionAlgorithmType{"", kubeadmv1beta4.EncryptionAlgorithmECDSAP384} {
		st := &PKIRotationStatus{
			Phase:               PKIRotationPhasePrepare,
			Tracks:              certificate.AllRotationTracks(),
			EncryptionAlgorithm: alg,
			Fingerprints:        map[certificate.RotationTrack]string{},
		}

		got, err := pkiRotationStatusFromConfigMap(&corev1.ConfigMap{Data: st.configMapData()})
		if err != nil {
			t.Fatalf("pkiRotationStatusFromConfigMap() error = %v", err)
		}
		if got.EncryptionAlgorithm != alg {
			t.Errorf("EncryptionAlgorithm = %q, want %q", got.EncryptionAlgorithm, alg)
		}
	}
}

func TestMachinesNotRolledBy(t *testing.T) {
	const (
		rollout    = "trust-both-20261216T135426Z"
		oldRollout = "trust-both-20250101T000000Z"
	)

	controller := func(kind, name string) []metav1.OwnerReference {
		return []metav1.OwnerReference{{Kind: kind, Name: name, Controller: new(true)}}
	}

	md := func(name, value string) clusterv1alpha1.MachineDeployment {
		d := clusterv1alpha1.MachineDeployment{ObjectMeta: metav1.ObjectMeta{Name: name}}
		if value != "" {
			d.Spec.Template.Annotations = map[string]string{pkiRotationAnnotation: value}
		}

		return d
	}

	ms := func(name, mdName string) clusterv1alpha1.MachineSet {
		return clusterv1alpha1.MachineSet{ObjectMeta: metav1.ObjectMeta{Name: name, OwnerReferences: controller("MachineDeployment", mdName)}}
	}

	machine := func(name, msName, value string, deleting bool) clusterv1alpha1.Machine {
		m := clusterv1alpha1.Machine{Name: name}
		if msName != "" {
			m.OwnerReferences = controller("MachineSet", msName)
		}
		if value != "" {
			m.Annotations = map[string]string{pkiRotationAnnotation: value}
		}
		if deleting {
			m.DeletionTimestamp = &metav1.Time{Time: time.Now()}
		}

		return m
	}

	mds := []clusterv1alpha1.MachineDeployment{md("md-a", rollout), md("md-b", rollout), md("md-unrolled", "")}
	mss := []clusterv1alpha1.MachineSet{ms("md-a-new", "md-a"), ms("md-a-old", "md-a"), ms("md-b-new", "md-b"), ms("md-unrolled-1", "md-unrolled")}

	tests := []struct {
		name    string
		phase   PKIRotationPhase
		machine clusterv1alpha1.Machine
		stale   bool
	}{
		{name: "new revision", phase: PKIRotationPhaseTrustBoth, machine: machine("a-1", "md-a-new", rollout, false)},
		{name: "old revision", phase: PKIRotationPhaseTrustBoth, machine: machine("a-2", "md-a-old", "", false), stale: true},
		{name: "earlier rotation", phase: PKIRotationPhaseTrustBoth, machine: machine("a-3", "md-a-old", oldRollout, false), stale: true},
		{name: "old revision being deleted", phase: PKIRotationPhaseTrustBoth, machine: machine("a-4", "md-a-old", "", true)},
		{name: "MachineDeployment not rolled", phase: PKIRotationPhaseTrustBoth, machine: machine("u-1", "md-unrolled-1", "", false), stale: true},
		{name: "rolled by another phase", phase: PKIRotationPhaseAbortRevertSigner, machine: machine("b-1", "md-b-new", rollout, false), stale: true},
		{name: "standalone machine", phase: PKIRotationPhaseTrustBoth, machine: machine("standalone", "", "", false), stale: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stale := machinesNotRolledBy(tc.phase, mds, mss, []clusterv1alpha1.Machine{tc.machine})
			if got := len(stale) == 1; got != tc.stale {
				t.Errorf("machinesNotRolledBy() = %v, want stale %v", stale, tc.stale)
			}
		})
	}
}
