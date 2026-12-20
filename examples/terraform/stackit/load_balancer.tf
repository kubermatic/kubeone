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

resource "stackit_public_ip" "kube_apiserver" {
  project_id = var.project_id
  labels     = local.labels

  # the load balancer associates the public IP itself
  lifecycle {
    ignore_changes = [network_interface_id]
  }
}

resource "stackit_loadbalancer" "kube_apiserver" {
  project_id       = var.project_id
  name             = "${var.cluster_name}-kube-apiserver"
  external_address = stackit_public_ip.kube_apiserver.ip
  labels           = local.labels

  networks = [
    {
      network_id = stackit_network.network.network_id
      role       = "ROLE_LISTENERS_AND_TARGETS"
    }
  ]

  listeners = [
    {
      display_name = "kube-apiserver"
      port         = 6443
      protocol     = "PROTOCOL_TCP"
      target_pool  = "kube-apiservers"
    }
  ]

  target_pools = [
    {
      name        = "kube-apiservers"
      target_port = 6443
      targets = [
        for i, server in stackit_server.control_plane : {
          display_name = server.name
          ip           = stackit_network_interface.control_plane[i].ipv4
        }
      ]
      active_health_check = {
        healthy_threshold   = 1
        unhealthy_threshold = 3
        interval            = "10s"
        interval_jitter     = "3s"
        timeout             = "5s"
      }
    }
  ]

  options = {
    acl = var.apiserver_allowed_ip_ranges
  }
}
