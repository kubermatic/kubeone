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

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"k8c.io/kubeone/pkg/archive"
	"k8c.io/kubeone/pkg/certificate"
	"k8c.io/kubeone/pkg/confirmation"
	"k8c.io/kubeone/pkg/fail"
	"k8c.io/kubeone/pkg/kubeconfig"
	"k8c.io/kubeone/pkg/state"
	"k8c.io/kubeone/pkg/tasks"
)

type restoreCAOpts struct {
	globalOptions
	AutoApprove            bool   `longflag:"auto-approve" shortflag:"y"`
	FromBackup             string `longflag:"from-backup"`
	BackupFile             string `longflag:"backup" shortflag:"b"`
	RestartWorkloads       bool   `longflag:"restart-workloads"`
	RegenerateLegacyTokens bool   `longflag:"regenerate-legacy-tokens"`
	Force                  bool   `longflag:"force"`
}

func (opts *restoreCAOpts) BuildState() (*state.State, error) {
	if opts.FromBackup == "" {
		return nil, fail.ConfigValidation(errors.New("--from-backup is required, it is the backup to restore the PKI from"))
	}
	if opts.BackupFile == "" {
		return nil, fail.ConfigValidation(errors.New("--backup is required, the current PKI is written there before it is replaced"))
	}
	if opts.BackupFile == opts.FromBackup {
		return nil, fail.ConfigValidation(errors.New("--backup must not be the same file as --from-backup"))
	}

	s, err := opts.globalOptions.BuildState()
	if err != nil {
		return nil, err
	}

	s.BackupFile = opts.BackupFile

	return s, initBackup(s.BackupFile)
}

func certificatesRestoreCACmd(rootFlags *pflag.FlagSet) *cobra.Command {
	opts := &restoreCAOpts{}

	cmd := &cobra.Command{
		Use:   "restore-ca",
		Short: "restore the cluster CAs and the ServiceAccount signing key from a backup",
		Long: heredoc.Doc(`
			Restore the cluster PKI (cluster CA, front-proxy CA, etcd CA and the ServiceAccount signing key) from a
			backup written by "kubeone certificates rotate-ca". The original material of the rotation is restored:
			the old copy of the rotated material if the backup holds one, and the live files of the backup otherwise.

			If a rotation is in progress, has not reached switch-signers yet and the Kubernetes API is reachable,
			the rotation is aborted with the material from the backup, which also repairs a missing or damaged
			/etc/kubernetes/pki/rotation directory. As with "rotate-ca --abort", this can take two invocations.

			Otherwise the PKI is restored in one go (emergency restore). This works even when the Kubernetes API is
			down; it only needs SSH until the control plane signs with the original material again. The nodes trust
			both the original and the current material while they are restored one at a time, so etcd and the API
			servers keep talking to each other. Afterwards:
			  * kubelet, webhook and kubeadm certificates are re-issued with the original CA
			  * workloads in kube-system (all namespaces with --restart-workloads) are restarted
			  * MachineDeployments are rolled; dynamic workers are NotReady until they are replaced
			  * pods outside kube-system use ServiceAccount tokens and CAs that are no longer valid until they restart

			The restore is idempotent: if it fails, fix the cause and run it again with the same --from-backup.
		`),
		Example: heredoc.Doc(`
			kubeone certificates restore-ca -m kubeone.yaml -t tf.json --from-backup pki-prepare.tar.gz --backup pki-before-restore.tar.gz
		`),
		SilenceErrors: true,
		RunE: func(*cobra.Command, []string) error {
			gopts, err := persistentGlobalOptions(rootFlags)
			if err != nil {
				return err
			}

			opts.globalOptions = *gopts

			return runRestoreCA(opts)
		},
	}

	cmd.Flags().BoolVarP(&opts.AutoApprove, longFlagName(opts, "AutoApprove"), shortFlagName(opts, "AutoApprove"), false, "auto approve plan")
	cmd.Flags().StringVar(&opts.FromBackup, longFlagName(opts, "FromBackup"), "",
		"path to the PKI backup .tar.gz file written by rotate-ca to restore from (required)")
	cmd.Flags().StringVarP(&opts.BackupFile, longFlagName(opts, "BackupFile"), shortFlagName(opts, "BackupFile"), "",
		"path to where the backup of the current PKI .tar.gz file should be placed (required)")
	cmd.Flags().BoolVar(&opts.RestartWorkloads, longFlagName(opts, "RestartWorkloads"), false,
		"restart Deployments, DaemonSets and StatefulSets in all namespaces, not only kube-system")
	cmd.Flags().BoolVar(&opts.RegenerateLegacyTokens, longFlagName(opts, "RegenerateLegacyTokens"), false,
		"re-create Secret-based ServiceAccount tokens, so they are signed with the restored key")
	cmd.Flags().BoolVar(&opts.Force, longFlagName(opts, "Force"), false,
		"restore although the backup doesn't seem to belong to the cluster, or abort although MachineDeployments haven't finished rolling")

	return cmd
}

