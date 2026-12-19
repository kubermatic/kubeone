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
	"fmt"
	"strings"
	"time"

	"k8c.io/kubeone/pkg/addons"
	"k8c.io/kubeone/pkg/certificate"
	"k8c.io/kubeone/pkg/fail"
	"k8c.io/kubeone/pkg/state"
	"k8c.io/kubeone/pkg/templates/resources"
	clusterv1alpha1 "k8c.io/machine-controller/sdk/apis/cluster/v1alpha1"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	pkiRotationAnnotation = "kubeone.k8c.io/pki-rotation"
	restartedAtAnnotation = "kubectl.kubernetes.io/restartedAt"
	ospAnnotation         = "k8c.io/operating-system-profile"

	rootCAConfigMapName       = "kube-root-ca.crt"
	clusterInfoConfigMapName  = "cluster-info"
	cloudInitSettingsNS       = "cloud-init-settings"
	serviceAccountNameAnnoKey = "kubernetes.io/service-account.name"

	rolloutTimeout = 10 * time.Minute
	publishTimeout = 5 * time.Minute

	maxListedObjects = 10
)

// updateClusterInfo sets the CA in kube-public/cluster-info, which kubeadm joins and operating-system-manager use to
// build bootstrap kubeconfigs.
func updateClusterInfo(s *state.State, caPEM []byte) error {
	cm := corev1.ConfigMap{}
	key := client.ObjectKey{Namespace: metav1.NamespacePublic, Name: clusterInfoConfigMapName}
	if err := s.DynamicClient.Get(s.Context, key, &cm); err != nil {
		return fail.KubeClient(err, "getting %s", key)
	}

	patched, changed, err := certificate.PatchKubeconfigCA([]byte(cm.Data["kubeconfig"]), caPEM)
	if err != nil {
		return fail.Runtime(err, "patching %s", key)
	}
	if !changed {
		return nil
	}

	s.Logger.Infof("Updating %s...", key)
	cm.Data["kubeconfig"] = string(patched)

	return fail.KubeClient(s.DynamicClient.Update(s.Context, &cm), "updating %s", key)
}

// waitForRootCAPublished waits until kube-controller-manager published the CA from --root-ca-file as kube-root-ca.crt
// in every namespace.
func waitForRootCAPublished(s *state.State, caPEM []byte) error {
	s.Logger.Infof("Waiting for %s to be updated in all namespaces...", rootCAConfigMapName)

	var pending []string
	err := wait.PollUntilContextTimeout(s.Context, 5*time.Second, publishTimeout, true, func(ctx context.Context) (bool, error) {
		cms := corev1.ConfigMapList{}
		if err := s.DynamicClient.List(ctx, &cms, client.MatchingFields{"metadata.name": rootCAConfigMapName}); err != nil {
			return false, nil
		}

		pending = nil
		for _, cm := range cms.Items {
			if !certificate.SameCertificates([]byte(cm.Data["ca.crt"]), caPEM) {
				pending = append(pending, cm.Namespace)
			}
		}

		return len(cms.Items) > 0 && len(pending) == 0, nil
	})

	return fail.Runtime(err, "waiting for %s, not updated yet in namespaces: %s", rootCAConfigMapName, listSome(pending))
}

