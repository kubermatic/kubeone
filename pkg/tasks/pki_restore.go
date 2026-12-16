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
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/certificate"
	"k8c.io/kubeone/pkg/executor"
	"k8c.io/kubeone/pkg/fail"
	"k8c.io/kubeone/pkg/kubeconfig"
	"k8c.io/kubeone/pkg/state"
	clusterv1alpha1 "k8c.io/machine-controller/sdk/apis/cluster/v1alpha1"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// PKIRestoreOptions are the user options of the emergency restore of `kubeone certificates ca-restore`.
type PKIRestoreOptions struct {
	RestartWorkloads       bool
	RegenerateLegacyTokens bool
}

// PKIRestorePlan is what the emergency restore found on the nodes, see PlanPKIRestore.
type PKIRestorePlan struct {
	// Original is the material to restore, read from the backup.
	Original map[string][]byte
	// Tracks are restored: their live material differs from the original, or an earlier restore recorded them.
	Tracks []certificate.RotationTrack
	// Current is the material the cluster signs with now, one entry per trust file, keyed by live path. The restore
	// trusts it together with the original until every node signs with the original again.
	Current map[string][]byte
	// NeedsTrust is true when some control plane node does not trust the original material yet (e.g. after
	// finalize), so the nodes first have to trust both before any of them signs with the original.
	NeedsTrust bool
	// Live holds the PKI files and the rotation material found on the leader, written to the backup before anything
	// changes.
	Live map[string][]byte
	// Status is the PKI rotation status, nil if there is none or the API is unreachable.
	Status *PKIRotationStatus
}

// Empty reports whether there is nothing to restore.
func (p *PKIRestorePlan) Empty() bool {
	return len(p.Tracks) == 0 && (p.Status == nil || p.Status.InProgress != PKIRotationPhaseRestore)
}

