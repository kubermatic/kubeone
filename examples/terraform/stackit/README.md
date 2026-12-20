# STACKIT Quickstart Terraform configs

The STACKIT Quickstart Terraform configs can be used to create the needed
infrastructure for a Kubernetes HA cluster. Check out the following
[Creating Infrastructure guide][docs-infrastructure] to learn more about how to
use the configs and how to provision a Kubernetes cluster using KubeOne.

machine-controller doesn't support STACKIT yet, so these configs create no
worker nodes. `kubeone init` disables machine-controller and
operating-system-manager in `kubeone.yaml`. In a manifest written by hand, the
validation rejects stackit clusters without:

```yaml
machineController:
  deploy: false
operatingSystemManager:
  deploy: false
```

Workloads run on the control plane nodes after removing their taint:

```sh
kubectl taint nodes --all node-role.kubernetes.io/control-plane-
kubectl label nodes --all node.kubernetes.io/exclude-from-external-load-balancers-
```

The second command lets the cloud controller manager add the nodes as targets of
`LoadBalancer` services. Worker nodes created outside of these configs can be
added as `staticWorkers` in `kubeone.yaml`. See
[docs/stackit.md](../../../docs/stackit.md) for details.

## Bastion Host

By default, no bastion host is created and KubeOne connects to the private
addresses of the nodes directly. Run KubeOne from a host that can reach the
cluster network, e.g. a jumphost in a network routed to it. With
`enable_bastion_host = true`, a bastion host with a public IP is created and
KubeOne connects through it.

## Operating System

`os` (`ubuntu`, `rockylinux` or `flatcar`) selects the newest image whose name
matches `image_references`, and the SSH user. `image_id` and `ssh_username`
override them. There is no public Flatcar image on STACKIT, so `os = "flatcar"`
needs a Flatcar image shared with the organization, or `image_id`.

KubeOne doesn't disable the automatic Flatcar updates, which reboot the nodes.
`disable_auto_update = true` disables them through Ignition user data, which is
only read when a server boots for the first time, so set it before creating the
servers. Worker nodes created outside of these configs need the same, e.g.:

```sh
sudo systemctl mask --now update-engine locksmithd
```

All resources that support labels get `kubeone_cluster_name = <cluster_name>`.

## Usage

Generate the Terraform configs and the KubeOneCluster manifest:

```sh
kubeone init --provider stackit --cluster-name demo --path ./demo
cd demo
```

Set `project_id` in `terraform.tfvars`. Terraform authenticates with a STACKIT
service account key:

```sh
export STACKIT_SERVICE_ACCOUNT_KEY_PATH=/path/to/sa_key.json
terraform init
terraform apply
terraform output -json > tf.json
```

Replace the placeholder `cloudConfig` in `kubeone.yaml` with the output of:

```sh
terraform output -raw stackit_cloud_config
```

The cloud controller manager and the CSI driver use the same service account
key:

```sh
export STACKIT_SERVICE_ACCOUNT_KEY="$(cat "$STACKIT_SERVICE_ACCOUNT_KEY_PATH")"
kubeone apply -m kubeone.yaml -t tf.json
```

Instead of the manifest, the `cloudConfig` can also be put into a credentials
file passed with `-c`.

Before running `terraform destroy`, run `kubeone reset` to remove the load
balancers and volumes created by the cluster.

## Kubernetes API Server Load Balancing

The kube-apiserver is exposed through a STACKIT load balancer. Access can be
restricted with `apiserver_allowed_ip_ranges`. See the
[Terraform loadbalancers in examples document][docs-tf-loadbalancer].

[docs-infrastructure]: https://docs.kubermatic.com/kubeone/main/guides/using-terraform-configs/
[docs-tf-loadbalancer]: https://docs.kubermatic.com/kubeone/main/examples/ha-load-balancing/
## Requirements

