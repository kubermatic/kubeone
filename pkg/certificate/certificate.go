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

package certificate

import (
	"cmp"
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io/fs"
	"net"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/pkg/errors"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/configupload"
	"k8c.io/kubeone/pkg/executor"
	"k8c.io/kubeone/pkg/fail"
	"k8c.io/kubeone/pkg/scripts"
	"k8c.io/kubeone/pkg/state"
	"k8c.io/kubeone/pkg/templates/resources"

	certificatesv1 "k8s.io/api/certificates/v1"
	"k8s.io/apimachinery/pkg/util/sets"
	certutil "k8s.io/client-go/util/cert"
	"k8s.io/client-go/util/keyutil"
)

// CAKeyPair parses generated PKI CA certificate and key
func CAKeyPair(config *configupload.Configuration) (crypto.Signer, *x509.Certificate, error) {
	caCert, found := config.KubernetesPKI[KubernetesCACertPath]
	if !found {
		return nil, nil, fail.RuntimeError{
			Op: "getting CA certificate from internal kubernetes PKI",
			Err: errors.WithStack(&os.PathError{
				Op:   "read",
				Path: KubernetesCACertPath,
				Err:  fmt.Errorf("not found"),
			}),
		}
	}

	caKey, found := config.KubernetesPKI[KubernetesCAKeyPath]
	if !found {
		return nil, nil, fail.RuntimeError{
			Op: "getting CA key from internal kubernetes PKI",
			Err: errors.WithStack(&os.PathError{
				Op:   "read",
				Path: KubernetesCAKeyPath,
				Err:  fmt.Errorf("not found"),
			}),
		}
	}

	certs, err := certutil.ParseCertsPEM(caCert)
	if err != nil {
		return nil, nil, fail.Runtime(err, "parsing kubernetes CA certificate PEM")
	}

	if len(certs) == 0 {
		return nil, nil, fail.Runtime(fmt.Errorf("does not contain at least one valid certificate"), "parsing kubernetes CA certificate PEM")
	}

	possibleKey, err := keyutil.ParsePrivateKeyPEM(caKey)
	if err != nil {
		return nil, nil, fail.Runtime(err, "parsing kubernetes CA key")
	}

	switch possibleKey := possibleKey.(type) {
	case *rsa.PrivateKey:
		return possibleKey, certs[0], nil
	case *ecdsa.PrivateKey:
		return possibleKey, certs[0], nil
	default:
		return nil, nil, fail.Runtime(fmt.Errorf("private key is not a RSA or ECDSA type"), "parsing kubernetes CA key")
	}
}

func NewSignedKubernetesServiceTLSCert(name, namespace, domain string, caKey crypto.Signer, caCert *x509.Certificate) (map[string]string, error) {
	serviceCommonName := strings.Join([]string{name, namespace, "svc"}, ".")
	serviceFQDNCommonName := strings.Join([]string{serviceCommonName, domain}, ".")

	altdnsNames := []string{
		serviceFQDNCommonName,
		serviceCommonName,
	}

	newKPKey, err := NewPrivateKey()
	if err != nil {
		return nil, fail.Runtime(err, "generating RSA private key")
	}

	certCfg := certutil.Config{
		AltNames: certutil.AltNames{
			DNSNames: altdnsNames,
		},
		CommonName: serviceCommonName,
		Usages:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}

	newKPCert, err := NewSignedCert(&certCfg, newKPKey, caCert, caKey, time.Now().Add(duration365d))
	if err != nil {
		return nil, fail.Runtime(err, "generating certificate")
	}

	return map[string]string{
		resources.TLSCertName:          string(encodeCertPEM(newKPCert)),
		resources.TLSKeyName:           string(encodePrivateKeyPEM(newKPKey)),
		resources.KubernetesCACertName: string(encodeCertPEM(caCert)),
	}, nil
}

// GetCertificateSANs combines host name and subject alternative names into a list of SANs after transformation
func GetCertificateSANs(host string, alternativeNames []string) []string {
	certSANS := []string{strings.ToLower(host)}
	for _, name := range alternativeNames {
		certSANS = append(certSANS, strings.ToLower(name))
	}

	return certSANS
}

