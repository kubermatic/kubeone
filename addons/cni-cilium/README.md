# Cilium CNI addon

This addon is used to deploy [Cilium CNI](https://cilium.io/).

## Available parameters

This section what [addon parameters][params] can be used with this addon.

[params]: https://docs.kubermatic.com/kubeone/main/guides/addons/#parameters

* `HubbleUI` - used to enable/disable Hubble UI listening on an IPv6 interface
  * `true` (default): enable listening on IPv6
  * `false`: disable listening on IPv6
  * Note: enabling this parameter requires having IPv6 support enabled in kernel

* `createGatewayClass` - used to control creation of the `cilium` GatewayClass and its ValidatingAdmissionPolicy. Only
  used when `enableGatewayAPI` is set
  * unset (default): created if the GatewayClass CRD is installed
  * `true`: always created, `kubeone apply` fails if the CRD is missing
  * `false`: never created

## Gateway API

`clusterNetwork.cni.cilium.enableGatewayAPI: true` enables the Cilium Gateway API support. It also requires
`kubeProxyReplacement: true` and the Gateway API CRDs, which can be installed in two ways:

* with the opt-in [gateway-api-crds](../gateway-api-crds/README.md) addon
* manually, or with another tool. Run `kubeone apply` again after installing the CRDs

Cilium reads its configuration and looks for the CRDs only on start, so KubeOne rolls the Cilium agent and operator when
`enableGatewayAPI` is changed, and the operator when Gateway API CRDs are added or removed.

## Development

`gateway-api.yaml`, `hubble.yaml` and `cilium-config-map.yaml` are maintained by hand. When updating Cilium, compare them
with the Helm chart, and update the version of the [gateway-api-crds](../gateway-api-crds/Kustomization) addon.


```shell
make update
```
