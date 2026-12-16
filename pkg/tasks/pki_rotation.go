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
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"

	kubeadmv1beta4 "k8c.io/kubeone/pkg/apis/kubeadm/v1beta4"
	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/certificate"
	"k8c.io/kubeone/pkg/executor"
	"k8c.io/kubeone/pkg/fail"
	"k8c.io/kubeone/pkg/kubeconfig"
	"k8c.io/kubeone/pkg/state"

	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// PKIRotationPhase is a step of the cluster PKI rotation. Every `kubeone certificates rotate-ca` invocation runs one
// phase.
type PKIRotationPhase string

const (
	PKIRotationPhasePrepare           PKIRotationPhase = "prepare"
	PKIRotationPhaseTrustBoth         PKIRotationPhase = "trust-both"
	PKIRotationPhaseSwitchSigners     PKIRotationPhase = "switch-signers"
	PKIRotationPhaseFinalize          PKIRotationPhase = "finalize"
	PKIRotationPhaseAbortRevertSigner PKIRotationPhase = "abort-revert-signer"
	PKIRotationPhaseAbortFinish       PKIRotationPhase = "abort-finish"
	// PKIRotationPhaseRestore is recorded as in progress while `kubeone certificates ca-restore` restores the PKI from
	// a backup. It is never recorded as completed: the restore deletes the status when it is done.
	PKIRotationPhaseRestore PKIRotationPhase = "ca-restore"
)

const (
	pkiRotationConfigMapName = "kubeone-pki-rotation"

	pkiRotationKeyPhase             = "phase"
	pkiRotationKeyInProgress        = "inProgress"
	pkiRotationKeyTracks            = "tracks"
	pkiRotationKeyPreparedAt        = "preparedAt"
	pkiRotationKeyTrustBothAt       = "trustBothAt"
	pkiRotationKeyRootCAPublishedAt = "rootCAPublishedAt"
	pkiRotationKeySwitchedAt        = "switchedAt"
	pkiRotationKeyAbortStartedAt    = "abortStartedAt"
	pkiRotationKeyFingerprintPrefix = "fingerprint-"
	pkiRotationKeyEncryptionAlgo    = "encryptionAlgorithm"
)

// PKIRotationStatus is the progress of a PKI rotation, stored in the kube-system/kubeone-pki-rotation ConfigMap.
type PKIRotationStatus struct {
	// Phase is the last completed phase.
	Phase PKIRotationPhase
	// InProgress is the phase that was started but not completed, empty if none.
	InProgress PKIRotationPhase
	Tracks     []certificate.RotationTrack
	// EncryptionAlgorithm is the key algorithm of the new material, empty to keep the algorithm of the old material.
	EncryptionAlgorithm kubeadmv1beta4.EncryptionAlgorithmType

	PreparedAt        time.Time
	TrustBothAt       time.Time
	RootCAPublishedAt time.Time
	SwitchedAt        time.Time
	AbortStartedAt    time.Time

	Fingerprints map[certificate.RotationTrack]string
}

func (st *PKIRotationStatus) has(track certificate.RotationTrack) bool {
	return slices.Contains(st.Tracks, track)
}

func (st *PKIRotationStatus) caTracks() bool {
	return slices.ContainsFunc(st.Tracks, certificate.RotationTrack.IsCA)
}

// PKIRotationOptions are the user options of `kubeone certificates rotate-ca`.
type PKIRotationOptions struct {
	// Tracks are used only by the prepare phase; later phases use the tracks stored in the status.
	Tracks []certificate.RotationTrack
	// EncryptionAlgorithm is used only by the prepare phase; later phases use the algorithm stored in the status.
	// Empty keeps the key algorithm of the old material.
	EncryptionAlgorithm    kubeadmv1beta4.EncryptionAlgorithmType
	MinTokenAge            time.Duration
	RegenerateLegacyTokens bool
	RestartWorkloads       bool
	Force                  bool
	// Material, when set, replaces the rotation material stored on the leader. `kubeone certificates ca-restore` uses
	// it to run an abort with the material from a backup.
	Material *PKIRotationMaterial
}

// PKIRotationMaterial is the old and new material of a rotation, keyed by the live path of the PKI files.
type PKIRotationMaterial struct {
	Old map[string][]byte
	New map[string][]byte
}

