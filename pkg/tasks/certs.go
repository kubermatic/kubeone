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

package tasks

import (
	"crypto/x509"
	"errors"
	"io/fs"
	"time"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/certificate"
	"k8c.io/kubeone/pkg/certificate/cabundle"
	"k8c.io/kubeone/pkg/clientutil"
	"k8c.io/kubeone/pkg/executor"
	"k8c.io/kubeone/pkg/executor/executorfs"
	"k8c.io/kubeone/pkg/fail"
	"k8c.io/kubeone/pkg/kubeconfig"
	"k8c.io/kubeone/pkg/scripts"
	"k8c.io/kubeone/pkg/state"
	"k8c.io/kubeone/pkg/templates/resources"

	certificatesv1 "k8s.io/api/certificates/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	certutil "k8s.io/client-go/util/cert"
)

func renewControlPlaneCerts(s *state.State) error {
	if s.LiveCluster.PKIRotationInProgress {
		s.Logger.Warn("Your control-plane certificates are about to expire in less then 90 days")
		s.Logger.Warn("Not renewing them while a PKI rotation is in progress, finish it with `kubeone certificates rotate-ca`")

		return nil
	}

	if !s.ForceUpgrade {
		s.Logger.Warn("Your control-plane certificates are about to expire in less then 90 days")
		s.Logger.Warn("To renew them without changing kubernetes version run `kubeone apply --force-upgrade`")

		return nil
	}
	s.Logger.Warn("Your control-plane certificates are about to expire in less then 90 days")
	s.Logger.Warn("Force renewing Kubernetes certificates")

	// /etc/kubernetes/admin.conf will be changed after certificates renew, so we have to initialize client again
	s.Logger.Infoln("Resetting Kubernetes clientset...")
	s.DynamicClient = nil

	renewCmd := "sudo kubeadm certs renew all"
	err := s.RunTaskOnControlPlane(
		func(s *state.State, node *kubeoneapi.HostConfig, _ executor.Interface) error {
			_, _, err := s.Runner.RunRaw(renewCmd)

			return fail.SSH(err, "running %q on %s node", renewCmd, node.PublicAddress)
		},
		state.RunParallel,
	)
	if err != nil {
		return err
	}

	return kubeconfig.BuildKubernetesClientset(s)
}

// fetchCerts returns the certificates in the file. CA files hold a bundle of several certificates while a PKI rotation
// is in progress.
func fetchCerts(virtfs fs.FS, filename string) ([]*x509.Certificate, error) {
	buf, err := fs.ReadFile(virtfs, filename)
	if err != nil {
		return nil, err
	}

	certs, err := certutil.ParseCertsPEM(buf)
	if err != nil {
		return nil, fail.Runtime(err, "parsing %q certificates", filename)
	}

	return certs, nil
}

func timeBefore(t1, t2 time.Time) bool {
	if t2.IsZero() {
		return true
	}

	return t1.Before(t2)
}

func earliestCertExpiry(conn executor.Interface) (time.Time, error) {
	var (
		earliestCertExpirationTime time.Time

		certsToCheck = []string{
			"/etc/kubernetes/pki/apiserver-etcd-client.crt",
			"/etc/kubernetes/pki/apiserver-kubelet-client.crt",
			"/etc/kubernetes/pki/apiserver.crt",
			"/etc/kubernetes/pki/ca.crt",
			"/etc/kubernetes/pki/etcd/ca.crt",
			"/etc/kubernetes/pki/etcd/healthcheck-client.crt",
			"/etc/kubernetes/pki/etcd/peer.crt",
			"/etc/kubernetes/pki/etcd/server.crt",
			"/etc/kubernetes/pki/front-proxy-ca.crt",
			"/etc/kubernetes/pki/front-proxy-client.crt",
		}
	)

	virtfs := executorfs.New(conn)
	for _, certName := range certsToCheck {
		certs, err := fetchCerts(virtfs, certName)
		if err != nil {
			return earliestCertExpirationTime, err
		}

		for _, cert := range certs {
			if timeBefore(cert.NotAfter, earliestCertExpirationTime) {
				earliestCertExpirationTime = cert.NotAfter
			}
		}
	}

	return earliestCertExpirationTime, nil
}

func ensureCABundleConfigMap(s *state.State) error {
	if s.DynamicClient == nil {
		return fail.NoKubeClient()
	}

	s.Logger.Infoln("Creating ca-bundle configMap...")

	cm := cabundle.ConfigMap(s.Cluster.CertificateAuthority.Bundle, metav1.NamespaceSystem)

	return clientutil.CreateOrUpdate(s.Context, s.DynamicClient, cm)
}

func ensureVsphereCSICABundleConfigMap(s *state.State) error {
	if s.DynamicClient == nil {
		return fail.NoKubeClient()
	}

	// CSI driver is installed only if external cloud provider is used and bundled CSI drivers are not disabled.
	if s.Cluster.CloudProvider.Vsphere == nil || !s.Cluster.CloudProvider.External || s.Cluster.CloudProvider.DisableBundledCSIDrivers {
		return nil
	}
	s.Logger.Infoln("Creating ca-bundle configmap for vSphere CSI...")

	cm := cabundle.ConfigMap(s.Cluster.CertificateAuthority.Bundle, resources.VsphereCSINamespace)

	return clientutil.CreateOrUpdate(s.Context, s.DynamicClient, cm)
}

