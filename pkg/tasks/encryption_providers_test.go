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
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/executor"
	"k8c.io/kubeone/pkg/state"
)

// fakeCrictl replaces the commands used by the restart scripts. Like the real crictl, it refuses to remove a running
// container. Removing the container records that it was restarted.
const fakeCrictl = `
sudo() { "$@"; }
sleep() { :; }
crictl() {
	case "$1" in
	ps) echo container-id ;;
	logs) echo healthy ;;
	stop) stopped=true ;;
	rm) [ "$stopped" = true ] && touch "$RESTARTED_FILE" ;;
	esac
}
`

// crictlHost runs scripts locally against fakeCrictl, and tunnels to a fake healthy kube-apiserver.
type crictlHost struct {
	apiserverAddr string
	restartedFile string
}

func (h *crictlHost) POpen(cmd string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	bash := exec.CommandContext(context.Background(), "bash", "-c", fakeCrictl+cmd)
	bash.Env = append(os.Environ(), "RESTARTED_FILE="+h.restartedFile)
	bash.Stdin, bash.Stdout, bash.Stderr = stdin, stdout, stderr
	err := bash.Run()

	return bash.ProcessState.ExitCode(), err
}

func (h *crictlHost) Exec(cmd string) (string, string, int, error) {
	var stdout, stderr strings.Builder
	exitCode, err := h.POpen(cmd, nil, &stdout, &stderr)

	return stdout.String(), stderr.String(), exitCode, err
}

func (h *crictlHost) TunnelTo(ctx context.Context, network, _ string) (net.Conn, error) {
	var dialer net.Dialer

	return dialer.DialContext(ctx, network, h.apiserverAddr)
}

func (h *crictlHost) Close() error { return nil }

type crictlAdapter map[string]*crictlHost

func (a crictlAdapter) Open(host kubeoneapi.HostConfig) (executor.Interface, error) {
	return a[host.Hostname], nil
}

func (a crictlAdapter) Tunnel(host kubeoneapi.HostConfig) (executor.Tunneler, error) {
	return a[host.Hostname], nil
}

// A healthy kube-apiserver has to be restarted every time the encryption configuration changes. Otherwise it keeps
// using the old key, and the secrets become unreadable once that key is removed from the configuration.
func TestEncryptionProvidersTasksRestartKubeAPIServer(t *testing.T) {
	tests := []struct {
		name         string
		tasks        Tasks
		wantRestarts int
	}{
		{name: "rotate key", tasks: WithRotateKey(nil), wantRestarts: 2},
		{name: "disable", tasks: WithDisableEncryptionProviders(nil, false), wantRestarts: 1},
		{name: "update custom configuration", tasks: WithCustomEncryptionConfigUpdated(nil), wantRestarts: 1},
	}

	apiserver := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer apiserver.Close()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			restarts := 0

			for _, task := range tt.tasks {
				if task.Description != "restart KubeAPI containers" {
					continue
				}
				restarts++

				adapter := crictlAdapter{}
				cluster := &kubeoneapi.KubeOneCluster{}
				for _, hostname := range []string{"cp-0", "cp-1", "cp-2"} {
					adapter[hostname] = &crictlHost{
						apiserverAddr: apiserver.Listener.Addr().String(),
						restartedFile: filepath.Join(t.TempDir(), "restarted"),
					}
					cluster.ControlPlane.Hosts = append(cluster.ControlPlane.Hosts, kubeoneapi.HostConfig{
						Hostname:        hostname,
						PrivateAddress:  hostname,
						OperatingSystem: kubeoneapi.OperatingSystemNameUbuntu,
					})
				}

				logger := logrus.New()
				logger.SetOutput(io.Discard)

				if err := task.Fn(&state.State{
					Cluster:  cluster,
					Context:  t.Context(),
					Executor: adapter,
					Logger:   logger,
				}); err != nil {
					t.Fatalf("restart %d failed: %v", restarts, err)
				}

				for hostname, host := range adapter {
					if _, err := os.Stat(host.restartedFile); err != nil {
						t.Errorf("restart %d: kube-apiserver was not restarted on %s", restarts, hostname)
					}
				}
			}

			if restarts != tt.wantRestarts {
				t.Errorf("got %d kube-apiserver restarts, want %d", restarts, tt.wantRestarts)
			}
		})
	}
}
