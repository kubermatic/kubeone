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

package validation

import (
	"bytes"
	"crypto/x509"
	"fmt"
	"net"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	helm "k8c.io/kubeone/pkg/localhelm"
	"k8c.io/kubeone/pkg/semverutil"
	digitaloceantypes "k8c.io/machine-controller/sdk/cloudprovider/digitalocean"
	gcetypes "k8c.io/machine-controller/sdk/cloudprovider/gce"
	vspheretypes "k8c.io/machine-controller/sdk/cloudprovider/vsphere"
	"k8c.io/machine-controller/sdk/jsonutil"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/apimachinery/pkg/util/validation/field"
	netutils "k8s.io/utils/net"
	"sigs.k8s.io/yaml"
)

const (
	// MinimumSupportedVersion defines the minimum Kubernetes version supported by KubeOne.
	MinimumSupportedVersion = "1.36"
	// MaximumSupportedVersion defines the maximum Kubernetes version supported by KubeOne.
	MaximumSupportedVersion = "1.38"
)

var (
	// minVersionConstraint defines the minimum Kubernetes version supported by KubeOne
	minVersionConstraint = semverutil.MustParseConstraint(fmt.Sprintf(">= %s", MinimumSupportedVersion))
	// maxVersionConstraint defines the maximum Kubernetes version supported by KubeOne
	maxVersionConstraint = semverutil.MustParseConstraint(fmt.Sprintf("<= %s", MaximumSupportedVersion))
	// dualstackProviders defines the cloud providers that support dualstack networking.
	dualstackProviders = []string{"aws", "openstack", "vsphere", "none"}
	// journaldSizeRegex matches sizes accepted by journald, e.g. 500M or 5G.
	journaldSizeRegex = regexp.MustCompile(`^[0-9]+[KMGTPE]?$`)
)

// ValidateKubeOneCluster validates the KubeOneCluster object
func ValidateKubeOneCluster(c kubeoneapi.KubeOneCluster) field.ErrorList {
	allErrs := field.ErrorList{}

	allErrs = append(allErrs, ValidateName(c.Name, field.NewPath("name"))...)
	allErrs = append(allErrs, ValidateControlPlaneConfig(c.ControlPlane, c.ClusterNetwork, field.NewPath("controlPlane"))...)
	allErrs = append(allErrs, ValidateKubeletConfig(c.KubeletConfig, field.NewPath("kubeletConfig"))...)
	allErrs = append(allErrs, ValidateJournaldConfig(c.Journald, field.NewPath("journald"))...)
	allErrs = append(allErrs, ValidateAPIEndpoint(c.APIEndpoint, c.ControlPlane.NodeSets, field.NewPath("apiEndpoint"))...)
	allErrs = append(allErrs, ValidateCloudProviderSpec(c, field.NewPath("cloudProvider"))...)
	allErrs = append(allErrs, ValidateVersionConfig(c.Versions, field.NewPath("versions"))...)
	allErrs = append(allErrs, ValidateKubernetesSupport(c, field.NewPath(""))...)
	allErrs = append(allErrs, ValidateContainerRuntimeConfig(c.ContainerRuntime, c.Versions, field.NewPath("containerRuntime"))...)
	allErrs = append(allErrs, ValidateClusterNetworkConfig(c.ClusterNetwork, c.CloudProvider, field.NewPath("clusterNetwork"))...)
	allErrs = append(allErrs, ValidateClusterDNS(c, field.NewPath("clusterNetwork", "clusterDNS"))...)
	if c.ClusterNetwork.CNI != nil && c.ClusterNetwork.CNI.Cilium != nil {
		allErrs = append(allErrs, ValidateCilium(c.ClusterNetwork.CNI.Cilium, field.NewPath("clusterNetwork", "cni", "cilium"), c)...)
	}
	allErrs = append(allErrs, ValidateStaticWorkersConfig(c.StaticWorkers, c.ControlPlane, c.ClusterNetwork, field.NewPath("staticWorkers"))...)

	if c.MachineController != nil && c.MachineController.Deploy {
		allErrs = append(allErrs, ValidateDynamicWorkerConfig(c.DynamicWorkers, c.CloudProvider, field.NewPath("dynamicWorkers"))...)
	} else if len(c.DynamicWorkers) > 0 {
		allErrs = append(allErrs, field.Forbidden(field.NewPath("dynamicWorkers"),
			"machine-controller deployment is disabled, but the configuration still contains dynamic workers"))
	}

	if c.OperatingSystemManager.Deploy {
		allErrs = append(allErrs, ValidateOperatingSystemManager(c.MachineController, field.NewPath("operatingSystemManager"))...)
	}

	allErrs = append(allErrs, ValidateCABundle(c.CertificateAuthority.Bundle, field.NewPath("certificateAuthority", "bundle"))...)
	allErrs = append(allErrs, ValidateFeatures(c.Features, field.NewPath("features"))...)
	allErrs = append(allErrs, ValidateAddons(c.Addons, field.NewPath("addons"))...)
	allErrs = append(allErrs, ValidateRegistryConfiguration(c.RegistryConfiguration, field.NewPath("registryConfiguration"))...)
	allErrs = append(allErrs, ValidateControlPlaneComponents(c.ControlPlaneComponents, field.NewPath("controlPlaneComponents"))...)
	allErrs = append(allErrs, ValidateAuthenticationConfigurationFlags(c.Features, c.ControlPlaneComponents, field.NewPath("controlPlaneComponents", "apiServer", "flags"))...)

	return allErrs
}

// maxClusterDNSServers is the maximum number of nameservers glibc resolver
// honors in resolv.conf (MAXNS); kubelet truncates anything beyond that.
const maxClusterDNSServers = 3

// ValidateClusterDNS validates the clusterNetwork.clusterDNS override
func ValidateClusterDNS(cluster kubeoneapi.KubeOneCluster, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	clusterDNS := cluster.ClusterNetwork.ClusterDNS
	if len(clusterDNS) == 0 {
		return allErrs
	}

	if len(clusterDNS) > maxClusterDNSServers {
		allErrs = append(allErrs, field.TooMany(fldPath, len(clusterDNS), maxClusterDNSServers))
	}

	for i, ip := range clusterDNS {
		if net.ParseIP(ip) == nil {
			allErrs = append(allErrs, field.Invalid(fldPath.Index(i), ip, "must be a valid IP address"))
		}
	}

	if cluster.Features.NodeLocalDNS != nil && cluster.Features.NodeLocalDNS.Deploy {
		allErrs = append(allErrs, field.Invalid(fldPath, clusterDNS, "cannot be used together with features.nodeLocalDNS.deploy; disable nodeLocalDNS when overriding clusterDNS"))
	}

	return allErrs
}

func ValidateCilium(cilium *kubeoneapi.CiliumSpec, cilFld *field.Path, cluster kubeoneapi.KubeOneCluster) field.ErrorList {
	allErrs := field.ErrorList{}

	// validate cilium local redirect policy requires nodeLocalDNS to be disabled
	if cilium.EnableLocalRedirectPolicy && cluster.Features.NodeLocalDNS != nil && cluster.Features.NodeLocalDNS.Deploy {
		allErrs = append(
			allErrs,
			field.Invalid(
				cilFld.Child("enableLocalRedirectPolicy"),
				cilium.EnableLocalRedirectPolicy,
				"cannot be used together with features.nodeLocalDNS.deploy; disable nodeLocalDNS when using Cilium Local Redirect Policy",
			),
		)
	}

	// validated cilium kube-proxy replacement
	if cilium.KubeProxyReplacement && (cluster.ClusterNetwork.KubeProxy == nil || !cluster.ClusterNetwork.KubeProxy.SkipInstallation) {
		allErrs = append(
			allErrs,
			field.Invalid(
				cilFld.Child("kubeProxyReplacement"),
				cilium.KubeProxyReplacement,
				".cilium.kubeProxyReplacement cannot be set with kube-proxy enabled",
			),
		)
	}

	if cilium.EnableGatewayAPI && !cilium.KubeProxyReplacement {
		allErrs = append(
			allErrs,
			field.Invalid(
				cilFld.Child("enableGatewayAPI"),
				cilium.EnableGatewayAPI,
				"enableGatewayAPI requires kubeProxyReplacement to be enabled",
			),
		)
	}

	// validate cilium local redirect policy requires kube-proxy replacement
	if cilium.EnableLocalRedirectPolicy && !cilium.KubeProxyReplacement {
		allErrs = append(
			allErrs,
			field.Invalid(
				cilFld.Child("enableLocalRedirectPolicy"),
				cilium.EnableLocalRedirectPolicy,
				"enableLocalRedirectPolicy requires kubeProxyReplacement to be enabled",
			),
		)
	}

	return allErrs
}

// ValidateName validates the Name of cluster
func ValidateName(name string, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if name == "" {
		allErrs = append(allErrs, field.Invalid(fldPath, name, "can't be empty"))
	}

	for _, err := range validation.IsDNS1123Subdomain(name) {
		allErrs = append(allErrs, field.Invalid(fldPath, name, err))
	}

	return allErrs
}

