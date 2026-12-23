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
	"errors"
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
	"k8c.io/kubeone/pkg/configupload"
	"k8c.io/kubeone/pkg/executor"
	"k8c.io/kubeone/pkg/state"
	"k8c.io/kubeone/pkg/templates/encryptionproviders"

	apiserverconfigv1 "k8s.io/apiserver/pkg/apis/apiserver/v1"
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

// flakyHost fails the first connections, and accepts every command after that.
type flakyHost struct {
	failures int
}

func (h *flakyHost) Open(kubeoneapi.HostConfig) (executor.Interface, error) {
	if h.failures > 0 {
		h.failures--

		return nil, errors.New("connection refused")
	}

	return h, nil
}

func (h *flakyHost) Tunnel(kubeoneapi.HostConfig) (executor.Tunneler, error) {
	return nil, errors.New("not implemented")
}

func (h *flakyHost) POpen(_ string, stdin io.Reader, _, _ io.Writer) (int, error) {
	if stdin != nil {
		_, _ = io.Copy(io.Discard, stdin)
	}

	return 0, nil
}

func (h *flakyHost) Exec(string) (string, string, int, error) { return "", "", 0, nil }

func (h *flakyHost) Close() error { return nil }

func TestUploadEncryptionConfigurationWithNewKeyRetry(t *testing.T) {
	const failures = 2

	config, err := encryptionproviders.NewEncryptionProvidersConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	oldKey := apiserverconfigv1.Key{Name: "old", Secret: "secret"}
	config.Resources[0].Providers[0].AESCBC.Keys = []apiserverconfigv1.Key{oldKey}

	logger := logrus.New()
	logger.SetOutput(io.Discard)

	s := &state.State{
		Cluster: &kubeoneapi.KubeOneCluster{
			ControlPlane: kubeoneapi.ControlPlaneConfig{Hosts: []kubeoneapi.HostConfig{{Hostname: "cp-0"}}},
		},
		Configuration: configupload.NewConfiguration(),
		Context:       t.Context(),
		Executor:      &flakyHost{failures: failures},
		LiveCluster:   &state.Cluster{EncryptionConfiguration: &state.EncryptionConfiguration{Config: config}},
		Logger:        logger,
	}

	for range failures {
		if err := uploadEncryptionConfigurationWithNewKey(s); err == nil {
			t.Fatal("expected the upload to fail")
		}
	}

	if err := uploadEncryptionConfigurationWithNewKey(s); err != nil {
		t.Fatal(err)
	}

	keys := s.LiveCluster.EncryptionConfiguration.Config.Resources[0].Providers[0].AESCBC.Keys
	if len(keys) != 2 || keys[0] == oldKey || keys[1] != oldKey {
		t.Errorf("got %d keys after %d retries, want the new key followed by the old one", len(keys), failures)
	}
}
