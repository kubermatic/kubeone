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
	"errors"
	"io"
	"slices"
	"testing"

	"github.com/sirupsen/logrus"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/state"
)

func Test_generateForceRestartKubeAPIServerTasks(t *testing.T) {
	controlPlane := []kubeoneapi.HostConfig{
		{PrivateAddress: "192.168.1.1"},
		{PrivateAddress: "192.168.1.2"},
		{PrivateAddress: "192.168.1.3"},
	}

	got := generateForceRestartKubeAPIServerTasks(controlPlane)
	if len(got) != len(controlPlane) {
		t.Fatalf("generateForceRestartKubeAPIServerTasks() = %d tasks, want %d", len(got), len(controlPlane))
	}

	logger := logrus.New()
	logger.SetOutput(io.Discard)

	for idx, task := range got {
		stubExecutor := &hostRecordingExecutor{}

		// Every attempt has to connect only to the node the task was generated for.
		for range 2 {
			err := task.Fn(&state.State{Logger: logger, Executor: stubExecutor})
			if !errors.Is(err, errRefusedByStub) {
				t.Fatalf("task %d error = %v, want %v", idx, err, errRefusedByStub)
			}
		}

		want := []string{controlPlane[idx].PrivateAddress, controlPlane[idx].PrivateAddress}
		if !slices.Equal(stubExecutor.openedHosts, want) {
			t.Errorf("task %d connected to %v, want %v", idx, stubExecutor.openedHosts, want)
		}
	}
}
