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

package openstack

import (
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"time"

	"github.com/gophercloud/gophercloud"
	"github.com/gophercloud/gophercloud/openstack"
	"github.com/gophercloud/gophercloud/openstack/loadbalancer/v2/loadbalancers"
	"github.com/gophercloud/gophercloud/openstack/loadbalancer/v2/pools"
	"github.com/gophercloud/gophercloud/pagination"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/cloudprovider"
	"k8c.io/kubeone/pkg/credentials"
	"k8c.io/kubeone/pkg/fail"
	"k8c.io/kubeone/pkg/provisioner"
	"k8c.io/kubeone/pkg/state"
	clusterv1alpha1 "k8c.io/machine-controller/sdk/apis/cluster/v1alpha1"
	openstacktypes "k8c.io/machine-controller/sdk/cloudprovider/openstack"
	"k8c.io/machine-controller/sdk/jsonutil"
	"k8c.io/machine-controller/sdk/providerconfig"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
)

const (
	protocolPort = 6443

	poolActiveTimeout = 10 * time.Minute
)

var (
	_ cloudprovider.ControlPlaneCloudProvider = &Provider{}
	_ cloudprovider.LoadBalancerProvider      = &Provider{}
)

func init() {
	cloudprovider.Register(&Provider{})
}

type Provider struct{}

func (p *Provider) Name() string { return "OpenStack" }

func (p *Provider) Enabled(s *state.State) bool {
	return s.Cluster.CloudProvider.Openstack != nil &&
		s.Cluster.CloudProvider.Openstack.ControlPlane != nil &&
		len(s.Cluster.ControlPlane.NodeSets) > 0
}

func (p *Provider) MatchesConfig(cluster *kubeoneapi.KubeOneCluster) bool {
	return cluster.CloudProvider.Openstack != nil
}

func (p *Provider) HasLoadBalancer(s *state.State) bool {
	return p.Enabled(s)
}

func (p *Provider) GenerateMachines(clusterName string, nodeSet []kubeoneapi.NodeSet, kubeletVersion string) ([]clusterv1alpha1.Machine, error) {
	return generateOpenstackControlPlaneMachines(clusterName, nodeSet, kubeletVersion)
}

func (p *Provider) EnsureVM(s *state.State, nodeSet kubeoneapi.NodeSet, capimachine clusterv1alpha1.Machine) error {
	provMachines, err := provisioner.FindOrCreateMachines(s.Context, []clusterv1alpha1.Machine{capimachine}, s.Logger)
	if err != nil {
		return err
	}

	s.Cluster.ControlPlane.Hosts = append(s.Cluster.ControlPlane.Hosts, hostConfigsFromMachines(provMachines, []clusterv1alpha1.Machine{capimachine}, []kubeoneapi.NodeSet{nodeSet})...)

	// The VM is added to the load balancer right away, the leader has to be
	// reachable through it when the cluster is initialized. Octavia proxies
	// the traffic, so joining nodes reach the cluster through the load
	// balancer even if they are its members, unhealthy members get no traffic.
	return ensureOpenstackLBMembers(s)
}

func (p *Provider) LookupVMs(s *state.State) error {
	capimachines, err := p.GenerateMachines(
		s.Cluster.Name,
		s.Cluster.ControlPlane.NodeSets,
		s.Cluster.Versions.Kubernetes,
	)
	if err != nil {
		return err
	}

	provMachines, err := provisioner.FindMachines(s.Context, capimachines, s.Logger)
	if err != nil {
		return err
	}

	s.Cluster.ControlPlane.Hosts = append(s.Cluster.ControlPlane.Hosts, hostConfigsFromMachines(provMachines, capimachines, s.Cluster.ControlPlane.NodeSets)...)

	return nil
}

// hostConfigsFromMachines maps the given machines to hosts named after their
// Nova instances.
//
// The machine-controller OpenStack driver reports only IP addresses, so
// without this the hostname is detected over SSH with `hostname -f`. On clouds
// with a non-empty Nova dhcp_domain (e.g. novalocal) that returns an FQDN, the
// node is registered under it, and the OpenStack cloud controller manager,
// which looks up nodes without a providerID by their exact instance name,
// never initializes it.
func hostConfigsFromMachines(machines []provisioner.Machine, capimachines []clusterv1alpha1.Machine, nodeSets []kubeoneapi.NodeSet) []kubeoneapi.HostConfig {
	hosts := cloudprovider.HostConfigsFromMachines(machines, nodeSets)
	for i := range hosts {
		if i < len(capimachines) {
			hosts[i].Hostname = capimachines[i].Spec.Name
		}
	}

	return hosts
}

