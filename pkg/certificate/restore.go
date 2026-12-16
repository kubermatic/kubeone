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
	"errors"
	"fmt"
	"strings"

	"k8c.io/kubeone/pkg/fail"

	certutil "k8s.io/client-go/util/cert"
	"k8s.io/client-go/util/keyutil"
)

// RestoreMaterial is the PKI that `kubeone certificates ca-restore` puts back, read from a backup.
type RestoreMaterial struct {
	// Original holds the PKI files from before the rotation, keyed by their live path.
	Original map[string][]byte
	// Rotated holds the new material of the rotation during which the backup was written, keyed by live path. It
	// only has the tracks the rotation replaced, and is empty for backups written outside of a rotation.
	Rotated map[string][]byte
}

// RestoreMaterialFromBackup extracts the PKI to restore from the files of a backup archive, keyed by their name in the
// archive (see configupload.Configuration.Backup). For every track, the original material is the rotation's old copy
// if the backup has one, and the live files otherwise. Every original CA must be a single certificate that matches
// its key, and the original SA public key must match the SA private key.
func RestoreMaterialFromBackup(files map[string][]byte) (*RestoreMaterial, error) {
	inArchive := func(livePath string) string {
		return strings.TrimPrefix(livePath, "/")
	}

	m := &RestoreMaterial{Original: map[string][]byte{}, Rotated: map[string][]byte{}}

	for _, track := range AllRotationTracks() {
		trust, key, fromOld := files[inArchive(RotationOldPath(track.TrustFile()))], files[inArchive(RotationOldPath(track.SigningFile()))], true
		if trust == nil || key == nil {
			trust, key, fromOld = files[inArchive(track.TrustFile())], files[inArchive(track.SigningFile())], false
		}
		if trust == nil || key == nil {
			return nil, fail.ConfigValidation(fmt.Errorf("the backup has no %s material (%s, %s)", track, track.TrustFile(), track.SigningFile()))
		}

		if err := validateTrackMaterial(track, trust, key); err != nil {
			source := "live"
			if fromOld {
				source = "old"
			}

			return nil, fail.ConfigValidation(fmt.Errorf("%s material (%s copy) in the backup can't be restored: %w", track, source, err))
		}

		m.Original[track.TrustFile()] = trust
		m.Original[track.SigningFile()] = key

		newTrust, newKey := files[inArchive(RotationNewPath(track.TrustFile()))], files[inArchive(RotationNewPath(track.SigningFile()))]
		if newTrust != nil && newKey != nil {
			m.Rotated[track.TrustFile()] = newTrust
			m.Rotated[track.SigningFile()] = newKey
		}
	}

	return m, nil
}

// validateTrackMaterial checks that the trust file holds exactly one certificate (or public key) and that it belongs
// to the private key.
func validateTrackMaterial(track RotationTrack, trust, keyPEM []byte) error {
	keyAny, err := keyutil.ParsePrivateKeyPEM(keyPEM)
	if err != nil {
		return fmt.Errorf("parsing %s: %w", track.SigningFile(), err)
	}
	key, ok := keyAny.(crypto.Signer)
	if !ok {
		return fmt.Errorf("unsupported key type %T in %s", keyAny, track.SigningFile())
	}

	var pub crypto.PublicKey
	if track.IsCA() {
		certs, err := certutil.ParseCertsPEM(trust)
		if err != nil {
			return fmt.Errorf("parsing %s: %w", track.TrustFile(), err)
		}
		if len(certs) != 1 {
			return fmt.Errorf("%s holds %d certificates, want exactly one", track.TrustFile(), len(certs))
		}
		pub = certs[0].PublicKey
	} else {
		keys, err := keyutil.ParsePublicKeysPEM(trust)
		if err != nil {
			return fmt.Errorf("parsing %s: %w", track.TrustFile(), err)
		}
		if len(keys) != 1 {
			return fmt.Errorf("%s holds %d public keys, want exactly one", track.TrustFile(), len(keys))
		}
		pub = keys[0]
	}

	eq, ok := pub.(interface{ Equal(x crypto.PublicKey) bool })
	if !ok || !eq.Equal(key.Public()) {
		return fmt.Errorf("%s does not belong to %s", track.TrustFile(), track.SigningFile())
	}

	return nil
}