// ValidateControlPlaneConfig validates the ControlPlaneConfig structure
func ValidateControlPlaneConfig(c kubeoneapi.ControlPlaneConfig, clusterNetwork kubeoneapi.ClusterNetworkConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	switch {
	case len(c.Hosts) > 0:
		allErrs = append(allErrs, ValidateHostConfig(c.Hosts, clusterNetwork, fldPath.Child("hosts"))...)

		for idx, host := range c.Hosts {
			if host.NoExternal {
				allErrs = append(allErrs, field.Forbidden(
					fldPath.Child("hosts").Index(idx).Child("noExternal"),
					"noExternal is supported only for static workers",
				))
			}
		}
	case len(c.NodeSets) > 0:
		allErrs = append(allErrs, ValidateControlPlaneMachines(c.NodeSets, fldPath.Child("nodeSets"))...)
	default:
		allErrs = append(
			allErrs,
			field.Invalid(fldPath, "", ".controlPlane.Hosts or .controlPlane.NodeSets is a required field. There must be at least one control plane instance in the cluster."),
		)
	}

	return allErrs
}

func ValidateControlPlaneMachines(nodeSets []kubeoneapi.NodeSet, fld *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if len(nodeSets)%2 == 0 {
		allErrs = append(allErrs, field.Invalid(fld, "", "number of control plane machines must be odd"))
	}

	// TBD

	return allErrs
}

// ValidateAPIEndpoint validates the APIEndpoint structure
func ValidateAPIEndpoint(a kubeoneapi.APIEndpoint, nodeSets []kubeoneapi.NodeSet, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if len(a.Host) == 0 && len(nodeSets) == 0 {
		allErrs = append(allErrs, field.Required(fldPath.Child("host"), ".apiEndpoint.host is a required field"))
	}
	if a.Port <= 0 {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("port"), a.Port, "apiEndpoint.port must be greater than 0"))
	}
	if a.Port > 65535 {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("port"), a.Port, "apiEndpoint.Port must be lower than 65535"))
	}

	visited := make(map[string]bool)
	for _, altName := range a.AlternativeNames {
		if visited[altName] {
			allErrs = append(allErrs, field.Invalid(fldPath, altName, "duplicates are not allowed in alternative names"))

			break
		}
		visited[altName] = true
	}

	return allErrs
}

// ValidateCloudProviderSpec validates the CloudProviderSpec structure
//
//nolint:gocyclo
func ValidateCloudProviderSpec(cluster kubeoneapi.KubeOneCluster, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}
	providerSpec := cluster.CloudProvider
	networkConfig := cluster.ClusterNetwork

	providerFound := false
	if providerSpec.AWS != nil {
		awsFld := fldPath.Child("aws")
		if networkConfig.IPFamily.IsDualstack() && providerSpec.External && len(providerSpec.CloudConfig) == 0 {
			allErrs = append(allErrs, field.Required(fldPath.Child("cloudConfig"), "cloudConfig is required for dualstack clusters for aws provider"))
		}
		providerFound = true
		allErrs = append(allErrs, validateAWSSpec(providerSpec.AWS, awsFld)...)
	}
	if providerSpec.Azure != nil {
		azureFld := fldPath.Child("azure")
		if providerFound {
			allErrs = append(allErrs, field.Forbidden(azureFld, "only one provider can be used at the same time"))
		}
		if len(providerSpec.CloudConfig) == 0 {
			allErrs = append(allErrs, field.Required(fldPath.Child("cloudConfig"), ".cloudProvider.cloudConfig is required for azure provider"))
		}
		providerFound = true
		allErrs = append(allErrs, validateAzureSpec(providerSpec.Azure, azureFld)...)
	}
	if providerSpec.DigitalOcean != nil {
		if providerFound {
			allErrs = append(allErrs, field.Forbidden(fldPath.Child("digitalocean"), "only one provider can be used at the same time"))
		}
		providerFound = true
		allErrs = append(allErrs, validateDigitalOceanSpec(providerSpec.DigitalOcean, cluster.Name, cluster.ControlPlane.NodeSets, fldPath.Child("digitalocean"))...)
	}
	if providerSpec.GCE != nil {
		gceFld := fldPath.Child("gce")
		if providerFound {
			allErrs = append(allErrs, field.Forbidden(gceFld, "only one provider can be used at the same time"))
		}
		providerFound = true
		allErrs = append(allErrs, validateGCESpec(providerSpec.GCE, cluster.Name, cluster.ControlPlane.NodeSets, gceFld)...)
	}
	if providerSpec.Hetzner != nil {
		hetznerFld := fldPath.Child("hetzner")
		if providerFound {
			allErrs = append(allErrs, field.Forbidden(hetznerFld, "only one provider can be used at the same time"))
		}
		providerFound = true
		allErrs = append(allErrs, validateHetznerSpec(providerSpec.Hetzner, hetznerFld)...)
	}
	if providerSpec.Kubevirt != nil {
		kubevirtFld := fldPath.Child("kubevirt")
		if providerFound {
			allErrs = append(allErrs, field.Forbidden(kubevirtFld, "only one provider can be used at the same time"))
		}
		providerFound = true
		allErrs = append(allErrs, validateKubevirtSpec(providerSpec.Kubevirt, kubevirtFld)...)

		if providerSpec.DisableBundledCSIDrivers {
			if len(providerSpec.Kubevirt.StorageClasses) > 0 {
				allErrs = append(allErrs, field.Forbidden(kubevirtFld.Child("storageClasses"),
					"can't be used together with .cloudProvider.disableBundledCSIDrivers"))
			}
			if len(providerSpec.Kubevirt.VolumeSnapshotClasses) > 0 {
				allErrs = append(allErrs, field.Forbidden(kubevirtFld.Child("volumeSnapshotClasses"),
					"can't be used together with .cloudProvider.disableBundledCSIDrivers"))
			}
		}

		// When KubeVirt managed control plane is used without a load balancer
		// (cloudProvider.kubevirt.controlPlane is nil), the user must provide
		// apiEndpoint.host explicitly because there's no LB to provide one.
		if len(cluster.ControlPlane.NodeSets) > 0 && providerSpec.Kubevirt.ControlPlane == nil && len(cluster.APIEndpoint.Host) == 0 {
			allErrs = append(allErrs, field.Required(field.NewPath("apiEndpoint", "host"),
				".apiEndpoint.host is required when using KubeVirt managed control plane without .cloudProvider.kubevirt.controlPlane"))
		}
	}
	if providerSpec.Nutanix != nil {
		if providerFound {
			allErrs = append(allErrs, field.Forbidden(fldPath.Child("nutanix"), "only one provider can be used at the same time"))
		}
		providerFound = true
	}
	if providerSpec.Openstack != nil {
		openstackFld := fldPath.Child("openstack")
		if providerFound {
			allErrs = append(allErrs, field.Forbidden(openstackFld, "only one provider can be used at the same time"))
		}
		if len(providerSpec.CloudConfig) == 0 {
			allErrs = append(allErrs, field.Required(fldPath.Child("cloudConfig"), ".cloudProvider.cloudConfig is required for openstack provider"))
		}
		providerFound = true
		allErrs = append(allErrs, validateOpenstackSpec(providerSpec.Openstack, openstackFld)...)
	}
	if providerSpec.EquinixMetal != nil {
		if providerFound {
			allErrs = append(allErrs, field.Forbidden(fldPath.Child("equinixmetal"), "only one provider can be used at the same time"))
		}
		providerFound = true
	}
	if providerSpec.VMwareCloudDirector != nil {
		if providerFound {
			allErrs = append(allErrs, field.Forbidden(fldPath.Child("vmwareCloudDirector"), "only one provider can be used at the same time"))
		}
		providerFound = true
		if providerSpec.External {
			allErrs = append(allErrs, field.Forbidden(fldPath.Child("external"), "external cloud provider is not supported for VMware Cloud Director clusters"))
		}
	}
	if providerSpec.Vsphere != nil {
		if providerFound {
			allErrs = append(allErrs, field.Forbidden(fldPath.Child("vsphere"), "only one provider can be used at the same time"))
		}
		if len(providerSpec.CloudConfig) == 0 {
			allErrs = append(allErrs, field.Required(fldPath.Child("cloudConfig"), ".cloudProvider.cloudConfig is required for vSphere provider"))
		}
		if providerSpec.External && !providerSpec.DisableBundledCSIDrivers && len(providerSpec.CSIConfig) == 0 {
			allErrs = append(allErrs, field.Required(fldPath.Child("csiConfig"), ".cloudProvider.csiConfig is required for vSphere provider"))
		}
		providerFound = true
		allErrs = append(allErrs, validateVsphereControlPlane(cluster)...)
	}
	if providerSpec.None != nil {
		if providerFound {
			allErrs = append(allErrs, field.Forbidden(fldPath.Child("none"), "only one provider can be used at the same time"))
		}
		if cluster.MachineController != nil && cluster.MachineController.Deploy {
			allErrs = append(allErrs, field.Forbidden(fldPath.Child("none"), "machine-controller requires a cloud provider"))
		}
		if cluster.OperatingSystemManager != nil && cluster.OperatingSystemManager.Deploy {
			allErrs = append(allErrs, field.Forbidden(fldPath.Child("none"), "operating-system-manager requires a cloud provider"))
		}
		providerFound = true
	}

	if !providerFound {
		allErrs = append(allErrs, field.Invalid(fldPath, "", "provider must be specified"))
	}

	if providerSpec.DisableBundledCSIDrivers && len(providerSpec.CSIConfig) > 0 {
		allErrs = append(allErrs, field.Forbidden(fldPath.Child("csiConfig"), ".cloudProvider.csiConfig is mutually exclusive with .cloudProvider.disableBundledCSIDrivers"))
	}

	if providerSpec.Vsphere == nil && len(providerSpec.CSIConfig) > 0 {
		allErrs = append(allErrs, field.Forbidden(fldPath.Child("csiConfig"), ".cloudProvider.csiConfig is currently supported only for vsphere clusters"))
	}

	return allErrs
}

