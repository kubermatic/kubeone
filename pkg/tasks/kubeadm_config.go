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

package tasks

import (
	"errors"
	"fmt"

	kubeadmv1beta4 "k8c.io/kubeone/pkg/apis/kubeadm/v1beta4"
	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/executor"
	"k8c.io/kubeone/pkg/fail"
	"k8c.io/kubeone/pkg/scripts"
	"k8c.io/kubeone/pkg/state"
	"k8c.io/kubeone/pkg/templates/kubeadm"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"
)

const (
	kubeadmConfigMapName                = "kubeadm-config"
	kubeadmConfigMapClusterConfigKey    = "ClusterConfiguration"
	kubeadmClusterConfigEncryptionField = "encryptionAlgorithm"
)

func determinePauseImage(s *state.State) error {
	s.Logger.Infoln("Determining Kubernetes pause image...")

	return s.RunTaskOnLeaderWithMutator(determinePauseImageExecutor, func(original, tmp *state.State) {
		original.PauseImage = tmp.PauseImage
	})
}

func determinePauseImageExecutor(s *state.State, _ *kubeoneapi.HostConfig, _ executor.Interface) error {
	cmd, err := scripts.KubeadmPauseImageVersion(s.Cluster.Versions.Kubernetes)
	if err != nil {
		return err
	}

	out, _, err := s.Runner.RunRaw(cmd)
	if err != nil {
		return fail.SSH(err, "getting kubeadm PauseImage version")
	}

	s.PauseImage = s.Cluster.RegistryConfiguration.ImageRegistry("registry.k8s.io") + "/pause:" + out

	return nil
}

func generateKubeadm(s *state.State) error {
	if err := determinePauseImage(s); err != nil {
		return err
	}

	kubeadmProvider, err := kubeadm.New(s.Cluster.Versions.Kubernetes)
	if err != nil {
		return err
	}

	for idx := range s.Cluster.ControlPlane.Hosts {
		node := s.Cluster.ControlPlane.Hosts[idx]
		kubeadmConf, err := kubeadmProvider.Config(s, node)
		if err != nil {
			return err
		}

		// TODO: This needs further refactoring. The follower control plane nodes should not need the full
		// configuration under any circumstances. However, the PR where this is being introduced is already
		// huge, and I don't want to make the reviewer's life miserable. :)
		if node.IsLeader {
			s.Configuration.AddFile(fmt.Sprintf("cfg/control_plane_full_%d.yaml", node.ID), kubeadmConf.ControlPlaneInitConfiguration)
			s.Configuration.AddFile(fmt.Sprintf("cfg/control_plane_%d.yaml", node.ID), kubeadmConf.ControlPlaneInitConfiguration)
		} else {
			s.Configuration.AddFile(fmt.Sprintf("cfg/control_plane_full_%d.yaml", node.ID), kubeadmConf.ControlPlaneInitConfiguration)
			s.Configuration.AddFile(fmt.Sprintf("cfg/control_plane_%d.yaml", node.ID), kubeadmConf.JoinConfiguration)
		}
	}

	for idx := range s.Cluster.StaticWorkers.Hosts {
		node := s.Cluster.StaticWorkers.Hosts[idx]
		kubeadmConf, err := kubeadmProvider.ConfigWorker(s, node)
		if err != nil {
			return err
		}

		s.Configuration.AddFile(fmt.Sprintf("cfg/worker_%d.yaml", node.ID), kubeadmConf.JoinConfiguration)
	}

	return s.RunTaskOnAllNodes(uploadKubeadmToNode, state.RunParallel)
}

func uploadKubeadmToNode(s *state.State, _ *kubeoneapi.HostConfig, conn executor.Interface) error {
	return s.Configuration.UploadTo(conn, s.WorkDir)
}

func uploadKubeadmToConfigMaps(s *state.State) error {
	s.Logger.Info("Updating kubeadm ConfigMaps...")

	leader, err := s.Cluster.Leader()
	if err != nil {
		return err
	}

	kubeadmProvider, err := kubeadm.New(s.Cluster.Versions.Kubernetes)
	if err != nil {
		return err
	}

	kubeadmConfig, err := kubeadmProvider.Config(s, leader)
	if err != nil {
		return err
	}

	return updateKubeadmConfigMaps(s, kubeadmConfig)
}