// restartWorkloads triggers a rolling restart of all Deployments, DaemonSets and StatefulSets in the namespace (all
// namespaces for metav1.NamespaceAll).
func restartWorkloads(s *state.State, namespace string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	inNamespace := client.InNamespace(namespace)

	restart := func(obj, original client.Object, template *corev1.PodTemplateSpec) error {
		patch := client.MergeFrom(original)
		if template.Annotations == nil {
			template.Annotations = map[string]string{}
		}
		template.Annotations[restartedAtAnnotation] = now

		return fail.KubeClient(s.DynamicClient.Patch(s.Context, obj, patch), "restarting %s/%s", obj.GetNamespace(), obj.GetName())
	}

	deployments := appsv1.DeploymentList{}
	if err := s.DynamicClient.List(s.Context, &deployments, inNamespace); err != nil {
		return fail.KubeClient(err, "listing Deployments")
	}
	for i := range deployments.Items {
		if err := restart(&deployments.Items[i], deployments.Items[i].DeepCopy(), &deployments.Items[i].Spec.Template); err != nil {
			return err
		}
	}

	daemonSets := appsv1.DaemonSetList{}
	if err := s.DynamicClient.List(s.Context, &daemonSets, inNamespace); err != nil {
		return fail.KubeClient(err, "listing DaemonSets")
	}
	for i := range daemonSets.Items {
		if err := restart(&daemonSets.Items[i], daemonSets.Items[i].DeepCopy(), &daemonSets.Items[i].Spec.Template); err != nil {
			return err
		}
	}

	statefulSets := appsv1.StatefulSetList{}
	if err := s.DynamicClient.List(s.Context, &statefulSets, inNamespace); err != nil {
		return fail.KubeClient(err, "listing StatefulSets")
	}
	for i := range statefulSets.Items {
		if err := restart(&statefulSets.Items[i], statefulSets.Items[i].DeepCopy(), &statefulSets.Items[i].Spec.Template); err != nil {
			return err
		}
	}

	s.Logger.Infof("Restarted %d Deployments, %d DaemonSets and %d StatefulSets",
		len(deployments.Items), len(daemonSets.Items), len(statefulSets.Items))

	return nil
}

// restartDeployment restarts the Deployment and waits for the rollout. It does nothing if the Deployment doesn't
// exist.
func restartDeployment(s *state.State, namespace, name string) error {
	dep := appsv1.Deployment{}
	key := client.ObjectKey{Namespace: namespace, Name: name}
	if err := s.DynamicClient.Get(s.Context, key, &dep); err != nil {
		if k8serrors.IsNotFound(err) {
			return nil
		}

		return fail.KubeClient(err, "getting Deployment %s", key)
	}

	s.Logger.Infof("Restarting Deployment %s...", key)

	patch := client.MergeFrom(dep.DeepCopy())
	if dep.Spec.Template.Annotations == nil {
		dep.Spec.Template.Annotations = map[string]string{}
	}
	dep.Spec.Template.Annotations[restartedAtAnnotation] = time.Now().UTC().Format(time.RFC3339)
	if err := s.DynamicClient.Patch(s.Context, &dep, patch); err != nil {
		return fail.KubeClient(err, "restarting Deployment %s", key)
	}

	err := wait.PollUntilContextTimeout(s.Context, 5*time.Second, rolloutTimeout, true, func(ctx context.Context) (bool, error) {
		cur := appsv1.Deployment{}
		if err := s.DynamicClient.Get(ctx, key, &cur); err != nil {
			return false, nil
		}

		replicas := int32(1)
		if cur.Spec.Replicas != nil {
			replicas = *cur.Spec.Replicas
		}

		return cur.Status.ObservedGeneration >= cur.Generation &&
			cur.Status.UpdatedReplicas == replicas &&
			cur.Status.AvailableReplicas == replicas &&
			cur.Status.Replicas == replicas, nil
	})

	return fail.KubeClient(err, "waiting for Deployment %s rollout", key)
}

// reapplyWebhookAddons re-applies the addons whose webhook configurations embed the cluster CA, so the webhook
// serving certificates are signed by the current signer and caBundle trusts the current CA file.
func reapplyWebhookAddons(s *state.State) error {
	if err := determinePauseImage(s); err != nil {
		return err
	}

	if err := s.RunTaskOnLeader(certificate.FetchKubePKI); err != nil {
		return err
	}

	webhooks := map[string]string{}
	if s.Cluster.MachineController.Deploy {
		webhooks[resources.AddonMachineController] = resources.MachineControllerWebhookName
	}
	if s.Cluster.OperatingSystemManager.Deploy {
		webhooks[resources.AddonOperatingSystemManager] = resources.OperatingSystemManagerWebhookName
	}

	for addon, webhook := range webhooks {
		s.Logger.Infof("Applying addon %q...", addon)
		if err := addons.EnsureAddonByName(s, addon); err != nil {
			return err
		}

		// the webhook reads its serving certificate only on start
		if err := restartDeployment(s, metav1.NamespaceSystem, webhook); err != nil {
			return err
		}
	}

	return nil
}

