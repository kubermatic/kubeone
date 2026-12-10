/*
Copyright 2021 The KubeOne Authors.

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

package resources

import (
	"fmt"
	"net"
	"strings"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/certificate/cabundle"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Names of the internal addons
const (
	AddonCCMAws                 = "ccm-aws"
	AddonAwsLoadBalancerCtrl    = "aws-load-balancer-controller"
	AddonCCMAzure               = "ccm-azure"
	AddonCCMDigitalOcean        = "ccm-digitalocean"
	AddonCCMEquinixMetal        = "ccm-equinixmetal"
	AddonCCMHetzner             = "ccm-hetzner"
	AddonCCMKubeVirt            = "ccm-kubevirt"
	AddonCCMGCP                 = "ccm-gcp"
	AddonCCMNutanix             = "ccm-nutanix"
	AddonCCMOpenStack           = "ccm-openstack"
	AddonCCMPacket              = "ccm-packet" // TODO: Remove after deprecation period.
	AddonCCMVsphere             = "ccm-vsphere"
	AddonClusterAutoscaler      = "cluster-autoscaler"
	AddonCNICanal               = "cni-canal"
	AddonCNICilium              = "cni-cilium"
	AddonCNIWeavenet            = "cni-weavenet"
	AddonCoreDNSPDB             = "coredns-pdb"
	AddonCSIExternalSnapshotter = "csi-external-snapshotter"
	AddonCSIAwsEBS              = "csi-aws-ebs"
	AddonCSIAzureDisk           = "csi-azuredisk"
	AddonCSIAzureFile           = "csi-azurefile"
	AddonCSIDigitalOcean        = "csi-digitalocean"
	AddonCSIGCPComputePD        = "csi-gcp-compute-persistent"
	AddonCSIHetzner             = "csi-hetzner"
	AddonCSIKubeVirt            = "csi-kubevirt"
	AddonCSINutanix             = "csi-nutanix"
	AddonCSIOpenStackCinder     = "csi-openstack-cinder"
	AddonCSIVMwareCloudDirector = "csi-vmware-cloud-director"
	AddonCSIVsphere             = "csi-vsphere"
	AddonMachineController      = "machinecontroller"
	AddonMetricsServer          = "metrics-server"
	AddonNodeLocalDNS           = "nodelocaldns"
	AddonNodeLocalDNSCilium     = "nodelocaldns-cilium"
	AddonOperatingSystemManager = "operating-system-manager"
	AddonBackupsRestic          = "backups-restic"
	AddonEtcdDefrag             = "etcd-defrag"
	AddonUnattendedUpgrades     = "unattended-upgrades"
)

func CloudAddons() []string {
	return []string{
		AddonCCMAws,
		AddonAwsLoadBalancerCtrl,
		AddonCCMAzure,
		AddonCCMGCP,
		AddonCCMDigitalOcean,
		AddonCCMEquinixMetal,
		AddonCCMHetzner,
		AddonCCMOpenStack,
		AddonCCMPacket,
		AddonCCMVsphere,
		AddonCSIExternalSnapshotter,
		AddonCSIAwsEBS,
		AddonCSIAzureDisk,
		AddonCSIAzureFile,
		AddonCSIDigitalOcean,
		AddonCSIGCPComputePD,
		AddonCSIHetzner,
		AddonCSIKubeVirt,
		AddonCSINutanix,
		AddonCSIOpenStackCinder,
		AddonCSIVMwareCloudDirector,
		AddonCSIVsphere,
	}
}

const (
	// NodeLocalDNSVirtualIP is the address NodeLocalDNS listens on in IPv4 and
	// IPv4-primary dual-stack clusters.
	NodeLocalDNSVirtualIP = "169.254.20.10"
	// NodeLocalDNSVirtualIPv6 is the address NodeLocalDNS listens on in IPv6-only
	// clusters, where pods can't reach the IPv4 link-local address. It's a unique
	// local address (fd00::/8), as recommended by the upstream NodeLocalDNS docs.
	NodeLocalDNSVirtualIPv6 = "fd00:169:254:20::10"
)

// NodeLocalDNSVirtualIPFor returns the address NodeLocalDNS listens on for the
// given cluster.
func NodeLocalDNSVirtualIPFor(cluster *kubeoneapi.KubeOneCluster) string {
	if cluster.ClusterNetwork.IPFamily.IsIPv6Primary() {
		return NodeLocalDNSVirtualIPv6
	}

	return NodeLocalDNSVirtualIP
}

const (
	// names used for deployments/labels/etc
	MachineControllerName        = "machine-controller"
	MachineControllerNameSpace   = metav1.NamespaceSystem
	MachineControllerWebhookName = "machine-controller-webhook"

	OperatingSystemManagerName        = "operating-system-manager"
	OperatingSystemManagerNamespace   = metav1.NamespaceSystem
	OperatingSystemManagerWebhookName = "operating-system-manager-webhook"

	MetricsServerName      = "metrics-server"
	MetricsServerNamespace = metav1.NamespaceSystem

	AwsLoadBalancerControllerWebhookName      = "aws-load-balancer-webhook-service"
	AwsLoadBalancerControllerWebhookNamespace = metav1.NamespaceSystem

	VsphereCSINamespace        = "vmware-system-csi"
	VsphereCSIWebhookName      = "vsphere-webhook-svc"
	VsphereCSIWebhookNamespace = "vmware-system-csi"
	GenericCSIWebhookName      = "snapshot-validation-service"
	GenericCSIWebhookNamespace = metav1.NamespaceSystem
)

const (
	TLSCertName          = "cert.pem"
	TLSKeyName           = "key.pem"
	KubernetesCACertName = "ca.pem"
)

const (
	KubeletImageRepository = "quay.io/kubermatic/kubelet"
)

// ClusterDNSIPs returns the DNS server IP addresses that kubelets should
// configure for pods. It's the single source of truth for both kubeadm-managed
// nodes and nodes provisioned by machine-controller/OSM.
func ClusterDNSIPs(cluster *kubeoneapi.KubeOneCluster) []string {
	if len(cluster.ClusterNetwork.ClusterDNS) > 0 {
		return cluster.ClusterNetwork.ClusterDNS
	}

	dnsServiceIP := cluster.ClusterNetwork.NthServiceSubnetIP(10)
	nodeLocalDNSIP := NodeLocalDNSVirtualIPFor(cluster)

	switch {
	case cluster.Features.NodeLocalDNS != nil && cluster.Features.NodeLocalDNS.Deploy:
		return []string{nodeLocalDNSIP}
	case cluster.ClusterNetwork.CNI != nil && cluster.ClusterNetwork.CNI.Cilium != nil && cluster.ClusterNetwork.CNI.Cilium.EnableLocalRedirectPolicy:
		return []string{nodeLocalDNSIP, dnsServiceIP}
	default:
		return []string{dnsServiceIP}
	}
}

// ClusterDNS returns ClusterDNSIPs as a comma-separated list.
func ClusterDNS(cluster *kubeoneapi.KubeOneCluster) string {
	return strings.Join(ClusterDNSIPs(cluster), ",")
}

// All returns the resource values exposed to addon templates as .Resources.
func All(cluster *kubeoneapi.KubeOneCluster) map[string]string {
	dnsServiceIP := cluster.ClusterNetwork.NthServiceSubnetIP(10)
	nodeLocalDNSIP := NodeLocalDNSVirtualIPFor(cluster)

	return map[string]string{
		"MachineControllerName":             MachineControllerName,
		"MachineControllerNameSpace":        MachineControllerNameSpace,
		"MachineControllerWebhookName":      MachineControllerWebhookName,
		"OperatingSystemManagerName":        OperatingSystemManagerName,
		"OperatingSystemManagerNamespace":   OperatingSystemManagerNamespace,
		"OperatingSystemManagerWebhookName": OperatingSystemManagerWebhookName,
		"KubeletImageRepository":            KubeletImageRepository,
		"NodeLocalDNSVirtualIP":             nodeLocalDNSIP,
		"NodeLocalDNSHealthAddress":         net.JoinHostPort(nodeLocalDNSIP, "8080"),
		"ClusterDNS":                        ClusterDNS(cluster),
		"CiliumNodeLocalDNSVirtualIP":       fmt.Sprintf("%s,%s", nodeLocalDNSIP, dnsServiceIP),
		"CABundleSSLCertFilePath":           cabundle.SSLCertFilePath,
	}
}
