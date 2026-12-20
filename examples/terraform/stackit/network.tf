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

resource "stackit_network" "network" {
  project_id       = var.project_id
  name             = "${var.cluster_name}-cluster"
  ipv4_prefix      = var.subnet_cidr
  ipv4_nameservers = var.subnet_dns_servers
  labels           = local.labels
}