func RenewAll(st *state.State) error {
	return st.RunTaskOnControlPlane(func(ctx *state.State, node *kubeoneapi.HostConfig, _ executor.Interface) error {
		logger := ctx.Logger.WithField("node", node.PublicAddress)
		logger.Infoln("Renew certificates...")

		sshfs := ctx.Runner.NewFS()
		apiserverCertFile, err := fs.ReadFile(sshfs, KubernetesAPIServerCertPath)
		if err != nil {
			return fail.SSH(err, "reading Kubernetes API server certificate")
		}

		apiserverPEM, _ := pem.Decode(apiserverCertFile)
		if apiserverPEM == nil {
			return fail.Runtime(fmt.Errorf("PEM block is empty"), "decoding Kubernetes API server certificate PEM")
		}

		apiserverCert, err := x509.ParseCertificate(apiserverPEM.Bytes)
		if err != nil {
			return fail.Runtime(err, "parsing Kubernetes API server certificate")
		}

		needToRecreateAPIServerCerts := false
		for _, san := range ctx.Cluster.APIEndpoint.AlternativeNames {
			if !slices.Contains(apiserverCert.DNSNames, san) {
				needToRecreateAPIServerCerts = true
			}
		}

		var certsCmd strings.Builder
		if needToRecreateAPIServerCerts {
			fmt.Fprintf(&certsCmd, "sudo rm %q %q\n", KubernetesAPIServerCertPath, KubernetesAPIServerKeyPath)
			kubeadmInitAllCertsCmd, serr := scripts.KubeadmCertsAll(ctx.WorkDir, node.ID, ctx.KubeadmVerboseFlag())
			if serr != nil {
				return serr
			}
			certsCmd.WriteString(kubeadmInitAllCertsCmd)
			certsCmd.WriteString("\n")
		}

		certsCmd.WriteString("sudo kubeadm certs renew all")

		_, _, err = ctx.Runner.RunRaw(certsCmd.String())
		if err != nil {
			return fail.SSH(err, "renewing certificates")
		}

		pods := []string{
			"etcd",
			"kube-apiserver",
			"kube-controller-manager",
			"kube-scheduler",
		}

		for _, pod := range pods {
			logger.Infof("Restarting %s pod...", pod)
			restartCmd, err := scripts.RestartControlPlaneContainer(pod)
			if err != nil {
				return err
			}

			if _, _, err = ctx.Runner.RunRaw(restartCmd); err != nil {
				return fail.SSH(err, "restarting pod %q after renewing certificates", pod)
			}
		}

		return nil
	}, state.RunParallel)
}

var allowedUsages = []certificatesv1.KeyUsage{
	certificatesv1.UsageDigitalSignature,
	certificatesv1.UsageKeyEncipherment,
	certificatesv1.UsageServerAuth,
}

// requiredUsages doesn't include "key encipherment", since kubelet requests it only for RSA keys.
var requiredUsages = []certificatesv1.KeyUsage{
	certificatesv1.UsageDigitalSignature,
	certificatesv1.UsageServerAuth,
}

const (
	nodeUserPrefix     = "system:node:"
	groupNodes         = "system:nodes"
	groupAuthenticated = "system:authenticated"
)

func NodeUsername(nodeName string) string {
	return nodeUserPrefix + nodeName
}

