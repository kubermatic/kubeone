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

package kubeone

import (
	"bytes"
	"fmt"
	"math/rand"
	"net"
	"net/url"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Masterminds/semver/v3"
	"github.com/pkg/errors"

	"k8c.io/kubeone/pkg/fail"
	"k8c.io/kubeone/pkg/semverutil"
)

const (
	credentialSecretName = "kube-system/kubeone-registry-credentials" //nolint:gosec
)

var postV136Constraint = semverutil.MustParseConstraint(">= 1.36")

// Leader returns the first configured host. Only call this after
// validating the cluster config to ensure a leader exists.
func (c KubeOneCluster) Leader() (HostConfig, error) {
	for _, host := range c.ControlPlane.Hosts {
		if host.IsLeader {
			return host, nil
		}
	}

	return HostConfig{}, fail.ConfigError{
		Op:  "leader",
		Err: errors.New("not found"),
	}
}

func (c KubeOneCluster) RandomHost() HostConfig {
	//nolint:gosec
	// G404: Use of weak random number generator (math/rand instead of crypto/rand) (gosec)
	n := rand.Int31n(int32(len(c.ControlPlane.Hosts)))

	return c.ControlPlane.Hosts[n]
}

// Followers returns all but the first configured host. Only call
// this after validating the cluster config to ensure hosts exist.
func (c KubeOneCluster) Followers() []HostConfig {
	followers := []HostConfig{}
	for _, h := range c.ControlPlane.Hosts {
		if !h.IsLeader {
			followers = append(followers, h)
		}
	}

	return followers
}

// IsManagedNode reports whether given node name is known to the KubeOne configuration
func (c *KubeOneCluster) IsManagedNode(nodename string) bool {
	for _, host := range append(c.ControlPlane.Hosts, c.StaticWorkers.Hosts...) {
		if host.Hostname == nodename {
			return true
		}
	}

	return false
}

// IsExternal reports whether the kubelet of the given host is started with --cloud-provider=external.
// That is the case if the external cloud provider is enabled for the cluster and the host doesn't opt out.
func (c *KubeOneCluster) IsExternal(host HostConfig) bool {
	return c.CloudProvider.External && !host.NoExternal
}

// SetHostname sets the hostname for the given host
func (h *HostConfig) SetHostname(hostname string) {
	h.Hostname = hostname
}

// SetOperatingSystem sets the operating system for the given host
func (h *HostConfig) SetOperatingSystem(os OperatingSystemName) error {
	if h.OperatingSystem.IsValid() {
		h.OperatingSystem = os

		return nil
	}

	return fail.ConfigValidation(fmt.Errorf("unknown operating system %q", os))
}

func (osName OperatingSystemName) IsValid() bool {
	// linter exhaustive will make sure this switch is iterating over all current and future possibilities
	switch osName {
	case OperatingSystemNameUbuntu:
	case OperatingSystemNameDebian:
	case OperatingSystemNameCentOS:
	case OperatingSystemNameRHEL:
	case OperatingSystemNameRockyLinux:
	case OperatingSystemNameFlatcar:
	case OperatingSystemNameUnknown:
	default:
		return false
	}

	return true
}

// SetLeader sets is the given host leader
func (h *HostConfig) SetLeader(leader bool) {
	h.IsLeader = leader
}

// MachineName is the deterministic machine (and VM) name of the idx-th replica
// of the NodeSet. Cloud providers regenerate it on reset to find the VMs to
// delete, and validation uses it to check provider hostname length limits, so
// it must not change between apply and reset.
func (ns NodeSet) MachineName(clusterName string, idx int) string {
	return fmt.Sprintf("%s-%s-%d", clusterName, ns.Name, idx)
}