// awsResourceNameMaxLength is the max length AWS accepts for NLB/Target Group names.
const awsResourceNameMaxLength = 32

// digitalOceanResourceNameMaxLength is the max length DigitalOcean accepts for load balancer and tag names.
const digitalOceanResourceNameMaxLength = 255

// digitalOceanDropletNameMaxLength is the max length of a control plane
// droplet name "<cluster>-<nodeSet>-<idx>". It becomes the hostname and node
// name, so it must fit in a DNS label. The droplet tags KubeOne derives from it
// (at most 255 characters) then always fit as well.
const digitalOceanDropletNameMaxLength = 63

func validateAWSSpec(awsSpec *kubeoneapi.AWSSpec, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList

	if awsSpec.ControlPlane != nil {
		if awsSpec.Region == "" {
			allErrs = append(allErrs, field.Required(fldPath.Child("region"), "region is required when controlPlane is specified"))
		}

		lbNameFld := fldPath.Child("controlPlane").Child("loadBalancer").Child("name")
		if name := awsSpec.ControlPlane.LoadBalancer.Name; len(name) > awsResourceNameMaxLength {
			allErrs = append(allErrs, field.Invalid(lbNameFld, name, fmt.Sprintf("loadBalancer name must not exceed %d characters", awsResourceNameMaxLength)))
		}
	}

	return allErrs
}

func validateHetznerSpec(hetznerSpec *kubeoneapi.HetznerSpec, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList

	if hetznerSpec.ControlPlane != nil {
		if hetznerSpec.NetworkID == "" {
			allErrs = append(allErrs, field.Required(fldPath.Child("networkID"), "networkID is required controlPlane is specified"))
		}
	}

	return allErrs
}

// validateGCESpec validates the GCE managed control plane. GCE resource names
// must match gceResourceNameRegex, see
// https://docs.cloud.google.com/compute/docs/naming-resources
func validateGCESpec(gceSpec *kubeoneapi.GCESpec, clusterName string, nodeSets []kubeoneapi.NodeSet, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList

	if len(nodeSets) == 0 {
		return allErrs
	}

	var lb kubeoneapi.GCELoadBalancer
	if gceSpec.ControlPlane != nil {
		lb = gceSpec.ControlPlane.LoadBalancer
	}
	lbFld := fldPath.Child("controlPlane", "loadBalancer")

	// Label values allow the same characters as resource names, plus "_"
	if !isGCEResourceName(clusterName) {
		allErrs = append(allErrs, field.Invalid(field.NewPath("name"), clusterName, "cluster name is used in GCE resource names and labels, it "+gceResourceNameMsg))
	}

	if lb.Name != "" {
		for _, name := range []string{lb.Name, lb.Name + "-6443", lb.Name + "-6443-hc"} {
			if !isGCEResourceName(name) {
				allErrs = append(allErrs, field.Invalid(lbFld.Child("name"), name, gceResourceNameMsg))
			}
		}
	}
	if tag := clusterName + "-control-plane"; !isGCEResourceName(tag) {
		allErrs = append(allErrs, field.Invalid(field.NewPath("name"), tag, "control plane network tag \"<cluster name>-control-plane\": "+gceResourceNameMsg))
	}

	for i, cidr := range lb.AllowedSourceRanges {
		ip, _, err := net.ParseCIDR(cidr)
		switch {
		case err != nil:
			allErrs = append(allErrs, field.Invalid(lbFld.Child("allowedSourceRanges").Index(i), cidr, "must be a valid CIDR"))
		case ip.To4() == nil:
			allErrs = append(allErrs, field.Invalid(lbFld.Child("allowedSourceRanges").Index(i), cidr, "must be an IPv4 CIDR, the load balancer is IPv4 only"))
		}
	}

	nodeSetsFld := field.NewPath("controlPlane", "nodeSets")
	for i, ns := range nodeSets {
		nsFld := nodeSetsFld.Index(i)

		// The instance name the provider generates for the highest replica index
		if name := ns.MachineName(clusterName, max(ns.Replicas-1, 0)); !isGCEResourceName(name) {
			allErrs = append(allErrs, field.Invalid(nsFld, name, "control plane instance name \"<cluster name>-<nodeSet name>-<replica index>\": "+gceResourceNameMsg))
		}

		var rawConfig gcetypes.RawConfig
		if err := jsonutil.StrictUnmarshal(ns.CloudProviderSpec, &rawConfig); err != nil {
			allErrs = append(allErrs, field.Invalid(nsFld.Child("cloudProviderSpec"), string(ns.CloudProviderSpec), fmt.Sprintf("invalid gce cloudProviderSpec: %v", err)))

			continue
		}

		specFld := nsFld.Child("cloudProviderSpec")
		// KubeOne checks the ownership of the VMs before deleting them with the
		// credentials service account and its project. An inline service account
		// can point the driver at another project, where that check doesn't run.
		if sa := rawConfig.ServiceAccount; sa.Value != "" || sa.SecretKeyRef.Name != "" || sa.ConfigMapKeyRef.Name != "" {
			allErrs = append(allErrs, field.Forbidden(specFld.Child("serviceAccount"), "serviceAccount must not be set in the config, use GOOGLE_CREDENTIALS credentials instead"))
		}

		// The load balancer can only reference VMs of its own project
		if p := rawConfig.ProjectID.Value; p != "" && lb.ProjectID != "" && p != lb.ProjectID {
			allErrs = append(allErrs, field.Invalid(specFld.Child("projectID"), p, fmt.Sprintf("must be the load balancer project %q", lb.ProjectID)))
		}

		zone := rawConfig.Zone.Value
		switch {
		case zone == "":
			allErrs = append(allErrs, field.Required(specFld.Child("zone"), "zone is required for control plane nodeSets"))
		case lb.Region != "" && !strings.HasPrefix(zone, lb.Region+"-"):
			allErrs = append(allErrs, field.Invalid(specFld.Child("zone"), zone, fmt.Sprintf("zone must be in the load balancer region %q", lb.Region)))
		case lb.Name != "" && !isGCEResourceName(lb.Name+"-"+zone):
			allErrs = append(allErrs, field.Invalid(lbFld.Child("name"), lb.Name+"-"+zone, "network endpoint group name \"<load balancer name>-<zone>\": "+gceResourceNameMsg))
		}
	}

	// The networks of the nodeSets are checked when the load balancer is
	// ensured, subnetworks have to be looked up for that

	return allErrs
}

const gceResourceNameMsg = "must be 1-63 lowercase letters, digits or \"-\", start with a letter and not end with \"-\""

var gceResourceNameRegex = regexp.MustCompile(`^[a-z]([-a-z0-9]*[a-z0-9])?$`)

func isGCEResourceName(name string) bool {
	return len(name) <= 63 && gceResourceNameRegex.MatchString(name)
}

func validateOpenstackSpec(openstackSpec *kubeoneapi.OpenstackSpec, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList

	if openstackSpec.ControlPlane != nil {
		lbFld := fldPath.Child("controlPlane").Child("loadBalancer")
		if openstackSpec.ControlPlane.LoadBalancer.Name == "" {
			allErrs = append(allErrs, field.Required(lbFld.Child("name"), "loadBalancer name is required when controlPlane is specified"))
		}
	}

	return allErrs
}

func validateAzureSpec(azureSpec *kubeoneapi.AzureSpec, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList

	if azureSpec.ControlPlane != nil {
		lbFld := fldPath.Child("controlPlane").Child("loadBalancer")
		sku := azureSpec.ControlPlane.LoadBalancer.Sku
		if sku != "" && sku != "Basic" && sku != "Standard" {
			allErrs = append(allErrs, field.NotSupported(lbFld.Child("sku"), sku, []string{"Basic", "Standard"}))
		}
	}

	return allErrs
}

// digitalOceanSupportedOperatingSystems are the operating systems supported by
// the machine-controller DigitalOcean driver
var digitalOceanSupportedOperatingSystems = []string{
	string(kubeoneapi.OperatingSystemNameUbuntu),
	string(kubeoneapi.OperatingSystemNameRockyLinux),
}

// vsphereUnsupportedOperatingSystems lists operating systems that can't be
// used for vSphere managed control plane nodes: the vSphere driver passes
// Flatcar user data as Ignition config, but KubeOne renders cloud-config.
var vsphereUnsupportedOperatingSystems = []kubeoneapi.OperatingSystemName{
	kubeoneapi.OperatingSystemNameFlatcar,
}

