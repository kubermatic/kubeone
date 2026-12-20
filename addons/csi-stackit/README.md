# STACKIT Block Storage CSI driver

See more: https://github.com/stackitcloud/cloud-provider-stackit

The manifest is maintained by hand, there is no upstream Helm chart.

The cloud config is taken from `.cloudProvider.cloudConfig` (Secret `kube-system/cloud-config`),
the service account key from `STACKIT_SERVICE_ACCOUNT_KEY` (Secret `kube-system/kubeone-ccm-credentials`).
The StorageClass and VolumeSnapshotClass are part of the `default-storage-class` addon.
