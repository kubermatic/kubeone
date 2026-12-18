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

package cmd

import (
	"errors"
	"os"
	"strings"
	"testing"
	"testing/synctest"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/executor"
	"k8c.io/kubeone/pkg/state"
)

func TestLocalCommands(t *testing.T) {
	root := NewRoot()
	local, _, err := root.Find([]string{"local"})
	if err != nil || local.Name() != "local" || local.RunE == nil {
		t.Fatalf("local provisioning command unavailable: %v", err)
	}
	reset, _, err := root.Find([]string{"local", "reset"})
	if err != nil || reset.Name() != "reset" || reset.Parent() != local || reset.RunE == nil {
		t.Fatalf("local reset command unavailable: %v", err)
	}
}

type resetRecorder struct {
	executor.Adapter
	executor.Interface
	commands []string
	err      error
}

func (r *resetRecorder) Open(kubeoneapi.HostConfig) (executor.Interface, error) {
	return r, nil
}

func (r *resetRecorder) Close() error { return nil }

func (r *resetRecorder) Exec(cmd string) (string, string, int, error) {
	r.commands = append(r.commands, cmd)
	if r.err != nil {
		return "", "", 1, r.err
	}

	return "", "", 0, nil
}

func TestLocalReset(t *testing.T) {
	const manifest = `apiVersion: kubeone.k8c.io/v1beta2
kind: KubeOneCluster
name: example
versions:
  kubernetes: 1.35.0
apiEndpoint:
  host: 192.0.2.1
cloudProvider:
  none: {}
machineController:
  deploy: false
operatingSystemManager:
  deploy: false
controlPlane:
  hosts:
    - publicAddress: 192.0.2.1
    - publicAddress: 192.0.2.2
    - publicAddress: 192.0.2.3
staticWorkers:
  hosts:
    - publicAddress: 192.0.2.4
`
	previous := defaultKubeVersion
	defaultKubeVersion = "1.37.0"
	t.Cleanup(func() { defaultKubeVersion = previous })

	for _, tc := range []struct {
		name     string
		args     []string
		config   string
		version  string
		approved bool
		binaries bool
		failExec bool
	}{
		{name: "cancel by default", version: defaultKubeVersion},
		{name: "generated", args: []string{"-y"}, version: defaultKubeVersion, approved: true},
		{name: "explicit multiple hosts", args: []string{"-m", "cluster.yaml", "--auto-approve", "--remove-binaries"}, config: manifest, version: "1.35.0", approved: true, binaries: true},
		{name: "missing explicit default", args: []string{"-m", "./kubeone.yaml"}},
		{name: "unreadable", args: []string{"-m", "."}},
		{name: "malformed", args: []string{"-m", "cluster.yaml"}, config: "["},
		{name: "invalid", args: []string{"-m", "cluster.yaml"}, config: strings.ReplaceAll(manifest, "1.35.0", "invalid")},
		{name: "reset fails", args: []string{"-y"}, version: defaultKubeVersion, approved: true, failExec: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if tc.config != "" {
				if err := os.WriteFile("cluster.yaml", []byte(tc.config), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			recorder := &resetRecorder{}
			if tc.failExec {
				recorder.err = errors.New("simulated reset failure")
			}
			flags := NewRoot().PersistentFlags()
			confirmed := false
			cmd := localResetCmd(flags, func(s *state.State, opts *resetOpts) error {
				s.Executor = recorder
				if tc.version == "" || s.Cluster.Versions.Kubernetes != tc.version {
					t.Fatalf("unexpected cluster version %q", s.Cluster.Versions.Kubernetes)
				}
				hosts := s.Cluster.ControlPlane.Hosts
				if len(hosts) != 1 || len(s.Cluster.StaticWorkers.Hosts) != 0 || strings.HasPrefix(hosts[0].PublicAddress, "192.0.2.") {
					t.Fatal("expected only the generated local control plane")
				}
				// Skip host probes so the recorder only sees destructive operations.
				hosts[0].Hostname = "local"
				hosts[0].OperatingSystem = kubeoneapi.OperatingSystemNameUbuntu

				approve := func(auto bool) (bool, error) {
					confirmed = true
					if auto != tc.approved || opts.RemoveBinaries != tc.binaries || s.RemoveBinaries != tc.binaries {
						t.Error("unexpected approval or binary removal flags")
					}
					if s.DestroyWorkers || s.DestroyControlPlaneMachines || s.DestroyControlPlaneLoadBalancer || s.RemoveVolumes || s.RemoveLBServices {
						t.Error("cloud cleanup enabled for local reset")
					}

					return auto, nil
				}

				// Advance the task retry backoff using a virtual clock.
				var resetErr error
				synctest.Test(t, func(*testing.T) {
					resetErr = resetCluster(s, opts, approve)
				})

				return resetErr
			})
			cmd.Flags().AddFlagSet(flags)
			cmd.SetArgs(append([]string{}, tc.args...))
			err := cmd.Execute()
			if tc.version == "" {
				if err == nil {
					t.Fatal("expected manifest error")
				}

				return
			}
			if !confirmed || (err != nil) != tc.failExec {
				t.Fatalf("confirmation reached = %v, reset error = %v", confirmed, err)
			}
			if tc.failExec {
				if len(recorder.commands) == 0 || !strings.Contains(err.Error(), recorder.err.Error()) {
					t.Fatalf("expected executor error, got %v", err)
				}

				return
			}

			wantCommands := 0
			if tc.approved {
				wantCommands++
			}
			if tc.binaries {
				wantCommands++
			}
			resets := strings.Count(strings.Join(recorder.commands, "\n"), "reset --force")
			if len(recorder.commands) != wantCommands || (tc.approved && resets != 1) {
				t.Fatalf("unexpected commands: %q", recorder.commands)
			}
		})
	}
}