// ChangedTracks returns the tracks whose live files differ from the original material.
func (m *RestoreMaterial) ChangedTracks(live map[string][]byte) []RotationTrack {
	var changed []RotationTrack

	for _, track := range AllRotationTracks() {
		for _, f := range track.Files() {
			if !bytes.Equal(live[f], m.Original[f]) {
				changed = append(changed, track)

				break
			}
		}
	}

	return changed
}

// CheckBelongsToCluster checks that the backup was written for the cluster whose live ca.crt is given: the live
// bundle must contain the original CA of the backup or, once the rotation was finalized, its new CA.
func (m *RestoreMaterial) CheckBelongsToCluster(liveCAPEM []byte) error {
	live, err := certutil.ParseCertsPEM(liveCAPEM)
	if err != nil {
		return fail.Runtime(err, "parsing the live %s", KubernetesCACertPath)
	}

	for _, candidate := range [][]byte{m.Original[KubernetesCACertPath], m.Rotated[KubernetesCACertPath]} {
		if candidate == nil {
			continue
		}

		certs, err := certutil.ParseCertsPEM(candidate)
		if err != nil {
			continue
		}

		for _, l := range live {
			if bytes.Equal(l.Raw, certs[0].Raw) {
				return nil
			}
		}
	}

	return errors.New("the live cluster CA is neither the original nor the new CA of the backup, the backup was probably written for another cluster")
}

// CurrentTrackMaterial returns the entry of the live trust file that belongs to the live signing key of the track: the
// CA certificate or SA public key that is in use now, as a single PEM entry.
func CurrentTrackMaterial(track RotationTrack, liveTrust, liveKeyPEM []byte) ([]byte, error) {
	keyAny, err := keyutil.ParsePrivateKeyPEM(liveKeyPEM)
	if err != nil {
		return nil, fail.Runtime(err, "parsing %s", track.SigningFile())
	}
	key, ok := keyAny.(crypto.Signer)
	if !ok {
		return nil, fail.RuntimeError{Op: "parsing " + track.SigningFile(), Err: fmt.Errorf("unsupported key type %T", keyAny)}
	}

	matches := func(pub crypto.PublicKey) bool {
		eq, ok := pub.(interface{ Equal(x crypto.PublicKey) bool })

		return ok && eq.Equal(key.Public())
	}

	if track.IsCA() {
		certs, err := certutil.ParseCertsPEM(liveTrust)
		if err != nil {
			return nil, fail.Runtime(err, "parsing %s", track.TrustFile())
		}
		for _, c := range certs {
			if matches(c.PublicKey) {
				return encodeCertPEM(c), nil
			}
		}
	} else {
		keys, err := keyutil.ParsePublicKeysPEM(liveTrust)
		if err != nil {
			return nil, fail.Runtime(err, "parsing %s", track.TrustFile())
		}
		for _, k := range keys {
			if matches(k) {
				return EncodePublicKeyPEM(k)
			}
		}
	}

	return nil, fail.RuntimeError{
		Op:  "finding the current " + string(track) + " material",
		Err: fmt.Errorf("%s holds no entry for the key in %s", track.TrustFile(), track.SigningFile()),
	}
}

// TrustContains reports whether the trust file of the track contains the first certificate (or public key) of item.
func TrustContains(track RotationTrack, trustFile, item []byte) bool {
	if track.IsCA() {
		bundle, err := BundleCertificates(trustFile, item)
		if err != nil {
			return false
		}

		return SameCertificates(bundle, trustFile)
	}

	bundle, err := BundlePublicKeys(trustFile, item)
	if err != nil {
		return false
	}

	before, err := BundlePublicKeys(trustFile)

	return err == nil && bytes.Equal(before, bundle)
}