func validateVsphereControlPlane(cluster kubeoneapi.KubeOneCluster) field.ErrorList {
	var allErrs field.ErrorList

	nodeSets := cluster.ControlPlane.NodeSets
	if len(nodeSets) == 0 {
		return allErrs
	}

	// vSphere has no load balancer, so the API endpoint must be provided.
	if len(cluster.APIEndpoint.Host) == 0 {
		allErrs = append(allErrs, field.Required(field.NewPath("apiEndpoint", "host"),
			".apiEndpoint.host is required when using vSphere managed control plane"))
	}

	nodeSetsFld := field.NewPath("controlPlane", "nodeSets")
	for i, ns := range nodeSets {
		nsFld := nodeSetsFld.Index(i)

		if slices.Contains(vsphereUnsupportedOperatingSystems, ns.OperatingSystem) {
			allErrs = append(allErrs, field.Invalid(nsFld.Child("operatingSystem"), ns.OperatingSystem, "operating system is not supported for vSphere managed control plane"))
		}

		var rawConfig vspheretypes.RawConfig
		if err := jsonutil.StrictUnmarshal(ns.CloudProviderSpec, &rawConfig); err != nil {
			allErrs = append(allErrs, field.Invalid(nsFld.Child("cloudProviderSpec"), string(ns.CloudProviderSpec), fmt.Sprintf("invalid vsphere cloudProviderSpec: %v", err)))

			continue
		}

		specFld := nsFld.Child("cloudProviderSpec")
		if rawConfig.Username.Value != "" || rawConfig.Password.Value != "" {
			allErrs = append(allErrs, field.Forbidden(specFld, "username and password must not be set in the config, use VSPHERE_USER and VSPHERE_PASSWORD credentials instead"))
		}
		if rawConfig.TemplateVMName.Value == "" {
			allErrs = append(allErrs, field.Required(specFld.Child("templateVMName"), "templateVMName is required"))
		}
		if rawConfig.Datacenter.Value == "" {
			allErrs = append(allErrs, field.Required(specFld.Child("datacenter"), "datacenter is required"))
		}
		if rawConfig.Datastore.Value == "" && rawConfig.DatastoreCluster.Value == "" {
			allErrs = append(allErrs, field.Required(specFld.Child("datastore"), "one of datastore or datastoreCluster is required"))
		}
	}

	return allErrs
}

func validateDigitalOceanSpec(doSpec *kubeoneapi.DigitalOceanSpec, clusterName string, nodeSets []kubeoneapi.NodeSet, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList

	if len(nodeSets) == 0 {
		return allErrs
	}

	var lb kubeoneapi.DigitalOceanLoadBalancer
	if doSpec.ControlPlane != nil {
		lb = doSpec.ControlPlane.LoadBalancer
	}
	lbFld := fldPath.Child("controlPlane", "loadBalancer")

	if len(lb.Name) > digitalOceanResourceNameMaxLength {
		allErrs = append(allErrs, field.Invalid(lbFld.Child("name"), lb.Name, fmt.Sprintf("loadBalancer name must not exceed %d characters", digitalOceanResourceNameMaxLength)))
	}
	if lb.SizeUnit > 100 {
		allErrs = append(allErrs, field.Invalid(lbFld.Child("sizeUnit"), lb.SizeUnit, "sizeUnit must be between 1 and 100"))
	}

	nodeSetsFld := field.NewPath("controlPlane", "nodeSets")
	regions := sets.New[string]()

	for i, ns := range nodeSets {
		nsFld := nodeSetsFld.Index(i)

		// The droplet name the provider generates for the highest replica index
		if dropletName := ns.MachineName(clusterName, max(ns.Replicas-1, 0)); len(dropletName) > digitalOceanDropletNameMaxLength {
			allErrs = append(allErrs, field.Invalid(nsFld, dropletName, fmt.Sprintf("control plane droplet name \"<cluster name>-<nodeSet name>-<replica index>\" must not exceed %d characters, it's used as hostname; shorten the cluster or nodeSet name", digitalOceanDropletNameMaxLength)))
		}

		if !slices.Contains(digitalOceanSupportedOperatingSystems, string(ns.OperatingSystem)) {
			allErrs = append(allErrs, field.NotSupported(nsFld.Child("operatingSystem"), ns.OperatingSystem, digitalOceanSupportedOperatingSystems))
		}

		var rawConfig digitaloceantypes.RawConfig
		if err := jsonutil.StrictUnmarshal(ns.CloudProviderSpec, &rawConfig); err != nil {
			allErrs = append(allErrs, field.Invalid(nsFld.Child("cloudProviderSpec"), string(ns.CloudProviderSpec), fmt.Sprintf("invalid digitalocean cloudProviderSpec: %v", err)))

			continue
		}

		specFld := nsFld.Child("cloudProviderSpec")
		if rawConfig.Token.Value != "" || rawConfig.Token.SecretKeyRef.Name != "" || rawConfig.Token.ConfigMapKeyRef.Name != "" {
			allErrs = append(allErrs, field.Forbidden(specFld.Child("token"), "token must not be set in the config, use DIGITALOCEAN_TOKEN credentials instead"))
		}
		if rawConfig.Region.Value == "" {
			allErrs = append(allErrs, field.Required(specFld.Child("region"), "region is required"))
		} else {
			regions.Insert(rawConfig.Region.Value)
		}
		if rawConfig.Size.Value == "" {
			allErrs = append(allErrs, field.Required(specFld.Child("size"), "size is required"))
		}
		if v := rawConfig.PrivateNetworking.Value; v != nil && !*v {
			allErrs = append(allErrs, field.Invalid(specFld.Child("private_networking"), *v, "private_networking must be enabled for control plane droplets"))
		}
	}

	if regions.Len() > 1 {
		allErrs = append(allErrs, field.Invalid(nodeSetsFld, sets.List(regions), "all control plane nodeSets must use the same region"))
	}
	if lb.Region != "" && regions.Len() == 1 && !regions.Has(lb.Region) {
		allErrs = append(allErrs, field.Invalid(lbFld.Child("region"), lb.Region, "loadBalancer region must match the control plane nodeSets region"))
	}

	return allErrs
}

func validateKubevirtSpec(kubevirtSpec *kubeoneapi.KubevirtSpec, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList

	if kubevirtSpec.InfraNamespace == "" {
		allErrs = append(allErrs, field.Required(fldPath.Child("infraNamespace"), "is required for kubevirt provider"))
	}

	allErrs = append(allErrs, validateKubevirtStorageClasses(kubevirtSpec.StorageClasses, fldPath.Child("storageClasses"))...)
	allErrs = append(allErrs, validateKubevirtVolumeSnapshotClasses(kubevirtSpec.VolumeSnapshotClasses, fldPath.Child("volumeSnapshotClasses"))...)

	return allErrs
}

// kubevirtClassNamePrefix is prepended by kubevirt-csi-driver-operator to the infra class name to name the class it
// creates in the cluster.
const kubevirtClassNamePrefix = "kubevirt-"

func validateKubevirtClassName(name string, fldPath *field.Path, seen sets.Set[string]) field.ErrorList {
	var allErrs field.ErrorList

	if name == "" {
		return append(allErrs, field.Required(fldPath, "is required"))
	}
	for _, msg := range validation.IsDNS1123Subdomain(kubevirtClassNamePrefix + name) {
		allErrs = append(allErrs, field.Invalid(fldPath, name, msg))
	}
	if seen.Has(name) {
		allErrs = append(allErrs, field.Duplicate(fldPath, name))
	}
	seen.Insert(name)

	return allErrs
}

func validateKubevirtStorageClasses(storageClasses []kubeoneapi.KubevirtStorageClass, fldPath *field.Path) field.ErrorList {
	var (
		allErrs  field.ErrorList
		seen     = sets.New[string]()
		defaults int
	)

	for i, sc := range storageClasses {
		scFld := fldPath.Index(i)

		allErrs = append(allErrs, validateKubevirtClassName(sc.InfraStorageClassName, scFld.Child("infraStorageClassName"), seen)...)

		if sc.IsDefaultClass {
			defaults++
		}

		switch sc.Bus {
		case "", "virtio", "scsi", "sata":
		default:
			allErrs = append(allErrs, field.NotSupported(scFld.Child("bus"), sc.Bus, []string{"virtio", "scsi", "sata"}))
		}

		switch sc.VolumeBindingMode {
		case "", storagev1.VolumeBindingImmediate, storagev1.VolumeBindingWaitForFirstConsumer:
		default:
			allErrs = append(allErrs, field.NotSupported(scFld.Child("volumeBindingMode"), sc.VolumeBindingMode,
				[]storagev1.VolumeBindingMode{storagev1.VolumeBindingImmediate, storagev1.VolumeBindingWaitForFirstConsumer}))
		}

		switch sc.ReclaimPolicy {
		case "", corev1.PersistentVolumeReclaimDelete, corev1.PersistentVolumeReclaimRetain:
		case corev1.PersistentVolumeReclaimRecycle:
			allErrs = append(allErrs, field.NotSupported(scFld.Child("reclaimPolicy"), sc.ReclaimPolicy,
				[]corev1.PersistentVolumeReclaimPolicy{corev1.PersistentVolumeReclaimDelete, corev1.PersistentVolumeReclaimRetain}))
		}
	}

	if defaults > 1 {
		allErrs = append(allErrs, field.Invalid(fldPath, defaults, "only one StorageClass can have isDefaultClass set"))
	}

	return allErrs
}

func validateKubevirtVolumeSnapshotClasses(volumeSnapshotClasses []kubeoneapi.KubevirtVolumeSnapshotClass, fldPath *field.Path) field.ErrorList {
	var (
		allErrs  field.ErrorList
		seen     = sets.New[string]()
		defaults int
	)

	for i, vsc := range volumeSnapshotClasses {
		vscFld := fldPath.Index(i)

		allErrs = append(allErrs, validateKubevirtClassName(vsc.InfraVolumeSnapshotClass, vscFld.Child("infraVolumeSnapshotClass"), seen)...)

		if vsc.IsDefaultClass {
			defaults++
		}

		switch vsc.DeletionPolicy {
		case "", "Delete", "Retain":
		default:
			allErrs = append(allErrs, field.NotSupported(vscFld.Child("deletionPolicy"), vsc.DeletionPolicy, []string{"Delete", "Retain"}))
		}
	}

	if defaults > 1 {
		allErrs = append(allErrs, field.Invalid(fldPath, defaults, "only one VolumeSnapshotClass can have isDefaultClass set"))
	}

	return allErrs
}

