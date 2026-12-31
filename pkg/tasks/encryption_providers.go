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
	"context"
	"io/fs"
	"path"

	"github.com/pkg/errors"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/configupload"
	"k8c.io/kubeone/pkg/executor"
	"k8c.io/kubeone/pkg/executor/executorfs"
	"k8c.io/kubeone/pkg/fail"
	"k8c.io/kubeone/pkg/scripts"
	"k8c.io/kubeone/pkg/state"
	"k8c.io/kubeone/pkg/templates"
	encryptionproviders "k8c.io/kubeone/pkg/templates/encryptionproviders"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	apiserverconfigv1 "k8s.io/apiserver/pkg/apis/apiserver/v1"
	"k8s.io/client-go/util/retry"
	dynclient "sigs.k8s.io/controller-runtime/pkg/client"
	kyaml "sigs.k8s.io/yaml"
)

// download the configuration from leader
func fetchEncryptionProvidersFile(s *state.State) error {
	s.Logger.Infof("Downloading EncryptionProviders configuration file...")
	host, err := s.Cluster.Leader()
	if err != nil {
		return err
	}

	conn, err := s.Executor.Open(host)
	if err != nil {
		return err
	}

	virtfs := executorfs.New(conn)
	fileName := s.GetEncryptionProviderConfigName()

	config, err := fs.ReadFile(virtfs, path.Join("/etc/kubernetes/encryption-providers", fileName))
	if err != nil {
		return err
	}

	s.LiveCluster.Lock.Lock()
	s.LiveCluster.EncryptionConfiguration.Config = &apiserverconfigv1.EncryptionConfiguration{}
	err = kyaml.UnmarshalStrict(config, s.LiveCluster.EncryptionConfiguration.Config)
	s.LiveCluster.Lock.Unlock()

	return fail.Runtime(err, "unmarshalling EncryptionConfiguration")
}

func uploadIdentityFirstEncryptionConfiguration(s *state.State) error {
	s.Logger.Infof("Uploading EncryptionProviders configuration file...")

	if ec := s.LiveCluster.EncryptionConfiguration; ec == nil || ec.Config == nil {
		return fail.RuntimeError{
			Op:  "validating live cluster encryption providers configuration",
			Err: errors.New("failed to read"),
		}
	}

	if s.LiveCluster.EncryptionConfiguration.Custom {
		return fail.RuntimeError{
			Op:  "validating custom encryption providers configuration",
			Err: errors.New("overriding is not supported"),
		}
	}

	oldConfig := s.LiveCluster.EncryptionConfiguration.Config.DeepCopy()

	if err := encryptionproviders.UpdateEncryptionConfigDecryptOnly(oldConfig); err != nil {
		return err
	}

	config, err := templates.KubernetesToYAML([]runtime.Object{oldConfig})
	if err != nil {
		return err
	}
	s.Configuration.AddFile("cfg/encryption-providers.yaml", config)

	return s.RunTaskOnControlPlane(pushEncryptionConfigurationOnNode, state.RunParallel)
}

// uploadEncryptionConfigurationWithNewKey adds a new key that is only used for decryption. All kube-apiservers have to
// know the new key before any of them encrypts with it.
func uploadEncryptionConfigurationWithNewKey(s *state.State) error {
	return uploadUpdatedEncryptionConfiguration(s, encryptionproviders.UpdateEncryptionConfigWithNewKey)
}

// uploadEncryptionConfigurationWithPromotedKey makes the new key the one used for encryption.
func uploadEncryptionConfigurationWithPromotedKey(s *state.State) error {
	return uploadUpdatedEncryptionConfiguration(s, func(config *apiserverconfigv1.EncryptionConfiguration) error {
		encryptionproviders.UpdateEncryptionConfigPromoteNewKey(config)

		return nil
	})
}

func uploadUpdatedEncryptionConfiguration(s *state.State, update func(*apiserverconfigv1.EncryptionConfiguration) error) error {
	s.Logger.Infof("Uploading EncryptionProviders configuration file...")

	if ec := s.LiveCluster.EncryptionConfiguration; ec == nil || ec.Config == nil {
		return fail.RuntimeError{
			Op:  "validating live cluster encryption providers configuration",
			Err: errors.New("failed to read"),
		}
	}

	// The task is retried if the upload fails. Work on a copy, so that a retry doesn't update the configuration twice.
	newConfig := s.LiveCluster.EncryptionConfiguration.Config.DeepCopy()

	if err := update(newConfig); err != nil {
		return err
	}

	config, err := templates.KubernetesToYAML([]runtime.Object{newConfig})
	if err != nil {
		return err
	}

	s.Configuration.AddFile("cfg/encryption-providers.yaml", config)

	if err := s.RunTaskOnControlPlane(pushEncryptionConfigurationOnNode, state.RunParallel); err != nil {
		return err
	}

	s.LiveCluster.EncryptionConfiguration.Config = newConfig

	return nil
}

func uploadEncryptionConfigurationWithoutOldKey(s *state.State) error {
	s.Logger.Infof("Uploading EncryptionProviders configuration file...")

	if ec := s.LiveCluster.EncryptionConfiguration; ec == nil || ec.Config == nil {
		return fail.RuntimeError{
			Op:  "validating live cluster encryption providers configuration",
			Err: errors.New("failed to read"),
		}
	}

	encryptionproviders.UpdateEncryptionConfigRemoveOldKey(s.LiveCluster.EncryptionConfiguration.Config)

	config, err := templates.KubernetesToYAML([]runtime.Object{s.LiveCluster.EncryptionConfiguration.Config})
	if err != nil {
		return err
	}
	s.Configuration.AddFile("cfg/encryption-providers.yaml", config)

	return s.RunTaskOnControlPlane(pushEncryptionConfigurationOnNode, state.RunParallel)
}