// NextPKIRotationPhase returns the phase to run next. status is nil when no rotation is in progress.
func NextPKIRotationPhase(status *PKIRotationStatus, abort bool) (PKIRotationPhase, error) {
	if status == nil {
		if abort {
			return "", fail.ConfigValidation(errors.New("no PKI rotation is in progress, nothing to abort"))
		}

		return PKIRotationPhasePrepare, nil
	}

	isAbort := func(p PKIRotationPhase) bool {
		return p == PKIRotationPhaseAbortRevertSigner || p == PKIRotationPhaseAbortFinish
	}

	if status.InProgress == PKIRotationPhaseRestore {
		return "", fail.ConfigValidation(errors.New("a CA restore is in progress, re-run \"kubeone certificates ca-restore\" to finish it"))
	}

	if status.InProgress != "" {
		switch {
		case abort && isAbort(status.InProgress):
			return status.InProgress, nil
		case abort && status.InProgress == PKIRotationPhasePrepare:
			return PKIRotationPhaseAbortFinish, nil
		case abort && status.InProgress == PKIRotationPhaseTrustBoth:
			return PKIRotationPhaseAbortRevertSigner, nil
		case abort:
			return "", fail.ConfigValidation(fmt.Errorf("phase %q was started, the rotation can not be aborted anymore; re-run without --abort to resume it", status.InProgress))
		case isAbort(status.InProgress):
			return "", fail.ConfigValidation(fmt.Errorf("abort phase %q was started, re-run with --abort to resume it", status.InProgress))
		default:
			return status.InProgress, nil
		}
	}

	switch status.Phase {
	case PKIRotationPhasePrepare:
		if abort {
			return PKIRotationPhaseAbortFinish, nil
		}

		return PKIRotationPhaseTrustBoth, nil
	case PKIRotationPhaseTrustBoth:
		if abort {
			return PKIRotationPhaseAbortRevertSigner, nil
		}

		return PKIRotationPhaseSwitchSigners, nil
	case PKIRotationPhaseSwitchSigners:
		if abort {
			return "", fail.ConfigValidation(errors.New("signers were switched to the new material, the rotation can not be aborted anymore; run finalize"))
		}

		return PKIRotationPhaseFinalize, nil
	case PKIRotationPhaseAbortRevertSigner:
		if !abort {
			return "", fail.ConfigValidation(errors.New("an abort is in progress, re-run with --abort to finish it"))
		}

		return PKIRotationPhaseAbortFinish, nil
	case PKIRotationPhaseFinalize, PKIRotationPhaseAbortFinish, PKIRotationPhaseRestore:
		// never recorded: these phases delete the status when they complete
	}

	return "", fail.RuntimeError{Op: "determining PKI rotation phase", Err: fmt.Errorf("unknown phase %q", status.Phase)}
}

// LoadPKIRotationStatus reads the rotation status from the cluster. It returns nil if no rotation is in progress.
func LoadPKIRotationStatus(s *state.State) (*PKIRotationStatus, error) {
	cm := corev1.ConfigMap{}
	err := s.DynamicClient.Get(s.Context, client.ObjectKey{Namespace: metav1.NamespaceSystem, Name: pkiRotationConfigMapName}, &cm)
	if k8serrors.IsNotFound(err) {
		return nil, nil //nolint:nilnil
	}
	if err != nil {
		return nil, fail.KubeClient(err, "getting %s ConfigMap", pkiRotationConfigMapName)
	}

	return pkiRotationStatusFromConfigMap(&cm)
}

func pkiRotationStatusFromConfigMap(cm *corev1.ConfigMap) (*PKIRotationStatus, error) {
	st := &PKIRotationStatus{
		Phase:               PKIRotationPhase(cm.Data[pkiRotationKeyPhase]),
		InProgress:          PKIRotationPhase(cm.Data[pkiRotationKeyInProgress]),
		EncryptionAlgorithm: kubeadmv1beta4.EncryptionAlgorithmType(cm.Data[pkiRotationKeyEncryptionAlgo]),
		Fingerprints:        map[certificate.RotationTrack]string{},
	}

	for name := range strings.SplitSeq(cm.Data[pkiRotationKeyTracks], ",") {
		if name == "" {
			continue
		}
		track, err := certificate.ParseRotationTrack(name)
		if err != nil {
			return nil, err
		}
		st.Tracks = append(st.Tracks, track)
		st.Fingerprints[track] = cm.Data[pkiRotationKeyFingerprintPrefix+name]
	}

	for key, dst := range map[string]*time.Time{
		pkiRotationKeyPreparedAt:        &st.PreparedAt,
		pkiRotationKeyTrustBothAt:       &st.TrustBothAt,
		pkiRotationKeyRootCAPublishedAt: &st.RootCAPublishedAt,
		pkiRotationKeySwitchedAt:        &st.SwitchedAt,
		pkiRotationKeyAbortStartedAt:    &st.AbortStartedAt,
	} {
		if cm.Data[key] == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, cm.Data[key])
		if err != nil {
			return nil, fail.Runtime(err, "parsing %s in %s ConfigMap", key, pkiRotationConfigMapName)
		}
		*dst = t
	}

	return st, nil
}

func (st *PKIRotationStatus) configMapData() map[string]string {
	tracks := make([]string, 0, len(st.Tracks))
	for _, t := range st.Tracks {
		tracks = append(tracks, string(t))
	}

	data := map[string]string{
		pkiRotationKeyPhase:      string(st.Phase),
		pkiRotationKeyInProgress: string(st.InProgress),
		pkiRotationKeyTracks:     strings.Join(tracks, ","),
	}

	if st.EncryptionAlgorithm != "" {
		data[pkiRotationKeyEncryptionAlgo] = string(st.EncryptionAlgorithm)
	}

	for key, t := range map[string]time.Time{
		pkiRotationKeyPreparedAt:        st.PreparedAt,
		pkiRotationKeyTrustBothAt:       st.TrustBothAt,
		pkiRotationKeyRootCAPublishedAt: st.RootCAPublishedAt,
		pkiRotationKeySwitchedAt:        st.SwitchedAt,
		pkiRotationKeyAbortStartedAt:    st.AbortStartedAt,
	} {
		if !t.IsZero() {
			data[key] = t.UTC().Format(time.RFC3339)
		}
	}

	for track, fp := range st.Fingerprints {
		if fp != "" {
			data[pkiRotationKeyFingerprintPrefix+string(track)] = fp
		}
	}

	return data
}