// ValidateVersionConfig validates the VersionConfig structure
func ValidateVersionConfig(version kubeoneapi.VersionConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	v, err := semver.NewVersion(version.Kubernetes)
	if err != nil {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("kubernetes"), version, ".versions.kubernetes is not a semver string"))

		return allErrs
	}

	if strings.HasPrefix(version.Kubernetes, "v") {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("kubernetes"), version, ".versions.kubernetes can't start with a leading 'v'"))
	}

	if valid, errs := minVersionConstraint.Validate(v); !valid {
		for _, err := range errs {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("kubernetes"), version, fmt.Sprintf("kubernetes version does not satisfy version constraint '%s': %s. You need to use an older KubeOne version to upgrade your cluster to a supported version. Please refer to the Compatibility section of docs for more details.", minVersionConstraint, err.Error())))
		}
	}

	if valid, errs := maxVersionConstraint.Validate(v); !valid {
		for _, err := range errs {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("kubernetes"), version, fmt.Sprintf("kubernetes version does not satisfy version constraint '%s': %s. This version is not yet supported. Please refer to the Compatibility section of docs for more details.", maxVersionConstraint, err.Error())))
		}
	}

	return allErrs
}

func ValidateKubernetesSupport(c kubeoneapi.KubeOneCluster, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if strings.Contains(c.Versions.Kubernetes, "-eks-") {
		return append(allErrs, field.Invalid(fldPath.Child("versions").Child("kubernetes"), c.Versions.Kubernetes, "Amazon EKS-D clusters are not supported by KubeOne 1.4+"))
	}

	v, err := semver.NewVersion(c.Versions.Kubernetes)
	if err != nil {
		return append(allErrs, field.Invalid(fldPath.Child("versions").Child("kubernetes"), c.Versions.Kubernetes, ".versions.kubernetes is not a semver string"))
	}

	if !c.CloudProvider.External {
		switch {
		case c.CloudProvider.AWS != nil && v.Minor() >= 27:
			// The in-tree cloud provider for AWS has been removed in Kubernetes 1.27.
			allErrs = append(allErrs, field.Invalid(fldPath.Child("cloudProvider").Child("external"), c.CloudProvider.External, "kubernetes 1.27 and newer doesn't support in-tree cloud provider with aws"))
		case c.CloudProvider.Azure != nil && v.Minor() >= 29:
			// The in-tree cloud provider for Azure has been removed in Kubernetes 1.29.
			allErrs = append(allErrs, field.Invalid(fldPath.Child("cloudProvider").Child("external"), c.CloudProvider.External, "kubernetes 1.29 and newer doesn't support in-tree cloud provider with azure"))
		case c.CloudProvider.GCE != nil && v.Minor() >= 29:
			// The in-tree cloud provider for GCE has been removed in Kubernetes 1.29.
			allErrs = append(allErrs, field.Invalid(fldPath.Child("cloudProvider").Child("external"), c.CloudProvider.External, "kubernetes 1.29 and newer doesn't support in-tree cloud provider with gce"))
		case c.CloudProvider.Openstack != nil && v.Minor() >= 26:
			// The in-tree cloud provider for OpenStack has been removed in Kubernetes 1.26.
			allErrs = append(allErrs, field.Invalid(fldPath.Child("cloudProvider").Child("external"), c.CloudProvider.External, "kubernetes 1.26 and newer doesn't support in-tree cloud provider with openstack"))
		case c.CloudProvider.Vsphere != nil && v.Minor() >= 25:
			// We require external CCM/CSI on vSphere starting with Kubernetes 1.25
			// because the in-tree volume plugin requires the CSI driver to be
			// deployed for Kubernetes 1.25 and newer.
			// Existing clusters running the in-tree cloud provider must be migrated
			// to the external CCM/CSI before upgrading to Kubernetes 1.25.
			allErrs = append(allErrs, field.Invalid(fldPath.Child("cloudProvider").Child("external"), c.CloudProvider.External, "kubernetes 1.25 and newer doesn't support in-tree cloud provider with vsphere"))
		}
	}

	return allErrs
}

func ValidateContainerRuntimeConfig(cr kubeoneapi.ContainerRuntimeConfig, _ kubeoneapi.VersionConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	allCRs := []any{
		cr.Containerd,
	}

	var found bool
	for _, x := range allCRs {
		if !reflect.ValueOf(x).IsNil() {
			if found {
				allErrs = append(allErrs, field.Invalid(fldPath, x, "only 1 container runtime can be activated"))
			}
			found = true
		}
	}

	if cr.Containerd != nil && cr.Containerd.Registries != nil {
		registriesPath := fldPath.Child("containerd").Child("registries")
		if _, hasDefault := cr.Containerd.Registries["_default"]; hasDefault {
			allErrs = append(allErrs, field.Invalid(registriesPath.Key("_default"), "_default",
				`"_default" is not a valid registry name; use "*" for the catch-all registry configuration`))
		}

		// Detect multiple registry keys that resolve to the same host.
		// Containerd's certs.d/ supports one hosts.toml per host, so
		// conflicting entries (e.g. "gitlab.com/org1" and "gitlab.com/org2")
		// would overwrite each other.
		hostSeen := make(map[string]string) // host -> first registry key
		for registryName := range cr.Containerd.Registries {
			host := registryName
			if i := strings.IndexByte(host, '/'); i >= 0 {
				host = host[:i]
			}
			if first, ok := hostSeen[host]; ok && first != registryName {
				allErrs = append(allErrs, field.Invalid(registriesPath.Key(registryName), registryName,
					fmt.Sprintf("conflicts with %q: both resolve to the same host %q", first, host)))
			} else {
				hostSeen[host] = registryName
			}
		}
	}

	return allErrs
}

// ValidateClusterNetworkConfig validates the ClusterNetworkConfig structure
func ValidateClusterNetworkConfig(netConf kubeoneapi.ClusterNetworkConfig, prov kubeoneapi.CloudProviderSpec, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	allErrs = append(allErrs, validateIPFamily(netConf.IPFamily, prov, fldPath.Child("ipFamily"))...)
	allErrs = append(allErrs, validateCIDRs(netConf, fldPath)...)
	allErrs = append(allErrs, validateNodeCIDRMaskSize(netConf, fldPath)...)

	if netConf.CNI != nil {
		allErrs = append(allErrs, ValidateCNI(netConf.CNI, fldPath.Child("cni"))...)
	}

	if netConf.KubeProxy != nil {
		allErrs = append(allErrs, ValidateKubeProxy(netConf.KubeProxy, fldPath.Child("kubeProxy"))...)
	}

	return allErrs
}

func validateIPFamily(ipFamily kubeoneapi.IPFamily, prov kubeoneapi.CloudProviderSpec, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	switch ipFamily {
	case kubeoneapi.IPFamilyIPv6, kubeoneapi.IPFamilyIPv6IPv4:
		allErrs = append(allErrs, field.Forbidden(fldPath, "ipv6 and ipv6+ipv4 ip families are currently not supported"))
	case kubeoneapi.IPFamilyIPv4IPv6:
		if !slices.Contains(dualstackProviders, prov.CloudProviderName()) {
			allErrs = append(allErrs, field.Forbidden(fldPath, fmt.Sprintf("dualstack is currently supported only on: %v", dualstackProviders)))
		}
	case kubeoneapi.IPFamilyIPv4:
	}

	return allErrs
}

func validateNodeCIDRMaskSize(c kubeoneapi.ClusterNetworkConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	validateNodeCIDRMaskSize := func(nodeCIDRMaskSize *int, podCIDR string, fldPath *field.Path) {
		if nodeCIDRMaskSize == nil {
			allErrs = append(allErrs, field.Invalid(fldPath, nodeCIDRMaskSize, "node CIDR mask size must be set"))

			return
		}

		_, podCIDRNet, err := net.ParseCIDR(podCIDR)
		if err != nil {
			allErrs = append(allErrs, field.Invalid(fldPath, podCIDR, fmt.Sprintf("couldn't parse CIDR %q: %v", podCIDR, err)))

			return
		}
		podCIDRMaskSize, _ := podCIDRNet.Mask.Size()

		if podCIDRMaskSize >= *nodeCIDRMaskSize {
			allErrs = append(allErrs, field.Invalid(fldPath, nodeCIDRMaskSize,
				fmt.Sprintf("node CIDR mask size (%d) must be longer than the mask size of the pod CIDR (%q)", *nodeCIDRMaskSize, podCIDR)))

			return
		}
	}

	switch c.IPFamily {
	case kubeoneapi.IPFamilyIPv4:
		validateNodeCIDRMaskSize(c.NodeCIDRMaskSizeIPv4, c.PodSubnet, fldPath.Child("nodeCIDRMaskSizeIPv4"))
	case kubeoneapi.IPFamilyIPv6:
		validateNodeCIDRMaskSize(c.NodeCIDRMaskSizeIPv6, c.PodSubnetIPv6, fldPath.Child("nodeCIDRMaskSizeIPv6"))
	case kubeoneapi.IPFamilyIPv4IPv6, kubeoneapi.IPFamilyIPv6IPv4:
		validateNodeCIDRMaskSize(c.NodeCIDRMaskSizeIPv4, c.PodSubnet, fldPath.Child("nodeCIDRMaskSizeIPv4"))
		validateNodeCIDRMaskSize(c.NodeCIDRMaskSizeIPv6, c.PodSubnetIPv6, fldPath.Child("nodeCIDRMaskSizeIPv6"))
	}

	return allErrs
}

