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

package scripts

import (
	"testing"

	"k8c.io/kubeone/pkg/testhelper"
)

func TestRestartContainer(t *testing.T) {
	t.Parallel()

	got, err := RestartControlPlaneContainer("etcd")
	if err != nil {
		t.Fatalf("RestartContainer() error = %v", err)
	}

	testhelper.DiffOutput(t, testhelper.FSGoldenName(t), got, *updateFlag)
}

func TestRestartUnhealthyKubeAPIServer(t *testing.T) {
	t.Parallel()

	got, err := RestartUnhealthyKubeAPIServer()
	if err != nil {
		t.Fatalf("RestartUnhealthyKubeAPIServer() error = %v", err)
	}

	testhelper.DiffOutput(t, testhelper.FSGoldenName(t), got, *updateFlag)
}