func (crc ContainerRuntimeConfig) MachineControllerFlags() []string {
	var mcFlags []string

	// example output:
	// -node-containerd-registry-mirrors=docker.io=custom.tld
	// -node-containerd-registry-mirrors=docker.io=https://secure-custom.tld
	// -node-containerd-registry-mirrors=registry.k8s.io=http://somewhere
	// -node-insecure-registries=docker.io,registry.k8s.io
	var (
		registryNames                 []string
		insecureSet                   = map[string]struct{}{}
		registryCredentialsSecretFlag bool
	)

	for registry := range crc.Containerd.Registries {
		registryNames = append(registryNames, registry)
	}

	// because iterating over map is randomized, we need this to have a "stable" output list
	sort.Strings(registryNames)

	for _, registryName := range registryNames {
		containerdRegistry := crc.Containerd.Registries[registryName]
		if containerdRegistry.TLSConfig != nil && containerdRegistry.TLSConfig.InsecureSkipVerify {
			insecureSet[registryName] = struct{}{}
		}

		for _, mirror := range containerdRegistry.Mirrors {
			if containerdRegistry.OverridePath {
				mirrorURL, _ := url.Parse(mirror)
				mirrorQS := mirrorURL.Query()
				kubermaticValues := url.Values{}
				kubermaticValues.Add("override_path", "true")
				mirrorQS.Add("kubermatic", kubermaticValues.Encode())
				mirrorURL.RawQuery = mirrorQS.Encode()
				mirror = mirrorURL.String()
			}

			mcFlags = append(
				mcFlags,
				fmt.Sprintf("-node-containerd-registry-mirrors=%s=%s", registryName, mirror),
			)
		}

		if containerdRegistry.Auth != nil {
			registryCredentialsSecretFlag = true
		}
	}

	if registryCredentialsSecretFlag {
		mcFlags = append(
			mcFlags,
			fmt.Sprintf("-node-registry-credentials-secret=%s", credentialSecretName),
		)
	}

	if len(insecureSet) > 0 {
		insecureNames := []string{}

		for insecureName := range insecureSet {
			insecureNames = append(insecureNames, insecureName)
		}

		sort.Strings(insecureNames)
		mcFlags = append(
			mcFlags,
			fmt.Sprintf("-node-insecure-registries=%s", strings.Join(insecureNames, ",")),
		)
	}

	return mcFlags
}

func (crc ContainerRuntimeConfig) String() string {
	return "containerd"
}

func (crc *ContainerRuntimeConfig) UnmarshalText(text []byte) error {
	switch {
	case bytes.Equal(text, []byte("containerd")):
		*crc = ContainerRuntimeConfig{Containerd: &ContainerRuntimeContainerd{}}
	default:
		return fail.ConfigValidation(fmt.Errorf("unknown container runtime: %q", text))
	}

	return nil
}

func (crc ContainerRuntimeConfig) ConfigPath() string {
	return "/etc/containerd/config.toml"
}

func (crc ContainerRuntimeConfig) CRISocket() string {
	return "/run/containerd/containerd.sock"
}

// SandboxImage is used to determine the pause image version that should be used,
// depending on the desired Kubernetes version. It's important to use the same
// pause image version for both container runtime and kubeadm to avoid issues.
// Values come from:
//   - https://github.com/kubernetes/kubernetes/blob/master/cmd/kubeadm/app/constants/constants.go#L438
//   - https://github.com/containerd/containerd/blob/main/internal/cri/config/config.go#L73
func (v VersionConfig) SandboxImage(imageRegistry func(string) string) (string, error) {
	registry := imageRegistry("registry.k8s.io")

	return SandboxImage(v.Kubernetes, registry)
}

func SandboxImage(version, registry string) (string, error) {
	kubeSemVer, err := semver.NewVersion(version)
	if err != nil {
		return "", fail.Config(err, "parsing kubernetes semver")
	}

	switch {
	case postV136Constraint.Check(kubeSemVer):
		return fmt.Sprintf("%s/pause:3.10.2", registry), nil
	default:
		return fmt.Sprintf("%s/pause:3.10.1", registry), nil
	}
}

// CloudProviderName returns name of the cloud provider
func (p CloudProviderSpec) CloudProviderName() string {
	switch {
	case p.AWS != nil:
		return "aws"
	case p.Azure != nil:
		return "azure"
	case p.DigitalOcean != nil:
		return "digitalocean"
	case p.GCE != nil:
		return "gce"
	case p.Hetzner != nil:
		return "hetzner"
	case p.Kubevirt != nil:
		return "kubevirt"
	case p.Nutanix != nil:
		return "nutanix"
	case p.Openstack != nil:
		return "openstack"
	case p.EquinixMetal != nil:
		return "equinixmetal"
	case p.Vsphere != nil:
		return "vsphere"
	case p.VMwareCloudDirector != nil:
		return "vmwareCloudDirector"
	case p.None != nil:
		return "none"
	}

	return ""
}