// EnsureLoadBalancer looks up the pre-existing load balancer, the control
// plane VMs are added to it by EnsureVM once they exist.
func (p *Provider) EnsureLoadBalancer(s *state.State) error {
	return p.LookupLoadBalancer(s)
}

func (p *Provider) LookupLoadBalancer(s *state.State) error {
	if s.Cluster.APIEndpoint.Host != "" {
		return nil
	}

	lbClient, err := openstackLBClient(s)
	if err != nil {
		return err
	}

	lbName := s.Cluster.CloudProvider.Openstack.ControlPlane.LoadBalancer.Name
	if lbName == "" {
		lbName = fmt.Sprintf("%s-kube-apiserver", s.Cluster.Name)
	}

	var vipAddress string
	err = loadbalancers.List(lbClient, loadbalancers.ListOpts{Name: lbName}).EachPage(func(page pagination.Page) (bool, error) {
		lbs, oserr := loadbalancers.ExtractLoadBalancers(page)
		if oserr != nil {
			return false, oserr
		}
		if len(lbs) > 0 {
			vipAddress = lbs[0].VipAddress
			s.Logger.Debugf("found loadbalancer %q with id: %s", lbName, lbs[0].ID)
		}

		return true, nil
	})
	if err != nil {
		return fail.Cloud(err, "openstack", "listing load balancers")
	}

	if vipAddress == "" {
		return fail.Cloud(fmt.Errorf("no load balancer found with name: %s", lbName), "openstack", "looking up load balancer VIP")
	}

	s.Cluster.APIEndpoint.Host = vipAddress

	return nil
}

func (p *Provider) CleanupLoadBalancer(s *state.State) error {
	lbClient, err := openstackLBClient(s)
	if err != nil {
		return err
	}

	lbName := s.Cluster.CloudProvider.Openstack.ControlPlane.LoadBalancer.Name
	if lbName == "" {
		lbName = fmt.Sprintf("%s-kube-apiserver", s.Cluster.Name)
	}

	var lbID string
	err = loadbalancers.List(lbClient, loadbalancers.ListOpts{Name: lbName}).EachPage(func(page pagination.Page) (bool, error) {
		lbs, oserr := loadbalancers.ExtractLoadBalancers(page)
		if oserr != nil {
			return false, oserr
		}
		if len(lbs) > 0 {
			lbID = lbs[0].ID
			s.Logger.Debugf("found loadbalancer %q with id: %s", lbName, lbID)
		}

		return true, nil
	})
	if err != nil {
		return fail.Cloud(err, "openstack", "listing load balancers")
	}

	if lbID == "" {
		s.Logger.Debugf("no load balancer %q found, skipping deletion", lbName)

		return nil
	}

	s.Logger.Debugf("deleting loadbalancer %q with id: %s", lbName, lbID)

	// Octavia refuses to delete a load balancer that still has listeners or
	// pools, cascade deletes them as well
	if err := loadbalancers.Delete(lbClient, lbID, loadbalancers.DeleteOpts{Cascade: true}).ExtractErr(); err != nil {
		return fail.Cloud(err, "openstack", "deleting load balancer")
	}

	return nil
}