func validateCIDRs(c kubeoneapi.ClusterNetworkConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	invalidFamilyErr := func(node, subnet string, ipFamily kubeoneapi.IPFamily) *field.Error {
		return field.Invalid(fldPath.Child(node), subnet, fmt.Sprintf(".clusterNetwork.%s must be valid %q subnet.", node, ipFamily))
	}

	validateCIDR := func(node, subnet string, ipFamily kubeoneapi.IPFamily) {
		switch ipFamily {
		case kubeoneapi.IPFamilyIPv4:
			if !netutils.IsIPv4CIDRString(subnet) {
				allErrs = append(allErrs, invalidFamilyErr(node, subnet, ipFamily))
			}
		case kubeoneapi.IPFamilyIPv6:
			if !netutils.IsIPv6CIDRString(subnet) {
				allErrs = append(allErrs, invalidFamilyErr(node, subnet, ipFamily))
			}
		case kubeoneapi.IPFamilyIPv4IPv6, kubeoneapi.IPFamilyIPv6IPv4:
			// just to make linter happy
		}
	}

	switch c.IPFamily {
	case kubeoneapi.IPFamilyIPv4:
		validateCIDR("podSubnet", c.PodSubnet, kubeoneapi.IPFamilyIPv4)
		validateCIDR("serviceSubnet", c.ServiceSubnet, kubeoneapi.IPFamilyIPv4)
	case kubeoneapi.IPFamilyIPv6:
		validateCIDR("podSubnetIPv6", c.PodSubnetIPv6, kubeoneapi.IPFamilyIPv6)
		validateCIDR("serviceSubnetIPv6", c.ServiceSubnetIPv6, kubeoneapi.IPFamilyIPv6)
	case kubeoneapi.IPFamilyIPv4IPv6, kubeoneapi.IPFamilyIPv6IPv4:
		validateCIDR("podSubnet", c.PodSubnet, kubeoneapi.IPFamilyIPv4)
		validateCIDR("serviceSubnet", c.ServiceSubnet, kubeoneapi.IPFamilyIPv4)
		validateCIDR("podSubnetIPv6", c.PodSubnetIPv6, kubeoneapi.IPFamilyIPv6)
		validateCIDR("serviceSubnetIPv6", c.ServiceSubnetIPv6, kubeoneapi.IPFamilyIPv6)
	default:
		allErrs = append(allErrs, field.Invalid(fldPath.Child("ipFamily"), c.IPFamily, "unknown ipFamily"))
	}

	return allErrs
}

func ValidateKubeProxy(kbPrxConf *kubeoneapi.KubeProxyConfig, fldPath *field.Path) field.ErrorList {
	var (
		allErrs    field.ErrorList
		modesFound int
	)

	if kbPrxConf.SkipInstallation {
		return allErrs
	}

	if kbPrxConf.IPTables != nil {
		modesFound++
	}
	if kbPrxConf.IPVS != nil { //nolint:staticcheck // ipvs is deprecated, but still supported
		modesFound++
	}
	if kbPrxConf.NFTables != nil {
		modesFound++
	}

	if modesFound == 0 {
		allErrs = append(allErrs, field.Invalid(fldPath, "", "none of iptables, ipvs or nftables has been set"))
	}

	if modesFound > 1 {
		allErrs = append(allErrs, field.Invalid(fldPath, "", "only one of iptables, ipvs or nftables can be set"))
	}

	return allErrs
}

// ValidateCNI validates the CNI structure
func ValidateCNI(c *kubeoneapi.CNI, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	cniFound := false
	if c.Canal != nil {
		cniFound = true
		if c.Canal.MTU == 0 {
			allErrs = append(allErrs,
				field.Invalid(fldPath.Child("canal").Child("mtu"), c.Canal.MTU, "invalid value"))
		}
	}
	if c.Cilium != nil {
		if cniFound {
			allErrs = append(allErrs, field.Forbidden(fldPath.Child("cilium"), "only one cni plugin can be used at the same time"))
		}
		cniFound = true
	}
	if c.WeaveNet != nil {
		if cniFound {
			allErrs = append(allErrs, field.Forbidden(fldPath.Child("weaveNet"), "only one cni plugin can be used at the same time"))
		}
		cniFound = true
	}
	if c.External != nil {
		if cniFound {
			allErrs = append(allErrs, field.Forbidden(fldPath.Child("external"), "only one cni plugin can be used at the same time"))
		}
		cniFound = true
	}

	if !cniFound {
		allErrs = append(allErrs, field.Invalid(fldPath, "", "cni plugin must be specified"))
	}

	return allErrs
}

// ValidateStaticWorkersConfig validates the StaticWorkersConfig structure
func ValidateStaticWorkersConfig(staticWorkers kubeoneapi.StaticWorkersConfig, controlPlane kubeoneapi.ControlPlaneConfig, clusterNetwork kubeoneapi.ClusterNetworkConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if len(staticWorkers.Hosts) > 0 {
		allErrs = append(allErrs, ValidateHostConfig(staticWorkers.Hosts, clusterNetwork, fldPath.Child("hosts"))...)
	}

	for idx, worker := range staticWorkers.Hosts {
		for _, cp := range controlPlane.Hosts {
			if cp.Hostname != "" && worker.Hostname != "" && cp.Hostname == worker.Hostname {
				allErrs = append(
					allErrs,
					field.Invalid(
						fldPath.Child("hosts").Index(idx),
						"Hostname",
						fmt.Sprintf("hostname %q already used for control-plane node", worker.Hostname),
					),
				)
			}

			if cp.PrivateAddress == worker.PrivateAddress {
				allErrs = append(
					allErrs,
					field.Invalid(
						fldPath.Child("hosts").Index(idx),
						"PrivateAddress",
						fmt.Sprintf("private IP address %q already used for control-plane node", worker.PrivateAddress),
					),
				)
			}

			if cp.PublicAddress == worker.PublicAddress {
				allErrs = append(
					allErrs,
					field.Invalid(
						fldPath.Child("hosts").Index(idx),
						"PublicAddress",
						fmt.Sprintf("public IP address %q already used for control-plane node", worker.PublicAddress),
					),
				)
			}
		}
	}

	return allErrs
}

// ValidateDynamicWorkerConfig validates the DynamicWorkerConfig structure
func ValidateDynamicWorkerConfig(workerset []kubeoneapi.DynamicWorkerConfig, prov kubeoneapi.CloudProviderSpec, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	for _, w := range workerset {
		if w.Name == "" {
			allErrs = append(allErrs, field.Required(fldPath.Child("name"), ".dynamicWorkers.name is a required field"))
		}
		if w.Replicas == nil || *w.Replicas < 0 {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("replicas"), w.Replicas, ".dynamicWorkers.replicas must be specified and >= 0"))
		}
		if w.Config.Network != nil && w.Config.Network.IPFamily != "" {
			allErrs = append(allErrs, validateIPFamily(w.Config.Network.IPFamily, prov, fldPath.Child("network", "ipFamily"))...)
		}
	}

	return allErrs
}

func ValidateCABundle(caBundle string, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	caPEM := bytes.TrimSpace([]byte(caBundle))
	if len(caPEM) == 0 {
		return allErrs
	}

	pool := x509.NewCertPool()
	if ok := pool.AppendCertsFromPEM(caPEM); !ok {
		allErrs = append(allErrs, field.Invalid(fldPath, "", "can't parse caBundle"))
	}

	return allErrs
}

// ValidateFeatures validates the Features structure
func ValidateFeatures(f kubeoneapi.Features, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if f.CoreDNS != nil && f.CoreDNS.Replicas != nil && *f.CoreDNS.Replicas < 0 {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("coreDNS", "replicas"), *f.CoreDNS.Replicas, "coreDNS replicas cannot be < 0"))
	}
	if f.EventRateLimit != nil && f.EventRateLimit.Enable {
		allErrs = append(allErrs, ValidateEventRateLimitConfig(f.EventRateLimit.Config, fldPath.Child("eventRateLimit"))...)
	}
	if f.PodNodeSelector != nil && f.PodNodeSelector.Enable {
		allErrs = append(allErrs, ValidatePodNodeSelectorConfig(f.PodNodeSelector.Config, fldPath.Child("podNodeSelector"))...)
	}
	if f.StaticAuditLog != nil && f.StaticAuditLog.Enable {
		allErrs = append(allErrs, ValidateStaticAuditLogConfig(f.StaticAuditLog.Config, fldPath.Child("staticAuditLog"))...)
	}
	if f.WebhookAuditLog != nil && f.WebhookAuditLog.Enable {
		allErrs = append(allErrs, ValidateWebhookAuditLogConfig(f.WebhookAuditLog.Config, fldPath.Child("webhookAuditLog"))...)
	}
	if f.OpenIDConnect != nil && f.OpenIDConnect.Enable {
		allErrs = append(allErrs, ValidateOIDCConfig(f.OpenIDConnect.Config, fldPath.Child("openidConnect"))...)
	}
	if f.AuthenticationConfiguration != nil && f.AuthenticationConfiguration.Enable {
		allErrs = append(allErrs, ValidateAuthenticationConfiguration(*f.AuthenticationConfiguration, fldPath.Child("authenticationConfiguration"))...)
		if f.OpenIDConnect != nil && f.OpenIDConnect.Enable {
			allErrs = append(allErrs, field.Forbidden(fldPath.Child("authenticationConfiguration"), ".authenticationConfiguration and .openidConnect features are mutually exclusive"))
		}
	}

	return allErrs
}

