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

package tasks

import (
	"fmt"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	kubeonescheme "k8c.io/kubeone/pkg/apis/kubeone/scheme"
	kubeonev1beta3 "k8c.io/kubeone/pkg/apis/kubeone/v1beta3"
	"k8c.io/kubeone/pkg/cloudprovider"
	_ "k8c.io/kubeone/pkg/cloudprovider/aws"          // register control plane provider
	_ "k8c.io/kubeone/pkg/cloudprovider/azure"        // register control plane provider
	_ "k8c.io/kubeone/pkg/cloudprovider/digitalocean" // register control plane provider
	_ "k8c.io/kubeone/pkg/cloudprovider/gce"          // register control plane provider
	_ "k8c.io/kubeone/pkg/cloudprovider/hetzner"      // register control plane provider
	_ "k8c.io/kubeone/pkg/cloudprovider/kubevirt"     // register control plane provider
	_ "k8c.io/kubeone/pkg/cloudprovider/openstack"    // register control plane provider
	_ "k8c.io/kubeone/pkg/cloudprovider/vsphere"      // register control plane provider
	"k8c.io/kubeone/pkg/fail"
	"k8c.io/kubeone/pkg/state"
)

func WithFindControlPlane(t Tasks) Tasks {
	for _, p := range cloudprovider.ControlPlaneProviders() {
		t = t.append(preflightTasks(p)...)
		if lb, ok := p.(cloudprovider.LoadBalancerProvider); ok {
			t = t.append(Task{
				Description: fmt.Sprintf("Find %s load balancer", p.Name()),
				Predicate:   lb.HasLoadBalancer,
				Fn:          lb.LookupLoadBalancer,
			})
		}
		t = t.append(Task{
			Description: fmt.Sprintf("Find %s VMs", p.Name()),
			Predicate:   p.Enabled,
			Fn:          p.LookupVMs,
		})
	}

	return t.append(
		Task{
			Operation: "defaulting cluster hosts",
			Predicate: func(s *state.State) bool { return len(s.Cluster.ControlPlane.NodeSets) != 0 },
			Fn:        defaultCluster,
		},
	).append(
		WithHostnameOS(nil)...,
	)
}

func WithEnsureControlPlane(steps Tasks, cluster *kubeoneapi.KubeOneCluster) (Tasks, error) {
	for _, p := range cloudprovider.ControlPlaneProviders() {
		if !p.MatchesConfig(cluster) {
			continue
		}

		machines, err := p.GenerateMachines(cluster.Name, cluster.ControlPlane.NodeSets, cluster.Versions.Kubernetes)
		if err != nil {
			return nil, err
		}

		steps = steps.append(preflightTasks(p)...)

		if lb, ok := p.(cloudprovider.LoadBalancerProvider); ok {
			steps = steps.append(Task{
				Description: fmt.Sprintf("Ensure %s load balancer", p.Name()),
				Predicate:   lb.HasLoadBalancer,
				Fn:          lb.EnsureLoadBalancer,
			})
		}

		nodeSets, err := cloudprovider.MachineNodeSets(machines, cluster.ControlPlane.NodeSets)
		if err != nil {
			return nil, err
		}

		for i, m := range machines {
			nodeSet := nodeSets[i]
			steps = steps.append(Task{
				Description: fmt.Sprintf("Ensure %s control-plane %q VM", p.Name(), m.Name),
				Predicate:   p.Enabled,
				Fn: func(s *state.State) error {
					return p.EnsureVM(s, nodeSet, m)
				},
			})
		}

		break
	}

	return steps.append(Task{
		Operation: "defaulting cluster hosts",
		Predicate: func(s *state.State) bool { return len(s.Cluster.ControlPlane.NodeSets) != 0 },
		Fn:        defaultCluster,
	}), nil
}

// preflightTasks returns the preflight check of the provider, if it has one.
// The check has no Description, so it's not listed as a change by apply.
func preflightTasks(p cloudprovider.ControlPlaneCloudProvider) []Task {
	pf, ok := p.(cloudprovider.Preflighter)
	if !ok {
		return nil
	}

	return []Task{{
		Operation: fmt.Sprintf("checking existing %s resources", p.Name()),
		Predicate: p.Enabled,
		Fn:        pf.Preflight,
		// Failed checks are mostly config errors, retrying won't help
		Retries: 3,
	}}
}

func defaultCluster(st *state.State) error {
	v1beta3Cluster := kubeonev1beta3.NewKubeOneCluster()
	if err := kubeonescheme.Scheme.Convert(st.Cluster, v1beta3Cluster, nil); err != nil {
		return fail.Config(err, fmt.Sprintf("converting internal to %s object", v1beta3Cluster.GroupVersionKind()))
	}

	kubeonescheme.Scheme.Default(v1beta3Cluster)

	if err := kubeonescheme.Scheme.Convert(v1beta3Cluster, st.Cluster, nil); err != nil {
		return fail.Config(err, fmt.Sprintf("converting %s to internal object", v1beta3Cluster.GroupVersionKind()))
	}

	return nil
}

// ensureLoadBalancerMembers adds the control plane VMs to the load balancer of
// providers that can do so only after they joined the cluster, see
// cloudprovider.LoadBalancerMemberProvider.
func ensureLoadBalancerMembers(s *state.State) error {
	for _, p := range cloudprovider.ControlPlaneProviders() {
		lb, ok := p.(cloudprovider.LoadBalancerMemberProvider)
		if !ok || !p.Enabled(s) {
			continue
		}

		if err := lb.EnsureLoadBalancerMembers(s); err != nil {
			return err
		}
	}

	return nil
}

// removeJoiningLoadBalancerMembers removes the followers about to join from
// the load balancer of providers that can add them only after they joined,
// see cloudprovider.LoadBalancerMemberProvider.
func removeJoiningLoadBalancerMembers(s *state.State) error {
	joining := joiningFollowers(s)

	for _, p := range cloudprovider.ControlPlaneProviders() {
		lb, ok := p.(cloudprovider.LoadBalancerMemberProvider)
		if !ok || !p.Enabled(s) {
			continue
		}

		if err := lb.RemoveJoiningLoadBalancerMembers(s, joining); err != nil {
			return err
		}
	}

	return nil
}

// joiningFollowers returns the followers that aren't part of the cluster, they
// are joined by joinControlplaneNode.
func joiningFollowers(s *state.State) []kubeoneapi.HostConfig {
	// Hosts are matched by ID, the public address is empty for VMs without
	// external IP that are reached through a bastion
	inCluster := map[int]bool{}
	if s.LiveCluster != nil {
		for _, host := range s.LiveCluster.ControlPlane {
			if host.IsInCluster && host.Config != nil {
				inCluster[host.Config.ID] = true
			}
		}
	}

	var joining []kubeoneapi.HostConfig
	for _, follower := range s.Cluster.Followers() {
		if !inCluster[follower.ID] {
			joining = append(joining, follower)
		}
	}

	return joining
}