func savePKIRotationStatus(s *state.State, st *PKIRotationStatus) error {
	cm := corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: metav1.NamespaceSystem,
			Name:      pkiRotationConfigMapName,
		},
	}

	existing := corev1.ConfigMap{}
	err := s.DynamicClient.Get(s.Context, client.ObjectKeyFromObject(&cm), &existing)
	switch {
	case k8serrors.IsNotFound(err):
		cm.Data = st.configMapData()

		return fail.KubeClient(s.DynamicClient.Create(s.Context, &cm), "creating %s ConfigMap", pkiRotationConfigMapName)
	case err != nil:
		return fail.KubeClient(err, "getting %s ConfigMap", pkiRotationConfigMapName)
	}

	existing.Data = st.configMapData()

	return fail.KubeClient(s.DynamicClient.Update(s.Context, &existing), "updating %s ConfigMap", pkiRotationConfigMapName)
}

func deletePKIRotationStatus(s *state.State) error {
	cm := corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: metav1.NamespaceSystem,
			Name:      pkiRotationConfigMapName,
		},
	}

	err := s.DynamicClient.Delete(s.Context, &cm)
	if k8serrors.IsNotFound(err) {
		return nil
	}

	return fail.KubeClient(err, "deleting %s ConfigMap", pkiRotationConfigMapName)
}

// pkiRotation carries the state shared by the tasks of one phase.
type pkiRotation struct {
	phase  PKIRotationPhase
	opts   PKIRotationOptions
	status *PKIRotationStatus

	// old and current hold the old and the new PKI files of the rotated tracks, keyed by their live path
	old     map[string][]byte
	current map[string][]byte
}

// WithPKIRotation returns the tasks of the given phase. status is nil when no rotation is in progress.
func WithPKIRotation(status *PKIRotationStatus, phase PKIRotationPhase, opts PKIRotationOptions) Tasks {
	if status == nil {
		status = &PKIRotationStatus{
			Tracks:              opts.Tracks,
			EncryptionAlgorithm: opts.EncryptionAlgorithm,
			Fingerprints:        map[certificate.RotationTrack]string{},
		}
	}

	r := &pkiRotation{
		phase:   phase,
		opts:    opts,
		status:  status,
		old:     map[string][]byte{},
		current: map[string][]byte{},
	}

	var phaseTasks Tasks

	switch phase {
	case PKIRotationPhasePrepare:
		phaseTasks = r.prepareTasks()
	case PKIRotationPhaseTrustBoth:
		phaseTasks = r.trustBothTasks()
	case PKIRotationPhaseSwitchSigners:
		phaseTasks = r.switchSignersTasks()
	case PKIRotationPhaseFinalize:
		phaseTasks = r.finalizeTasks()
	case PKIRotationPhaseAbortRevertSigner:
		phaseTasks = r.abortRevertSignerTasks()
	case PKIRotationPhaseAbortFinish:
		phaseTasks = r.abortFinishTasks()
	case PKIRotationPhaseRestore:
		// the restore has its own pipeline, see WithPKIRestore
	}

	tasks := Tasks{
		{Fn: r.markInProgress, Operation: "recording PKI rotation progress"},
	}

	if phase != PKIRotationPhasePrepare && (phase != PKIRotationPhaseAbortFinish || r.nodesTouched()) {
		tasks = tasks.append(
			Task{Fn: r.loadMaterial, Operation: "loading PKI rotation material"},
			Task{Fn: r.syncMaterial, Operation: "copying PKI rotation material to control plane nodes"},
		)
	}

	return tasks.append(phaseTasks...)
}

func (r *pkiRotation) markInProgress(s *state.State) error {
	r.status.InProgress = r.phase
	if r.phase == PKIRotationPhaseAbortRevertSigner && r.status.AbortStartedAt.IsZero() {
		r.status.AbortStartedAt = time.Now()
	}

	return savePKIRotationStatus(s, r.status)
}

func (r *pkiRotation) markCompleted(s *state.State) error {
	r.status.Phase = r.phase
	r.status.InProgress = ""

	switch r.phase {
	case PKIRotationPhasePrepare:
		r.status.PreparedAt = time.Now()
	case PKIRotationPhaseTrustBoth:
		r.status.TrustBothAt = time.Now()
	case PKIRotationPhaseSwitchSigners:
		r.status.SwitchedAt = time.Now()
	case PKIRotationPhaseFinalize, PKIRotationPhaseAbortRevertSigner, PKIRotationPhaseAbortFinish, PKIRotationPhaseRestore:
	}

	return savePKIRotationStatus(s, r.status)
}

func (r *pkiRotation) completedTask() Task {
	return Task{Fn: r.markCompleted, Operation: "recording PKI rotation progress"}
}

func (r *pkiRotation) hasCA() bool {
	return r.status.has(certificate.RotationTrackCA)
}

func (r *pkiRotation) restartsEtcd() bool {
	return r.status.has(certificate.RotationTrackEtcdCA)
}

func (r *pkiRotation) rollsMachineDeployments(s *state.State) bool {
	return r.hasCA() && s.Cluster.MachineController.Deploy
}