func ensureOpenstackLBMembers(s *state.State) error {
	osCP := s.Cluster.CloudProvider.Openstack.ControlPlane

	lbClient, err := openstackLBClient(s)
	if err != nil {
		return err
	}

	poolID := osCP.LoadBalancer.PoolID
	if poolID == "" {
		discoveredPoolID, oserr := discoverOpenstackLBPool(lbClient, osCP.LoadBalancer.Name)
		if oserr != nil {
			return oserr
		}
		poolID = discoveredPoolID
	}

	subnetID, err := controlPlaneSubnet(s.Cluster.ControlPlane.NodeSets)
	if err != nil {
		return err
	}

	existingMembers := map[string]bool{}
	err = pools.ListMembers(lbClient, poolID, pools.ListMembersOpts{}).EachPage(func(page pagination.Page) (bool, error) {
		members, oserr := pools.ExtractMembers(page)
		if oserr != nil {
			return false, oserr
		}
		for _, m := range members {
			existingMembers[m.Address] = true
		}

		return true, nil
	})
	if err != nil {
		return fail.Cloud(err, "openstack", "listing LB pool members")
	}

	for _, host := range s.Cluster.ControlPlane.Hosts {
		addr := host.PrivateAddress
		if addr == "" {
			addr = host.PublicAddress
		}
		if addr == "" || existingMembers[addr] {
			continue
		}

		s.Logger.Infof("Adding control plane node %s (%s) to LB pool", host.Hostname, addr)

		if err = waitForPoolActive(lbClient, poolID); err != nil {
			return err
		}

		_, err = pools.CreateMember(lbClient, poolID, pools.CreateMemberOpts{
			Address:      addr,
			ProtocolPort: protocolPort,
			Name:         host.Hostname,
			SubnetID:     subnetID,
		}).Extract()
		if err != nil {
			return fail.Cloud(err, "openstack", "adding member %s to LB pool", addr)
		}
	}

	return nil
}

// waitForPoolActive waits until Octavia applied the previous change of the
// pool, the load balancer rejects further changes (409 Conflict) until then.
func waitForPoolActive(lbClient *gophercloud.ServiceClient, poolID string) error {
	err := gophercloud.WaitFor(int(poolActiveTimeout.Seconds()), func() (bool, error) {
		pool, err := pools.Get(lbClient, poolID).Extract()
		if err != nil {
			return false, err
		}

		switch pool.ProvisioningStatus {
		case "ACTIVE":
			return true, nil
		case "ERROR":
			return false, fmt.Errorf("LB pool %s is in ERROR state", poolID)
		default:
			return false, nil
		}
	})
	if err != nil {
		return fail.Cloud(err, "openstack", "waiting for LB pool %s to become active", poolID)
	}

	return nil
}

// controlPlaneSubnet returns the subnet configured in the control plane NodeSets' cloudProviderSpec. An empty
// result means no subnet is set, in which case Octavia places the member on the load balancer's VIP subnet.
func controlPlaneSubnet(nodeSets []kubeoneapi.NodeSet) (string, error) {
	var subnet string

	for _, nodeSet := range nodeSets {
		var osConfig openstacktypes.RawConfig
		if err := jsonutil.StrictUnmarshal(nodeSet.CloudProviderSpec, &osConfig); err != nil {
			return "", fail.Config(err, "decode openstack config")
		}

		nodeSetSubnet := osConfig.Subnet.Value
		if nodeSetSubnet == "" {
			continue
		}
		if subnet != "" && subnet != nodeSetSubnet {
			return "", fail.ConfigValidation(fmt.Errorf("control plane NodeSets use different subnets (%q and %q)", subnet, nodeSetSubnet))
		}
		subnet = nodeSetSubnet
	}

	return subnet, nil
}

func openstackLBClient(s *state.State) (*gophercloud.ServiceClient, error) {
	providerCreds, err := credentials.ProviderCredentials(s.Cluster.CloudProvider, s.CredentialsFilePath, credentials.TypeUniversal)
	if err != nil {
		return nil, err
	}

	opts := gophercloud.AuthOptions{
		IdentityEndpoint:            providerCreds["OS_AUTH_URL"],
		Username:                    providerCreds["OS_USERNAME"],
		Password:                    providerCreds["OS_PASSWORD"],
		DomainName:                  providerCreds["OS_DOMAIN_NAME"],
		TenantName:                  providerCreds["OS_TENANT_NAME"],
		TenantID:                    providerCreds["OS_TENANT_ID"],
		ApplicationCredentialID:     providerCreds["OS_APPLICATION_CREDENTIAL_ID"],
		ApplicationCredentialSecret: providerCreds["OS_APPLICATION_CREDENTIAL_SECRET"],
	}

	provider, err := openstack.AuthenticatedClient(opts)
	if err != nil {
		return nil, fail.Cloud(err, "openstack", "authenticating")
	}

	region := providerCreds["OS_REGION_NAME"]
	lbClient, err := openstack.NewLoadBalancerV2(provider, gophercloud.EndpointOpts{
		Region: region,
	})
	if err != nil {
		return nil, fail.Cloud(err, "openstack", "creating load balancer client")
	}

	return lbClient, nil
}

