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
  labels = {
    "kubeone_cluster_name" = var.cluster_name
  }

  image_id     = var.image_id == "" ? data.stackit_image_v2.image[0].image_id : var.image_id
  ssh_username = var.ssh_username == "" ? var.image_references[var.os].ssh_username : var.ssh_username
  bastion_user = var.bastion_user == "" ? local.ssh_username : var.bastion_user

  # Ignition config, only for Flatcar images
  user_data = var.disable_auto_update ? templatefile("./userdata_flatcar_upgrades.json", {
    ssh_key = trimspace(file(pathexpand(var.ssh_public_key_file)))
  }) : null
}

# newest image (by name, descending) matching var.os, unless var.image_id is set
data "stackit_image_v2" "image" {
  count      = var.image_id == "" ? 1 : 0
  project_id = var.project_id
  name_regex = var.image_references[var.os].image_name_regex
}

resource "stackit_key_pair" "deployer" {
  name       = "${var.cluster_name}-deployer-key"
  public_key = chomp(file(pathexpand(var.ssh_public_key_file)))
  labels     = local.labels
}
