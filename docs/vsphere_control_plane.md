# vSphere Managed Control Plane

KubeOne can provision control-plane VMs directly on vSphere, eliminating the
need for external tooling (e.g. Terraform) to manage control-plane VMs.

When `cloudProvider.vsphere` is set and `controlPlane.nodeSets` is configured in
your `kubeone.yaml`, KubeOne will:

1. Clone the control-plane VMs from a template using the machine-controller
   vSphere provider, driven by the `controlPlane.nodeSets` spec.
2. Inject the SSH public keys through a cloud-init NoCloud ISO and set the VM
   name as the hostname.
3. Wait for VMware Tools to report the VM IP address and use it for SSH and as
   the node address.

vSphere has no native load balancer, so KubeOne does **not** create an API
endpoint. You must provide `apiEndpoint.host` yourself (see
[API Endpoint](#api-endpoint)).

## Prerequisites

- A VM template with cloud-init (NoCloud datasource) and VMware Tools
  (`open-vm-tools`) installed. Ubuntu, Rocky Linux and RHEL are supported.
  Flatcar is **not** supported for managed control-plane nodes yet.
- DHCP on the VM network(s). The vSphere provider doesn't configure static IPs.
- `genisoimage` or `mkisofs` installed on the machine running `kubeone`. The
  cloud-init ISO is built locally and uploaded to the datastore.
- A DNS name, VIP or external load balancer to serve as the API endpoint.

## Configuration

```yaml
apiVersion: kubeone.k8c.io/v1beta2
kind: KubeOneCluster
name: my-vsphere-cluster

versions:
  kubernetes: 1.36.2

apiEndpoint:
  # Required: DNS name, VIP or load balancer pointing to the control-plane VMs.
  host: api.my-vsphere-cluster.example.com
  port: 6443

cloudProvider:
  vsphere: {}
  external: true
  cloudConfig: |
    [Global]
    secret-name = "vsphere-ccm-credentials"
    secret-namespace = "kube-system"
    port = "443"
    insecure-flag = "0"

    [VirtualCenter "<VCENTER-ADDRESS>"]

    [Workspace]
    server = "<VCENTER-ADDRESS>"
    datacenter = "<DATACENTER>"
    default-datastore="<DATASTORE>"
    resourcepool-path=""
    folder = ""

    [Disk]
    scsicontrollertype = pvscsi

    [Network]
    public-network = "<VM-NETWORK>"
  csiConfig: |
    [Global]
    cluster-id = "<CLUSTER-ID>"
    cluster-distribution = "<CLUSTER-DISTRIBUTION>"

    [VirtualCenter "<VCENTER-ADDRESS>"]
    insecure-flag = "false"
    user = "<USERNAME>"
    password = "<PASSWORD>"
    port = "<PORT>"
    datacenters = "<DATACENTER>"

controlPlane:
  nodeSets:
    - name: cp
      replicas: 3
      operatingSystem: ubuntu
      ssh:
        publicKeys:
          - ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAA...
        username: ubuntu
      cloudProviderSpec:
        templateVMName: ubuntu-24.04-template
        datacenter: dc-1
        cluster: cluster-1
        folder: /dc-1/vm/kubeone
        resourcePool: kubeone
        datastore: datastore-1
        networks:
          - VM Network
        cpus: 2
        memoryMB: 4096
        diskSizeGB: 50
        allowInsecure: false
        vmAntiAffinity: true
```

VM names are `<CLUSTER_NAME>-<NODESET_NAME>-<REPLICA_INDEX>` and are created in
`folder`. KubeOne uses these names to find the VMs on every run, so don't
rename the VMs, the cluster or the nodeSets.

`cloudProviderSpec` is the machine-controller vSphere spec. KubeOne validates:

| Field | Required | Description |
|-------|----------|-------------|
| `templateVMName` | yes | Template to clone the VMs from |
| `datacenter` | yes | Datacenter to create the VMs in |
| `datastore` / `datastoreCluster` | one of | Where to store the VM disks |
| `username` / `password` | forbidden | Use the credentials described below |

`vmAntiAffinity` creates a DRS anti-affinity rule and needs `cluster` to be set.

## API Endpoint

KubeOne doesn't manage a VIP or load balancer for vSphere. `apiEndpoint.host`
is **required** when `controlPlane.nodeSets` is used. Common options:

- An external load balancer (e.g. HAProxy, F5, NSX) forwarding TCP 6443 to the
  control-plane VMs.
- A DNS name with A records for the control-plane VM addresses (use DHCP
  reservations so the addresses are known in advance).

The endpoint must resolve and forward to the first control-plane VM before
`kubeone apply` initializes the cluster.

## Without Managed Control Plane

If you prefer to manage control-plane VMs externally (e.g., via Terraform, see
`examples/terraform/vsphere`), omit `controlPlane.nodeSets` and provide
`controlPlane.hosts` instead.

## Reset

`kubeone reset --destroy-control-plane` powers off and deletes the
control-plane VMs, **including all disks attached to them**.

## Credentials

KubeOne reads the vSphere credentials from the environment or the credentials
file:

| Variable | Description |
|----------|-------------|
| `VSPHERE_SERVER` | vCenter address, without scheme |
| `VSPHERE_USER` | vCenter username |
| `VSPHERE_PASSWORD` | vCenter password |
