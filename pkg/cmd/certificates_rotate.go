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

package cmd

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	kubeadmv1beta4 "k8c.io/kubeone/pkg/apis/kubeadm/v1beta4"
	"k8c.io/kubeone/pkg/certificate"
	"k8c.io/kubeone/pkg/confirmation"
	"k8c.io/kubeone/pkg/fail"
	"k8c.io/kubeone/pkg/state"
	"k8c.io/kubeone/pkg/tasks"
)

type rotateCAOpts struct {
	globalOptions
	AutoApprove            bool          `longflag:"auto-approve" shortflag:"y"`
	BackupFile             string        `longflag:"backup" shortflag:"b"`
	Tracks                 []string      `longflag:"tracks"`
	EncryptionAlgorithm    string        `longflag:"encryption-algorithm"`
	Abort                  bool          `longflag:"abort"`
	MinTokenAge            time.Duration `longflag:"min-token-age"`
	RegenerateLegacyTokens bool          `longflag:"regenerate-legacy-tokens"`
	RestartWorkloads       bool          `longflag:"restart-workloads"`
	Force                  bool          `longflag:"force"`
}

func (opts *rotateCAOpts) BuildState() (*state.State, error) {
	if opts.BackupFile == "" {
		return nil, fail.ConfigValidation(errors.New("--backup is required, every PKI rotation phase writes a backup of the old and new material"))
	}

	s, err := opts.globalOptions.BuildState()
	if err != nil {
		return nil, err
	}

	s.BackupFile = opts.BackupFile

	return s, initBackup(s.BackupFile)
}

func (opts *rotateCAOpts) tracks() ([]certificate.RotationTrack, error) {
	var tracks []certificate.RotationTrack
	for _, name := range opts.Tracks {
		track, err := certificate.ParseRotationTrack(name)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(tracks, track) {
			tracks = append(tracks, track)
		}
	}

	if len(tracks) == 0 {
		return nil, fail.ConfigValidation(errors.New("--tracks must not be empty"))
	}

	return tracks, nil
}

func (opts *rotateCAOpts) encryptionAlgorithm() (kubeadmv1beta4.EncryptionAlgorithmType, error) {
	if opts.EncryptionAlgorithm == "" {
		return "", nil
	}

	alg := kubeadmv1beta4.EncryptionAlgorithmType(opts.EncryptionAlgorithm)
	if !slices.Contains(certificate.EncryptionAlgorithms(), alg) {
		return "", fail.ConfigValidation(fmt.Errorf("unsupported --encryption-algorithm %q, must be one of %v", alg, certificate.EncryptionAlgorithms()))
	}

	return alg, nil
}

func certificatesRotateCACmd(rootFlags *pflag.FlagSet) *cobra.Command {
	opts := &rotateCAOpts{}

	allTracks := make([]string, 0, len(certificate.AllRotationTracks()))
	for _, t := range certificate.AllRotationTracks() {
		allTracks = append(allTracks, string(t))
	}

	cmd := &cobra.Command{
		Use:   "rotate-ca",
		Short: "rotate the cluster CAs and the ServiceAccount signing key",
		Long: heredoc.Doc(`
			Rotate the cluster trust roots (cluster CA, front-proxy CA, etcd CA and the ServiceAccount signing key)
			without downtime. Every invocation runs the next phase of the rotation; progress is stored in the
			kube-system/kubeone-pki-rotation ConfigMap, so you can wait between phases:

			  1. prepare         generate the new material and store it on the control plane nodes
			  2. trust-both      trust old and new material everywhere, restart workloads, sign new kubelet
			                     certificates with the new CA and roll MachineDeployments
			  3. switch-signers  sign everything with the new material and re-issue all certificates
			  4. finalize        remove the old material

			Before switch-signers, all MachineDeployments must have finished rolling and all pods must have been
			restarted. Before finalize, wait at least --min-token-age so ServiceAccount tokens are re-issued.

			--abort reverts a rotation that has not reached switch-signers yet. If trust-both was started, abort
			takes two invocations, because the MachineDeployments have to roll again in between.

			A backup (--backup) is required for every phase. Upgrades and certificate renewals are refused while a
			rotation is in progress.

			By default the new keys use the same algorithm and size as the old ones. --encryption-algorithm moves the
			cluster to another algorithm, for example clusters created with RSA keys to ECDSA-P384, the default for
			new clusters. switch-signers then re-issues all kubeadm certificates with keys of that algorithm, and
			later "kubeone apply" runs keep using it.
		`),
		Example: heredoc.Doc(`
			kubeone certificates rotate-ca -m kubeone.yaml -t tf.json --backup pki-prepare.tar.gz

			# rotate and migrate the keys to ECDSA P-384
			kubeone certificates rotate-ca -m kubeone.yaml -t tf.json --backup pki-prepare.tar.gz --encryption-algorithm ECDSA-P384
		`),
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			gopts, err := persistentGlobalOptions(rootFlags)
			if err != nil {
				return err
			}

			opts.globalOptions = *gopts

			return runRotateCA(opts, cmd.Flags().Changed(longFlagName(opts, "Tracks")))
		},
	}

	cmd.Flags().BoolVarP(&opts.AutoApprove, longFlagName(opts, "AutoApprove"), shortFlagName(opts, "AutoApprove"), false, "auto approve plan")
	cmd.Flags().StringVarP(&opts.BackupFile, longFlagName(opts, "BackupFile"), shortFlagName(opts, "BackupFile"), "",
		"path to where the PKI backup .tar.gz file should be placed (required)")
	cmd.Flags().StringSliceVar(&opts.Tracks, longFlagName(opts, "Tracks"), allTracks,
		"what to rotate, used by the prepare phase only")
	cmd.Flags().StringVar(&opts.EncryptionAlgorithm, longFlagName(opts, "EncryptionAlgorithm"), "",
		fmt.Sprintf("key algorithm of the new material, one of %v; empty keeps the current algorithm. Used by the prepare phase only", certificate.EncryptionAlgorithms()))
	cmd.Flags().BoolVar(&opts.Abort, longFlagName(opts, "Abort"), false, "abort the rotation (only before switch-signers)")
	cmd.Flags().DurationVar(&opts.MinTokenAge, longFlagName(opts, "MinTokenAge"), time.Hour,
		"minimum time between switch-signers and finalize, so ServiceAccount tokens are re-issued")
	cmd.Flags().BoolVar(&opts.RegenerateLegacyTokens, longFlagName(opts, "RegenerateLegacyTokens"), false,
		"re-create Secret-based ServiceAccount tokens in finalize, so they are signed with the new key")
	cmd.Flags().BoolVar(&opts.RestartWorkloads, longFlagName(opts, "RestartWorkloads"), false,
		"in trust-both, restart Deployments, DaemonSets and StatefulSets in all namespaces, not only kube-system")
	cmd.Flags().BoolVar(&opts.Force, longFlagName(opts, "Force"), false,
		"continue although preconditions (rolled Machines, restarted pods, token age, legacy tokens) are not met")

	return cmd
}

