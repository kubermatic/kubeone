/*
Copyright 2019 The KubeOne Authors.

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
	"github.com/MakeNowJust/heredoc/v2"

	"k8c.io/kubeone/pkg/fail"
)

var (
	hostnameScript = heredoc.Doc(`
		fqdn=$(hostname -f)
		[ "$fqdn" = localhost ] && fqdn=$(hostname)
		echo -n "$fqdn"
	`)

	// restartControlPlaneContainerTemplate is the only place where control plane containers are restarted. It succeeds only if the
	// container was replaced by a new one, or if it didn't have to be restarted.
	restartControlPlaneContainerTemplate = heredoc.Doc(`
		running_id() {
			sudo crictl ps \
				--label io.kubernetes.container.name={{ .NAME }} \
				--label io.kubernetes.pod.namespace=kube-system \
				-q | head -n1
		}

		old=$(running_id)
		if [ -z "$old" ]; then
			echo "{{ .NAME }} is not running" >&2
			exit 1
		fi
		{{- if .ONLY_UNHEALTHY }}

		# crictl logs can fail if kubelet fails to set up symlink for the container logs. This usually happens on
		# subsequent script run, for example when upgrading the cluster.
		# This is a known issue and it's described here:
		# https://github.com/kubernetes/kubernetes/issues/52172
		sudo crictl logs "$old" > /tmp/{{ .NAME }}.log 2>&1 || true
		if ! sudo grep -q "etcdserver: no leader\|failed to open log file" /tmp/{{ .NAME }}.log; then
			exit 0
		fi
		{{- end }}

		# Errors are ignored because the loop below checks that the container was really restarted.
		sudo crictl stop "$old" || true
		sudo crictl rm "$old" || true
		# let it restart
		sleep 30

		for i in $(seq 1 60); do
			id=$(running_id || true)
			if [ -n "$id" ] && [ "$id" != "$old" ]; then
				exit 0
			fi
			sleep 3
		done
		echo "timed out waiting for {{ .NAME }} to restart" >&2
		exit 1
	`)

	restartKubeletTemplate = heredoc.Doc(`
		sudo systemctl restart kubelet
	`)

	pruneImages = heredoc.Doc(`
		sudo crictl rmi --prune
	`)
)

func Hostname() string {
	return hostnameScript
}

// RestartControlPlaneContainer returns a script that restarts the given control plane container and waits for the new one to run.
func RestartControlPlaneContainer(name string) (string, error) {
	result, err := Render(restartControlPlaneContainerTemplate, Data{
		"NAME":           name,
		"ONLY_UNHEALTHY": false,
	})

	return result, fail.Runtime(err, "rendering restartControlPlaneContainerTemplate script")
}

// RestartUnhealthyKubeAPIServer returns a script that restarts kube-apiserver only if its logs show that it's unhealthy.
func RestartUnhealthyKubeAPIServer() (string, error) {
	result, err := Render(restartControlPlaneContainerTemplate, Data{
		"NAME":           "kube-apiserver",
		"ONLY_UNHEALTHY": true,
	})

	return result, fail.Runtime(err, "rendering restartControlPlaneContainerTemplate script")
}

func RestartKubelet() string {
	return restartKubeletTemplate
}

func PruneImages() string {
	return pruneImages
}
