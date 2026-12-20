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

resource "stackit_network_interface" "bastion" {
  count              = var.enable_bastion_host ? 1 : 0
  project_id         = var.project_id
  network_id         = stackit_network.network.network_id
  name               = "${var.cluster_name}-bastion"
  security_group_ids = [stackit_security_group.securitygroup.security_group_id]
  labels             = local.labels
}

resource "stackit_server" "bastion" {
  count             = var.enable_bastion_host ? 1 : 0
  project_id        = var.project_id
  name              = "${var.cluster_name}-bastion"
  machine_type      = var.bastion_machine_type
  availability_zone = var.availability_zone
  keypair_name      = stackit_key_pair.deployer.name
  user_data         = local.user_data
  labels            = local.labels

  boot_volume = {
    source_type           = "image"
    source_id             = local.image_id
    size                  = var.boot_volume_size
    delete_on_termination = true
  }

  network_interfaces = [
    stackit_network_interface.bastion[0].network_interface_id
  ]
}

resource "stackit_public_ip" "bastion" {
  count                = var.enable_bastion_host ? 1 : 0
  project_id           = var.project_id
  network_interface_id = stackit_network_interface.bastion[0].network_interface_id
  labels               = local.labels

  depends_on = [stackit_server.bastion]
}