// MachineControllerCloudProvider returns name of the cloud provider for machine-controller
// It handles special cases where the cloud provider name in KubeOne might differ to that required in machine-controller.
func (p CloudProviderSpec) MachineControllerCloudProvider() string {
	switch {
	case p.VMwareCloudDirector != nil:
		return "vmware-cloud-director"
	default:
		return p.CloudProviderName()
	}
}

// ImageRegistry returns the image registry to use or the passed in
// default if no override is specified
func (r *RegistryConfiguration) ImageRegistry(defaultRegistry string) string {
	if r != nil && r.OverwriteRegistry != "" {
		return r.OverwriteRegistry
	}

	return defaultRegistry
}

// InsecureRegistryAddress returns the registry that should be configured
// as insecure if InsecureRegistry is enabled
func (r *RegistryConfiguration) InsecureRegistryAddress() string {
	insecureRegistry := ""
	if r != nil && r.InsecureRegistry {
		insecureRegistry = r.OverwriteRegistry
	}

	return insecureRegistry
}

// Enabled returns whether addons are enabled.
// this is true when either an addonsPath is provided or the addonsRef are provided
func (ads *Addons) Enabled() bool {
	return ads != nil && (ads.Path != "" || len(ads.Addons) > 0)
}

// DeclaredAddonsOnly returns a slice of Addons which are declared in the kubeone config manifest
// it does not return any addons which might exist in the addons' path.
func (ads *Addons) DeclaredAddonsOnly() []Addon {
	if ads == nil {
		return nil
	}

	var result []Addon

	for _, addon := range ads.Addons {
		if addon.Addon != nil {
			result = append(result, *addon.Addon)
		}
	}

	return result
}

func (ads *Addons) OnlyHelmReleases() []HelmRelease {
	if ads == nil {
		return nil
	}

	var result []HelmRelease

	for _, addon := range ads.Addons {
		if addon.HelmRelease != nil {
			result = append(result, *addon.HelmRelease)
		}
	}

	return result
}

// RelativePath returns addons path relative to the KubeOneCluster manifest file
// path
func (ads *Addons) RelativePath(manifestFilePath string) (string, error) {
	addonsPath := ads.Path
	if !filepath.IsAbs(addonsPath) && manifestFilePath != "" {
		manifestAbsPath, err := filepath.Abs(filepath.Dir(manifestFilePath))
		if err != nil {
			return "", fail.Runtime(err, "getting absolute path to the cluster manifest")
		}
		addonsPath = filepath.Join(manifestAbsPath, addonsPath)
	}

	return addonsPath, nil
}

// DefaultAssetConfiguration determines what image repository should be used
// for Kubernetes and metrics-server images. The AssetsConfiguration has the
// highest priority, then comes the RegistryConfiguration.
// This function is needed because the AssetsConfiguration API has been removed
// in the v1beta2 API, so we can't use defaulting
func (c *KubeOneCluster) DefaultAssetConfiguration() {
	// IMPORTANT: Please pay attention to this part when removing AssetConfiguration.
	// We allow overriding CoreDNS image in v1beta2 API.
	// Priorities:
	//  - 1st: c.Features.CoreDNS.ImageRepository (only v1beta2 API)
	//         c.AssetConfiguration.CoreDNS.ImageRepository (only v1beta1 API)
	//  - 2nd: c.RegistryConfiguration.OverwriteRegistry (both APIs)
	// NOTE: We want to allow configuring CoreDNS ImageRepository even if
	// OverwriteRegistry is not used (to avoid confusion since CoreDNS.ImageRepository is
	// decoupled from OverwriteRegistry)
	if c.Features.CoreDNS != nil {
		c.AssetConfiguration.CoreDNS.ImageRepository = defaults(
			c.AssetConfiguration.CoreDNS.ImageRepository, // If we're using v1beta2, this is going to be empty anyways
			c.Features.CoreDNS.ImageRepository,
		)
	}

	if c.RegistryConfiguration == nil || c.RegistryConfiguration.OverwriteRegistry == "" {
		// We default AssetConfiguration only if RegistryConfiguration.OverwriteRegistry
		// is used
		return
	}

	c.AssetConfiguration.Kubernetes.ImageRepository = defaults(
		c.AssetConfiguration.Kubernetes.ImageRepository,
		c.RegistryConfiguration.OverwriteRegistry,
	)
	c.AssetConfiguration.CoreDNS.ImageRepository = defaults(
		c.AssetConfiguration.CoreDNS.ImageRepository,
		c.RegistryConfiguration.OverwriteRegistry,
	)
	c.AssetConfiguration.Etcd.ImageRepository = defaults(
		c.AssetConfiguration.Etcd.ImageRepository,
		c.RegistryConfiguration.OverwriteRegistry,
	)
	c.AssetConfiguration.MetricsServer.ImageRepository = defaults(
		c.AssetConfiguration.MetricsServer.ImageRepository,
		c.RegistryConfiguration.OverwriteRegistry,
	)
}

