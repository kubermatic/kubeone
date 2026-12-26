# Full cluster PKI rotation

**Status:** **Draft**
**Created:** 2026-12-10
**Last updated:** 2026-12-16
**Author:** Artiom Diomin ([@kron4eg](https://github.com/kron4eg))

## Abstract

KubeOne can renew leaf certificates, but it cannot replace the cluster trust roots: the cluster CA, the front-proxy CA,
the etcd CA, and the ServiceAccount signing key. This proposal adds `kubeone certificates rotate-ca`, which rotates
all of them with no downtime. The command goes through resumable phases. For a while the cluster trusts both the old
and the new material, ServiceAccount tokens move over to the new signing key gradually, and then the old material is
removed.

## Goals

- Rotate the cluster CA, front-proxy CA, etcd CA and SA key pair. Each one is a separate track (`ca`,
  `front-proxy-ca`, `etcd-ca`, `sa-key`), selected with `--tracks`. All tracks are selected by default.
- No API downtime, and running workloads keep working.
- Resumable phases. Each invocation moves to the next phase, and progress is stored in the cluster, so the operator can
  wait hours or days between phases.
- Cover control planes, static workers, and dynamic (machine-controller) workers.
- Allow aborting the rotation until signing moves to the new material.

## Non-goals

- Rotating the user CA bundle (`CertificateAuthority.Bundle`, `pkg/certificate/cabundle`). That bundle is separate
  from the cluster PKI.
- Rotating encryption-at-rest keys. `apply --rotate-encryption-key` already does that.
- Integrating with an external CA or HSM.
- Rotating credentials outside the cluster, such as kubeconfigs that embed SA tokens and are handed out to CI systems.
  KubeOne warns about these and does nothing else.

## Background

### What exists today

- `kubeone certificates renew` (`pkg/cmd/certificates.go`) calls `certificate.RenewAll`
  (`pkg/certificate/certificate.go:141`). It runs `kubeadm certs renew all` on every control plane and restarts the
  static pods.
- On `kubeone apply --force-upgrade`, `renewControlPlaneCerts` (`pkg/tasks/certs.go:60`) runs when certificates expire
  in under 90 days (`LiveCluster.CertsToExpireInLessThen90Days`).
- On the leader, `kubeadm init phase certs all` generates the CAs. KubeOne then copies them to the followers over SSH
  with `DownloadKubePKI`/`UploadKubePKI` (`pkg/certificate/ca.go`). It does not use `kubeadm upload-certs`.
- KubeOne also signs with the cluster CA itself:
  - `kubeconfig.Generate` creates client certificates for `kubeone kubeconfig generate`.
  - `pkg/addons/applier.go` creates the machine-controller, OSM and metrics-server serving certificates, and puts the
    CA into the webhook `caBundle` through `.Certificates.KubernetesCA`.
- KubeOne sets none of these flags, so kubeadm's defaults apply: `--client-ca-file`, `--root-ca-file`,
  `--service-account-key-file`, `--service-account-signing-key-file`, `--service-account-private-key-file`,
  `--cluster-signing-*`.
- Kubelets run with `rotateCertificates: true` and `serverTLSBootstrap: true`
  (`pkg/templates/kubernetesconfigs/kubelet.go`). KubeOne approves serving CSRs itself with `ApprovePendingCSR`
  (`pkg/tasks/certs.go:225`). machine-controller approves them for dynamic workers.

Every existing renewal path keeps the existing CA keys.

### How Kubernetes handles two trust roots

There is no single "dual CA" switch. Each trust path accepts a bundle on its own:

| Trust path | Mechanism |
|---|---|
| Client certificates presented to the API server | `--client-ca-file` accepts a bundle |
| Pods trusting the API server | `kube-root-ca.crt` is published from the controller-manager `--root-ca-file`, which can be a bundle |
| Aggregation layer | `--requestheader-client-ca-file` accepts a bundle |
| etcd | `--trusted-ca-file` and `--peer-trusted-ca-file` accept bundles |
| Kubelet trusting the API server | `kubelet.conf` `certificate-authority-data` can be a bundle |
| API server trusting kubelets | `--kubelet-certificate-authority` accepts a bundle, and so does kubelet `clientCAFile` |
| ServiceAccount tokens | the `--service-account-key-file` file can hold several public keys, so the API server verifies tokens signed by either key |

ServiceAccount tokens are signed by `sa.key`, not by the CA. Bound projected tokens have a 1h TTL, and the kubelet
refreshes them at about 80% of that, so once signing switches they move to the new key on their own. Legacy
Secret-based tokens are never refreshed, so they have to be regenerated explicitly.

## Design

### Command and state

```
kubeone certificates rotate-ca --backup <file> [--tracks=ca,front-proxy-ca,etcd-ca,sa-key]
                               [--encryption-algorithm=ECDSA-P384]
                               [--abort] [--min-token-age=1h] [--regenerate-legacy-tokens]
                               [--restart-workloads] [--force] [--auto-approve]
```

- Each invocation runs the next phase. Before running, it prints the planned actions and asks for confirmation,
  following `runApplyRotateKey` (`pkg/cmd/apply.go`).
- `--tracks` selects what to rotate; all tracks are selected by default. It is used only by `prepare`, later phases
  use the tracks stored in the status.
- `--backup` is required. Every phase writes the live PKI together with the old and new material to the backup file.
- Progress is stored in the ConfigMap `kube-system/kubeone-pki-rotation`: the last completed phase, the phase in
  progress, the selected tracks, the fingerprints of the new material, and timestamps. The probes read it into
  `LiveCluster.PKIRotationInProgress`.
- A phase that fails part-way is resumed by running the command again. All steps are idempotent.
- The old and new material is stored on every control plane node in `/etc/kubernetes/pki/rotation/{old,new}/`, with
  the same layout as `/etc/kubernetes/pki`. Later phases read it from the leader and check it against the recorded
  fingerprints.

### Bundles in the default files

The rotation keeps every component on its kubeadm default file paths and changes the contents of those files:

| File | `trust-both` | `switch-signers` | `finalize` | abort |
|---|---|---|---|---|
| `ca.crt`, `front-proxy-ca.crt`, `etcd/ca.crt` | old + new | new + old | new | old |
| `ca.key`, `front-proxy-ca.key`, `etcd/ca.key` | old | new | new | old |
| `sa.pub` | old + new | new + old | new | old |
| `sa.key` | old | new | new | old |

This works because every consumer of these files handles bundles:

- The trust flags (`--client-ca-file`, `--root-ca-file`, `--requestheader-client-ca-file`, `--etcd-cafile`,
  `--kubelet-certificate-authority`, etcd `--trusted-ca-file`/`--peer-trusted-ca-file`, kubelet `clientCAFile`) accept
  a bundle.
- `--service-account-key-file` reads all public keys in `sa.pub`.
- The signers use the first certificate of a CA file together with the key. That is
  `kubeadm certs renew` (`pkiutil.TryLoadCertFromDisk`), kube-controller-manager `--cluster-signing-cert-file`, and
  KubeOne's `CAKeyPair` and `kubeconfig.Generate`. The active signer is therefore always the first certificate.
- `kubeadm certs renew` embeds only the first certificate in the kubeconfigs it renews, so KubeOne writes the bundle
  back into them after every renew.

So no component flag changes, with one exception. During `trust-both`, kube-controller-manager signs kubelet CSRs
with the new CA, while `ca.key` is still the old key. KubeOne points `--cluster-signing-cert-file` and
`--cluster-signing-key-file` at `/etc/kubernetes/pki/rotation/new/ca.{crt,key}` by editing the static pod manifest
directly. `switch-signers` and abort point them back at `ca.{crt,key}`.

### Phases

#### 1. `prepare`

- Generate the new CAs and the new SA key pair. By default each new key uses the same algorithm and size as the
  current one. `--encryption-algorithm` picks another one instead (see
  [Key algorithm migration](#key-algorithm-migration)). Each new CA copies the subject of the old one. CA validity comes from
  `CertificateAuthority.CACertificateValidityPeriod` (default 10 years).
- Store the old and new material on every control plane node and in the backup.
- No component changes.

#### 2. `trust-both`

After this phase every component trusts both the old and the new material, and new kubelet certificates are signed by
the new CA.

1. On each control plane node, one at a time:
   - Write the `trust-both` files.
   - Set `certificate-authority-data` to the CA bundle in `admin.conf`, `super-admin.conf`, `controller-manager.conf`,
     `scheduler.conf` and `kubelet.conf`.
   - Restart etcd (only for the etcd track) and wait until it is healthy. Then restart kube-apiserver and wait until
     it is healthy. Then restart kube-controller-manager, kube-scheduler and kubelet.
2. On static workers: write the CA bundle to `ca.crt`, patch `kubelet.conf`, and restart kubelet.
3. Update `kube-public/cluster-info` and wait until kube-controller-manager has published the bundle as
   `kube-root-ca.crt` in every namespace. Record that time.
4. Re-apply the machine-controller and operating-system-manager addons. The webhook `caBundle` is the whole `ca.crt`,
   so it is now the bundle. Then restart the webhook Deployments.
5. Restart Deployments, DaemonSets and StatefulSets in `kube-system`, or in all namespaces with
   `--restart-workloads`. In-cluster clients read the CA only at startup, so pods have to restart before any serving
   certificate changes.
6. Point the kube-controller-manager signer at the new CA, one control plane node at a time, and wait for the static
   pod to restart. This comes after the steps above because only now do all components trust the new CA.
7. Roll dynamic workers:
   See [Dynamic worker bootstrap](#dynamic-worker-bootstrap) for why each step is needed.
   1. Restart the operating-system-manager controller and wait for the rollout, so it reads the bundle as its
      `caCert`.
   2. For each MachineDeployment, patch `spec.template.metadata.annotations["kubeone.k8c.io/pki-rotation"]`. The
      template change bumps the MachineDeployment revision, and operating-system-manager reconciles on it:
      - It rotates the OperatingSystemConfig and both `cloud-init-settings` cloud-config Secrets.
      - It rewrites the `<md-namespace>-<md-name>-kubelet-bootstrap-config` Secret from `cluster-info`. This needs an
        operating-system-manager build that includes kubermatic/operating-system-manager#709.

      machine-controller then rolls the Machines.
   3. Before rolling the next MachineDeployment, wait until the bootstrap kubeconfig Secret's
      `certificate-authority-data` is the bundle.
   4. Replacement machines trust both CAs and get kubelet client certificates signed by the new CA.

#### 3. `switch-signers`

Preflight checks:

- All nodes are Ready.
- Every Machine belongs to the rollout that `trust-both` started, so the MachineDeployments finished rolling.
  machine-controller copies the MachineSet template annotations to its Machines, so a Machine of the new revision
  carries the same `kubeone.k8c.io/pki-rotation` value as its MachineDeployment template. The check compares these
  values and does not use timestamps. machine-controller creates the new Machines right after the patch, before
  `trust-both` is recorded as completed, and `creationTimestamp` has only one-second resolution.
- Every running pod started after the bundle was published (mirror pods excluded).

`--force` skips the last two checks.

Steps:

1. On each control plane node, one at a time:
   - Write the `switch-signers` files. The new material is now the signer, and the new SA key signs tokens.
   - Point the kube-controller-manager signer back at `ca.{crt,key}`.
   - Run `kubeadm certs renew all`, which re-issues the leaf certificates and the kubeconfig client certificates with
     the new CAs.
   - Write the CA bundle back into the kubeconfigs.
   - Restart etcd, kube-apiserver, kube-controller-manager, kube-scheduler and kubelet, with health checks.
2. On control plane nodes and static workers, one at a time:
   - Issue a kubelet client certificate signed by the new CA (`system:node:<name>` / `system:nodes`).
   - Point `kubelet.conf` at `kubelet-client-current.pem`.
   - Delete the kubelet serving certificates and restart kubelet.
   - Approve the new serving CSR with `ApprovePendingCSR`.
3. Re-apply the webhook addons, so the webhook serving certificates are signed by the new CA.
4. Regenerate the local `<cluster>-kubeconfig`.

Bound ServiceAccount tokens move to the new key on their own; the kubelet refreshes projected tokens at about 80% of
their 1h TTL.

#### 4. `finalize`

Preflight checks:

- At least `--min-token-age` (default 1h) has passed since `switch-signers`.
- For the SA key track, look for legacy `kubernetes.io/service-account-token` Secrets. If any exist, refuse unless
  `--regenerate-legacy-tokens` is set or `--force` is set. `--regenerate-legacy-tokens` deletes and recreates them, so
  the token controller signs them with the new key.

Steps:

1. On control plane nodes, one at a time: write the `finalize` files (new material only), set the new CA in the
   kubeconfigs, and restart the components.
2. On static workers: keep only the new CA in `ca.crt` and `kubelet.conf`, and restart kubelet.
3. Update `cluster-info`, wait for `kube-root-ca.crt`, and re-apply the webhook addons.
4. Restart operating-system-manager and roll all MachineDeployments again. Dynamic workers rolled in `trust-both`
   still trust the old CA. If the rotation was triggered by a compromised key, a node that trusts the old CA lets an
   attacker impersonate the API server to the kubelet.
5. Remove `/etc/kubernetes/pki/rotation/` and the status ConfigMap, then regenerate the local kubeconfig.

#### Abort

`--abort` is allowed until `switch-signers` starts.

- After `prepare`: remove the stored material and the status. Nothing else changed.
- After or during `trust-both`, abort takes two invocations:
  1. `abort-revert-signer`:
     - Point the kube-controller-manager signer back at the old CA.
     - Re-issue the kubelet client and serving certificates with the old CA.
     - Roll the MachineDeployments. Dynamic workers rolled in `trust-both` hold certificates signed by the new CA,
       which stop working once the new CA is no longer trusted.
  2. `abort-finish`: once every Machine belongs to the `abort-revert-signer` rollout (same annotation check):
     - Write the old material on all nodes and restore `cluster-info`, `kube-root-ca.crt` and the webhook addons.
     - Remove the stored material and the status.

     Dynamic workers keep trusting the CA bundle until they are replaced; the new CA key is deleted from the nodes.

#### Restore from backup

`kubeone certificates restore-ca --from-backup <file> --backup <file>` restores the original PKI from any backup
written by `rotate-ca`. That is the material from before the rotation: the `rotation/old` copy of each rotated track,
and the live files for tracks the backup did not rotate. A backup written by `kubeone apply` works too. Before it
changes anything, the command checks the backup:

- Each original CA must be a single certificate that matches its key, and `sa.pub` must match `sa.key`.
- The live `ca.crt` on the leader must contain either the original CA or the backup's new CA, so a backup of another
  cluster is refused. `--force` skips this check.
- The current PKI and rotation material are written to `--backup` first.

There are two modes:

- **Abort**: the API is reachable, a rotation is in progress, and `--abort` would be allowed (switch-signers has not
  started). The command runs the abort phases with the material from the backup (`PKIRotationOptions.Material`).
  `syncMaterial` then rewrites `/etc/kubernetes/pki/rotation` on all control plane nodes, so a missing or damaged
  directory is repaired. As with `--abort`, this takes two invocations once trust-both was started.
- **Emergency restore**: every other case. That is switch-signers or later, after finalize, with the status lost, or
  with the API down. The restore runs the rotation backwards, with the original material as "old" and the material in
  use as "new". The material in use is the leader's `rotation/new` copy while it belongs to the backup, and the live
  entry that matches the live key otherwise. The restore goes through the same bundles as a rotation; restoring one
  node straight to the original material would cut its etcd off from the peers that still use the new etcd CA.
  1. If some control plane node doesn't trust the original material yet (after finalize), every node first trusts
     both and keeps signing with the current material (`RotationStageSwitched`).
  2. The nodes sign with the original material while still trusting both, and run `kubeadm certs renew all`
     (`RotationStageTrustBoth`). Static workers get the bundle.
  3. Once the control plane is back, the API is used again:
     - re-issue the kubelet certificates with the original CA
     - keep only the original material (`RotationStageReverted`)
     - publish the CA and re-apply the webhook addons
     - restart workloads in kube-system, or all namespaces with `--restart-workloads`
     - check legacy tokens, regenerating them with `--regenerate-legacy-tokens`
     - roll the MachineDeployments, then clean up

  Steps 1 and 2 only need SSH, so the restore works with the API down. kubeadm falls back to its default
  configuration when it can't read `kubeadm-config`. The restore runs in one invocation and is idempotent; if it
  fails, run it again. While it runs, the status ConfigMap records `inProgress: restore-ca` whenever the API is
  reachable. What breaks until it finishes:
  - dynamic workers are NotReady until their MachineDeployment replaced them
  - pods outside kube-system keep ServiceAccount tokens signed by the current key until they restart

### Key algorithm migration

New clusters use ECDSA P-384 keys: KubeOne sets the kubeadm `ClusterConfiguration.encryptionAlgorithm` to
`ECDSA-P384`. Clusters created by older releases use RSA-2048, the kubeadm default. They keep that algorithm until the
operator migrates them with this command.

- `kubeone apply` probes the algorithm of the active cluster CA, which is the first certificate in
  `/etc/kubernetes/pki/ca.crt`, on the leader (`LiveCluster.EncryptionAlgorithm()`) and renders it into the kubeadm
  configuration. A cluster without an initialized control plane node gets `ECDSA-P384`. If the CA key type is one
  kubeadm can't generate, the field is left unset and KubeOne logs a warning. The value ends up in the `kubeadm-config`
  ConfigMap. `kubeadm certs renew`, `kubeadm upgrade` and control plane joins read it from there and create new keys
  for leaf certificates and kubeconfigs with that algorithm. Without the probe, the first `apply` on an RSA cluster
  would silently re-key its leaf certificates to ECDSA under the RSA CA.
- `--encryption-algorithm` (`RSA-2048`, `RSA-3072`, `RSA-4096`, `ECDSA-P256` or `ECDSA-P384`) is used by `prepare`
  only and recorded in the status ConfigMap. All selected tracks get new keys of that algorithm, including `sa-key`.
  The API server accepts RSA and ECDSA public keys side by side in `sa.pub`.
- In `switch-signers`, before the first `kubeadm certs renew all`, KubeOne sets `encryptionAlgorithm` in the
  `kubeadm-config` ConfigMap to the algorithm of the new cluster CA. The renewal then re-keys all leaf certificates and
  kubeconfigs. The kubelet client certificates that KubeOne issues use the algorithm of the signing CA. Abort is only
  possible before `switch-signers`, so the ConfigMap never has to be reverted.
- From `switch-signers` on, the new CA is the first certificate in `ca.crt`, so later `kubeone apply` runs detect the
  new algorithm and keep it.
- The kubeadm algorithm follows the `ca` track. If `--encryption-algorithm` is set without the `ca` track, the other
  tracks change algorithm but kubeadm keeps issuing leaf keys of the cluster CA's algorithm. KubeOne warns about this.
- The serving certificates KubeOne issues for webhooks and the client certificates from `kubeone kubeconfig generate`
  always use ECDSA P-384, whatever the CA algorithm is. A certificate signed by a CA with another key type is valid
  X.509.

### Interaction with other commands

- While a rotation is in progress, KubeOne refuses:
  - Kubernetes upgrades and `kubeone apply --force-upgrade`. `kubeadm upgrade` renews certificates and regenerates
    the static pod manifests, which would drop the kube-controller-manager signer override and the bundles in the
    kubeconfigs.
  - `kubeone certificates renew`.
- While `restore-ca` runs, the status records `inProgress: restore-ca`. The guards above apply, and `rotate-ca` (also
  with `--abort`) refuses until `restore-ca` was run again to completion.
- The automatic renewal in `kubeone apply` (`renewControlPlaneCerts`) is skipped with a warning.
- `kubeone apply` without an upgrade keeps working. Adding a control plane node copies the bundled files, as it copies
  the CA files today.
- The kubeadm templating and the kubelet configuration are unchanged. Everything stays on the default file paths.

## Implementation

| Area | Change |
|---|---|
| `pkg/cmd/certificates_rotate.go` (new) | `kubeone certificates rotate-ca` and its options |
| `pkg/tasks/pki_rotation.go` (new) | Phase state machine, status ConfigMap, phase pipelines |
| `pkg/tasks/pki_rotation_nodes.go` (new) | Node operations: atomic file writes, kubeconfig patching, kube-controller-manager signer, component restarts with health checks, kubelet certificates |
| `pkg/tasks/pki_rotation_cluster.go` (new) | Cluster operations: `cluster-info`, `kube-root-ca.crt`, workload restarts, webhook addons, MachineDeployment roll, preflight checks, legacy tokens |
| `pkg/certificate/rotation.go` (new) | Material generation, per-stage file contents, bundles, kubeconfig patching, kubelet client certificates |
| `pkg/certificate/ca.go` | `FetchKubePKI`, `DownloadKubePKI` without the backup side effect |
| `pkg/addons/applier.go` | `.Certificates.KubernetesCA` is the whole `ca.crt` instead of only its first certificate |
| `pkg/state/cluster.go`, `pkg/tasks/probes.go` | `LiveCluster.PKIRotationInProgress` |
| `pkg/cmd/apply.go`, `pkg/cmd/certificates.go`, `pkg/tasks/certs.go` | The guards listed above |
| `pkg/templates/images/images.go` | operating-system-manager image that contains #709 (`381962f`) |

### Dynamic worker bootstrap

A new dynamic worker gets its bootstrap kubeconfig from OSM through cloud-init:

```sh
curl -s -k -v --header 'Authorization: Bearer {{ .Token }}' \
  {{ .ServerURL }}/api/v1/namespaces/cloud-init-settings/secrets/{{ .BootstrapKubeconfigSecretName }} \
  | jq '.data["kubeconfig"]' -r | base64 -d > /etc/kubernetes/bootstrap-kubelet.conf
```

- The fetch uses `-k`, so it works whichever CA signed the API server's serving certificate.
- The CA embedded in `bootstrap-kubelet.conf` is the one in the OSM-generated Secret. After TLS bootstrap the kubelet
  copies that CA into `kubelet.conf`, so it decides what the node trusts.
This section is based on the
[operating-system-manager](https://github.com/kubermatic/operating-system-manager) source at commit `7c73fa1`.

A new node gets the CA through two separate paths:

| What lands on the node | Where OSM gets the CA | When OSM reads it |
|---|---|---|
| `bootstrap-kubelet.conf`, later `kubelet.conf` (node → API server trust) | `kube-public/cluster-info`, read on every reconcile (`pkg/clusterinfo/configmap.go`). The fallback is `caCert` plus the `kubernetes` EndpointSlice. | Every MachineDeployment reconcile |
| `/etc/kubernetes/pki/ca.crt`, the kubelet `clientCAFile` (API server → kubelet trust); OSPs template it as `{{ .KubernetesCACert }}` | `caCert`. This is `-kubernetes-ca-bundle` if set. Otherwise it comes from `certificate.GetCACert`: the CA of `-kubeconfig`, or the in-cluster `rest.Config` CA file, which is projected from `kube-root-ca.crt` (`cmd/osm-controller/main.go`, `pkg/util/certificate/certificate.go`). | Once, at controller startup |

KubeOne sets neither `-kubernetes-ca-bundle` nor `-kubeconfig`
(`addons/operating-system-manager/deployment-controller.yaml`). So:

- `caCert` is the pod's `kube-root-ca.crt` as it was when OSM started. OSM has to be restarted after the
  controller-manager `--root-ca-file` change.
- OSM needs no new flag or template value.

When OSM regenerates its output (`pkg/controllers/osc/osc_controller.go`):

- The controller watches only MachineDeployments that have the OSP annotation. It does not watch Secrets,
  `cluster-info` or its own startup, so a restart alone regenerates nothing.
- The OperatingSystemConfig and the `<md>-<ns>-{provisioning,bootstrap}-config` cloud-config Secrets are immutable.
  They are rotated (deleted and recreated) when any of these changes:
  - the MachineDeployment revision annotation, which changes when `spec.template` changes
  - the hash of the MachineDeployment annotations
  - the OSP `spec.version`

  A deleted cloud-config Secret is also recreated on the next reconcile.
- The cloud-init `curl` fetches the `<key>-kubelet-bootstrap-config` Secret. `CreateBootstrapKubeconfig` rebuilds it
  from `cluster-info` on every reconcile and writes it whenever the content differs, including when the existing
  bootstrap token is reused. This is
  [kubermatic/operating-system-manager#709](https://github.com/kubermatic/operating-system-manager/pull/709), commit
  `381962f`. Older OSM builds skip the write while a bootstrap token exists. Tokens live 1h and are extended on every
  reconcile, so with those builds the Secret would keep the old CA, and KubeOne would have to delete it before every
  patch. The rotation therefore requires an OSM image that contains `381962f`.

machine-controller waits for OSM output that matches the new revision. This is based on the
[machine-controller](https://github.com/kubermatic/machine-controller) source at commit `eb0484b`:

- Before it creates a cloud instance, `ensureInstanceExistsForMachine` (`pkg/controller/machine/controller.go`) works
  out the revision of the Machine's MachineSet. It then reads `cloud-init-settings/<md>-<ns>-bootstrap-config`.
- It requeues while that Secret is missing or its `k8c.io/machine-deployment-revision` differs from the MachineSet
  revision. It builds userdata only once they match.
- OSM writes, in order: `kubelet-bootstrap-config`, then the OperatingSystemConfig, then the provisioning cloud-config,
  then the bootstrap cloud-config. When the bootstrap cloud-config matches the new revision, everything else the node
  needs already contains the bundle. Machines of the new revision therefore cannot boot with material that has only
  the old CA.
- The `kubelet-bootstrap-config` Secret is updated in place and never deleted, so a node that is booting always
  finds it. Old-revision Machines that fetch it during the roll get the bundle, which still trusts the old CA.
- machine-controller also reads `cluster-info`, but only for its `valid-info-kubeconfig` readiness check, which needs
  non-empty CA data. The bundle passes this check.

### kubeadm behaviour

Verified against the kubeadm source:

- `kubeadm certs renew` loads a CA with `certutil.CertsFromFile` and uses the first certificate. The source says so
  explicitly: "the sender's certificate must come first in the list".
- When it renews a kubeconfig, it sets `certificate-authority-data` to that first certificate only. That is why every
  phase writes the CA bundle back into the kubeconfigs after a renew.
- It does not touch component flags. Flags change only when static pod manifests are regenerated
  (`kubeadm init phase control-plane`, upgrades), and upgrades are refused during a rotation.


## Open questions

None at the moment.

## Testing

- Unit tests:
  - `pkg/certificate/rotation_test.go`:
    - material generation for RSA and ECDSA keys
    - per-stage file contents and order, including that the first certificate matches the signing key in every stage
    - bundles, kubeconfig patching, kubelet client certificates
  - `pkg/tasks/pki_rotation_test.go`:
    - phase transitions, including resuming and aborting interrupted phases
    - status ConfigMap round-trip
    - kube-controller-manager manifest patching
    - abort after `prepare` only cleaning up
- A manual test after each phase, on a cluster with 3 control planes, a static worker and a MachineDeployment. Check:
  - `openssl x509` issuers of the files in `/etc/kubernetes/pki`
  - `/readyz`
  - `kubectl logs` and `kubectl exec`, which use the API server → kubelet path
  - `etcdctl endpoint health`
  - a pod that calls the API with its SA token
  - webhook admission
  - `kubeadm certs check-expiration`
  - a `kubeone apply` in the middle of the rotation
  - `--abort` from `trust-both`
- Follow-up: an e2e scenario in `test/tests.yml`.
