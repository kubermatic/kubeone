# Gateway API CRDs addon

This addon installs the [Gateway API][gateway-api] CRDs from the standard channel, together with the upstream
`safe-upgrades.gateway.networking.k8s.io` ValidatingAdmissionPolicy. The version matches the one used by the Cilium
release that KubeOne deploys, currently v1.6.1.

KubeOne never enables this addon automatically, because the CRDs are cluster-wide and may already be managed by another
tool. Don't enable it in that case: KubeOne takes over the CRDs and sets them to the version from this addon.

## Usage

```yaml
clusterNetwork:
  kubeProxy:
    skipInstallation: true
  cni:
    cilium:
      kubeProxyReplacement: true
      enableGatewayAPI: true

addons:
  enable: true
  addons:
    - name: gateway-api-crds
```

The CRDs are applied before Cilium, so a single `kubeone apply` is enough.

## Removal

Removing the addon from the manifest, or setting `delete: true`, leaves the CRDs in the cluster, because deleting them
also deletes **all Gateways and routes**. To remove everything anyway, disable `enableGatewayAPI`, remove the addon from
the manifest, run `kubeone apply`, and then run:

```shell
kubectl delete validatingadmissionpolicybindings,validatingadmissionpolicies,customresourcedefinitions \
  -l kubeone.io/addon=gateway-api-crds
```

## Development

```shell
make update
```

[gateway-api]: https://gateway-api.sigs.k8s.io/