func pushEncryptionConfigurationOnNode(s *state.State, _ *kubeoneapi.HostConfig, conn executor.Interface) error {
	err := s.Configuration.UploadTo(conn, s.WorkDir)
	if err != nil {
		return err
	}
	cmd, err := scripts.SaveEncryptionProvidersConfig(s.WorkDir, s.GetEncryptionProviderConfigName())
	if err != nil {
		return err
	}

	_, _, err = s.Runner.RunRaw(cmd)

	return fail.SSH(err, "saving encryption providers config")
}

// joiningControlPlaneHosts returns the control plane hosts that are not initialized yet. Node objects are not considered,
// because a recreated host can still have the Node object of its predecessor.
func joiningControlPlaneHosts(s *state.State) []kubeoneapi.HostConfig {
	var joining []kubeoneapi.HostConfig

	for _, node := range s.Cluster.ControlPlane.Hosts {
		if host := s.LiveCluster.Host(node.ID); host == nil || !host.Initialized() {
			joining = append(joining, node)
		}
	}

	return joining
}

// validateEncryptionConfigurationForJoiningNodes ensures that the kube-apiserver flag on the joining control plane
// nodes, which is based on the manifest, is going to point to the file used by the live cluster.
func validateEncryptionConfigurationForJoiningNodes(s *state.State) error {
	if len(joiningControlPlaneHosts(s)) == 0 {
		return nil
	}

	customConfigured := s.Cluster.Features.EncryptionProviders.CustomEncryptionConfiguration != ""
	if customConfigured != s.LiveCluster.EncryptionConfiguration.Custom {
		return fail.ConfigValidation(errors.New("switching between the generated and the custom encryption providers configuration is not supported while control plane nodes are joining the cluster"))
	}

	return nil
}

// uploadEncryptionConfigurationToJoiningNodes uploads the generated configuration used by the live cluster to the
// joining control plane nodes. kube-apiserver doesn't start without it, and needs the existing keys to read the secrets.
func uploadEncryptionConfigurationToJoiningNodes(s *state.State) error {
	joining := joiningControlPlaneHosts(s)

	// custom configuration is uploaded along with the other configuration files
	if len(joining) == 0 || s.LiveCluster.EncryptionConfiguration.Custom {
		return nil
	}

	if s.LiveCluster.EncryptionConfiguration.Config == nil {
		return fail.RuntimeError{
			Op:  "validating live cluster encryption providers configuration",
			Err: errors.New("failed to read"),
		}
	}

	config, err := templates.KubernetesToYAML([]runtime.Object{s.LiveCluster.EncryptionConfiguration.Config})
	if err != nil {
		return err
	}

	fileName := s.GetEncryptionProviderConfigName()
	cfg := configupload.NewConfiguration()
	cfg.AddFile(path.Join("cfg", fileName), config)

	return s.RunTaskOnNodes(joining, func(s *state.State, _ *kubeoneapi.HostConfig, conn executor.Interface) error {
		s.Logger.Infoln("Uploading existing EncryptionProviders configuration file...")

		if err := cfg.UploadTo(conn, s.WorkDir); err != nil {
			return err
		}

		cmd, err := scripts.SaveEncryptionProvidersConfig(s.WorkDir, fileName)
		if err != nil {
			return err
		}

		_, _, err = s.Runner.RunRaw(cmd)

		return fail.SSH(err, "saving encryption providers config")
	}, state.RunParallel, nil)
}

func rewriteClusterSecrets(s *state.State) error {
	s.Logger.Infof("Rewriting cluster secrets...")
	secrets := corev1.SecretList{}
	err := s.DynamicClient.List(context.Background(), &secrets, &dynclient.ListOptions{})
	if err != nil {
		return fail.KubeClient(err, "getting %T", secrets)
	}

	for _, secret := range secrets.Items {
		name := secret.Name
		namespace := secret.Namespace
		key := types.NamespacedName{
			Namespace: namespace,
			Name:      name,
		}

		updateErr := retry.RetryOnConflict(retry.DefaultRetry, func() error {
			return rewriteSecret(s, name, namespace)
		})
		if updateErr != nil {
			return fail.KubeClient(updateErr, "updating %T %s", secret, key)
		}
	}

	return nil
}

func removeEncryptionProviderFile(s *state.State) error {
	s.Logger.Infof("Removing EncryptionProviders configuration file...")

	return s.RunTaskOnControlPlane(func(s *state.State, _ *kubeoneapi.HostConfig, _ executor.Interface) error {
		cmd := scripts.DeleteEncryptionProvidersConfig()

		_, _, err := s.Runner.RunRaw(cmd)

		return fail.SSH(err, "deleting encryption providers config")
	}, state.RunParallel)
}

func rewriteSecret(s *state.State, name, namespace string) error {
	secret := corev1.Secret{}

	if err := s.DynamicClient.Get(s.Context, types.NamespacedName{Name: name, Namespace: namespace}, &secret); err != nil {
		return err
	}

	return s.DynamicClient.Update(s.Context, &secret)
}