func saveCABundle(s *state.State) error {
	s.Configuration.AddFile("ca-certs/"+cabundle.FileName, s.Cluster.CertificateAuthority.Bundle)

	return s.RunTaskOnControlPlane(saveCABundleOnControlPlane, state.RunParallel)
}

func saveCABundleOnControlPlane(s *state.State, _ *kubeoneapi.HostConfig, conn executor.Interface) error {
	if err := s.Configuration.UploadTo(conn, s.WorkDir); err != nil {
		return err
	}

	cmd, err := scripts.SaveCABundle(s.WorkDir)
	if err != nil {
		return err
	}

	_, _, err = s.Runner.RunRaw(cmd)

	return fail.SSH(err, "save CABundle")
}

func restartKubelet(s *state.State, node *kubeoneapi.HostConfig, _ executor.Interface) error {
	s.Logger.WithField("node", node.PublicAddress).Debug("Restarting Kubelet to force regenerating CSRs...")

	if _, _, err := s.Runner.RunRaw(scripts.RestartKubelet()); err != nil {
		return fail.SSH(err, "restart Kubelet")
	}

	// Wait 40 seconds to give Kubelet time to come up and generate correct CSRs.
	// NB: We'll wait 20 seconds on the next step, so that's one minute in total
	// which should be enough.
	sleepTime := 40 * time.Second
	s.Logger.Infof("Waiting %s to give Kubelet time to regenerate CSRs...", sleepTime)
	time.Sleep(sleepTime)

	return nil
}

func restartKubeletOnControlPlane(s *state.State) error {
	s.Logger.Infof("Restarting Kubelet on control plane nodes to force Kubelet to generate correct CSRs...")

	// Restart Kubelet on all control plane nodes to force CSRs to be regenerated
	err := s.RunTaskOnControlPlane(restartKubelet, state.RunSequentially)

	return fail.SSH(err, "restart Kubelet on all control-plane nodes")
}

func ApprovePendingCSR(s *state.State, node *kubeoneapi.HostConfig, _ executor.Interface) error {
	sleepTime := 20 * time.Second
	s.Logger.Infof("Waiting %s for CSRs to approve...", sleepTime)
	time.Sleep(sleepTime)

	return approveNodeCSRs(s, node)
}

// approveNodeCSRs approves all valid kubelet serving CSRs of the node. Invalid CSRs are skipped, because they can be
// leftovers from before a configuration change. It's an error only if the node has no valid or already approved CSR.
func approveNodeCSRs(s *state.State, node *kubeoneapi.HostConfig) error {
	var (
		csrFound bool
		rejected []error
	)

	csrList := certificatesv1.CertificateSigningRequestList{}
	if err := s.DynamicClient.List(s.Context, &csrList); err != nil {
		return fail.KubeClient(err, "getting %T", csrList)
	}

	for _, csr := range csrList.Items {
		if csr.Spec.SignerName != certificatesv1.KubeletServingSignerName {
			continue
		}

		if certificate.NodeUsername(node.Hostname) != csr.Spec.Username {
			// that's not the CSR we are looking for
			continue
		}

		var approved bool
		for _, cond := range csr.Status.Conditions {
			if cond.Type == certificatesv1.CertificateApproved && cond.Status == corev1.ConditionTrue {
				approved = true
			}
		}
		if approved {
			// CSR matched but it's already approved
			csrFound = true

			continue
		}

		unknownSANs, err := certificate.ValidateCSR(csr.Spec, node, s.Cluster)
		if err != nil {
			s.Logger.Warnf("Not approving CSR %q of node %q: %v", csr.Name, node.Hostname, err)
			rejected = append(rejected, fail.Runtime(err, "validating CSR %q", csr.Name))

			continue
		}
		if len(unknownSANs) > 0 {
			s.Logger.Warnf("CSR %q of node %q requests names or addresses not known to KubeOne: %q", csr.Name, node.Hostname, unknownSANs)
		}
		csrFound = true

		csr := csr.DeepCopy()
		csr.Status.Conditions = append(csr.Status.Conditions, certificatesv1.CertificateSigningRequestCondition{
			Type:   certificatesv1.CertificateApproved,
			Reason: "kubeone approved node serving cert",
			Status: corev1.ConditionTrue,
		})

		s.Logger.Infof("Approve pending CSR %q for username %q", csr.Name, csr.Spec.Username)
		if err := s.DynamicClient.SubResource("approval").Update(s.Context, csr); err != nil {
			return fail.KubeClient(err, "approving CSR %q", csr.Name)
		}
	}

	if !csrFound {
		if len(rejected) > 0 {
			return errors.Join(rejected...)
		}

		s.Logger.Infof("No CSR found for node %q, assuming it was garbage-collected", node.Hostname)
	}

	return nil
}
