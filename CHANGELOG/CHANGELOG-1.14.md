# [v1.14.6](https://github.com/kubermatic/kubeone/releases/tag/v1.14.6) - 2026-12-23

## Changelog since v1.14.5

## Changes by Kind

### Updates

- Bump OSM to v1.11.10 (#[4379](https://github.com/kubermatic/kubeone/pull/4379)), [@kron4eg](https://github.com/kron4eg))

# [v1.14.5](https://github.com/kubermatic/kubeone/releases/tag/v1.14.5) - 2026-12-15

## Changelog since v1.14.4

## Changes by Kind

### Bugfixes or Regression

- Update golang.org/x/net v0.60.0 ([#4253](https://github.com/kubermatic/kubeone/pull/4253)), [@kron4eg](https://github.com/kron4eg))
- Update vulnerable golang.org/x/net to v0.64.0 ([#4363](https://github.com/kubermatic/kubeone/pull/4363)), [@kron4eg](https://github.com/kron4eg))
- Fix OSM flags cluster-dns handling ([#4256](https://github.com/kubermatic/kubeone/pull/4256)), [@kron4eg](https://github.com/kron4eg))
- add lease permissions for Cilium and enable l2announcements in helm values ([#4258](https://github.com/kubermatic/kubeone/pull/4258)), [@kron4eg](https://github.com/kron4eg))

### Updates

- Bump OSM to v1.11.5 (#[4302](https://github.com/kubermatic/kubeone/pull/4302)), [@kron4eg](https://github.com/kron4eg))
- Update Calico images and manifests to v3.32.4 (#[4354](https://github.com/kubermatic/kubeone/pull/4354)), [@kron4eg](https://github.com/kron4eg))

# [v1.14.4](https://github.com/kubermatic/kubeone/releases/tag/v1.14.4) - 2026-10-06

## Changelog since v1.14.3

## Changes by Kind

### Bugfixes or Regression

- Update machine-controller to v1.66.3 ([#4243](https://github.com/kubermatic/kubeone/pull/4243))
- Update flatcar-linux-update-operator to v0.10.0 ([#4238](https://github.com/kubermatic/kubeone/pull/4238))
  - Fixes the update agent crashing on Flatcar >= 4757 due to quoted /etc/os-release values
- Fix OCI registry auth for helm charts ([#4240](https://github.com/kubermatic/kubeone/pull/4240))
  - Fixed OCI Helm chart authentication so `HelmRelease.Auth` credentials are correctly passed to private OCI registries.
  - Fixed `mirror-images` failing to retag digest-pinned images by preserving the source digest instead of incorrectly using it as a tag.
- Update oras-go dependency to v2.6.2 ([#4239](https://github.com/kubermatic/kubeone/pull/4239))
- Upgrade golang.org/x/crypto to v0.56.0 ([#4218](https://github.com/kubermatic/kubeone/pull/4218))

# [v1.14.3](https://github.com/kubermatic/kubeone/releases/tag/v1.14.3) - 2026-08-24

## Changelog since v1.14.2

## Changes by Kind

### Bug or Regression

- Fix the Cilium LRP by [@kron4eg](https://github.com/kron4eg) in [#4189](https://github.com/kubermatic/kubeone/pull/4189)
- Fixed a bug where upgrading a vSphere cluster from an older KubeOne version left behind a stale `validation.csi.vsphere.vmware.com` ValidatingWebhookConfiguration, blocking StorageClass changes and all new dynamic volume provisioning/PVC deletion by [@steled](https://github.com/steled) in [#4195](https://github.com/kubermatic/kubeone/pull/4195)

### Updates

- Update Cilium version to v1.19.7 by [@archups](https://github.com/archups) in [#4209](https://github.com/kubermatic/kubeone/pull/4209)

# [v1.14.2](https://github.com/kubermatic/kubeone/releases/tag/v1.14.2) - 2026-08-13

## Changelog since v1.14.1

## Changes by Kind

### Bug or Regression

- Fixed overridePath handling by [@kron4eg](https://github.com/kron4eg) in [#4174](https://github.com/kubermatic/kubeone/pull/4174)
- Fix busy loop when pod eviction is blocked during node drain by [@taaahaaa](https://github.com/taaahaaa) in [#4181](https://github.com/kubermatic/kubeone/pull/4181)

### Updates

- Update OSM version to v1.11.1 by [@archups](https://github.com/archups) in [#4180](https://github.com/kubermatic/kubeone/pull/4180)

# [v1.14.1](https://github.com/kubermatic/kubeone/releases/tag/v1.14.1) - 2026-08-05

## Changelog since v1.14.0

## Changes by Kind

### Updates

- Update Machine-controller to [v1.66.1](https://github.com/kubermatic/machine-controller/releases/tag/v1.66.1) by [@archups](https://github.com/archups) in [#4157](https://github.com/kubermatic/kubeone/pull/4157)
- Update cilium to v1.19.6 by [@kron4eg](https://github.com/kron4eg) in [#4163](https://github.com/kubermatic/kubeone/pull/4163)

### Bug or Regression

- Update Helm dry run strategy on release upgrade by [@kron4eg](https://github.com/kron4eg) in [#4168](https://github.com/kubermatic/kubeone/pull/4168)

# [v1.14.0](https://github.com/kubermatic/kubeone/releases/tag/v1.14.0) - 2026-07-27

## Changelog since v1.13.0

## Urgent and BREAKING Upgrade Notes

### (No, really, you MUST read this before you upgrade)

- Support for Kubernetes **1.33** has been removed. KubeOne v1.14 supports Kubernetes versions **1.34, 1.35, and 1.36**. Before upgrading KubeOne, ensure your clusters are running Kubernetes v1.34 or newer. ([#4096](https://github.com/kubermatic/kubeone/pull/4096), [@kron4eg](https://github.com/kron4eg))
- All CCM/CSI migration tooling has been removed. The `kubeone migrate to-ccm-csi` command is now a no-op (kept only for backward compatibility) since Kubernetes has fully moved on from in-tree cloud providers and CSI migration. If any of your clusters are still running with the in-tree cloud provider (`.cloudProvider.external: false`) and haven't completed the CCM/CSI migration, complete it using KubeOne v1.13 or earlier **before** upgrading to v1.14. ([#4096](https://github.com/kubermatic/kubeone/pull/4096), [@kron4eg](https://github.com/kron4eg))

## Changes by Kind

### Feature

- Add support for Kubernetes v1.36
  - Remove everything related to CCM/CSI migration ([#4096](https://github.com/kubermatic/kubeone/pull/4096), [@kron4eg](https://github.com/kron4eg))
- Add support for KubeOne-managed KubeVirt control planes ([#4108](https://github.com/kubermatic/kubeone/pull/4108), [@kron4eg](https://github.com/kron4eg))
- Add openstack managed control-plane ([#4098](https://github.com/kubermatic/kubeone/pull/4098), [@kron4eg](https://github.com/kron4eg))
- Add kubevirt as a supported provider for init command ([#4110](https://github.com/kubermatic/kubeone/pull/4110), [@kron4eg](https://github.com/kron4eg))
- Add parallel image copy support for mirror-images ([#4107](https://github.com/kubermatic/kubeone/pull/4107), [@kron4eg](https://github.com/kron4eg))
- Add successfulJobsHistoryLimit param to backups-restic addon ([#4113](https://github.com/kubermatic/kubeone/pull/4113), [@kron4eg](https://github.com/kron4eg))
- Support gatewayAPI in Cilium ([#4069](https://github.com/kubermatic/kubeone/pull/4069), [@kron4eg](https://github.com/kron4eg))
- EnableLocalRedirectPolicy for Cilium ([#4070](https://github.com/kubermatic/kubeone/pull/4070), [@kron4eg](https://github.com/kron4eg))
- `kubeone certificates renew` will detect and fix the drift between apiserver certificate and APIEndpoint.AlternativeNames ([#4114](https://github.com/kubermatic/kubeone/pull/4114), [@kron4eg](https://github.com/kron4eg))
- Add new UI features ([#3975](https://github.com/kubermatic/kubeone/pull/3975), [@kron4eg](https://github.com/kron4eg))
  - Added MachineDeployment scale up/down
  - Added listing of pods on individual Node
  - Added deletion of specific Machine
  - Added forced rollout of the MachineDeployment
- Add `etcd-defrag` addon with CronJob for periodic automatic etcd defragmentation ([#4155](https://github.com/kubermatic/kubeone/pull/4155), [@kron4eg](https://github.com/kron4eg))
- Add support for a `customSecrets` section in the credentials file, allowing arbitrary user-defined secrets to be referenced from addon templates (built-in and custom) as `.CustomCredentials.KEY` ([#4156](https://github.com/kubermatic/kubeone/pull/4156), [@steled](https://github.com/steled))

### Bug or Regression

- Fix Azure CCM and CNM image versions ([#4042](https://github.com/kubermatic/kubeone/pull/4042), [@kron4eg](https://github.com/kron4eg))
- Fix csi-azuredisk-controller pods crashing on startup. ([#4064](https://github.com/kubermatic/kubeone/pull/4064), [@bastianpaetzold](https://github.com/bastianpaetzold))
- Fixed typo in cilium configmap ([#4044](https://github.com/kubermatic/kubeone/pull/4044), [@kron4eg](https://github.com/kron4eg))
- Fix v1.kubelet-config annotations in terraform examples ([#4090](https://github.com/kubermatic/kubeone/pull/4090), [@kron4eg](https://github.com/kron4eg))
- Avoid modprobe ip_tables ([#4088](https://github.com/kubermatic/kubeone/pull/4088), [@kron4eg](https://github.com/kron4eg))
- The jump host can have a different SSH key. ([#4063](https://github.com/kubermatic/kubeone/pull/4063), [@mohamed-rafraf](https://github.com/mohamed-rafraf))
- Fixed `kubeone reset` failing to delete PersistentVolumes when a PodDisruptionBudget blocked Pod eviction, and PVCs getting stuck in Terminating because workload controllers recreated the Pods during volume cleanup. ([#4100](https://github.com/kubermatic/kubeone/pull/4100), [@rajaSahil](https://github.com/rajaSahil))
- Prevent Gateway controllers from recreating LoadBalancer Services during reset. ([#4084](https://github.com/kubermatic/kubeone/pull/4084), [@rajaSahil](https://github.com/rajaSahil))
- Update Operating System Manager image version to v1.10.5 ([#4068](https://github.com/kubermatic/kubeone/pull/4068), [@kron4eg](https://github.com/kron4eg))
- Upgrade helm library to helm4 ([#4123](https://github.com/kubermatic/kubeone/pull/4123), [@kron4eg](https://github.com/kron4eg))
- Upgrade golang.org/x/crypto v0.52.0 ([#4092](https://github.com/kubermatic/kubeone/pull/4092), [@kron4eg](https://github.com/kron4eg))
- Update google.golang.org/grpc from 1.82.0 to 1.82.1 ([#4148](https://github.com/kubermatic/kubeone/pull/4148), [@dependabot[bot]](https://github.com/apps/dependabot))
- Configure default IFACE_REGEX for canal to correctly autodetect internal interface on Hetzner ([#4149](https://github.com/kubermatic/kubeone/pull/4149), [@kron4eg](https://github.com/kron4eg))

### Documentation

- Docs: add managed control-plane guides for Hetzner and OpenStack ([#4143](https://github.com/kubermatic/kubeone/pull/4143), [@kron4eg](https://github.com/kron4eg))

### Chore

- Add SBOM generation and Cosign signing to release workflow. ([#4117](https://github.com/kubermatic/kubeone/pull/4117), [@rajaSahil](https://github.com/rajaSahil))
- Add govulncheck to the linter job ([#4051](https://github.com/kubermatic/kubeone/pull/4051), [@kron4eg](https://github.com/kron4eg))
- Kubeone mirror-images github action ([#4116](https://github.com/kubermatic/kubeone/pull/4116), [@kron4eg](https://github.com/kron4eg))
- Let unattended-upgrades work on RHEL9 like systems as well ([#4147](https://github.com/kubermatic/kubeone/pull/4147), [@kron4eg](https://github.com/kron4eg))
- Upgrade machine-controller to v1.66.0 ([#4142](https://github.com/kubermatic/kubeone/pull/4142), [@kron4eg](https://github.com/kron4eg))
- Update vSphere CSI to v3.7.1
  Update Hetzner CSI to v2.21.2
  Update Hetzner CCM to v1.31.1
  Update GCP CSI driver to v1.26.0
  Update GCP CCM to v36.0.7
  Update DigitalOcean CSI driver to v4.17.0
  Update DigitalOcean CCM to v0.1.67
  Update Azure File CSI driver to v1.35.3
  Update Azure Disk CSI driver to v1.34.4
  Update AWS CSI driver to v1.61.1
  Update Canal CNI to v3.32.0
  Update cilium to v1.19.4
  Update OSM to the latest main ([#4106](https://github.com/kubermatic/kubeone/pull/4106), [@kron4eg](https://github.com/kron4eg))
- Upgrade hcloud-ccm to v1.34.0 ([#4151](https://github.com/kubermatic/kubeone/pull/4151), [@rajaSahil](https://github.com/rajaSahil))
- Upgrade AzureFile CSI Driver to v1.35.2
  - Upgrade AzureDisk CSI Driver to v1.34.3 ([#4055](https://github.com/kubermatic/kubeone/pull/4055), [@kron4eg](https://github.com/kron4eg))
- Upgrade GCP CSI compute-persistent driver to v1.23.3
  Upgrade GCP CCM to v35.0.2
  Upgrade DigitalOceam CSI Driver to v4.16.0
  Upgrade DigitalOcean CCM to v0.1.66
  Upgrade AzureDisk CSI driver to 1.34.2
  Upgrade AzureFile CSI driver to v1.35.1 ([#4054](https://github.com/kubermatic/kubeone/pull/4054), [@kron4eg](https://github.com/kron4eg))
- Update restic addon images restic 0.19.1, etcd 3.5.32 ([#4134](https://github.com/kubermatic/kubeone/pull/4134), [@kron4eg](https://github.com/kron4eg))
- Update Flatcar version to 4593.2.2 for azure ([#4140](https://github.com/kubermatic/kubeone/pull/4140), [@rajaSahil](https://github.com/rajaSahil))
- Update golang.org/x/net to v0.54.0 ([#4076](https://github.com/kubermatic/kubeone/pull/4076), [@kron4eg](https://github.com/kron4eg))
- Update oras-go dependency to v2.6.1 ([#4120](https://github.com/kubermatic/kubeone/pull/4120), [@kron4eg](https://github.com/kron4eg))
- Fix goreleaser formats ([#4049](https://github.com/kubermatic/kubeone/pull/4049), [@kron4eg](https://github.com/kron4eg))
- Bump github.com/containerd/containerd from 1.7.30 to 1.7.33 ([#4111](https://github.com/kubermatic/kubeone/pull/4111), [@dependabot[bot]](https://github.com/apps/dependabot))
- Upgrade helm.sh/helm/v3 to 3.20.2 ([#4041](https://github.com/kubermatic/kubeone/pull/4041), [@dependabot[bot]](https://github.com/apps/dependabot))
- Update OSM to v1.11.0 ([#4154](https://github.com/kubermatic/kubeone/pull/4154), [@kron4eg](https://github.com/kron4eg))