// desiredCA returns the contents of ca.crt for the stage.
func (r *pkiRotation) desiredCA(stage certificate.RotationStage) ([]byte, error) {
	files, err := certificate.DesiredRotationFiles(r.old, r.current, []certificate.RotationTrack{certificate.RotationTrackCA}, stage)
	if err != nil {
		return nil, err
	}

	return files[certificate.KubernetesCACertPath], nil
}

func (r *pkiRotation) trackFiles() []string {
	var files []string
	for _, t := range r.status.Tracks {
		files = append(files, t.Files()...)
	}

	return files
}

// prepare

func (r *pkiRotation) prepareTasks() Tasks {
	return Tasks{
		{Fn: r.generateMaterial, Operation: "generating new PKI material", Description: "generate new CAs / SA key for: " + r.tracksString()},
		{Fn: r.syncMaterial, Operation: "copying PKI rotation material to control plane nodes", Description: "store old and new material in " + certificate.RotationDir + " on control plane nodes"},
		{Fn: r.backup, Operation: "backing up PKI"},
		r.completedTask(),
	}
}

func (r *pkiRotation) tracksString() string {
	names := make([]string, 0, len(r.status.Tracks))
	for _, t := range r.status.Tracks {
		names = append(names, string(t))
	}

	return strings.Join(names, ", ")
}

func (r *pkiRotation) generateMaterial(s *state.State) error {
	return s.RunTaskOnLeader(func(s *state.State, _ *kubeoneapi.HostConfig, _ executor.Interface) error {
		sshfs := s.Runner.NewFS()

		for _, f := range r.trackFiles() {
			buf, err := fs.ReadFile(sshfs, f)
			if err != nil {
				return fail.SSH(err, "reading %s", f)
			}
			r.old[f] = buf
		}

		// Resuming an interrupted prepare must reuse the material that might already be on the nodes, as long as it
		// belongs to the live PKI (and is not a leftover of an earlier rotation).
		existingOld, okOld := readFiles(sshfs, r.trackFiles(), certificate.RotationOldPath)
		existingNew, okNew := readFiles(sshfs, r.trackFiles(), certificate.RotationNewPath)
		if okOld && okNew && sameFiles(existingOld, r.old) {
			s.Logger.Info("Reusing previously generated PKI rotation material...")
			r.current = existingNew
			r.recordFingerprints()

			return nil
		}

		var validity time.Duration
		if p := s.Cluster.CertificateAuthority.CACertificateValidityPeriod; p != nil {
			validity = p.Duration
		}

		generated, err := certificate.GenerateRotationMaterial(r.old, r.status.Tracks, validity, r.status.EncryptionAlgorithm)
		if err != nil {
			return err
		}
		r.current = generated
		r.recordFingerprints()

		return nil
	})
}

func (r *pkiRotation) recordFingerprints() {
	for _, t := range r.status.Tracks {
		r.status.Fingerprints[t] = certificate.Fingerprint(r.current[t.TrustFile()])
	}
}

func sameFiles(a, b map[string][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if !bytes.Equal(v, b[k]) {
			return false
		}
	}

	return true
}

// readFiles reads the files mapped through pathFn. It reports false if any of them is missing.
func readFiles(sshfs fs.FS, files []string, pathFn func(string) string) (map[string][]byte, bool) {
	result := map[string][]byte{}
	for _, f := range files {
		buf, err := fs.ReadFile(sshfs, pathFn(f))
		if err != nil || len(buf) == 0 {
			return nil, false
		}
		result[f] = buf
	}

	return result, true
}

func (r *pkiRotation) loadMaterial(s *state.State) error {
	if m := r.opts.Material; m != nil {
		old, okOld := pickFiles(m.Old, r.trackFiles())
		current, okNew := pickFiles(m.New, r.trackFiles())
		if !okOld || !okNew {
			return fail.ConfigValidation(fmt.Errorf("the backup is missing the old or new material of the tracks %s", r.tracksString()))
		}

		r.old, r.current = old, current

		return r.checkFingerprints("the backup")
	}

	return s.RunTaskOnLeader(func(s *state.State, _ *kubeoneapi.HostConfig, _ executor.Interface) error {
		sshfs := s.Runner.NewFS()

		old, okOld := readFiles(sshfs, r.trackFiles(), certificate.RotationOldPath)
		current, okNew := readFiles(sshfs, r.trackFiles(), certificate.RotationNewPath)
		if !okOld || !okNew {
			return fail.RuntimeError{
				Op:  "loading PKI rotation material",
				Err: fmt.Errorf("material is missing in %s on the leader, restore it from the backup with \"kubeone certificates ca-restore\"", certificate.RotationDir),
			}
		}

		r.old, r.current = old, current

		return r.checkFingerprints(certificate.RotationDir)
	})
}

// checkFingerprints verifies that the loaded new material is the one generated at prepare.
func (r *pkiRotation) checkFingerprints(source string) error {
	for _, t := range r.status.Tracks {
		if fp := r.status.Fingerprints[t]; fp != "" && fp != certificate.Fingerprint(r.current[t.TrustFile()]) {
			return fail.RuntimeError{
				Op:  "loading PKI rotation material",
				Err: fmt.Errorf("new %s material in %s does not match the fingerprint recorded at prepare", t, source),
			}
		}
	}

	return nil
}

