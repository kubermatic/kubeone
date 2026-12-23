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
	"bytes"
	"context"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/MakeNowJust/heredoc/v2"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/certificate"
	"k8c.io/kubeone/pkg/clusterstatus/apiserverstatus"
	"k8c.io/kubeone/pkg/clusterstatus/etcdstatus"
	"k8c.io/kubeone/pkg/executor"
	"k8c.io/kubeone/pkg/fail"
	"k8c.io/kubeone/pkg/runner"
	"k8c.io/kubeone/pkg/scripts"
	"k8c.io/kubeone/pkg/state"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"sigs.k8s.io/yaml"
)

const (
	kubeControllerManagerManifest = "/etc/kubernetes/manifests/kube-controller-manager.yaml"
	kubeletPKIDir                 = "/var/lib/kubelet/pki"
	kubeletClientCurrentPEM       = kubeletPKIDir + "/kubelet-client-current.pem"
	kubeletConfPath               = "/etc/kubernetes/kubelet.conf"

	clusterSigningCertFileFlag = "--cluster-signing-cert-file"
	clusterSigningKeyFileFlag  = "--cluster-signing-key-file"

	componentHealthTimeout = 5 * time.Minute
)

// kubeconfigFilesWithCA are the kubeconfig files on a node that embed the cluster CA. Missing files are skipped.
var kubeconfigFilesWithCA = []string{
	"/etc/kubernetes/admin.conf",
	superAdminConfPath,
	"/etc/kubernetes/controller-manager.conf",
	"/etc/kubernetes/scheduler.conf",
	kubeletConfPath,
}

var waitForContainerRestartScript = heredoc.Doc(`
	old="{{ .OLD }}"
	for i in $(seq 1 60); do
		id=$(sudo crictl ps --name={{ .NAME }} --state=running -q | head -n1)
		if [ -n "$id" ] && [ "$id" != "$old" ]; then
			exit 0
		fi
		sleep 3
	done
	echo "timed out waiting for {{ .NAME }} to restart" >&2
	exit 1
`)

// writeRemoteFile atomically replaces the file on the node the runner is connected to.
func writeRemoteFile(s *state.State, filePath string, mode os.FileMode, content []byte) error {
	cmd := fmt.Sprintf(
		`sudo sh -c 'set -e; umask 077; mkdir -p "$(dirname "$1")"; cat > "$1.kubeone-tmp"; chmod %o "$1.kubeone-tmp"; mv -f "$1.kubeone-tmp" "$1"' _ %q`,
		mode, filePath,
	)

	var stderr bytes.Buffer
	if _, err := s.Runner.Executor.POpen(cmd, bytes.NewReader(content), &bytes.Buffer{}, &stderr); err != nil {
		return fail.SSH(fmt.Errorf("%w: %s", err, stderr.String()), "writing %s", filePath)
	}

	return nil
}

// readRemoteFile returns the file contents, or nil if the file doesn't exist.
//
// The existence check must not go through Runner.RunRaw: a missing file makes the check exit non-zero, and RunRaw
// treats any error as a broken connection, closing it and leaving Runner.Executor nil for the next call.
func readRemoteFile(s *state.State, filePath string) ([]byte, error) {
	const missingExitCode = 3

	cmd := fmt.Sprintf(`sudo sh -c 'test -f "$1" || exit %d; cat "$1"' _ %q`, missingExitCode, filePath)

	var stdout, stderr bytes.Buffer
	exitCode, err := s.Runner.Executor.POpen(cmd, nil, &stdout, &stderr)
	if exitCode == missingExitCode {
		return nil, nil
	}
	if err != nil {
		return nil, fail.SSH(fmt.Errorf("%w: %s", err, stderr.String()), "reading %s", filePath)
	}

	return stdout.Bytes(), nil
}

func writeRemoteFileIfChanged(s *state.State, filePath string, mode os.FileMode, content []byte) error {
	existing, err := readRemoteFile(s, filePath)
	if err != nil {
		return err
	}

	if existing != nil && bytes.Equal(existing, content) {
		return nil
	}

	return writeRemoteFile(s, filePath, mode, content)
}

// writePKIFiles writes the PKI files; private keys are only readable by root.
func writePKIFiles(s *state.State, files map[string][]byte) error {
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	slices.Sort(paths)

	for _, p := range paths {
		mode := os.FileMode(0o644)
		if strings.HasSuffix(p, ".key") {
			mode = 0o600
		}

		if err := writeRemoteFileIfChanged(s, p, mode, files[p]); err != nil {
			return err
		}
	}

	return nil
}