// rollMachineDeployments restarts operating-system-manager, so it picks up the current kube-root-ca.crt, and rolls
// every MachineDeployment. It verifies that operating-system-manager regenerated the bootstrap kubeconfig with the
// expected CA before rolling the next MachineDeployment.
func rollMachineDeployments(s *state.State, reason string, caPEM []byte) error {
	osm := s.Cluster.OperatingSystemManager.Deploy
	if osm {
		if err := restartDeployment(s, resources.OperatingSystemManagerNamespace, resources.OperatingSystemManagerName); err != nil {
			return err
		}
	}

	mds := clusterv1alpha1.MachineDeploymentList{}
	if err := s.DynamicClient.List(s.Context, &mds, client.InNamespace(metav1.NamespaceSystem)); err != nil {
		return fail.KubeClient(err, "listing MachineDeployments")
	}

	value := fmt.Sprintf("%s-%s", reason, time.Now().UTC().Format("20060102T150405Z"))

	for i := range mds.Items {
		md := &mds.Items[i]
		s.Logger.Infof("Rolling MachineDeployment %s/%s...", md.Namespace, md.Name)

		patch := client.MergeFrom(md.DeepCopy())
		if md.Spec.Template.Annotations == nil {
			md.Spec.Template.Annotations = map[string]string{}
		}
		md.Spec.Template.Annotations[pkiRotationAnnotation] = value
		if err := s.DynamicClient.Patch(s.Context, md, patch); err != nil {
			return fail.KubeClient(err, "patching MachineDeployment %s/%s", md.Namespace, md.Name)
		}

		if !osm || md.Annotations[ospAnnotation] == "" {
			continue
		}

		if err := waitForBootstrapKubeconfigCA(s, md, caPEM); err != nil {
			return err
		}
	}

	if len(mds.Items) > 0 {
		s.Logger.Info("MachineDeployments are rolling. Wait until all Machines are replaced before running the next phase.")
	}

	return nil
}

// bootstrapKubeconfigSecretName mirrors how operating-system-manager names the bootstrap kubeconfig Secret.
func bootstrapKubeconfigSecretName(md *clusterv1alpha1.MachineDeployment) string {
	key := fmt.Sprintf("%s-%s", md.Namespace, md.Name)
	if len(key) >= 63 {
		key = md.Name
	}

	return key + "-kubelet-bootstrap-config"
}

func waitForBootstrapKubeconfigCA(s *state.State, md *clusterv1alpha1.MachineDeployment, caPEM []byte) error {
	key := client.ObjectKey{Namespace: cloudInitSettingsNS, Name: bootstrapKubeconfigSecretName(md)}
	s.Logger.Infof("Waiting for %s to contain the expected CA...", key)

	err := wait.PollUntilContextTimeout(s.Context, 5*time.Second, publishTimeout, true, func(ctx context.Context) (bool, error) {
		secret := corev1.Secret{}
		if err := s.DynamicClient.Get(ctx, key, &secret); err != nil {
			return false, nil
		}

		cfg, err := clientcmd.Load(secret.Data["kubeconfig"])
		if err != nil {
			return false, nil
		}

		for _, cluster := range cfg.Clusters {
			if !certificate.SameCertificates(cluster.CertificateAuthorityData, caPEM) {
				return false, nil
			}
		}

		return len(cfg.Clusters) > 0, nil
	})

	return fail.KubeClient(err, "waiting for %s to contain the expected CA", key)
}