// pickFiles returns the given files from material, and whether all of them were found.
func pickFiles(material map[string][]byte, files []string) (map[string][]byte, bool) {
	out := map[string][]byte{}
	for _, f := range files {
		buf, ok := material[f]
		if !ok {
			return nil, false
		}
		out[f] = buf
	}

	return out, true
}

func (r *pkiRotation) syncMaterial(s *state.State) error {
	return s.RunTaskOnControlPlane(func(s *state.State, _ *kubeoneapi.HostConfig, _ executor.Interface) error {
		for _, f := range r.trackFiles() {
			if err := writeRemoteFileIfChanged(s, certificate.RotationOldPath(f), 0o600, r.old[f]); err != nil {
				return err
			}
			if err := writeRemoteFileIfChanged(s, certificate.RotationNewPath(f), 0o600, r.current[f]); err != nil {
				return err
			}
		}

		return nil
	}, state.RunParallel)
}

// backup writes the current PKI together with the rotation material to the backup file.
func (r *pkiRotation) backup(s *state.State) error {
	if s.BackupFile == "" {
		return nil
	}

	if err := s.RunTaskOnLeader(certificate.FetchKubePKI); err != nil {
		return err
	}

	for _, f := range r.trackFiles() {
		s.Configuration.KubernetesPKI[certificate.RotationOldPath(f)] = r.old[f]
		s.Configuration.KubernetesPKI[certificate.RotationNewPath(f)] = r.current[f]
	}

	s.Logger.Infof("Writing PKI backup to %s...", s.BackupFile)

	return fail.Runtime(s.Configuration.Backup(s.BackupFile), "writing PKI backup")
}

// trust-both

func (r *pkiRotation) trustBothTasks() Tasks {
	return Tasks{
		{Fn: r.backup, Operation: "backing up PKI"},
		{
			Fn:          r.rollControlPlane(certificate.RotationStageTrustBoth, false),
			Operation:   "trusting old and new material on control plane nodes",
			Description: "write old+new bundles on control plane nodes and restart control plane components one node at a time",
		},
		{
			Fn:          r.updateStaticWorkers(certificate.RotationStageTrustBoth),
			Operation:   "trusting old and new CA on static worker nodes",
			Description: "write the CA bundle and kubelet.conf on static worker nodes and restart kubelet",
			Predicate:   func(*state.State) bool { return r.hasCA() },
		},
		{Fn: kubeconfig.BuildKubernetesClientset, Operation: "building Kubernetes clientset"},
		{
			Fn:          r.publishCA(certificate.RotationStageTrustBoth, true),
			Operation:   "publishing the CA bundle",
			Description: "update kube-public/cluster-info and wait for kube-root-ca.crt in all namespaces",
			Predicate:   func(*state.State) bool { return r.hasCA() },
		},
		{
			Fn:          reapplyWebhookAddons,
			Operation:   "re-applying webhook addons",
			Description: "re-apply machine-controller and operating-system-manager with the CA bundle as webhook caBundle",
			Predicate:   func(*state.State) bool { return r.hasCA() },
		},
		{
			Fn:          r.restartWorkloads,
			Operation:   "restarting workloads",
			Description: r.restartWorkloadsDescription(),
			Predicate:   func(*state.State) bool { return r.hasCA() },
		},
		{
			Fn:          r.setControllerManagerSigner(true),
			Operation:   "switching kube-controller-manager signer to the new CA",
			Description: "sign new kubelet certificates with the new CA",
			Predicate:   func(*state.State) bool { return r.hasCA() },
		},
		{
			Fn:          r.rollMachineDeployments(certificate.RotationStageTrustBoth),
			Operation:   "rolling MachineDeployments",
			Description: "restart operating-system-manager and roll all MachineDeployments",
			Predicate:   r.rollsMachineDeployments,
		},
		r.completedTask(),
	}
}

func (r *pkiRotation) restartWorkloadsDescription() string {
	if r.opts.RestartWorkloads {
		return "restart Deployments, DaemonSets and StatefulSets in all namespaces"
	}

	return "restart Deployments, DaemonSets and StatefulSets in kube-system"
}

// rollControlPlane writes the PKI files of the stage on every control plane node and restarts its components, one
// node at a time. With renew, it also renews all kubeadm certificates (signed by the new CAs).
func (r *pkiRotation) rollControlPlane(stage certificate.RotationStage, renew bool) func(*state.State) error {
	return func(s *state.State) error {
		desired, err := certificate.DesiredRotationFiles(r.old, r.current, r.status.Tracks, stage)
		if err != nil {
			return err
		}

		signerCert, signerKey, signerIsCAFile := controllerManagerSigningFiles(stage)

		if renew && r.status.has(certificate.RotationTrackCA) {
			if err := setKubeadmEncryptionAlgorithmFromCA(s, desired[certificate.KubernetesCACertPath]); err != nil {
				return err
			}
		}

		return s.RunTaskOnControlPlane(func(s *state.State, node *kubeoneapi.HostConfig, _ executor.Interface) error {
			// kube-controller-manager refuses to start when its signing certificate file holds more than one
			// certificate, so it must never point at ca.crt while ca.crt is a bundle: move it off ca.crt before
			// writing a bundle, and back onto ca.crt only after ca.crt holds a single certificate again.
			if r.hasCA() && !signerIsCAFile {
				if err := setControllerManagerSigningFiles(s, signerCert, signerKey); err != nil {
					return err
				}
			}

			s.Logger.Info("Writing PKI files...")
			if err := writePKIFiles(s, desired); err != nil {
				return err
			}

			if r.hasCA() && signerIsCAFile {
				if err := setControllerManagerSigningFiles(s, signerCert, signerKey); err != nil {
					return err
				}
			}

			if renew {
				// kubeadm signs with the first certificate of each CA file, which is the new CA now
				s.Logger.Info("Renewing kubeadm certificates...")
				if _, _, err := s.Runner.RunRaw("sudo kubeadm certs renew all"); err != nil {
					return fail.SSH(err, "renewing certificates")
				}
			}

			if r.hasCA() {
				if err := patchNodeKubeconfigs(s, desired[certificate.KubernetesCACertPath]); err != nil {
					return err
				}
			}

			// renewed etcd certificates are loaded only on restart
			if err := restartControlPlaneComponents(s, node, r.restartsEtcd() || renew); err != nil {
				return err
			}

			return restartKubeletOnNode(s)
		}, state.RunSequentially)
	}
}

