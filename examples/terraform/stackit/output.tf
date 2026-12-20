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

locals {
  # without a bastion host, KubeOne connects to the private addresses directly
  bastion  = var.enable_bastion_host ? stackit_public_ip.bastion[0].ip : null
  ssh_jump = var.enable_bastion_host ? "-J ${local.bastion_user}@${local.bastion} " : ""
}

output "kubeone_api" {
  description = "kube-apiserver LB endpoint"

  value = {
    endpoint                    = stackit_public_ip.kube_apiserver.ip
    apiserver_alternative_names = var.apiserver_alternative_names
  }
}

output "ssh_commands" {
  value = formatlist("ssh ${local.ssh_jump}${local.ssh_username}@%s", stackit_network_interface.control_plane[*].ipv4)
}

# The cloudConfig isn't read from the Terraform output. Put it into the
# KubeOneCluster manifest as cloudProvider.cloudConfig, or into the credentials
# file as cloudConfig.
output "stackit_cloud_config" {
  description = "cloudConfig for the STACKIT cloud controller manager and CSI driver"

  value = yamlencode({
    global = {
      projectId = var.project_id
      region    = var.region
    }
    loadBalancer = {
      networkId = stackit_network.network.network_id
    }
  })
}

output "kubeone_hosts" {
  description = "Control plane endpoints to SSH to"

  value = {
    control_plane = {
      cluster_name         = var.cluster_name
      cloud_provider       = "stackit"
      private_address      = stackit_network_interface.control_plane[*].ipv4
      hostnames            = stackit_server.control_plane[*].name
      ssh_agent_socket     = var.ssh_agent_socket
      ssh_port             = var.ssh_port
      ssh_private_key_file = var.ssh_private_key_file
      ssh_user             = local.ssh_username
      bastion              = local.bastion
      bastion_port         = var.bastion_port
      bastion_user         = local.bastion_user
      ssh_hosts_keys       = var.ssh_hosts_keys
      bastion_host_key     = var.bastion_host_key
    }
  }
}