| Name | Version |
|------|---------|
| <a name="requirement_terraform"></a> [terraform](#requirement\_terraform) | >= 1.0.0 |
| <a name="requirement_stackit"></a> [stackit](#requirement\_stackit) | ~> 0.124 |

## Providers

| Name | Version |
|------|---------|
| <a name="provider_stackit"></a> [stackit](#provider\_stackit) | ~> 0.124 |

## Modules

No modules.

## Resources

| Name | Type |
|------|------|
| [stackit_affinity_group.control_plane](https://registry.terraform.io/providers/stackitcloud/stackit/latest/docs/resources/affinity_group) | resource |
| [stackit_key_pair.deployer](https://registry.terraform.io/providers/stackitcloud/stackit/latest/docs/resources/key_pair) | resource |
| [stackit_loadbalancer.kube_apiserver](https://registry.terraform.io/providers/stackitcloud/stackit/latest/docs/resources/loadbalancer) | resource |
| [stackit_network.network](https://registry.terraform.io/providers/stackitcloud/stackit/latest/docs/resources/network) | resource |
| [stackit_network_interface.bastion](https://registry.terraform.io/providers/stackitcloud/stackit/latest/docs/resources/network_interface) | resource |
| [stackit_network_interface.control_plane](https://registry.terraform.io/providers/stackitcloud/stackit/latest/docs/resources/network_interface) | resource |
| [stackit_public_ip.bastion](https://registry.terraform.io/providers/stackitcloud/stackit/latest/docs/resources/public_ip) | resource |
| [stackit_public_ip.kube_apiserver](https://registry.terraform.io/providers/stackitcloud/stackit/latest/docs/resources/public_ip) | resource |
| [stackit_security_group.securitygroup](https://registry.terraform.io/providers/stackitcloud/stackit/latest/docs/resources/security_group) | resource |
| [stackit_security_group_rule.internal](https://registry.terraform.io/providers/stackitcloud/stackit/latest/docs/resources/security_group_rule) | resource |
| [stackit_security_group_rule.nodeports](https://registry.terraform.io/providers/stackitcloud/stackit/latest/docs/resources/security_group_rule) | resource |
| [stackit_security_group_rule.ssh](https://registry.terraform.io/providers/stackitcloud/stackit/latest/docs/resources/security_group_rule) | resource |
| [stackit_server.bastion](https://registry.terraform.io/providers/stackitcloud/stackit/latest/docs/resources/server) | resource |
| [stackit_server.control_plane](https://registry.terraform.io/providers/stackitcloud/stackit/latest/docs/resources/server) | resource |
| [stackit_image_v2.image](https://registry.terraform.io/providers/stackitcloud/stackit/latest/docs/data-sources/image_v2) | data source |

## Inputs

| Name | Description | Type | Default | Required |
|------|-------------|------|---------|:--------:|
| <a name="input_apiserver_allowed_ip_ranges"></a> [apiserver\_allowed\_ip\_ranges](#input\_apiserver\_allowed\_ip\_ranges) | IP ranges allowed to access the kube-apiserver load balancer | `list(string)` | <pre>[<br>  "0.0.0.0/0"<br>]</pre> | no |
| <a name="input_apiserver_alternative_names"></a> [apiserver\_alternative\_names](#input\_apiserver\_alternative\_names) | subject alternative names for the API Server signing cert. | `list(string)` | `[]` | no |
| <a name="input_availability_zone"></a> [availability\_zone](#input\_availability\_zone) | STACKIT availability zone for all servers | `string` | `"eu01-1"` | no |
| <a name="input_bastion_host_key"></a> [bastion\_host\_key](#input\_bastion\_host\_key) | Bastion SSH host public key | `string` | `null` | no |
| <a name="input_bastion_machine_type"></a> [bastion\_machine\_type](#input\_bastion\_machine\_type) | STACKIT machine type for the bastion host | `string` | `"g2i.1"` | no |
| <a name="input_bastion_port"></a> [bastion\_port](#input\_bastion\_port) | Bastion SSH port | `number` | `22` | no |
| <a name="input_bastion_user"></a> [bastion\_user](#input\_bastion\_user) | Bastion SSH username, empty (default) uses the SSH user | `string` | `""` | no |
| <a name="input_boot_volume_size"></a> [boot\_volume\_size](#input\_boot\_volume\_size) | Size of the boot volume of all servers in GB | `number` | `50` | no |
| <a name="input_cluster_name"></a> [cluster\_name](#input\_cluster\_name) | Name of the cluster | `string` | n/a | yes |
| <a name="input_control_plane_affinity_group_policy"></a> [control\_plane\_affinity\_group\_policy](#input\_control\_plane\_affinity\_group\_policy) | Affinity group policy for the control plane nodes: hard-affinity, hard-anti-affinity,<br>soft-affinity or soft-anti-affinity. Empty (default) disables the affinity group.<br>soft-anti-affinity is recommended: it spreads nodes across compute nodes when<br>possible, without failing when it isn't.<br>Changing this on an existing cluster recreates all control plane VMs! | `string` | `""` | no |
| <a name="input_control_plane_machine_type"></a> [control\_plane\_machine\_type](#input\_control\_plane\_machine\_type) | STACKIT machine type for the control plane nodes | `string` | `"g2i.2"` | no |
| <a name="input_control_plane_vm_count"></a> [control\_plane\_vm\_count](#input\_control\_plane\_vm\_count) | number of control plane instances | `number` | `3` | no |
| <a name="input_disable_auto_update"></a> [disable\_auto\_update](#input\_disable\_auto\_update) | Disable automatic Flatcar updates (and reboots) via Ignition user data. Only for Flatcar images | `bool` | `false` | no |
| <a name="input_enable_bastion_host"></a> [enable\_bastion\_host](#input\_enable\_bastion\_host) | Create a bastion host with a public IP. Without it (default), KubeOne connects to the private addresses of the nodes directly, so it must run in a network that can reach them | `bool` | `false` | no |
| <a name="input_image_id"></a> [image\_id](#input\_image\_id) | ID of the image to use for all servers (see `stackit image list`). Empty (default) selects the image by os | `string` | `""` | no |
| <a name="input_image_references"></a> [image\_references](#input\_image\_references) | Image name regex and SSH user per operating system. There is no public Flatcar image, the regex matches images shared with the organization | <pre>map(object({<br>    image_name_regex = string<br>    ssh_username     = string<br>  }))</pre> | <pre>{<br>  "flatcar": {<br>    "image_name_regex": "^flatcar-stable-",<br>    "ssh_username": "core"<br>  },<br>  "rockylinux": {<br>    "image_name_regex": "^Rocky Linux 9$",<br>    "ssh_username": "rocky"<br>  },<br>  "ubuntu": {<br>    "image_name_regex": "^Ubuntu 24\\.04$",<br>    "ssh_username": "ubuntu"<br>  }<br>}</pre> | no |
| <a name="input_os"></a> [os](#input\_os) | Operating system, used to select the image (unless image\_id is set) and the SSH user (unless ssh\_username is set) | `string` | `"ubuntu"` | no |
| <a name="input_project_id"></a> [project\_id](#input\_project\_id) | STACKIT project ID | `string` | n/a | yes |
| <a name="input_region"></a> [region](#input\_region) | STACKIT region, also used as global.region in the cloudConfig | `string` | `"eu01"` | no |
| <a name="input_ssh_agent_socket"></a> [ssh\_agent\_socket](#input\_ssh\_agent\_socket) | SSH Agent socket, default to grab from $SSH\_AUTH\_SOCK | `string` | `"env:SSH_AUTH_SOCK"` | no |
| <a name="input_ssh_hosts_keys"></a> [ssh\_hosts\_keys](#input\_ssh\_hosts\_keys) | A list of SSH hosts public keys to verify | `list(string)` | `null` | no |
| <a name="input_ssh_port"></a> [ssh\_port](#input\_ssh\_port) | SSH port to be used to provision instances | `number` | `22` | no |
| <a name="input_ssh_private_key_file"></a> [ssh\_private\_key\_file](#input\_ssh\_private\_key\_file) | SSH private key file used to access instances | `string` | `""` | no |
| <a name="input_ssh_public_key_file"></a> [ssh\_public\_key\_file](#input\_ssh\_public\_key\_file) | SSH public key file | `string` | `"~/.ssh/id_rsa.pub"` | no |
| <a name="input_ssh_username"></a> [ssh\_username](#input\_ssh\_username) | SSH user, used only in output, empty (default) derives it from os | `string` | `""` | no |
| <a name="input_subnet_cidr"></a> [subnet\_cidr](#input\_subnet\_cidr) | STACKIT network IPv4 prefix | `string` | `"192.168.1.0/24"` | no |
| <a name="input_subnet_dns_servers"></a> [subnet\_dns\_servers](#input\_subnet\_dns\_servers) | n/a | `list(string)` | <pre>[<br>  "8.8.8.8",<br>  "8.8.4.4"<br>]</pre> | no |

## Outputs

| Name | Description |
|------|-------------|
| <a name="output_kubeone_api"></a> [kubeone\_api](#output\_kubeone\_api) | kube-apiserver LB endpoint |
| <a name="output_kubeone_hosts"></a> [kubeone\_hosts](#output\_kubeone\_hosts) | Control plane endpoints to SSH to |
| <a name="output_ssh_commands"></a> [ssh\_commands](#output\_ssh\_commands) | n/a |
| <a name="output_stackit_cloud_config"></a> [stackit\_cloud\_config](#output\_stackit\_cloud\_config) | cloudConfig for the STACKIT cloud controller manager and CSI driver |