// PlanPKIRestore inspects the control plane nodes over SSH. status is the PKI rotation status, nil if there is none
// or the API is unreachable.
func PlanPKIRestore(s *state.State, original map[string][]byte, status *PKIRotationStatus) (*PKIRestorePlan, error) {
	plan := &PKIRestorePlan{
		Original: original,
		Current:  map[string][]byte{},
		Live:     map[string][]byte{},
		Status:   status,
	}

	var allFiles []string
	for _, t := range certificate.AllRotationTracks() {
		allFiles = append(allFiles, t.Files()...)
	}

	err := s.RunTaskOnLeader(func(s *state.State, _ *kubeoneapi.HostConfig, _ executor.Interface) error {
		for _, f := range allFiles {
			for _, p := range []string{f, certificate.RotationOldPath(f), certificate.RotationNewPath(f)} {
				buf, err := readRemoteFile(s, p)
				if err != nil {
					return err
				}
				if buf != nil {
					plan.Live[p] = buf
				}
			}
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	var recorded []certificate.RotationTrack
	if status != nil && status.InProgress == PKIRotationPhaseRestore {
		recorded = status.Tracks
	}

	for _, track := range certificate.AllRotationTracks() {
		current, curErr := currentMaterial(track, plan.Live, original)
		if curErr != nil {
			return nil, curErr
		}

		changed := slices.Contains(recorded, track) || !bytes.Equal(current[track.TrustFile()], original[track.TrustFile()])
		for _, f := range track.Files() {
			changed = changed || !bytes.Equal(plan.Live[f], original[f])
		}
		if !changed {
			continue
		}

		plan.Tracks = append(plan.Tracks, track)
		maps.Copy(plan.Current, current)
	}

	if len(plan.Tracks) == 0 {
		return plan, nil
	}

	var lock sync.Mutex

	err = s.RunTaskOnControlPlane(func(s *state.State, _ *kubeoneapi.HostConfig, _ executor.Interface) error {
		for _, track := range plan.Tracks {
			trust, readErr := readRemoteFile(s, track.TrustFile())
			if readErr != nil {
				return readErr
			}

			if trust == nil || !certificate.TrustContains(track, trust, original[track.TrustFile()]) {
				lock.Lock()
				plan.NeedsTrust = true
				lock.Unlock()
			}
		}

		return nil
	}, state.RunParallel)

	return plan, err
}

// currentMaterial returns the material of the track the cluster signs with now. While the rotation material of the
// backup is still on the leader (and belongs to it), that is the rotation's new material: it stays valid however far
// an earlier restore got. Otherwise it is the live trust entry of the live signing key.
func currentMaterial(track certificate.RotationTrack, live, original map[string][]byte) (map[string][]byte, error) {
	oldTrust := live[certificate.RotationOldPath(track.TrustFile())]
	newTrust := live[certificate.RotationNewPath(track.TrustFile())]
	newKey := live[certificate.RotationNewPath(track.SigningFile())]

	if bytes.Equal(oldTrust, original[track.TrustFile()]) && newTrust != nil && newKey != nil {
		return map[string][]byte{track.TrustFile(): newTrust, track.SigningFile(): newKey}, nil
	}

	liveTrust, liveKey := live[track.TrustFile()], live[track.SigningFile()]
	if liveTrust == nil || liveKey == nil {
		return nil, fail.RuntimeError{
			Op:  "inspecting the live PKI",
			Err: fmt.Errorf("%s or %s is missing on the leader", track.TrustFile(), track.SigningFile()),
		}
	}

	trust, err := certificate.CurrentTrackMaterial(track, liveTrust, liveKey)
	if err != nil {
		return nil, err
	}

	return map[string][]byte{track.TrustFile(): trust, track.SigningFile(): liveKey}, nil
}

// WithPKIRestore returns the tasks of the emergency restore. They only need SSH until the control plane signs with
// the original material again, and are idempotent, so the restore is resumed by running it again.
//
// The restore is a rotation backwards, with the original material as "old" and the material in use as "new". It
// goes through the same bundles as a rotation, so etcd peers and API server clients keep trusting each other while
// the nodes are restored one at a time:
//
//  1. trust-both (only if some node doesn't trust the original yet): trust both, keep signing with the current
//     material
//  2. sign with the original material, still trusting both, and renew all kubeadm certificates
//  3. trust only the original material
func WithPKIRestore(plan *PKIRestorePlan, opts PKIRestoreOptions) Tasks {
	// whether an earlier run of the restore was interrupted; evaluated before markInProgress records this run
	resumed := plan.Status != nil && plan.Status.InProgress == PKIRotationPhaseRestore

	status := plan.Status
	if status == nil {
		status = &PKIRotationStatus{}
	}
	status.Tracks = plan.Tracks
	status.Fingerprints = map[certificate.RotationTrack]string{}
	for _, t := range plan.Tracks {
		status.Fingerprints[t] = certificate.Fingerprint(plan.Current[t.TrustFile()])
	}

	r := &pkiRotation{
		phase:   PKIRotationPhaseRestore,
		opts:    PKIRotationOptions{RestartWorkloads: opts.RestartWorkloads},
		status:  status,
		old:     plan.Original,
		current: plan.Current,
	}

	hasAPI := func(s *state.State) bool { return s.DynamicClient != nil }
	hasCA := func(*state.State) bool { return r.hasCA() }

	return Tasks{
		{Fn: restoreBackup(plan.Live), Operation: "backing up the current PKI", Description: "write the current PKI and rotation material to the backup"},
		{Fn: r.markInProgress, Operation: "recording the PKI restore", Predicate: hasAPI},
		{
			Fn:          r.syncMaterial,
			Operation:   "storing the restore material on control plane nodes",
			Description: "store the original and the current material in " + certificate.RotationDir + " on control plane nodes",
		},
		{
			Fn:          r.rollControlPlane(certificate.RotationStageSwitched, false),
			Operation:   "trusting the original material on control plane nodes",
			Description: "trust the original material besides the current one on control plane nodes and restart control plane components one node at a time",
			Predicate:   func(*state.State) bool { return plan.NeedsTrust },
		},
		{
			Fn:          r.updateStaticWorkers(certificate.RotationStageSwitched),
			Operation:   "trusting the original CA on static worker nodes",
			Description: "trust the original CA besides the current one on static worker nodes and restart kubelet",
			Predicate:   func(*state.State) bool { return plan.NeedsTrust && r.hasCA() },
		},
		{
			Fn:          r.rollControlPlane(certificate.RotationStageTrustBoth, true),
			Operation:   "signing with the original material on control plane nodes",
			Description: "sign with the original material, renew kubeadm certificates and restart control plane components one node at a time",
		},
		{
			Fn:          r.updateStaticWorkers(certificate.RotationStageTrustBoth),
			Operation:   "updating the CA on static worker nodes",
			Description: "trust the original and the current CA on static worker nodes and restart kubelet",
			Predicate:   hasCA,
		},
		{Fn: kubeconfig.BuildKubernetesClientset, Operation: "building Kubernetes clientset"},
		{Fn: runProbes, Operation: "running probes"},
		{Fn: r.markInProgress, Operation: "recording the PKI restore"},
		{
			Fn:          r.setKubeadmEncryptionAlgorithm,
			Operation:   "setting the kubeadm encryptionAlgorithm",
			Description: "set the kubeadm encryptionAlgorithm to the key algorithm of the original CA",
		},
		{
			Fn:          r.reissueKubeletCertificates(true),
			Operation:   "re-issuing kubelet certificates",
			Description: "re-issue kubelet client and serving certificates with the original CA on control plane and static worker nodes",
			Predicate:   hasCA,
		},
		{
			Fn:          r.rollControlPlane(certificate.RotationStageReverted, false),
			Operation:   "removing the current material on control plane nodes",
			Description: "keep only the original material on control plane nodes and restart control plane components one node at a time",
		},
		{
			Fn:          r.updateStaticWorkers(certificate.RotationStageReverted),
			Operation:   "removing the current CA on static worker nodes",
			Description: "keep only the original CA on static worker nodes and restart kubelet",
			Predicate:   hasCA,
		},
		{Fn: kubeconfig.BuildKubernetesClientset, Operation: "building Kubernetes clientset"},
		{
			Fn:          r.publishCA(certificate.RotationStageReverted, false),
			Operation:   "publishing the original CA",
			Description: "update kube-public/cluster-info and wait for kube-root-ca.crt in all namespaces",
			Predicate:   hasCA,
		},
		{
			Fn:          reapplyWebhookAddons,
			Operation:   "re-applying webhook addons",
			Description: "re-issue webhook serving certificates with the original CA",
			Predicate:   hasCA,
		},
		{
			Fn:          r.restartWorkloadsAfterRestore,
			Operation:   "restarting workloads",
			Description: r.restartWorkloadsDescription(),
		},
		{
			Fn: func(s *state.State) error {
				return handleLegacyServiceAccountTokens(s, opts.RegenerateLegacyTokens, true)
			},
			Operation:   "checking legacy ServiceAccount tokens",
			Description: "check Secret-based ServiceAccount tokens, which were signed with the current key",
			Predicate:   func(*state.State) bool { return r.status.has(certificate.RotationTrackSAKey) },
		},
		{
			Fn:          r.rollMachineDeploymentsForRestore(resumed),
			Operation:   "rolling MachineDeployments",
			Description: "restart operating-system-manager and roll all MachineDeployments so dynamic workers get certificates signed by the original CA",
			Predicate:   r.rollsMachineDeployments,
		},
		{Fn: r.cleanup, Operation: "cleaning up PKI restore", Description: "remove " + certificate.RotationDir + " and the rotation status"},
		{Fn: saveKubeconfig, Operation: "saving kubeconfig"},
	}
}

// restoreBackup writes the PKI found on the leader to the backup file.
func restoreBackup(live map[string][]byte) func(*state.State) error {
	return func(s *state.State) error {
		maps.Copy(s.Configuration.KubernetesPKI, live)

		s.Logger.Infof("Writing PKI backup to %s...", s.BackupFile)

		return fail.Runtime(s.Configuration.Backup(s.BackupFile), "writing PKI backup")
	}
}

// setKubeadmEncryptionAlgorithm sets the kubeadm encryptionAlgorithm to the original CA's algorithm. The control
// plane roll sets it too, but only if the API was reachable at that point.
func (r *pkiRotation) setKubeadmEncryptionAlgorithm(s *state.State) error {
	return setKubeadmEncryptionAlgorithmFromCA(s, r.old[certificate.KubernetesCACertPath])
}

func (r *pkiRotation) restartWorkloadsAfterRestore(s *state.State) error {
	namespace := metav1.NamespaceSystem
	if r.opts.RestartWorkloads {
		namespace = metav1.NamespaceAll
	}

	if err := restartWorkloads(s, namespace); err != nil {
		return err
	}

	if !r.opts.RestartWorkloads && (r.hasCA() || r.status.has(certificate.RotationTrackSAKey)) {
		s.Logger.Warn("Workloads outside kube-system were not restarted. Pods that talk to the Kubernetes API keep " +
			"the CA and ServiceAccount token they started with; restart them, or re-run with --restart-workloads.")
	}

	return nil
}

// rollMachineDeploymentsForRestore rolls the MachineDeployments, unless an interrupted earlier run of the restore
// already did.
func (r *pkiRotation) rollMachineDeploymentsForRestore(resumed bool) func(*state.State) error {
	return func(s *state.State) error {
		if resumed {
			rolled, err := machineDeploymentsRolledBy(s, PKIRotationPhaseRestore)
			if err != nil {
				return err
			}
			if rolled {
				s.Logger.Info("MachineDeployments were already rolled by this restore.")

				return nil
			}
		}

		return rollMachineDeployments(s, string(PKIRotationPhaseRestore), r.old[certificate.KubernetesCACertPath])
	}
}

// machineDeploymentsRolledBy reports whether every MachineDeployment was last rolled by the given phase.
func machineDeploymentsRolledBy(s *state.State, phase PKIRotationPhase) (bool, error) {
	mds := clusterv1alpha1.MachineDeploymentList{}
	if err := s.DynamicClient.List(s.Context, &mds, client.InNamespace(metav1.NamespaceSystem)); err != nil {
		return false, fail.KubeClient(err, "listing MachineDeployments")
	}

	for _, md := range mds.Items {
		if !strings.HasPrefix(md.Spec.Template.Annotations[pkiRotationAnnotation], string(phase)+"-") {
			return false, nil
		}
	}

	return true, nil
}
