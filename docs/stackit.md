# STACKIT

STACKIT is based on OpenStack. KubeOne deploys the STACKIT cloud controller manager (`ccm-stackit`)
and the STACKIT block storage CSI driver (`csi-stackit`) as embedded addons whenever
`cloudProvider.stackit` is set. No entry in `addons` is needed.

## Manifest

```yaml
apiVersion: kubeone.k8c.io/v1beta2
kind: KubeOneCluster
versions:
  kubernetes: "1.36.0"
cloudProvider:
  stackit: {}
  external: true # default, the in-tree cloud provider is not supported
  cloudConfig: |
    global:
      projectId: "<project-id>"
      region: eu01
    loadBalancer:
      networkId: "<network-id>"
machineController:
  deploy: false # machine-controller doesn't support STACKIT, use staticWorkers
```

`kubeone config print --provider stackit` prints a minimal example.

The Terraform configs in [examples/terraform/stackit](../examples/terraform/stackit) create the
control plane and output the `cloudConfig`. They create no worker nodes, because machine-controller
doesn't support STACKIT yet. By default, they create no bastion host (`enable_bastion_host =
false`), so KubeOne must run in a network that can reach the private addresses of the nodes.

- `cloudConfig` is required. KubeOne stores it in the Secret `kube-system/cloud-config`, which is
  mounted by the CCM and the CSI driver. `global.region` is required as well: KubeOne passes it
  to the CSI controller as `STACKIT_REGION`. Like for OpenStack, it can also be put into the
  credentials file.
- Only static workers are supported (`machineController.deploy: false`).
- The default StorageClass `premium-perf4-stackit` and the VolumeSnapshotClass `stackit-csi` are
  deployed by the `default-storage-class` addon.
- The canal MTU is defaulted the same way as for OpenStack.

## Credentials

The service account key is passed as `STACKIT_SERVICE_ACCOUNT_KEY`, either as an environment
variable or in the credentials file:

```sh
export STACKIT_SERVICE_ACCOUNT_KEY="$(cat sa_key.json)"
kubeone apply -m kubeone.yaml
```

KubeOne stores it in the Secret `kube-system/kubeone-ccm-credentials`. It is mounted as
`sa_key.json` into the CCM and the CSI controller.

## Addon parameters

- `ccm-stackit`, `controllers`: overrides the `--controllers` flag of the CCM, e.g. to leave out
  `service-lb-controller` if load balancers are provided by KubeLB.

## Clusters using the former external addons

Clusters that were built with the external `ccm-stackit` and `csi-stackit` addons are not
migrated and must be rebuilt. Remove both directories from the local addons path: a local addon
with the same name overrides the embedded one.