// ValidateCSR checks that the CSR satisfies the requirements of the kubernetes.io/kubelet-serving signer, that it was
// requested by the given node, and that the requested DNS names and IP addresses belong to that node. Names and addresses
// that are not known to KubeOne, but can be legitimate because the CCM assigned them, are returned for the caller to log.
func ValidateCSR(
	spec certificatesv1.CertificateSigningRequestSpec,
	node *kubeoneapi.HostConfig,
	cluster *kubeoneapi.KubeOneCluster,
) ([]string, error) {
	if !sets.NewString(spec.Groups...).HasAll(groupNodes, groupAuthenticated) {
		return nil, fail.Runtime(errors.New("CSR groups is expected to be an authenticated node"), "")
	}

	for _, usage := range spec.Usages {
		if !slices.Contains(allowedUsages, usage) {
			return nil, fail.Runtime(errors.New("CSR usages is invalid"), "")
		}
	}

	for _, usage := range requiredUsages {
		if !slices.Contains(spec.Usages, usage) {
			return nil, fail.Runtime(errors.Errorf("CSR is missing required usage %q", usage), "")
		}
	}

	csrBlock, rest := pem.Decode(spec.Request)
	if csrBlock == nil {
		return nil, fail.Runtime(errors.New("no certificate request found for the given CSR"), "")
	}

	if csrBlock.Type != certutil.CertificateRequestBlockType {
		return nil, fail.Runtime(errors.Errorf("unexpected PEM block type %q, expected %q", csrBlock.Type, certutil.CertificateRequestBlockType), "")
	}

	if len(rest) != 0 {
		return nil, fail.Runtime(errors.New("found more than one PEM encoded block in the result"), "")
	}

	certReq, err := x509.ParseCertificateRequest(csrBlock.Bytes)
	if err != nil {
		return nil, fail.Runtime(err, "parsing kubelet %q CSR", spec.Username)
	}

	if err := certReq.CheckSignature(); err != nil {
		return nil, fail.Runtime(err, "checking signature of kubelet %q CSR", spec.Username)
	}

	if node.Hostname == "" {
		return nil, fail.RuntimeError{
			Op:  "checking CSR username",
			Err: errors.New("node hostname is unknown"),
		}
	}

	if expected := NodeUsername(node.Hostname); spec.Username != expected {
		return nil, fail.RuntimeError{
			Op:  "checking CSR username",
			Err: errors.Errorf("username %q doesn't match the expected node user %q", spec.Username, expected),
		}
	}

	if certReq.Subject.CommonName != spec.Username {
		return nil, fail.RuntimeError{
			Op:  "checking match between CSR subject CN and CSR username",
			Err: errors.Errorf("commonName %q is different then CSR username %q", certReq.Subject.CommonName, spec.Username),
		}
	}

	if len(certReq.Subject.Organization) != 1 {
		return nil, fail.RuntimeError{
			Op:  "checking match between CSR subject CN and CSR username",
			Err: errors.Errorf("expected only one organization but got %d instead", len(certReq.Subject.Organization)),
		}
	}

	if certReq.Subject.Organization[0] != groupNodes {
		return nil, fail.RuntimeError{
			Op:  "checking match between CSR subject CN and CSR username",
			Err: errors.Errorf("organization %q doesn't match node group %q", certReq.Subject.Organization[0], groupNodes),
		}
	}

	if len(certReq.DNSNames) == 0 && len(certReq.IPAddresses) == 0 {
		return nil, fail.RuntimeError{
			Op:  "checking CSR subject alternative names",
			Err: errors.New("at least one DNS name or IP address is required"),
		}
	}

	return validateNodeSANs(certReq, node, cluster)
}