// ValidateEventRateLimitConfig validates the EventRateLimitConfig structure.
func ValidateEventRateLimitConfig(n kubeoneapi.EventRateLimitConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if len(n.ConfigFilePath) == 0 {
		allErrs = append(allErrs, field.Required(fldPath.Child("configFilePath"), ""))
	}

	return allErrs
}

// ValidatePodNodeSelectorConfig validates the PodNodeSelectorConfig structure
func ValidatePodNodeSelectorConfig(n kubeoneapi.PodNodeSelectorConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if len(n.ConfigFilePath) == 0 {
		allErrs = append(allErrs, field.Required(fldPath.Child("configFilePath"), ".podNodeSelector.config.configFilePath is a required field"))
	}

	return allErrs
}

// ValidateStaticAuditLogConfig validates the StaticAuditLogConfig structure
func ValidateStaticAuditLogConfig(s kubeoneapi.StaticAuditLogConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if len(s.PolicyFilePath) == 0 {
		allErrs = append(allErrs, field.Required(fldPath.Child("policyFilePath"), ".staticAuditLog.config.policyFilePath is a required field"))
	}
	if len(s.LogPath) == 0 {
		allErrs = append(allErrs, field.Required(fldPath.Child("logPath"), ".staticAuditLog.config.logPath is a required field"))
	}
	if s.LogMaxAge <= 0 {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("logMaxAge"), s.LogMaxAge, ".staticAuditLog.config.logMaxAge must be greater than 0"))
	}
	if s.LogMaxBackup <= 0 {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("logMaxBackup"), s.LogMaxBackup, ".staticAuditLog.config.logMaxBackup must be greater than 0"))
	}
	if s.LogMaxSize <= 0 {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("logMaxSize"), s.LogMaxSize, ".staticAuditLog.config.logMaxSize must be greater than 0"))
	}

	return allErrs
}

// ValidateWebhookAuditLogConfig validates the WebhookAuditLogConfig structure
func ValidateWebhookAuditLogConfig(s kubeoneapi.WebhookAuditLogConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if len(s.PolicyFilePath) == 0 {
		allErrs = append(allErrs, field.Required(fldPath.Child("policyFilePath"), ".staticAuditLog.config.policyFilePath is a required field"))
	}
	if len(s.ConfigFilePath) == 0 {
		allErrs = append(allErrs, field.Required(fldPath.Child("configFilePath"), ".webhookAuditLog.config.configFilePath is a required field"))
	}

	return allErrs
}

// ValidateOIDCConfig validates the OpenIDConnectConfig structure
func ValidateOIDCConfig(o kubeoneapi.OpenIDConnectConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if len(o.IssuerURL) == 0 {
		allErrs = append(allErrs, field.Required(fldPath.Child("issuerURL"), ".openidConnect.config.issuerURL is a required field"))
	}
	if len(o.ClientID) == 0 {
		allErrs = append(allErrs, field.Required(fldPath.Child("clientID"), ".openidConnect.config.clientID is a required field"))
	}

	return allErrs
}

// ValidateAuthenticationConfiguration validates the AuthenticationConfiguration structure
func ValidateAuthenticationConfiguration(a kubeoneapi.AuthenticationConfiguration, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if len(a.ConfigFilePath) == 0 {
		allErrs = append(allErrs, field.Required(fldPath.Child("configFilePath"), ".authenticationConfiguration.configFilePath is a required field"))
	}

	return allErrs
}

// ValidateAuthenticationConfigurationFlags ensures that kube-apiserver flags conflicting with the
// AuthenticationConfiguration feature are not set via .controlPlaneComponents.apiServer.flags
func ValidateAuthenticationConfigurationFlags(f kubeoneapi.Features, c *kubeoneapi.ControlPlaneComponents, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if f.AuthenticationConfiguration == nil || !f.AuthenticationConfiguration.Enable {
		return allErrs
	}
	if c == nil || c.APIServer == nil {
		return allErrs
	}

	for flag := range c.APIServer.Flags {
		if flag == "authentication-config" || strings.HasPrefix(flag, "oidc-") {
			allErrs = append(allErrs, field.Forbidden(fldPath.Key(flag), "can't be used together with the .features.authenticationConfiguration feature"))
		}
	}

	return allErrs
}

// ValidateAddons validates the Addons configuration
func ValidateAddons(o *kubeoneapi.Addons, fldPath *field.Path) field.ErrorList {
	var allErrs field.ErrorList

	allErrs = append(allErrs, validateHelmReleases(o.OnlyHelmReleases(), fldPath)...)

	return allErrs
}

func validateHelmReleases(helmReleases []kubeoneapi.HelmRelease, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	for i, hr := range helmReleases {
		fldPath := fldPath.Index(i) //nolint:govet
		if hr.Chart == "" && hr.ChartURL == "" {
			allErrs = append(allErrs, field.Required(fldPath.Child("chart"), hr.Chart))
		}

		if hr.Auth != nil {
			if hr.Auth.Username != "" && hr.Auth.Password == "" {
				allErrs = append(allErrs, field.Required(fldPath.Child("auth").Child("password"), "password is required when username is set"))
			}
			if hr.Auth.Password != "" && hr.Auth.Username == "" {
				allErrs = append(allErrs, field.Required(fldPath.Child("auth").Child("username"), "username is required when password is set"))
			}
		}

		if hr.Namespace == "" {
			allErrs = append(allErrs, field.Required(fldPath.Child("namespace"), hr.Namespace))
		}

		if hr.RepoURL == "" && hr.ChartURL == "" {
			_, err := helm.GetChartNameFromChartYAML(hr.Chart)
			if err != nil {
				allErrs = append(allErrs, field.Invalid(fldPath.Child("chart"), hr.Chart, fmt.Sprintf("invalid local chart: %v", err)))
			}
		}

		if hr.ChartURL != "" && hr.ReleaseName == "" {
			allErrs = append(allErrs, field.Required(fldPath.Child("releaseName"), "since chartURL is given directly, releaseName is required"))
		}

		for idx, helmValues := range hr.Values {
			fldIdentity := fldPath.Child("values").Index(idx)

			if helmValues.ValuesFile != "" {
				err := func() error {
					valFile, err := os.Open(helmValues.ValuesFile)
					if valFile != nil {
						defer valFile.Close()
					}

					return err
				}()
				if err != nil {
					allErrs = append(
						allErrs,
						field.Invalid(fldIdentity.Child("valuesFile"), hr.Values[idx].ValuesFile, fmt.Sprintf("file is invalid: %v", err)),
					)
				}
			}

			if helmValues.Inline != nil {
				obj := map[string]any{}
				err := yaml.Unmarshal(helmValues.Inline, &obj)
				if err != nil {
					allErrs = append(
						allErrs,
						field.Invalid(fldIdentity.Child("inline"), hr.Values[idx].Inline, fmt.Sprintf("inline is not a valid YAML: %v", err)),
					)
				}
			}
		}
	}

	return allErrs
}

// ValidateHostConfig validates the HostConfig structure
func ValidateHostConfig(hosts []kubeoneapi.HostConfig, clusterNetwork kubeoneapi.ClusterNetworkConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	leaderFound := false
	for idx, host := range hosts {
		hostFldPath := fldPath.Index(idx)

		if leaderFound && host.IsLeader {
			allErrs = append(allErrs, field.Invalid(hostFldPath.Child("isLeader"), host.IsLeader, "only one leader is allowed"))
		}
		if host.IsLeader {
			leaderFound = true
		}
		if len(host.PublicAddress) == 0 {
			allErrs = append(allErrs, field.Required(hostFldPath.Child("publicAddress"), "no public IP/address given"))
		}
		if (clusterNetwork.IPFamily == kubeoneapi.IPFamilyIPv6 || clusterNetwork.IPFamily == kubeoneapi.IPFamilyIPv4IPv6 || clusterNetwork.IPFamily == kubeoneapi.IPFamilyIPv6IPv4) && len(host.IPv6Addresses) == 0 {
			allErrs = append(allErrs, field.Required(hostFldPath.Child("ipFamily"), "no IPv6 address given"))
		}
		if len(host.PrivateAddress) == 0 {
			allErrs = append(allErrs, field.Required(hostFldPath.Child("privateAddress"), "no private IP/address givevn"))
		}
		allErrs = append(allErrs, validateHostAddressesNotInClusterSubnets(host, clusterNetwork, hostFldPath)...)
		if len(host.SSHPrivateKeyFile) == 0 && len(host.SSHAgentSocket) == 0 {
			allErrs = append(allErrs, field.Invalid(hostFldPath.Child("sshPrivateKeyFile"), host.SSHPrivateKeyFile, "neither SSH private key nor agent socket given, don't know how to authenticate"))
			allErrs = append(allErrs, field.Invalid(hostFldPath.Child("sshAgentSocket"), host.SSHAgentSocket, "neither SSH private key nor agent socket given, don't know how to authenticate"))
		}
		if len(host.SSHUsername) == 0 {
			allErrs = append(allErrs, field.Required(hostFldPath.Child("sshUsername"), "no SSH username given"))
		}
		if !host.OperatingSystem.IsValid() {
			allErrs = append(allErrs, field.Invalid(hostFldPath.Child("operatingSystem"), host.OperatingSystem, "invalid operatingSystem provided"))
		}
		allErrs = append(allErrs, ValidateKubeletConfig(host.Kubelet, hostFldPath.Child("kubelet"))...)
		allErrs = append(allErrs, validateLabels(host.Annotations, hostFldPath.Child("annotations"))...)
		allErrs = append(allErrs, validateLabels(host.Labels, hostFldPath.Child("labels"))...)
		for _, taint := range host.Taints {
			if taint.Key == "node-role.kubernetes.io/master" {
				allErrs = append(allErrs, field.Forbidden(hostFldPath.Child("taints"), fmt.Sprintf("%q taint is forbidden for clusters running Kubernetes 1.25+", "node-role.kubernetes.io/master")))
			}
		}
	}

	return allErrs
}