// setKubeadmEncryptionAlgorithmFromCA makes kubeadm generate keys of the signing CA's algorithm (the first certificate
// of caPEM) when it renews the leaf certificates and kubeconfigs. The kubeadm-config ConfigMap is left alone when it
// already holds that algorithm. Without a Kubernetes client (`kubeone certificates ca-restore` with the API down)
// it only warns; kubeadm then falls back to its default configuration.
func setKubeadmEncryptionAlgorithmFromCA(s *state.State, caPEM []byte) error {
	alg, err := certificate.EncryptionAlgorithmFromCertPEM(caPEM)
	if err != nil {
		return fail.Runtime(err, "detecting the key algorithm of the signing cluster CA")
	}

	if s.DynamicClient == nil {
		s.Logger.Warnf("The Kubernetes API is not available, not setting kubeadm encryptionAlgorithm to %s", alg)

		return nil
	}

	s.Logger.Infof("Setting kubeadm encryptionAlgorithm to %s...", alg)

	return setKubeadmEncryptionAlgorithm(s, alg)
}

func (r *pkiRotation) updateStaticWorkers(stage certificate.RotationStage) func(*state.State) error {
	return func(s *state.State) error {
		caPEM, err := r.desiredCA(stage)
		if err != nil {
			return err
		}

		return updateStaticWorkersCA(s, caPEM)
	}
}

// updateStaticWorkersCA writes the CA to ca.crt and kubelet.conf on every static worker, one at a time, and restarts
// kubelet.
func updateStaticWorkersCA(s *state.State, caPEM []byte) error {
	return s.RunTaskOnStaticWorkers(func(s *state.State, _ *kubeoneapi.HostConfig, _ executor.Interface) error {
		if err := writeRemoteFileIfChanged(s, certificate.KubernetesCACertPath, 0o644, caPEM); err != nil {
			return err
		}
		if err := patchNodeKubeconfigs(s, caPEM); err != nil {
			return err
		}

		return restartKubeletOnNode(s)
	}, state.RunSequentially)
}

// publishCA updates cluster-info and waits until kube-controller-manager published the CA to every namespace.
func (r *pkiRotation) publishCA(stage certificate.RotationStage, record bool) func(*state.State) error {
	return func(s *state.State) error {
		caPEM, err := r.desiredCA(stage)
		if err != nil {
			return err
		}

		if err := updateClusterInfo(s, caPEM); err != nil {
			return err
		}

		if err := waitForRootCAPublished(s, caPEM); err != nil {
			return err
		}

		if !record {
			return nil
		}

		r.status.RootCAPublishedAt = time.Now()

		return savePKIRotationStatus(s, r.status)
	}
}

func (r *pkiRotation) restartWorkloads(s *state.State) error {
	namespace := metav1.NamespaceSystem
	if r.opts.RestartWorkloads {
		namespace = metav1.NamespaceAll
	}

	if err := restartWorkloads(s, namespace); err != nil {
		return err
	}

	if !r.opts.RestartWorkloads {
		s.Logger.Warn("Workloads outside kube-system were not restarted. Restart every pod that talks to the " +
			"Kubernetes API before running switch-signers, or re-run trust-both with --restart-workloads.")
	}

	return nil
}

// controllerManagerSigningFiles returns the kube-controller-manager CSR signer files for a stage, and whether they
// are ca.crt/ca.key. While ca.crt is a bundle (trust-both, switched) the signer uses the single-certificate copy of
// the signing CA kept in the rotation directory.
func controllerManagerSigningFiles(stage certificate.RotationStage) (string, string, bool) {
	switch stage {
	case certificate.RotationStageTrustBoth:
		return certificate.RotationOldPath(certificate.KubernetesCACertPath), certificate.RotationOldPath(certificate.KubernetesCAKeyPath), false
	case certificate.RotationStageSwitched:
		return certificate.RotationNewPath(certificate.KubernetesCACertPath), certificate.RotationNewPath(certificate.KubernetesCAKeyPath), false
	case certificate.RotationStageFinal, certificate.RotationStageReverted:
	}

	return certificate.KubernetesCACertPath, certificate.KubernetesCAKeyPath, true
}