func defaults(input, defaultValue string) string {
	if input != "" {
		return input
	}

	return defaultValue
}

func MapStringStringToString(m1 map[string]string, pairSeparator string) string {
	var pairs []string
	for k, v := range m1 {
		pairs = append(pairs, fmt.Sprintf("%s%s%s", k, pairSeparator, v))
	}
	sort.Strings(pairs)

	return strings.Join(pairs, ",")
}

func (c ClusterNetworkConfig) HasIPv4() bool {
	return c.IPFamily == IPFamilyIPv4 || c.IPFamily == IPFamilyIPv4IPv6 || c.IPFamily == IPFamilyIPv6IPv4
}

func (c ClusterNetworkConfig) HasIPv6() bool {
	return c.IPFamily == IPFamilyIPv6 || c.IPFamily == IPFamilyIPv4IPv6 || c.IPFamily == IPFamilyIPv6IPv4
}

func (c IPFamily) IsDualstack() bool {
	return c == IPFamilyIPv4IPv6 || c == IPFamilyIPv6IPv4
}

func (c IPFamily) IsIPv6Primary() bool {
	return c == IPFamilyIPv6 || c == IPFamilyIPv6IPv4
}

// HostInternalAddress returns the address that the host's control-plane
// components (kube-apiserver, etcd) and kubelet use: the first IPv6 address for
// IPv6-only and IPv6-primary clusters, and the private address otherwise.
func (c ClusterNetworkConfig) HostInternalAddress(host HostConfig) string {
	if c.IPFamily.IsIPv6Primary() && len(host.IPv6Addresses) > 0 {
		return host.IPv6Addresses[0]
	}

	return host.PrivateAddress
}

func (v VersionConfig) KubernetesMajorMinorVersion() string {
	// Validation passed at this point so we know that version is valid
	kubeSemVer := semver.MustParse(v.Kubernetes)

	return fmt.Sprintf("v%d.%d", kubeSemVer.Major(), kubeSemVer.Minor())
}

// NthServiceSubnetIP returns the n-th IP address within the primary service
// subnet CIDR, where n=0 is the network address, n=1 is the first host address,
// etc. The primary service subnet is ServiceSubnetIPv6 for IPv6-only and
// IPv6-primary dual-stack clusters, and ServiceSubnet otherwise, mirroring the
// subnet order KubeOne passes to kubeadm.
func (c ClusterNetworkConfig) NthServiceSubnetIP(n int) string {
	serviceSubnet := c.ServiceSubnet
	if c.IPFamily.IsIPv6Primary() {
		serviceSubnet = c.ServiceSubnetIPv6
	}

	_, ipNet, err := net.ParseCIDR(serviceSubnet)
	if err != nil {
		// unreachable for validated and defaulted configs
		return ""
	}

	ip := ipNet.IP
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}

	result := make(net.IP, len(ip))
	carry := n
	for i := len(ip) - 1; i >= 0; i-- {
		val := int(ip[i]) + carry
		result[i] = byte(val & 0xff)
		carry = val >> 8
	}

	return result.String()
}

// kube-proxy modes, as used in the KubeProxyConfiguration .mode field.
const (
	KubeProxyModeIPTables = "iptables"
	KubeProxyModeIPVS     = "ipvs"
	KubeProxyModeNFTables = "nftables"
)

// ProxyMode returns the effective kube-proxy mode, or an empty string when kube-proxy installation is skipped.
// Without any mode set, kube-proxy falls back to iptables, which is what is returned. The versioned APIs default the
// mode to nftables, so this case only happens for internal objects that didn't go through defaulting.
func (c *KubeProxyConfig) ProxyMode() string {
	switch {
	case c == nil:
		return KubeProxyModeIPTables
	case c.SkipInstallation:
		return ""
	case c.NFTables != nil:
		return KubeProxyModeNFTables
	case c.IPVS != nil:
		return KubeProxyModeIPVS
	default:
		return KubeProxyModeIPTables
	}
}