// updateKubeadmConfigMaps writes the generated kubeadm, kubelet and conditionally kube-proxy
// configurations to their kube-system ConfigMaps. Any failure is returned, so
// the caller does not continue with stale ConfigMaps.
func updateKubeadmConfigMaps(s *state.State, kubeadmConfig *kubeadm.Config) error {
	type nameKeyValue struct {
		name  string
		key   string
		value string
	}

	configMaps := []nameKeyValue{
		{name: kubeadmConfigMapName, key: kubeadmConfigMapClusterConfigKey, value: kubeadmConfig.ClusterConfiguration},
		{name: "kubelet-config", key: "kubelet", value: kubeadmConfig.KubeletConfiguration},
	}

	if !ptr.Deref(s.Cluster.ClusterNetwork.KubeProxy, kubeoneapi.KubeProxyConfig{}).SkipInstallation {
		configMaps = append(configMaps, nameKeyValue{
			name: "kube-proxy", key: "config.conf", value: kubeadmConfig.KubeProxyConfiguration,
		})
	}

	for _, cm := range configMaps {
		s.Logger.Debugf("Updating %s/%s ConfigMap...", metav1.NamespaceSystem, cm.name)
		updateErr := retry.RetryOnConflict(retry.DefaultRetry, func() error {
			return updateConfigMap(s, cm.name, metav1.NamespaceSystem, cm.key, cm.value)
		})
		if updateErr != nil {
			return fail.Runtime(updateErr, "updating kubeadm ConfigMaps")
		}
	}

	return nil
}

func updateConfigMap(s *state.State, name, namespace, key, value string) error {
	configMap := corev1.ConfigMap{}
	objKey := client.ObjectKey{
		Name:      name,
		Namespace: namespace,
	}

	if err := s.DynamicClient.Get(s.Context, objKey, &configMap); err != nil {
		return fmt.Errorf("getting %s/%s ConfigMap: %w", objKey.Namespace, objKey.Name, err)
	}

	if configMap.Data == nil {
		configMap.Data = map[string]string{}
	}
	configMap.Data[key] = value

	return s.DynamicClient.Update(s.Context, &configMap)
}

// setKubeadmEncryptionAlgorithm sets the encryption algorithm in the ClusterConfiguration stored in the
// kube-system/kubeadm-config ConfigMap. `kubeadm certs renew` and `kubeadm upgrade` read it from there to generate
// new keys.
func setKubeadmEncryptionAlgorithm(s *state.State, alg kubeadmv1beta4.EncryptionAlgorithmType) error {
	updateErr := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		configMap := corev1.ConfigMap{}
		objKey := client.ObjectKey{Name: kubeadmConfigMapName, Namespace: metav1.NamespaceSystem}

		if err := s.DynamicClient.Get(s.Context, objKey, &configMap); err != nil {
			return fmt.Errorf("getting %s/%s ConfigMap: %w", objKey.Namespace, objKey.Name, err)
		}

		updated, changed, err := setClusterConfigurationEncryptionAlgorithm(configMap.Data[kubeadmConfigMapClusterConfigKey], alg)
		if err != nil {
			return err
		}
		if !changed {
			return nil
		}

		configMap.Data[kubeadmConfigMapClusterConfigKey] = updated

		return s.DynamicClient.Update(s.Context, &configMap)
	})

	return fail.KubeClient(updateErr, "setting encryptionAlgorithm in %s ConfigMap", kubeadmConfigMapName)
}

// setClusterConfigurationEncryptionAlgorithm sets encryptionAlgorithm in the ClusterConfiguration YAML. It edits a
// generic map, so that fields this version of KubeOne does not know about are kept.
func setClusterConfigurationEncryptionAlgorithm(clusterConfiguration string, alg kubeadmv1beta4.EncryptionAlgorithmType) (string, bool, error) {
	obj := map[string]any{}
	if err := yaml.Unmarshal([]byte(clusterConfiguration), &obj); err != nil {
		return "", false, fail.Runtime(err, "parsing kubeadm ClusterConfiguration")
	}
	if len(obj) == 0 {
		return "", false, fail.RuntimeError{Op: "parsing kubeadm ClusterConfiguration", Err: errors.New("ClusterConfiguration is empty")}
	}

	if current, _ := obj[kubeadmClusterConfigEncryptionField].(string); current == string(alg) {
		return clusterConfiguration, false, nil
	}

	obj[kubeadmClusterConfigEncryptionField] = string(alg)

	buf, err := yaml.Marshal(obj)
	if err != nil {
		return "", false, fail.Runtime(err, "encoding kubeadm ClusterConfiguration")
	}

	return string(buf), true, nil
}