// patchNodeKubeconfigs sets the embedded CA of all kubeconfig files on the node.
func patchNodeKubeconfigs(s *state.State, caPEM []byte) error {
	for _, f := range kubeconfigFilesWithCA {
		existing, err := readRemoteFile(s, f)
		if err != nil {
			return err
		}
		if existing == nil {
			continue
		}

		patched, changed, err := certificate.PatchKubeconfigCA(existing, caPEM)
		if err != nil {
			return fail.Runtime(err, "patching %s", f)
		}
		if !changed {
			continue
		}

		if err := writeRemoteFile(s, f, 0o600, patched); err != nil {
			return err
		}
	}

	return nil
}

// setSigningFlags sets the kube-controller-manager CSR signer flags in the static pod manifest. It reports whether
// the manifest changed.
func setSigningFlags(manifest []byte, certFile, keyFile string) ([]byte, bool, error) {
	pod := corev1.Pod{}
	if err := yaml.Unmarshal(manifest, &pod); err != nil {
		return nil, false, fail.Runtime(err, "unmarshalling kube-controller-manager manifest")
	}

	idx := slices.IndexFunc(pod.Spec.Containers, func(c corev1.Container) bool { return c.Name == "kube-controller-manager" })
	if idx < 0 {
		return nil, false, fail.RuntimeError{Op: "patching kube-controller-manager manifest", Err: fmt.Errorf("container not found")}
	}

	container := &pod.Spec.Containers[idx]
	changed := false

	for flag, value := range map[string]string{clusterSigningCertFileFlag: certFile, clusterSigningKeyFileFlag: keyFile} {
		want := flag + "=" + value
		found := false

		for i, arg := range container.Command {
			if arg != flag && !strings.HasPrefix(arg, flag+"=") {
				continue
			}
			found = true
			if arg != want {
				container.Command[i] = want
				changed = true
			}
		}

		if !found {
			container.Command = append(container.Command, want)
			changed = true
		}
	}

	if !changed {
		return manifest, false, nil
	}

	out, err := yaml.Marshal(&pod)
	if err != nil {
		return nil, false, fail.Runtime(err, "marshalling kube-controller-manager manifest")
	}

	return out, true, nil
}

// setControllerManagerSigningFiles points the kube-controller-manager CSR signer at the given files, and waits for
// kubelet to restart the static pod if the manifest changed.
func setControllerManagerSigningFiles(s *state.State, certFile, keyFile string) error {
	manifest, err := readRemoteFile(s, kubeControllerManagerManifest)
	if err != nil {
		return err
	}
	if manifest == nil {
		return fail.RuntimeError{Op: "reading kube-controller-manager manifest", Err: fmt.Errorf("%s not found", kubeControllerManagerManifest)}
	}

	patched, changed, err := setSigningFlags(manifest, certFile, keyFile)
	if err != nil || !changed {
		return err
	}

	oldID, _, _ := s.Runner.RunRaw("sudo crictl ps --name=kube-controller-manager --state=running -q | head -n1")

	s.Logger.Infof("Pointing kube-controller-manager signer at %s...", certFile)
	// Not written atomically into the manifests directory on purpose: kubelet would pick up the temporary file as an
	// additional static pod. Write next to it and move it in place.
	tmp := path.Join("/etc/kubernetes", path.Base(kubeControllerManagerManifest)+".kubeone-tmp")
	if err = writeRemoteFile(s, tmp, 0o600, patched); err != nil {
		return err
	}
	if _, _, err = s.Runner.RunRaw(fmt.Sprintf("sudo mv -f %q %q", tmp, kubeControllerManagerManifest)); err != nil {
		return fail.SSH(err, "replacing %s", kubeControllerManagerManifest)
	}

	_, _, err = s.Runner.Run(waitForContainerRestartScript, runner.TemplateVariables{
		"NAME": "kube-controller-manager",
		"OLD":  strings.TrimSpace(oldID),
	})

	return fail.SSH(err, "waiting for kube-controller-manager to restart")
}