func runRotateCA(opts *rotateCAOpts, tracksChanged bool) error {
	tracks, err := opts.tracks()
	if err != nil {
		return err
	}

	alg, err := opts.encryptionAlgorithm()
	if err != nil {
		return err
	}

	s, err := opts.BuildState()
	if err != nil {
		return err
	}

	if err = tasks.WithFindControlPlane(nil).Run(s); err != nil {
		return err
	}

	if err = tasks.WithHostnameOSAndProbes(nil).Run(s); err != nil {
		return err
	}

	if !s.LiveCluster.IsProvisioned() || !s.LiveCluster.Healthy() {
		return fail.RuntimeError{Op: "checking cluster", Err: errors.New("the cluster must be provisioned and healthy to rotate its PKI")}
	}

	status, err := tasks.LoadPKIRotationStatus(s)
	if err != nil {
		return err
	}

	phase, err := tasks.NextPKIRotationPhase(status, opts.Abort)
	if err != nil {
		return err
	}

	if status != nil && tracksChanged && !slices.Equal(status.Tracks, tracks) {
		s.Logger.Warnf("Ignoring --tracks, the rotation in progress uses the tracks selected at prepare: %v", status.Tracks)
	}

	if status != nil && alg != "" && alg != status.EncryptionAlgorithm {
		s.Logger.Warnf("Ignoring --encryption-algorithm, the rotation in progress uses the algorithm selected at prepare: %q", status.EncryptionAlgorithm)
	}

	if status == nil && alg != "" && !slices.Contains(tracks, certificate.RotationTrackCA) {
		s.Logger.Warnf("--encryption-algorithm is set but the %q track is not rotated, kubeadm keeps issuing %s keys signed by the cluster CA",
			certificate.RotationTrackCA, s.LiveCluster.EncryptionAlgorithm())
	}

	tasksToRun := tasks.WithPKIRotation(status, phase, tasks.PKIRotationOptions{
		Tracks:                 tracks,
		EncryptionAlgorithm:    alg,
		MinTokenAge:            opts.MinTokenAge,
		RegenerateLegacyTokens: opts.RegenerateLegacyTokens,
		RestartWorkloads:       opts.RestartWorkloads,
		Force:                  opts.Force,
	})

	if phase == tasks.PKIRotationPhasePrepare {
		newAlg := alg
		if status != nil {
			newAlg = status.EncryptionAlgorithm
		}
		if newAlg == "" {
			fmt.Println("The new keys use the same algorithm and size as the current ones.")
		} else {
			fmt.Printf("The new keys use the %s algorithm.\n", newAlg)
		}
	}

	fmt.Printf("PKI rotation phase %q will run the following actions:\n", phase)
	for _, op := range tasksToRun.Descriptions(s) {
		fmt.Printf("\t~ %s\n", op)
	}
	fmt.Println()

	approved, err := confirmation.Approved(opts.AutoApprove)
	if err != nil {
		return err
	}

	if !approved {
		s.Logger.Println("Operation canceled.")

		return nil
	}

	if err = tasksToRun.Run(s); err != nil {
		return err
	}

	s.Logger.Infof("PKI rotation phase %q completed. %s", phase, rotateCANextStep(phase, opts.MinTokenAge))

	return nil
}

func rotateCANextStep(phase tasks.PKIRotationPhase, minTokenAge time.Duration) string {
	switch phase {
	case tasks.PKIRotationPhasePrepare:
		return "Run the command again to trust both the old and the new material."
	case tasks.PKIRotationPhaseTrustBoth:
		return "Once all MachineDeployments finished rolling and all pods were restarted, run the command again to switch signers."
	case tasks.PKIRotationPhaseSwitchSigners:
		return fmt.Sprintf("Wait at least %s, then run the command again to finalize the rotation.", minTokenAge)
	case tasks.PKIRotationPhaseAbortRevertSigner:
		return "Once all MachineDeployments finished rolling, run the command again with --abort to finish the abort."
	case tasks.PKIRotationPhaseFinalize, tasks.PKIRotationPhaseAbortFinish:
		return "The PKI rotation is finished."
	case tasks.PKIRotationPhaseRestore:
		// run by `kubeone certificates ca-restore`, never chosen by rotate-ca
	}

	return ""
}