// setControllerManagerSigner points the kube-controller-manager CSR signer at the new or the old CA. It uses the
// copies in the rotation directory, because ca.crt is a bundle at this point.
func (r *pkiRotation) setControllerManagerSigner(toNew bool) func(*state.State) error {
	return func(s *state.State) error {
		pathFn := certificate.RotationOldPath
		if toNew {
			pathFn = certificate.RotationNewPath
		}
		certFile, keyFile := pathFn(certificate.KubernetesCACertPath), pathFn(certificate.KubernetesCAKeyPath)

		return s.RunTaskOnControlPlane(func(s *state.State, _ *kubeoneapi.HostConfig, _ executor.Interface) error {
			return setControllerManagerSigningFiles(s, certFile, keyFile)
		}, state.RunSequentially)
	}
}

func (r *pkiRotation) rollMachineDeployments(stage certificate.RotationStage) func(*state.State) error {
	return func(s *state.State) error {
		caPEM, err := r.desiredCA(stage)
		if err != nil {
			return err
		}

		return rollMachineDeployments(s, string(r.phase), caPEM)
	}
}

// switch-signers

func (r *pkiRotation) switchSignersTasks() Tasks {
	return Tasks{
		{Fn: r.preflightSwitchSigners, Operation: "checking switch-signers preconditions"},
		{Fn: r.backup, Operation: "backing up PKI"},
		{
			Fn:          r.rollControlPlane(certificate.RotationStageSwitched, r.status.caTracks()),
			Operation:   "switching signers on control plane nodes",
			Description: "install the new material as signer, renew kubeadm certificates and restart control plane components one node at a time",
		},
		{Fn: kubeconfig.BuildKubernetesClientset, Operation: "building Kubernetes clientset"},
		{
			Fn:          r.reissueKubeletCertificates(false),
			Operation:   "re-issuing kubelet certificates",
			Description: "re-issue kubelet client and serving certificates on control plane and static worker nodes",
			Predicate:   func(*state.State) bool { return r.hasCA() },
		},
		{
			Fn:          reapplyWebhookAddons,
			Operation:   "re-applying webhook addons",
			Description: "re-issue webhook serving certificates with the new CA",
			Predicate:   func(*state.State) bool { return r.hasCA() },
		},
		{Fn: saveKubeconfig, Operation: "saving kubeconfig"},
		r.completedTask(),
	}
}

func (r *pkiRotation) preflightSwitchSigners(s *state.State) error {
	if err := preflightNodesReady(s); err != nil {
		return err
	}

	if !r.hasCA() {
		return nil
	}

	if r.rollsMachineDeployments(s) {
		if err := preflightMachinesRolled(s, PKIRotationPhaseTrustBoth, r.opts.Force); err != nil {
			return err
		}
	}

	return preflightPodsStartedAfter(s, r.status.RootCAPublishedAt, r.opts.Force)
}

// reissueKubeletCertificates issues new kubelet client certificates signed by the new CA (or the old one, when
// reverting), and makes kubelet request new serving certificates.
func (r *pkiRotation) reissueKubeletCertificates(useOld bool) func(*state.State) error {
	return func(s *state.State) error {
		material := r.current
		if useOld {
			material = r.old
		}
		caPEM, caKeyPEM := material[certificate.KubernetesCACertPath], material[certificate.KubernetesCAKeyPath]

		var validity time.Duration
		if p := s.Cluster.CertificateAuthority.CertificateValidityPeriod; p != nil {
			validity = p.Duration
		}

		task := func(s *state.State, node *kubeoneapi.HostConfig, conn executor.Interface) error {
			return reissueKubeletCertificatesOnNode(s, node, conn, caPEM, caKeyPEM, validity)
		}

		if err := s.RunTaskOnControlPlane(task, state.RunSequentially); err != nil {
			return err
		}

		return s.RunTaskOnStaticWorkers(task, state.RunSequentially)
	}
}

// finalize

func (r *pkiRotation) finalizeTasks() Tasks {
	return Tasks{
		{Fn: r.preflightFinalize, Operation: "checking finalize preconditions"},
		{Fn: r.backup, Operation: "backing up PKI"},
		{
			Fn:          r.rollControlPlane(certificate.RotationStageFinal, false),
			Operation:   "removing old material on control plane nodes",
			Description: "keep only the new material on control plane nodes and restart control plane components one node at a time",
		},
		{
			Fn:          r.updateStaticWorkers(certificate.RotationStageFinal),
			Operation:   "removing old CA on static worker nodes",
			Description: "keep only the new CA on static worker nodes and restart kubelet",
			Predicate:   func(*state.State) bool { return r.hasCA() },
		},
		{Fn: kubeconfig.BuildKubernetesClientset, Operation: "building Kubernetes clientset"},
		{
			Fn:          r.publishCA(certificate.RotationStageFinal, false),
			Operation:   "publishing the new CA",
			Description: "update kube-public/cluster-info and wait for kube-root-ca.crt in all namespaces",
			Predicate:   func(*state.State) bool { return r.hasCA() },
		},
		{
			Fn:          reapplyWebhookAddons,
			Operation:   "re-applying webhook addons",
			Description: "re-apply machine-controller and operating-system-manager with the new CA as webhook caBundle",
			Predicate:   func(*state.State) bool { return r.hasCA() },
		},
		{
			Fn:          r.rollMachineDeployments(certificate.RotationStageFinal),
			Operation:   "rolling MachineDeployments",
			Description: "restart operating-system-manager and roll all MachineDeployments so dynamic workers stop trusting the old CA",
			Predicate:   r.rollsMachineDeployments,
		},
		{Fn: r.cleanup, Operation: "cleaning up PKI rotation", Description: "remove " + certificate.RotationDir + " and the rotation status"},
		{Fn: saveKubeconfig, Operation: "saving kubeconfig"},
	}
}