// restartControlPlaneComponents restarts the static pods on the node and waits for etcd and kube-apiserver to become
// healthy.
func restartControlPlaneComponents(s *state.State, node *kubeoneapi.HostConfig, etcd bool) error {
	restart := func(name string) error {
		s.Logger.Infof("Restarting %s...", name)
		_, _, err := s.Runner.Run(scripts.RestartPodCrictlTemplate, runner.TemplateVariables{"NAME": name})

		return fail.SSH(err, "restarting %s", name)
	}

	if etcd {
		if err := restart("etcd"); err != nil {
			return err
		}
		if err := waitForEtcdHealthy(s, node); err != nil {
			return err
		}
	}

	if err := restart("kube-apiserver"); err != nil {
		return err
	}
	if err := waitForAPIServerHealthy(s, node); err != nil {
		return err
	}

	for _, name := range []string{"kube-controller-manager", "kube-scheduler"} {
		if err := restart(name); err != nil {
			return err
		}
	}

	return nil
}

func waitForEtcdHealthy(s *state.State, node *kubeoneapi.HostConfig) error {
	s.Logger.Info("Waiting for etcd to become healthy...")

	err := wait.PollUntilContextTimeout(s.Context, 5*time.Second, componentHealthTimeout, true, func(context.Context) (bool, error) {
		ring, err := etcdstatus.MemberList(s)
		if err != nil {
			return false, nil
		}

		report, err := etcdstatus.Get(s, *node, ring)
		if err != nil {
			return false, nil
		}

		return report.Health && report.Member, nil
	})

	return fail.Etcd(err, "waiting for etcd on %s to become healthy", node.Hostname)
}

func waitForAPIServerHealthy(s *state.State, node *kubeoneapi.HostConfig) error {
	s.Logger.Info("Waiting for kube-apiserver to become healthy...")

	err := wait.PollUntilContextTimeout(s.Context, 5*time.Second, componentHealthTimeout, true, func(context.Context) (bool, error) {
		report, err := apiserverstatus.Get(s, *node)
		if err != nil {
			return false, nil
		}

		return report.Health, nil
	})

	return fail.Runtime(err, "waiting for kube-apiserver on %s to become healthy", node.Hostname)
}

func restartKubeletOnNode(s *state.State) error {
	s.Logger.Info("Restarting kubelet...")
	_, _, err := s.Runner.RunRaw(scripts.RestartKubelet())

	return fail.SSH(err, "restarting kubelet")
}

// reissueKubeletCertificatesOnNode replaces the kubelet client certificate with one signed by the given CA and makes
// kubelet request a new serving certificate, which is then approved.
func reissueKubeletCertificatesOnNode(s *state.State, node *kubeoneapi.HostConfig, conn executor.Interface, caPEM, caKeyPEM []byte, validity time.Duration) error {
	s.Logger.Info("Issuing kubelet client certificate...")

	clientPEM, err := certificate.NewKubeletClientCertificate(caPEM, caKeyPEM, node.Hostname, validity)
	if err != nil {
		return err
	}

	clientFile := fmt.Sprintf("%s/kubelet-client-kubeone-%d.pem", kubeletPKIDir, time.Now().Unix())
	if err = writeRemoteFile(s, clientFile, 0o600, clientPEM); err != nil {
		return err
	}
	if _, _, err = s.Runner.RunRaw(fmt.Sprintf("sudo ln -sfn %q %q", clientFile, kubeletClientCurrentPEM)); err != nil {
		return fail.SSH(err, "linking %s", kubeletClientCurrentPEM)
	}

	kubeletConf, err := readRemoteFile(s, kubeletConfPath)
	if err != nil {
		return err
	}
	if kubeletConf != nil {
		patched, changed, err := certificate.SetKubeconfigClientCertFile(kubeletConf, kubeletClientCurrentPEM)
		if err != nil {
			return fail.Runtime(err, "patching %s", kubeletConfPath)
		}
		if changed {
			if err := writeRemoteFile(s, kubeletConfPath, 0o600, patched); err != nil {
				return err
			}
		}
	}

	// kubelet requests a new serving certificate when it starts without one
	if _, _, err := s.Runner.RunRaw(fmt.Sprintf("sudo sh -c 'rm -f %s/kubelet-server-*.pem'", kubeletPKIDir)); err != nil {
		return fail.SSH(err, "removing kubelet serving certificates")
	}

	if err := restartKubeletOnNode(s); err != nil {
		return err
	}

	return ApprovePendingCSR(s, node, conn)
}