// validateNodeSANs checks the requested DNS names and IP addresses against the hosts in the cluster config. SANs that are
// not known, but can be legitimate because the CCM assigns node addresses, are returned.
func validateNodeSANs(
	certReq *x509.CertificateRequest,
	node *kubeoneapi.HostConfig,
	cluster *kubeoneapi.KubeOneCluster,
) ([]string, error) {
	const op = "checking CSR subject alternative names"

	requested := sets.New[string]()
	for _, name := range certReq.DNSNames {
		// Kubelet never requests wildcards, and they would also match names of other hosts.
		if strings.Contains(name, "*") {
			return nil, fail.RuntimeError{
				Op:  op,
				Err: errors.Errorf("wildcard DNS name %q requested by the node %q is not allowed", name, node.Hostname),
			}
		}

		requested.Insert(normalizeSAN(name))
	}
	for _, ip := range certReq.IPAddresses {
		requested.Insert(ip.String())
	}

	external := cluster.IsExternal(*node)
	nodeAddress := cmp.Or(node.PrivateAddress, node.PublicAddress)
	nodeIPKnown := net.ParseIP(nodeAddress) != nil
	// KubeOne doesn't set kubelet --node-ip on dualstack clusters with the CCM, see the kubeadm templates.
	nodeIPConfigured := !external || !cluster.ClusterNetwork.IPFamily.IsDualstack()

	if nodeIPKnown && nodeIPConfigured && !requested.Has(normalizeSAN(nodeAddress)) {
		return nil, fail.RuntimeError{
			Op:  op,
			Err: errors.Errorf("address %q of the node %q is not requested", nodeAddress, node.Hostname),
		}
	}

	// SANs of the node itself are removed first, because hosts can share an address, e.g. publicAddress behind a NAT.
	unknown := requested.Difference(hostSANs(*node))

	for _, host := range slices.Concat(cluster.ControlPlane.Hosts, cluster.StaticWorkers.Hosts) {
		if foreign := unknown.Intersection(hostSANs(host)); foreign.Len() > 0 {
			return nil, fail.RuntimeError{
				Op:  op,
				Err: errors.Errorf("%q requested by the node %q belong to another host", sets.List(foreign), node.Hostname),
			}
		}
	}

	apiServer, err := apiServerSANs(unknown, node, cluster)
	if err != nil {
		return nil, err
	}
	if len(apiServer) > 0 {
		return nil, fail.RuntimeError{
			Op:  op,
			Err: errors.Errorf("%q requested by the node %q belong to the Kubernetes API server or services", apiServer, node.Hostname),
		}
	}

	// Without the CCM all node names and addresses come from the HostConfig. If the node address is a DNS name, its IP is
	// not known, so unknown IP addresses can't be rejected.
	if !external {
		rejected := slices.DeleteFunc(sets.List(unknown), func(san string) bool {
			return !nodeIPKnown && net.ParseIP(san) != nil
		})
		if len(rejected) > 0 {
			return nil, fail.RuntimeError{
				Op:  op,
				Err: errors.Errorf("%q requested by the node %q are not known", rejected, node.Hostname),
			}
		}
	}

	return sets.List(unknown), nil
}

// apiServerSANs returns the given normalized SANs that identify the Kubernetes API server or an address of a service. They
// are signed by the same CA as the API server certificate, so clients would trust the node as the API server.
func apiServerSANs(sans sets.Set[string], node *kubeoneapi.HostConfig, cluster *kubeoneapi.KubeOneCluster) ([]string, error) {
	endpoint := sets.New[string]()

	// The CCM can assign the API endpoint, e.g. a virtual IP, to control plane nodes. They run the API server and have its
	// certificate anyway.
	isControlPlane := slices.ContainsFunc(cluster.ControlPlane.Hosts, func(host kubeoneapi.HostConfig) bool {
		return host.Hostname == node.Hostname
	})
	if !isControlPlane {
		for _, san := range append([]string{cluster.APIEndpoint.Host}, cluster.APIEndpoint.AlternativeNames...) {
			endpoint.Insert(normalizeSAN(san))
		}
	}

	var serviceSubnets []*net.IPNet
	for _, cidr := range []string{cluster.ClusterNetwork.ServiceSubnet, cluster.ClusterNetwork.ServiceSubnetIPv6} {
		if cidr == "" {
			continue
		}

		_, subnet, err := net.ParseCIDR(cidr)
		if err != nil {
			return nil, fail.Runtime(err, "parsing service subnet %q", cidr)
		}
		serviceSubnets = append(serviceSubnets, subnet)
	}

	var found []string
	for _, san := range sets.List(sans) {
		ip := net.ParseIP(san)
		isServiceIP := ip != nil && slices.ContainsFunc(serviceSubnets, func(subnet *net.IPNet) bool {
			return subnet.Contains(ip)
		})

		if endpoint.Has(san) || isServiceIP ||
			san == "kubernetes" || san == "kubernetes.default" || strings.HasPrefix(san, "kubernetes.default.") {
			found = append(found, san)
		}
	}

	return found, nil
}

// hostSANs returns all names and addresses that the HostConfig assigns to the host.
func hostSANs(host kubeoneapi.HostConfig) sets.Set[string] {
	sans := sets.New[string]()
	for _, san := range slices.Concat([]string{host.Hostname, host.PublicAddress, host.PrivateAddress}, host.IPv6Addresses) {
		if san != "" {
			sans.Insert(normalizeSAN(san))
		}
	}

	return sans
}

// normalizeSAN makes different spellings of the same IP address or DNS name comparable.
func normalizeSAN(san string) string {
	if ip := net.ParseIP(san); ip != nil {
		return ip.String()
	}

	return strings.ToLower(strings.TrimSuffix(san, "."))
}