func runRestoreCA(opts *restoreCAOpts) error {
	s, err := opts.BuildState()
	if err != nil {
		return err
	}

	files, err := archive.ReadTarGzip(opts.FromBackup)
	if err != nil {
		return err
	}

	material, err := certificate.RestoreMaterialFromBackup(files)
	if err != nil {
		return err
	}

	if err = tasks.WithFindControlPlane(nil).Run(s); err != nil {
		return err
	}

	if err = tasks.WithHostnameOS(nil).Run(s); err != nil {
		return err
	}

	status, apiErr := connectForRestore(s)
	if apiErr != nil {
		s.Logger.Warnf("The Kubernetes API is not usable (%v), restoring over SSH until the control plane is restored", apiErr)
	}

	if abortPhase, abortErr := tasks.NextPKIRotationPhase(status, true); apiErr == nil && status != nil && abortErr == nil {
		return runRestoreAbort(s, opts, status, abortPhase, material)
	}

	plan, err := tasks.PlanPKIRestore(s, material.Original, status)
	if err != nil {
		return err
	}

	if err = material.CheckBelongsToCluster(plan.Live[certificate.KubernetesCACertPath]); err != nil {
		if !opts.Force {
			return fail.ConfigValidation(fmt.Errorf("%w; use --force to restore anyway", err))
		}
		s.Logger.Warnf("Ignoring because of --force: %v", err)
	}

	if plan.Empty() {
		s.Logger.Info("The cluster already uses the PKI of the backup, nothing to restore.")

		return nil
	}

	alg, err := certificate.EncryptionAlgorithmFromCertPEM(material.Original[certificate.KubernetesCACertPath])
	if err != nil {
		return fail.Runtime(err, "detecting the key algorithm of the original CA")
	}

	tasksToRun := tasks.WithPKIRestore(plan, tasks.PKIRestoreOptions{
		RestartWorkloads:       opts.RestartWorkloads,
		RegenerateLegacyTokens: opts.RegenerateLegacyTokens,
	})

	fmt.Println("The PKI will be restored from the backup (emergency restore).")
	fmt.Printf("\tTracks:      %v\n", plan.Tracks)
	fmt.Printf("\tOriginal CA: %s (%s)\n", certificate.Fingerprint(material.Original[certificate.KubernetesCACertPath]), alg)
	if apiErr != nil {
		fmt.Println("\tThe Kubernetes API is not usable, it is needed again once the control plane is restored.")
	}
	fmt.Println("The following actions will be run:")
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

	s.Logger.Info("The PKI was restored from the backup.")

	return nil
}

// connectForRestore probes the cluster and reads the PKI rotation status. An error means the Kubernetes API can't be
// used; the client is reset then, so the restore runs over SSH only.
func connectForRestore(s *state.State) (*tasks.PKIRotationStatus, error) {
	err := tasks.WithProbes(nil).Run(s)
	if err == nil {
		err = kubeconfig.BuildKubernetesClientset(s)
	}

	var status *tasks.PKIRotationStatus
	if err == nil {
		status, err = tasks.LoadPKIRotationStatus(s)
	}

	if err != nil {
		s.DynamicClient = nil

		return nil, err
	}

	return status, nil
}

// runRestoreAbort aborts a rotation that has not reached switch-signers yet, with the material from the backup.
func runRestoreAbort(s *state.State, opts *restoreCAOpts, status *tasks.PKIRotationStatus, phase tasks.PKIRotationPhase, material *certificate.RestoreMaterial) error {
	rotationOpts := tasks.PKIRotationOptions{
		RestartWorkloads: opts.RestartWorkloads,
		Force:            opts.Force,
	}

	// the backup only replaces the material on the nodes if it has the material of every rotated track
	complete := true
	for _, t := range status.Tracks {
		for _, f := range t.Files() {
			if material.Rotated[f] == nil {
				complete = false
			}
		}
	}
	if complete {
		rotationOpts.Material = &tasks.PKIRotationMaterial{Old: material.Original, New: material.Rotated}
	} else {
		s.Logger.Warn("The backup doesn't hold the new material of the rotation, using the material stored on the leader")
	}

	tasksToRun := tasks.WithPKIRotation(status, phase, rotationOpts)

	fmt.Printf("The rotation in progress has not reached switch-signers yet, so it will be aborted (phase %q).\n", phase)
	fmt.Println("The following actions will be run:")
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

	if phase == tasks.PKIRotationPhaseAbortRevertSigner {
		s.Logger.Info("Once all MachineDeployments finished rolling, run \"kubeone certificates restore-ca\" again to finish the restore.")

		return nil
	}

	s.Logger.Info("The rotation was aborted and the original PKI is in place again.")

	return nil
}
