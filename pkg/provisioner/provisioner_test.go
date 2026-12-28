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

package provisioner

import (
	"context"
	"testing"

	"k8c.io/machine-controller/sdk/providerconfig"

	corev1 "k8s.io/api/core/v1"
)

func TestNewProviderDataClientListsNothing(t *testing.T) {
	data := newProviderData(context.Background())
	if data.Client == nil {
		t.Fatal("expected ProviderData.Client to be set")
	}

	pvs := &corev1.PersistentVolumeList{}
	if err := data.Client.List(context.Background(), pvs); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(pvs.Items) != 0 {
		t.Fatalf("expected no PersistentVolumes, got %d", len(pvs.Items))
	}
}

func TestAddressRetries(t *testing.T) {
	if got := addressRetries(providerconfig.CloudProviderVsphere); got != maxRetrieForVsphereMachines {
		t.Errorf("expected %d retries for vsphere, got %d", maxRetrieForVsphereMachines, got)
	}
	if got := addressRetries(providerconfig.CloudProviderHetzner); got != maxRetrieForMachines {
		t.Errorf("expected %d retries for hetzner, got %d", maxRetrieForMachines, got)
	}
}
