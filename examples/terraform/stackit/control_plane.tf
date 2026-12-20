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

resource "stackit_affinity_group" "control_plane" {
  count      = var.control_plane_affinity_group_policy != "" ? 1 : 0
  project_id = var.project_id
  name       = "${var.cluster_name}-control-plane"
  policy     = var.control_plane_affinity_group_policy
}

resource "stackit_network_interface" "control_plane" {
  count              = var.control_plane_vm_count
  project_id         = var.project_id
  network_id         = stackit_network.network.network_id
  name               = "${var.cluster_name}-cp-${count.index}"
  security_group_ids = [stackit_security_group.securitygroup.security_group_id]
  labels             = local.labels
}

# The STACKIT cloud controller manager finds the server of a Node by its name,
# so the server name is passed to KubeOne as the hostname (see output.tf).
resource "stackit_server" "control_plane" {
  count             = var.control_plane_vm_count
  project_id        = var.project_id
  name              = "${var.cluster_name}-cp-${count.index}"
  machine_type      = var.control_plane_machine_type
  availability_zone = var.availability_zone
  keypair_name      = stackit_key_pair.deployer.name
  user_data         = local.user_data
  labels            = local.labels
  affinity_group    = one(stackit_affinity_group.control_plane[*].affinity_group_id)

  boot_volume = {
    source_type           = "image"
    source_id             = local.image_id
    size                  = var.boot_volume_size
    delete_on_termination = true
  }

  network_interfaces = [
    stackit_network_interface.control_plane[count.index].network_interface_id
  ]
}