func (r *pkiRotation) preflightFinalize(s *state.State) error {
	if age := time.Since(r.status.SwitchedAt); age < r.opts.MinTokenAge {
		err := fmt.Errorf("signers were switched %s ago, wait at least %s so all ServiceAccount tokens are re-issued", age.Round(time.Second), r.opts.MinTokenAge)
		if !r.opts.Force {
			return fail.ConfigValidation(err)
		}
		s.Logger.Warnf("Ignoring because of --force: %v", err)
	}

	if !r.status.has(certificate.RotationTrackSAKey) {
		return nil
	}

	return handleLegacyServiceAccountTokens(s, r.opts.RegenerateLegacyTokens, r.opts.Force)
}

func (r *pkiRotation) cleanup(s *state.State) error {
	if err := s.RunTaskOnControlPlane(func(s *state.State, _ *kubeoneapi.HostConfig, _ executor.Interface) error {
		_, _, err := s.Runner.RunRaw(fmt.Sprintf("sudo rm -rf %q", certificate.RotationDir))

		return fail.SSH(err, "removing %s", certificate.RotationDir)
	}, state.RunParallel); err != nil {
		return err
	}

	return deletePKIRotationStatus(s)
}

// abort

func (r *pkiRotation) abortRevertSignerTasks() Tasks {
	return Tasks{
		{Fn: r.backup, Operation: "backing up PKI"},
		{
			Fn:          r.setControllerManagerSigner(false),
			Operation:   "switching kube-controller-manager signer back to the old CA",
			Description: "sign new kubelet certificates with the old CA again",
			Predicate:   func(*state.State) bool { return r.hasCA() },
		},
		{
			Fn:          r.reissueKubeletCertificates(true),
			Operation:   "re-issuing kubelet certificates",
			Description: "re-issue kubelet client and serving certificates with the old CA on control plane and static worker nodes",
			Predicate:   func(*state.State) bool { return r.hasCA() },
		},
		{
			Fn:          r.rollMachineDeployments(certificate.RotationStageTrustBoth),
			Operation:   "rolling MachineDeployments",
			Description: "roll all MachineDeployments so dynamic workers get certificates signed by the old CA",
			Predicate:   r.rollsMachineDeployments,
		},
		r.completedTask(),
	}
}

// nodesTouched reports whether the rotation changed anything beyond storing the material. abort-finish always runs
// after abort-revert-signer once trust-both was started, so that is the only case to look for.
func (r *pkiRotation) nodesTouched() bool {
	return r.status.Phase == PKIRotationPhaseAbortRevertSigner
}

func (r *pkiRotation) abortFinishTasks() Tasks {
	// Evaluated before markInProgress overwrites the status.
	nodesTouched := r.nodesTouched()
	touched := func(*state.State) bool { return nodesTouched }
	touchedCA := func(*state.State) bool { return nodesTouched && r.hasCA() }

	return Tasks{
		{Fn: r.preflightAbortFinish, Operation: "checking abort preconditions", Predicate: touchedCA},
		{Fn: r.backup, Operation: "backing up PKI", Predicate: touched},
		{
			Fn:          r.rollControlPlane(certificate.RotationStageReverted, false),
			Operation:   "restoring old material on control plane nodes",
			Description: "restore the old material on control plane nodes and restart control plane components one node at a time",
			Predicate:   touched,
		},
		{
			Fn:          r.updateStaticWorkers(certificate.RotationStageReverted),
			Operation:   "restoring old CA on static worker nodes",
			Description: "restore the old CA on static worker nodes and restart kubelet",
			Predicate:   touchedCA,
		},
		{Fn: kubeconfig.BuildKubernetesClientset, Operation: "building Kubernetes clientset", Predicate: touched},
		{
			Fn:          r.publishCA(certificate.RotationStageReverted, false),
			Operation:   "publishing the old CA",
			Description: "restore kube-public/cluster-info and wait for kube-root-ca.crt in all namespaces",
			Predicate:   touchedCA,
		},
		{
			Fn:          reapplyWebhookAddons,
			Operation:   "re-applying webhook addons",
			Description: "re-apply machine-controller and operating-system-manager with the old CA as webhook caBundle",
			Predicate:   touchedCA,
		},
		{Fn: r.cleanup, Operation: "cleaning up PKI rotation", Description: "remove " + certificate.RotationDir + " and the rotation status"},
		{Fn: saveKubeconfig, Operation: "saving kubeconfig", Predicate: touched},
	}
}

func (r *pkiRotation) preflightAbortFinish(s *state.State) error {
	if !r.rollsMachineDeployments(s) {
		return nil
	}

	return preflightMachinesRolled(s, PKIRotationPhaseAbortRevertSigner, r.opts.Force)
}