func preflightNodesReady(s *state.State) error {
	nodes := corev1.NodeList{}
	if err := s.DynamicClient.List(s.Context, &nodes); err != nil {
		return fail.KubeClient(err, "listing Nodes")
	}

	var notReady []string
	for _, node := range nodes.Items {
		ready := false
		for _, cond := range node.Status.Conditions {
			if cond.Type == corev1.NodeReady && cond.Status == corev1.ConditionTrue {
				ready = true
			}
		}
		if !ready {
			notReady = append(notReady, node.Name)
		}
	}

	if len(notReady) > 0 {
		return fail.RuntimeError{Op: "checking Nodes", Err: fmt.Errorf("nodes are not Ready: %s", listSome(notReady))}
	}

	return nil
}

// preflightMachinesRolled checks that every Machine was created by the MachineDeployment rollout that the given phase
// started, i.e. that the MachineDeployments finished rolling. machine-controller copies the MachineSet template
// annotations to the Machines, so a Machine of the new revision carries the same pki-rotation annotation as its
// MachineDeployment template. This doesn't depend on timestamps: machine-controller creates the new Machines right
// after the patch, before the phase is recorded as completed, and creationTimestamp has only a one second resolution.
func preflightMachinesRolled(s *state.State, phase PKIRotationPhase, force bool) error {
	mds := clusterv1alpha1.MachineDeploymentList{}
	if err := s.DynamicClient.List(s.Context, &mds, client.InNamespace(metav1.NamespaceSystem)); err != nil {
		return fail.KubeClient(err, "listing MachineDeployments")
	}

	mss := clusterv1alpha1.MachineSetList{}
	if err := s.DynamicClient.List(s.Context, &mss, client.InNamespace(metav1.NamespaceSystem)); err != nil {
		return fail.KubeClient(err, "listing MachineSets")
	}

	machines := clusterv1alpha1.MachineList{}
	if err := s.DynamicClient.List(s.Context, &machines, client.InNamespace(metav1.NamespaceSystem)); err != nil {
		return fail.KubeClient(err, "listing Machines")
	}

	stale := machinesNotRolledBy(phase, mds.Items, mss.Items, machines.Items)
	if len(stale) == 0 {
		return nil
	}

	err := fmt.Errorf("machines not created by the %s MachineDeployment rollout still exist, wait until the MachineDeployments finished rolling: %s",
		phase, listSome(stale))

	return failUnlessForced(s, force, err)
}

// machinesNotRolledBy returns the names of the Machines that are not being deleted and don't carry the pki-rotation
// annotation value that the given phase set on their MachineDeployment.
func machinesNotRolledBy(phase PKIRotationPhase, mds []clusterv1alpha1.MachineDeployment, mss []clusterv1alpha1.MachineSet, machines []clusterv1alpha1.Machine) []string {
	rolloutPrefix := string(phase) + "-"

	mdRollout := map[string]string{}
	for i := range mds {
		mdRollout[mds[i].Name] = mds[i].Spec.Template.Annotations[pkiRotationAnnotation]
	}

	msRollout := map[string]string{}
	for i := range mss {
		if owner := metav1.GetControllerOf(&mss[i]); owner != nil && owner.Kind == "MachineDeployment" {
			msRollout[mss[i].Name] = mdRollout[owner.Name]
		}
	}

	var stale []string
	for i := range machines {
		m := &machines[i]
		if m.DeletionTimestamp != nil {
			continue
		}

		var want string
		if owner := metav1.GetControllerOf(m); owner != nil && owner.Kind == "MachineSet" {
			want = msRollout[owner.Name]
		}

		if !strings.HasPrefix(want, rolloutPrefix) || m.Annotations[pkiRotationAnnotation] != want {
			stale = append(stale, m.Name)
		}
	}

	return stale
}