func discoverOpenstackLBPool(lbClient *gophercloud.ServiceClient, lbName string) (string, error) {
	var lbID string

	err := loadbalancers.List(lbClient, loadbalancers.ListOpts{Name: lbName}).EachPage(func(page pagination.Page) (bool, error) {
		lbs, err := loadbalancers.ExtractLoadBalancers(page)
		if err != nil {
			return false, err
		}
		if len(lbs) > 0 {
			lbID = lbs[0].ID
		}

		return true, nil
	})
	if err != nil {
		return "", fail.Cloud(err, "openstack", "listing load balancers")
	}

	if lbID == "" {
		return "", fail.Cloud(fmt.Errorf("no load balancer found with name: %s", lbName), "openstack", "looking up load balancer")
	}

	var poolID string
	err = pools.List(lbClient, pools.ListOpts{LoadbalancerID: lbID}).EachPage(func(page pagination.Page) (bool, error) {
		poolList, oserr := pools.ExtractPools(page)
		if oserr != nil {
			return false, oserr
		}
		if len(poolList) > 0 {
			poolID = poolList[0].ID
		}

		return true, nil
	})
	if err != nil {
		return "", fail.Cloud(err, "openstack", "listing LB pools")
	}

	if poolID == "" {
		return "", fail.Cloud(fmt.Errorf("no pool found for load balancer: %s", lbName), "openstack", "looking up LB pool")
	}

	return poolID, nil
}

func openstackLabels(clusterName string) map[string]string {
	return map[string]string{
		"kubeone_cluster_name": clusterName,
		"kubeone_role":         "control-plane",
	}
}

func generateOpenstackControlPlaneMachines(clusterName string, nodeSet []kubeoneapi.NodeSet, kubeletVersion string) ([]clusterv1alpha1.Machine, error) {
	var machines []clusterv1alpha1.Machine

	for _, node := range nodeSet {
		timestamp := strconv.FormatInt(time.Now().UTC().Unix(), 10)
		nodeLabels := map[string]string{
			"kubeone_own_since_timestamp": timestamp,
		}
		maps.Copy(nodeLabels, openstackLabels(clusterName))

		if node.NodeSettings.Labels == nil {
			node.NodeSettings.Labels = map[string]string{}
		}
		maps.Copy(node.NodeSettings.Labels, nodeLabels)

		for idx := range node.Replicas {
			osSpecRaw, err := json.Marshal(node.OperatingSystemSpec)
			if err != nil {
				return nil, err
			}

			var osConfig openstacktypes.RawConfig
			if err = jsonutil.StrictUnmarshal(node.CloudProviderSpec, &osConfig); err != nil {
				return nil, fail.Config(err, "decode openstack config")
			}

			if osConfig.Tags == nil {
				osConfig.Tags = map[string]string{}
			}
			maps.Copy(osConfig.Tags, nodeLabels)

			openstackSpec, err := json.Marshal(osConfig)
			if err != nil {
				return nil, fail.Config(err, "marshaling cloud provider spec")
			}

			providerConfig := providerconfig.Config{
				SSHPublicKeys: node.SSH.PublicKeys,
				CloudProvider: providerconfig.CloudProviderOpenstack,
				CloudProviderSpec: runtime.RawExtension{
					Raw: openstackSpec,
				},
				OperatingSystem: providerconfig.OperatingSystem(node.OperatingSystem),
				OperatingSystemSpec: runtime.RawExtension{
					Raw: osSpecRaw,
				},
			}

			providerSpecRaw, err := json.Marshal(providerConfig)
			if err != nil {
				return nil, fail.Cloud(err, "openstack", "json marshaling provider config")
			}

			name := node.MachineName(clusterName, idx)
			machines = append(machines, clusterv1alpha1.Machine{
				ObjectMeta: metav1.ObjectMeta{
					Name: name,
					UID:  types.UID(name),
				},
				Spec: clusterv1alpha1.MachineSpec{
					ObjectMeta: metav1.ObjectMeta{
						Name:        name,
						Labels:      node.NodeSettings.Labels,
						Annotations: node.NodeSettings.Annotations,
					},
					Taints: node.NodeSettings.Taints,
					Versions: clusterv1alpha1.MachineVersionInfo{
						Kubelet: kubeletVersion,
					},
					ProviderSpec: clusterv1alpha1.ProviderSpec{
						Value: &runtime.RawExtension{
							Raw: providerSpecRaw,
						},
					},
				},
			})
		}
	}

	return machines, nil
}