// validateHostAddressesNotInClusterSubnets ensures that host's private IP and IPv6 addresses don't
// fall into the configured pod or service subnets. Such overlap breaks routing between nodes,
// pods and services. Addresses that are not IPs (e.g. DNS names) and subnets that don't parse
// (reported by validateCIDRs) are skipped.
func validateHostAddressesNotInClusterSubnets(host kubeoneapi.HostConfig, clusterNetwork kubeoneapi.ClusterNetworkConfig, hostFldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	subnets := []struct {
		name string
		cidr string
	}{
		{name: "podSubnet", cidr: clusterNetwork.PodSubnet},
		{name: "serviceSubnet", cidr: clusterNetwork.ServiceSubnet},
		{name: "podSubnetIPv6", cidr: clusterNetwork.PodSubnetIPv6},
		{name: "serviceSubnetIPv6", cidr: clusterNetwork.ServiceSubnetIPv6},
	}

	checkAddress := func(addr string, fldPath *field.Path) {
		ip := netutils.ParseIPSloppy(addr)
		if ip == nil {
			return
		}

		for _, subnet := range subnets {
			if subnet.cidr == "" {
				continue
			}

			_, ipNet, err := netutils.ParseCIDRSloppy(subnet.cidr)
			if err != nil {
				continue
			}

			if ipNet.Contains(ip) {
				allErrs = append(allErrs, field.Invalid(
					fldPath,
					addr,
					fmt.Sprintf("address overlaps with .clusterNetwork.%s %q", subnet.name, subnet.cidr),
				))
			}
		}
	}

	checkAddress(host.PrivateAddress, hostFldPath.Child("privateAddress"))
	for i, addr := range host.IPv6Addresses {
		checkAddress(addr, hostFldPath.Child("ipv6Addresses").Index(i))
	}

	return allErrs
}

func validateLabels(kv map[string]string, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	for labelKey, labelValue := range kv {
		if strings.HasSuffix(labelKey, "-") && labelValue != "" {
			allErrs = append(allErrs, field.Invalid(fldPath, labelValue, "key to remove cannot have value"))
		}
	}

	return allErrs
}

func ValidateRegistryConfiguration(r *kubeoneapi.RegistryConfiguration, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if r == nil {
		return allErrs
	}

	if r.InsecureRegistry && r.OverwriteRegistry == "" {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("insecureRegistry"), r.InsecureRegistry, "insecureRegistry requires overwriteRegistry to be configured"))
	}

	return allErrs
}

func ValidateControlPlaneComponents(c *kubeoneapi.ControlPlaneComponents, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if c == nil {
		return allErrs
	}

	if c.ControllerManager != nil && c.ControllerManager.Flags != nil {
		if _, ok := c.ControllerManager.Flags["feature-gates"]; ok {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("controllerManager").Child("flags"), c.ControllerManager.Flags, "specifying feature-gates flag is forbidden here. Use .controlPlaneComponents.controllerManager.featureGates instead"))
		}
	}

	if c.Scheduler != nil && c.Scheduler.Flags != nil {
		if _, ok := c.Scheduler.Flags["feature-gates"]; ok {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("scheduler").Child("flags"), c.Scheduler.Flags, "specifying feature-gates flag is forbidden here. Use .controlPlaneComponents.scheduler.featureGates instead"))
		}
	}

	if c.APIServer != nil && c.APIServer.Flags != nil {
		if _, ok := c.APIServer.Flags["feature-gates"]; ok {
			allErrs = append(allErrs, field.Invalid(fldPath.Child("apiServer").Child("flags"), c.APIServer.Flags, "specifying feature-gates flag is forbidden here. Use .controlPlaneComponents.apiServer.featureGates instead"))
		}
	}

	allErrs = ValidateEtcdConfig(c.Etcd, fldPath, allErrs)

	return allErrs
}

func ValidateEtcdConfig(etcdConf *kubeoneapi.EtcdConfig, fldPath *field.Path, allErrs field.ErrorList) field.ErrorList {
	if etcdConf == nil {
		return allErrs
	}

	etcdFldPath := fldPath.Child("etcd")
	if etcdConf.QuotaBackendBytes != 0 && etcdConf.QuotaBackendBytes < 2*1024*1024*1024 {
		allErrs = append(allErrs, field.Invalid(etcdFldPath.Child("quotaBackendBytes"), etcdConf.QuotaBackendBytes, "quotaBackendBytes must be greater than 2GB"))
	}

	switch etcdConf.AutoCompactionMode {
	case kubeoneapi.EtcdAutoCompactionModePeriodic, kubeoneapi.EtcdAutoCompactionModeRevision:
		if etcdConf.AutoCompactionRetention != "" {
			_, err := time.ParseDuration(etcdConf.AutoCompactionRetention) // validate if it's time.Duration format
			if err != nil {
				_, err = strconv.Atoi(etcdConf.AutoCompactionRetention) // validate if it's simply a number
			}
			if err != nil {
				allErrs = append(allErrs, field.Invalid(etcdFldPath.Child("autoCompactionRetention"), etcdConf.AutoCompactionRetention, fmt.Sprintf("invalid duration format: %v", err)))
			}
		}
	case "":
	default:
		allErrs = append(allErrs, field.Invalid(etcdFldPath.Child("autoCompactionMode"), etcdConf.AutoCompactionMode, "invalid autoCompactionMode"))
	}

	return allErrs
}

func ValidateAssetConfiguration(a *kubeoneapi.AssetConfiguration, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if a.Kubernetes.ImageTag != "" {
		allErrs = append(allErrs, field.Forbidden(fldPath.Child("imageTag"), "imageTag is forbidden for Kubernetes images"))
	}

	if a.Pause.ImageRepository != "" && a.Pause.ImageTag == "" {
		allErrs = append(allErrs, field.Required(fldPath.Child("imageTag"), "imageTag for sandbox (pause) image is required"))
	}
	if a.Pause.ImageRepository == "" && a.Pause.ImageTag != "" {
		allErrs = append(allErrs, field.Required(fldPath.Child("imageRepository"), "imageRepository for sandbox (pause) image is required"))
	}

	found := 0
	if a.CNI.URL != "" {
		found++
	}
	if a.NodeBinaries.URL != "" {
		found++
	}
	if a.Kubectl.URL != "" {
		found++
	}
	if found != 0 && found != 3 {
		allErrs = append(allErrs, field.Invalid(fldPath, "", "all binary assets must be specified (cni, nodeBinaries, kubectl)"))
	}

	return allErrs
}

// ValidateOperatingSystemManager validates the OperatingSystemManager structure
func ValidateOperatingSystemManager(mc *kubeoneapi.MachineControllerConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if mc == nil || !mc.Deploy {
		allErrs = append(allErrs, field.Invalid(fldPath, "", "machineController needs to be enabled to use operatingSystemManager"))
	}

	return allErrs
}

// ValidateJournaldConfig validates the JournaldConfig structure
func ValidateJournaldConfig(jc kubeoneapi.JournaldConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if jc.SystemMaxUse != "" && !journaldSizeRegex.MatchString(jc.SystemMaxUse) {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("systemMaxUse"), jc.SystemMaxUse, "must be a number with an optional K, M, G, T, P or E suffix, e.g. 500M or 5G"))
	}

	return allErrs
}

func ValidateKubeletConfig(klcfg kubeoneapi.KubeletConfig, fldPath *field.Path) field.ErrorList {
	allErrs := field.ErrorList{}

	if klcfg.MaxPods != nil && *klcfg.MaxPods <= 0 {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("maxPods"), klcfg.MaxPods, "maxPods must be a positive number"))
	}
	if v := klcfg.ImageGCHighThresholdPercent; v != nil && (*v < 0 || *v > 100) {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("imageGCHighThresholdPercent"), *v, "must be between 0 and 100, inclusive"))
	}
	if v := klcfg.ImageGCLowThresholdPercent; v != nil && (*v < 0 || *v > 100) {
		allErrs = append(allErrs, field.Invalid(fldPath.Child("imageGCLowThresholdPercent"), *v, "must be between 0 and 100, inclusive"))
	}

	return allErrs
}