// preflightPodsStartedAfter checks that every running pod started after the bundled CA was published, so in-cluster
// clients trust the new CA.
func preflightPodsStartedAfter(s *state.State, since time.Time, force bool) error {
	pods := corev1.PodList{}
	if err := s.DynamicClient.List(s.Context, &pods); err != nil {
		return fail.KubeClient(err, "listing Pods")
	}

	// StartTime has only a one second resolution, so a pod started in the same second as since would look older
	since = since.Truncate(time.Second)

	var stale []string
	for _, pod := range pods.Items {
		if pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}
		if _, mirror := pod.Annotations[corev1.MirrorPodAnnotationKey]; mirror {
			continue
		}
		if pod.Status.StartTime != nil && pod.Status.StartTime.Time.Before(since) {
			stale = append(stale, pod.Namespace+"/"+pod.Name)
		}
	}

	if len(stale) == 0 {
		return nil
	}

	err := fmt.Errorf("%d pods started before the CA bundle was published at %s and may not trust the new CA, restart them: %s",
		len(stale), since.UTC().Format(time.RFC3339), listSome(stale))

	return failUnlessForced(s, force, err)
}

// handleLegacyServiceAccountTokens finds Secret-based ServiceAccount tokens, which are signed once and never
// refreshed. With regenerate, they are recreated so the token controller signs them with the new key.
func handleLegacyServiceAccountTokens(s *state.State, regenerate, force bool) error {
	secrets := corev1.SecretList{}
	if err := s.DynamicClient.List(s.Context, &secrets, client.MatchingFields{"type": string(corev1.SecretTypeServiceAccountToken)}); err != nil {
		return fail.KubeClient(err, "listing ServiceAccount token Secrets")
	}

	if len(secrets.Items) == 0 {
		return nil
	}

	if !regenerate {
		names := make([]string, 0, len(secrets.Items))
		for _, sec := range secrets.Items {
			names = append(names, sec.Namespace+"/"+sec.Name)
		}
		err := fmt.Errorf("%d legacy ServiceAccount token Secrets are signed with the old key and stop working once it is removed; "+
			"use --regenerate-legacy-tokens to re-issue them: %s", len(secrets.Items), listSome(names))

		return failUnlessForced(s, force, err)
	}

	for _, sec := range secrets.Items {
		s.Logger.Infof("Regenerating ServiceAccount token Secret %s/%s...", sec.Namespace, sec.Name)

		recreated := corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:   sec.Namespace,
				Name:        sec.Name,
				Labels:      sec.Labels,
				Annotations: map[string]string{serviceAccountNameAnnoKey: sec.Annotations[serviceAccountNameAnnoKey]},
			},
			Type: corev1.SecretTypeServiceAccountToken,
		}

		if err := s.DynamicClient.Delete(s.Context, &sec); err != nil && !k8serrors.IsNotFound(err) {
			return fail.KubeClient(err, "deleting Secret %s/%s", sec.Namespace, sec.Name)
		}

		err := wait.PollUntilContextTimeout(s.Context, time.Second, time.Minute, true, func(ctx context.Context) (bool, error) {
			createErr := s.DynamicClient.Create(ctx, &recreated)
			if k8serrors.IsAlreadyExists(createErr) {
				// the old object is still being deleted
				return false, nil
			}

			return createErr == nil, createErr
		})
		if err != nil {
			return fail.KubeClient(err, "recreating Secret %s/%s", sec.Namespace, sec.Name)
		}
	}

	return nil
}

func failUnlessForced(s *state.State, force bool, err error) error {
	if force {
		s.Logger.Warnf("Ignoring because of --force: %v", err)

		return nil
	}

	return fail.ConfigValidation(err)
}

func listSome(items []string) string {
	if len(items) <= maxListedObjects {
		return strings.Join(items, ", ")
	}

	return strings.Join(items[:maxListedObjects], ", ") + fmt.Sprintf(" and %d more", len(items)-maxListedObjects)
}
