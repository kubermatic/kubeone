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

package state

import (
	"errors"
	"sync"
	"time"

	"github.com/Masterminds/semver/v3"
	"go.uber.org/multierr"

	kubeadmv1beta4 "k8c.io/kubeone/pkg/apis/kubeadm/v1beta4"
	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/fail"

	apiserverconfigv1 "k8s.io/apiserver/pkg/apis/apiserver/v1"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

type Cluster struct {
	ExpectedKubernetesVersion *semver.Version
	ControlPlane              []Host
	StaticWorkers             []Host
	EncryptionConfiguration   *EncryptionConfiguration
	CCMClusterName            string
	// AuthenticationConfigEnabled is true when the kube-apiserver runs with the --authentication-config flag
	AuthenticationConfigEnabled bool
	// KubeProxyMode is the mode from the live kube-proxy ConfigMap, empty if the ConfigMap doesn't exist
	KubeProxyMode string
	// PKIRotationInProgress is true while `kubeone certificates rotate-ca` has not finished or been aborted
	PKIRotationInProgress bool
	Lock                  sync.Mutex
}

type EncryptionConfiguration struct {
	Enable bool
	Config *apiserverconfigv1.EncryptionConfiguration
	Custom bool
}

type Host struct {
	Config *kubeoneapi.HostConfig

	KernelRelease              ComponentStatus
	ContainerRuntimeContainerd ComponentStatus
	Kubelet                    ComponentStatus

	// Applicable only for CP nodes
	APIServer ContainerStatus
	Etcd      ContainerStatus

	EarliestCertExpiry time.Time

	// CAEncryptionAlgorithm is the key algorithm of the active cluster CA (the first certificate in ca.crt) on the CP
	// node. Empty if the CA was not probed or its key type is not one kubeadm supports.
	CAEncryptionAlgorithm kubeadmv1beta4.EncryptionAlgorithmType

	// AuthenticationConfigChecksum is the sha256 checksum of the AuthenticationConfiguration file on the CP node.
	// Empty if the file doesn't exist.
	AuthenticationConfigChecksum string

	IsInCluster bool
	Kubeconfig  []byte
}

type ComponentStatus struct {
	Version *semver.Version
	Status  uint64
	Name    string
}

type ContainerStatus struct {
	Status uint64
}

const (
	SystemDStatusUnknown    uint64 = 1 << iota // systemd unit unknown
	SystemdDStatusDead                         // systemd unit dead
	SystemDStatusRestarting                    // systemd unit restarting
	ComponentInstalled                         // installed (package, or direct download)
	SystemDStatusActive                        // systemd unit is activated
	SystemDStatusRunning                       // systemd unit is running
	KubeletInitialized                         // kubelet config found (means node is initialized)
	PodRunning                                 // pod is running
	KernelRelease4Dot19Plus                    // Kernel is 4.19+
)

/*
	Cluster level checks
*/

const (
	MoreThen4Dot19 = ">= 4.19"
	x90Days        = time.Hour * 24 * 90
)

var MoreThen4Dot19Constraint = mustParseSemverConstraint(MoreThen4Dot19)

func mustParseSemverConstraint(c string) *semver.Constraints {
	constaint, err := semver.NewConstraint(c)
	if err != nil {
		panic(err)
	}

	return constaint
}

// CertsToExpireInLessThen90Days will return true if any of the control plane certificates are to be expired soon (90
// days).
func (c *Cluster) CertsToExpireInLessThen90Days() bool {
	var (
		now       = time.Now()
		needRenew bool
	)

	for _, host := range c.ControlPlane {
		if !host.EarliestCertExpiry.IsZero() && host.EarliestCertExpiry.Sub(now) <= x90Days {
			needRenew = true
		}
	}

	return needRenew
}

func (c *Cluster) InspectKernelVersions() error {
	const lessThem1Dot32 = "<1.32"

	lessThen1Dot32Check, err := semver.NewConstraint(lessThem1Dot32)
	if err != nil {
		return err
	}

	if lessThen1Dot32Check.Check(c.ExpectedKubernetesVersion) {
		// kubernetes releases older then 1.32 works OK with older kernels
		return nil
	}

	var hostErrors []error

	for _, host := range append(c.ControlPlane, c.StaticWorkers...) {
		if host.KernelRelease.Status&KernelRelease4Dot19Plus == 0 {
			hostErrors = append(hostErrors,
				fail.NewConfigError("checking kernel release version",
					"host %q has kernel version %q, which is not supported by kubernetes version %q",
					host.Config.Hostname,
					host.KernelRelease.Version,
					c.ExpectedKubernetesVersion,
				))
		}
	}

	return multierr.Combine(hostErrors...)
}

// DefaultEncryptionAlgorithm is the key algorithm of new clusters.
const DefaultEncryptionAlgorithm = kubeadmv1beta4.EncryptionAlgorithmECDSAP384

// EncryptionAlgorithm returns the key algorithm kubeadm should use for new keys. Existing clusters keep the algorithm
// of their cluster CA, as probed on the leader or else on the first initialized control plane node; they only move to
// another algorithm through `kubeone certificates rotate-ca --encryption-algorithm`. Clusters without an initialized
// control plane node get DefaultEncryptionAlgorithm. An empty result means the CA key type is unknown, in which case
// kubeadm falls back to its own default.
func (c *Cluster) EncryptionAlgorithm() kubeadmv1beta4.EncryptionAlgorithmType {
	var initialized *Host

	for i := range c.ControlPlane {
		host := &c.ControlPlane[i]
		if !host.Initialized() {
			continue
		}
		if host.Config != nil && host.Config.IsLeader {
			return host.CAEncryptionAlgorithm
		}
		if initialized == nil {
			initialized = host
		}
	}

	if initialized == nil {
		return DefaultEncryptionAlgorithm
	}

	return initialized.CAEncryptionAlgorithm
}

// IsProvisioned returns is the target cluster provisioned.
// The cluster is consider provisioned if there is at least one initialized host
func (c *Cluster) IsProvisioned() bool {
	for i := range c.ControlPlane {
		if c.ControlPlane[i].Initialized() {
			return true
		}
	}

	return false
}

// Host returns the probed control-plane or static worker host with the given
// ID, or nil if there is no such host.
func (c *Cluster) Host(id int) *Host {
	if c == nil {
		return nil
	}

	for i := range c.ControlPlane {
		if c.ControlPlane[i].Config != nil && c.ControlPlane[i].Config.ID == id {
			return &c.ControlPlane[i]
		}
	}

	for i := range c.StaticWorkers {
		if c.StaticWorkers[i].Config != nil && c.StaticWorkers[i].Config.ID == id {
			return &c.StaticWorkers[i]
		}
	}

	return nil
}

// Healthy checks the cluster overall healthiness
func (c *Cluster) Healthy() bool {
	for i := range c.ControlPlane {
		if !c.ControlPlane[i].ControlPlaneHealthy() {
			return false
		}
	}

	for i := range c.StaticWorkers {
		if !c.StaticWorkers[i].WorkerHealthy() {
			return false
		}
	}

	return true
}

// BrokenHosts returns a list of broken hosts that needs to be removed manually
func (c *Cluster) BrokenHosts() []string {
	brokenNodes := []string{}
	for i := range c.ControlPlane {
		if c.ControlPlane[i].IsInCluster && !c.ControlPlane[i].ControlPlaneHealthy() {
			brokenNodes = append(brokenNodes, c.ControlPlane[i].Config.Hostname)
		}
	}
	for i := range c.StaticWorkers {
		if c.StaticWorkers[i].IsInCluster && !c.StaticWorkers[i].WorkerHealthy() {
			brokenNodes = append(brokenNodes, c.StaticWorkers[i].Config.Hostname)
		}
	}

	return brokenNodes
}

func (c *Cluster) SafeToDeleteHosts() []string {
	safeToDelete := []string{}
	deleteCandidate := []string{}
	tolerance := c.EtcdToleranceRemain()

	for i := range c.ControlPlane {
		if !c.ControlPlane[i].IsInCluster {
			continue
		}
		if !c.ControlPlane[i].Etcd.Healthy() {
			safeToDelete = append(safeToDelete, c.ControlPlane[i].Config.Hostname)
		} else if !c.ControlPlane[i].APIServer.Healthy() {
			deleteCandidate = append(deleteCandidate, c.ControlPlane[i].Config.Hostname)
		}
	}
	tolerance -= len(safeToDelete)
	if tolerance > 0 && len(deleteCandidate) > 0 {
		if tolerance >= len(deleteCandidate) {
			safeToDelete = append(safeToDelete, deleteCandidate...)
		} else {
			safeToDelete = append(safeToDelete, deleteCandidate[:tolerance]...)
		}
	}

	// Worker nodes are always safe to delete as quorum is not affected
	for i := range c.StaticWorkers {
		if c.StaticWorkers[i].IsInCluster && !c.StaticWorkers[i].WorkerHealthy() {
			safeToDelete = append(safeToDelete, c.StaticWorkers[i].Config.Hostname)
		}
	}

	return safeToDelete
}

// EtcdToleranceRemain returns how many non-working nodes can be removed at the same time.
func (c *Cluster) EtcdToleranceRemain() int {
	var healthyEtcd int
	for i := range c.ControlPlane {
		if c.ControlPlane[i].IsInCluster && c.ControlPlane[i].Etcd.Healthy() {
			healthyEtcd++
		}
	}

	quorum := int(float64((healthyEtcd / 2) + 1))
	tolerance := healthyEtcd - quorum

	return tolerance
}

// UpgradeNeeded compares actual and expected Kubernetes versions for control plane and static worker nodes
func (c *Cluster) UpgradeNeeded() (bool, error) {
	for i := range c.ControlPlane {
		verDiff := c.ExpectedKubernetesVersion.Compare(c.ControlPlane[i].Kubelet.Version)
		if verDiff > 0 {
			return true, nil
		} else if verDiff < 0 {
			return false, fail.Config(errors.New("cluster downgrades are disallowed"), "sanity check")
		}
	}

	for i := range c.StaticWorkers {
		verDiff := c.ExpectedKubernetesVersion.Compare(c.StaticWorkers[i].Kubelet.Version)
		if verDiff > 0 {
			return true, nil
		} else if verDiff < 0 {
			return false, fail.Config(errors.New("cluster downgrades are disallowed"), "sanity check")
		}
	}

	return false, nil
}

func (c *Cluster) SafeToRepair(targetVersion string) (bool, string) {
	targetVer, err := semver.NewVersion(targetVersion)
	if err != nil {
		return false, ""
	}

	var highestVer *semver.Version
	for _, host := range c.ControlPlane {
		if !host.IsInCluster || host.Kubelet.Version == nil {
			continue
		}
		if highestVer == nil || host.Kubelet.Version.GreaterThan(highestVer) {
			highestVer = host.Kubelet.Version
		}
	}

	if highestVer != nil && targetVer.GreaterThan(highestVer) {
		return false, highestVer.String()
	}

	return true, targetVer.String()
}

func (c *Cluster) EncryptionEnabled() bool {
	return c.EncryptionConfiguration != nil && c.EncryptionConfiguration.Enable
}

func (c *Cluster) CustomEncryptionEnabled() bool {
	return c.EncryptionEnabled() && c.EncryptionConfiguration.Custom && c.EncryptionConfiguration.Config != nil
}

// AuthenticationConfigOutdated returns true if any initialized control plane node has an AuthenticationConfiguration
// file with a checksum different from the expected one
func (c *Cluster) AuthenticationConfigOutdated(expectedChecksum string) bool {
	for _, host := range c.ControlPlane {
		if host.Initialized() && host.AuthenticationConfigChecksum != expectedChecksum {
			return true
		}
	}

	return false
}

/*
	Host level checks
*/

// RestConfig grabs Kubeconfig from a node
func (h *Host) RestConfig() (*rest.Config, error) {
	return clientcmd.RESTConfigFromKubeConfig(h.Kubeconfig)
}

// Initialized checks is a host provisioned and is kubelet initialized
func (h *Host) Initialized() bool {
	return h.IsProvisioned() && h.Kubelet.Status&KubeletInitialized != 0
}

// IsProvisioned checks are CRI and Kubelet provisioned on a host
func (h *Host) IsProvisioned() bool {
	return h.ContainerRuntimeContainerd.IsProvisioned() && h.Kubelet.IsProvisioned()
}

// ControlPlaneHealthy checks is a control-plane host part of the cluster and are CRI, Kubelet, and API server healthy
func (h *Host) ControlPlaneHealthy() bool {
	return h.healthy() && h.APIServer.Healthy()
}

// WorkerHealthy checks is a worker host part of the cluster and are CRI and Kubelet healthy
func (h *Host) WorkerHealthy() bool {
	return h.healthy()
}

func (h *Host) healthy() bool {
	return h.IsInCluster && h.ContainerRuntimeContainerd.Healthy() && h.Kubelet.Healthy()
}

/*
	Component status level checks
*/

// IsProvisioned checks is a component running, installed and active
func (cs *ComponentStatus) IsProvisioned() bool {
	return cs.Status&(SystemDStatusRunning|ComponentInstalled|SystemDStatusActive) != 0
}

// Healthy checks is a component running and not restarting
func (cs *ComponentStatus) Healthy() bool {
	return cs.Status&SystemDStatusRunning != 0 && cs.Status&SystemDStatusRestarting == 0
}

/*
	Container status level checks
*/

// Healthy checks is a pod running
func (cs *ContainerStatus) Healthy() bool {
	return cs.Status&PodRunning != 0
}
