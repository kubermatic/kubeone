/*
Copyright 2025 The KubeOne Authors.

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

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"k8c.io/kubeone/pkg/certificate"
	"k8c.io/kubeone/pkg/fail"
	"k8c.io/kubeone/pkg/kubeconfig"
	"k8c.io/kubeone/pkg/state"
	"k8c.io/kubeone/pkg/tasks"
)

func certificatesCmd(rootFlags *pflag.FlagSet) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "certificates",
		Short: "certificates manipulations",
	}
	cmd.AddCommand(certificatesRenewCmd(rootFlags))
	cmd.AddCommand(certificatesRotateCACmd(rootFlags))
	cmd.AddCommand(certificatesRestoreCACmd(rootFlags))

	return cmd
}

func certificatesRenewCmd(rootFlags *pflag.FlagSet) *cobra.Command {
	return &cobra.Command{
		Use:   "renew",
		Short: "renew all the certificates of the Kubernetes control plane and kubelets",
		Long: heredoc.Doc(`
			This command will run "kubeadm certs renew all" across control plane VMs and restart control plane pods after that.
			see more: https://kubernetes.io/docs/tasks/administer-cluster/kubeadm/kubeadm-certs/#manual-certificate-renewal

			Additionally it will approve pending kubelet CSRs.
		`),
		Example: heredoc.Doc(`
			kubeone certificates renew --tfjson tf.json --manifest kubeone.yaml
		`),
		RunE: func(*cobra.Command, []string) error {
			gopts, err := persistentGlobalOptions(rootFlags)
			if err != nil {
				return err
			}

			st, err := gopts.BuildState()
			if err != nil {
				return err
			}

			if err := tasks.WithFindControlPlane(nil).Run(st); err != nil {
				return err
			}

			probbing := tasks.WithHostnameOS(nil)
			probbing = tasks.WithProbesAndSafeguard(probbing)

			if err := probbing.Run(st); err != nil {
				return err
			}

			if st.LiveCluster.PKIRotationInProgress {
				return fail.RuntimeError{
					Op:  "checking PKI rotation",
					Err: errors.New("a PKI rotation is in progress, finish or abort it with `kubeone certificates rotate-ca` first"),
				}
			}

			renew := append(
				tasks.KubernetesConfigFiles(),
				tasks.Tasks{
					{Fn: certificate.RenewAll, Description: "Renew all the certificates of the Kubernetes control plane and kubelets"},
					{Fn: kubeconfig.BuildKubernetesClientset, Operation: "building Kubernetes clientset"},
					{
						Fn: func(s *state.State) error {
							return s.RunTaskOnLeader(tasks.ApprovePendingCSR)
						},
						Description: "Approve pending kubelet CSRs",
					},
				}...,
			)

			return renew.Run(st)
		},
	}
}
