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

package addons

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/state"
	"k8c.io/kubeone/pkg/templates/resources"
)

func addonsTestState(t *testing.T) *state.State {
	t.Helper()

	addonsDir := t.TempDir()
	for _, dir := range []string{resources.AddonMetricsServer, resources.AddonCCMHetzner, "backups-restic", "my-custom-ingress"} {
		if err := os.Mkdir(filepath.Join(addonsDir, dir), 0o750); err != nil {
			t.Fatalf("unable to create addon directory: %v", err)
		}
	}

	return &state.State{
		ManifestFilePath: filepath.Join(addonsDir, "kubeone.yaml"),
		Cluster: &kubeoneapi.KubeOneCluster{
			Features: kubeoneapi.Features{
				CoreDNS:       &kubeoneapi.CoreDNS{DeployPodDisruptionBudget: new(bool)},
				MetricsServer: &kubeoneapi.MetricsServer{Enable: true},
				NodeLocalDNS:  &kubeoneapi.NodeLocalDNS{},
			},
			CloudProvider:          kubeoneapi.CloudProviderSpec{DisableBundledCSIDrivers: true},
			ClusterNetwork:         kubeoneapi.ClusterNetworkConfig{CNI: &kubeoneapi.CNI{}},
			MachineController:      &kubeoneapi.MachineControllerConfig{},
			OperatingSystemManager: &kubeoneapi.OperatingSystemManagerConfig{},
			Addons: &kubeoneapi.Addons{
				Path: addonsDir,
				Addons: []kubeoneapi.AddonRef{
					{Addon: &kubeoneapi.Addon{Name: "unattended-upgrades"}},
					{Addon: &kubeoneapi.Addon{Name: "secrets-store-csi-driver", Delete: true}},
					{Addon: &kubeoneapi.Addon{Name: resources.AddonCCMAws, Delete: true}},
					{Addon: &kubeoneapi.Addon{Name: resources.AddonCCMAzure}},
					{Addon: &kubeoneapi.Addon{Name: resources.AddonClusterAutoscaler}},
					{Addon: &kubeoneapi.Addon{Name: "not-existing"}},
				},
			},
		},
	}
}

func TestResolveAddons(t *testing.T) {
	t.Parallel()

	items, err := resolveAddons(addonsTestState(t))
	if err != nil {
		t.Fatalf("resolveAddons() returned an error: %v", err)
	}

	if !slices.IsSortedFunc(items, func(a, b addonItem) int {
		return strings.Compare(a.Name, b.Name)
	}) {
		t.Errorf("resolveAddons() result is not sorted by name: %v", items)
	}

	expected := map[string]addonItem{
		// embedded addon, enabled by the cluster configuration, overridden by a directory
		resources.AddonMetricsServer: {Name: resources.AddonMetricsServer, Status: addonStatusInstall, Source: addonSourceOverridden},
		// only in the addons directory
		"my-custom-ingress": {Name: "my-custom-ingress", Status: addonStatusInstall, Source: addonSourceCustom},
		// embedded addon, declared in the manifest
		"unattended-upgrades": {Name: "unattended-upgrades", Status: addonStatusInstall, Source: addonSourceEmbedded},
		// embedded addon, not managed by KubeOne, overridden by a directory
		"backups-restic": {Name: "backups-restic", Status: addonStatusInstall, Source: addonSourceOverridden},
		// embedded addon, not managed by KubeOne, declared in the manifest with delete: true
		"secrets-store-csi-driver": {Name: "secrets-store-csi-driver", Status: addonStatusDelete, Source: addonSourceEmbedded},
		// managed embedded addon, declared in the manifest with delete: true;
		// apply ignores declared managed addons, so it's not deleted
		resources.AddonCCMAws: {Name: resources.AddonCCMAws, Status: addonStatusInactive, Source: addonSourceEmbedded},
		// managed embedded addon, declared in the manifest, but not enabled by
		// the cluster configuration
		resources.AddonCCMAzure: {Name: resources.AddonCCMAzure, Status: addonStatusInactive, Source: addonSourceEmbedded},
		// managed embedded addon, overridden by a directory, but not enabled by
		// the cluster configuration
		resources.AddonCCMHetzner: {Name: resources.AddonCCMHetzner, Status: addonStatusInactive, Source: addonSourceOverridden},
		// managed embedded addon, enabled by declaring it in the manifest
		resources.AddonClusterAutoscaler: {Name: resources.AddonClusterAutoscaler, Status: addonStatusInstall, Source: addonSourceEmbedded},
		// managed embedded addon, applied only if it's declared in the manifest
		resources.AddonGatewayAPICRDs: {Name: resources.AddonGatewayAPICRDs, Status: addonStatusInactive, Source: addonSourceEmbedded},
		// embedded addon, not used
		resources.AddonCCMGCP: {Name: resources.AddonCCMGCP, Status: addonStatusInactive, Source: addonSourceEmbedded},
		// declared in the manifest, but neither embedded nor in the addons directory
		"not-existing": {Name: "not-existing", Status: addonStatusInstall},
	}

	got := map[string]addonItem{}
	for _, item := range items {
		got[item.Name] = item
	}

	for name, want := range expected {
		if got[name] != want {
			t.Errorf("addon %q: got %+v, want %+v", name, got[name], want)
		}
	}
}

func TestPlannedActions(t *testing.T) {
	t.Parallel()

	got, err := PlannedActions(addonsTestState(t))
	if err != nil {
		t.Fatalf("PlannedActions() returned an error: %v", err)
	}

	// unused addons are not part of the result, the result is sorted by addon name
	expected := []string{
		`apply addon "backups-restic" (overridden)`,
		`apply addon "cluster-autoscaler" (embedded)`,
		`apply addon "metrics-server" (overridden)`,
		`apply addon "my-custom-ingress" (custom)`,
		`apply addon "not-existing"`,
		`delete addon "secrets-store-csi-driver" (embedded)`,
		`apply addon "unattended-upgrades" (embedded)`,
	}

	if !slices.Equal(got, expected) {
		t.Errorf("PlannedActions() = %q, want %q", got, expected)
	}
}
