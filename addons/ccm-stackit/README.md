# STACKIT Cloud Controller Manager (CCM)

See more: https://github.com/stackitcloud/cloud-provider-stackit

The manifest is maintained by hand, there is no upstream Helm chart.

The cloud config is taken from `.cloudProvider.cloudConfig` (Secret `kube-system/cloud-config`),
the service account key from `STACKIT_SERVICE_ACCOUNT_KEY` (Secret `kube-system/kubeone-ccm-credentials`).

Params:

* `controllers`: overrides the `--controllers` flag, e.g. to leave out `service-lb-controller`
