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

# Egress traffic is allowed by default. The STACKIT load balancers, including
# the ones created by the cloud controller manager, add the rules for their
# targets themselves.
resource "stackit_security_group" "securitygroup" {
  project_id  = var.project_id
  name        = "${var.cluster_name}-cluster"
  description = "Security group for the KubeOne Kubernetes cluster ${var.cluster_name}"
  stateful    = true
  labels      = local.labels
}

# Traffic between the nodes (etcd, kubelet, CNI, ...) isn't allowed by default.
resource "stackit_security_group_rule" "internal" {
  project_id               = var.project_id
  security_group_id        = stackit_security_group.securitygroup.security_group_id
  description              = "Allow all traffic between the cluster nodes"
  direction                = "ingress"
  ether_type               = "IPv4"
  remote_security_group_id = stackit_security_group.securitygroup.security_group_id
}

resource "stackit_security_group_rule" "ssh" {
  project_id        = var.project_id
  security_group_id = stackit_security_group.securitygroup.security_group_id
  description       = "Allow SSH"
  direction         = "ingress"
  ether_type        = "IPv4"
  ip_range          = "0.0.0.0/0"

  protocol = {
    name = "tcp"
  }

  port_range = {
    min = 22
    max = 22
  }
}

resource "stackit_security_group_rule" "nodeports" {
  project_id        = var.project_id
  security_group_id = stackit_security_group.securitygroup.security_group_id
  description       = "Allow NodePorts"
  direction         = "ingress"
  ether_type        = "IPv4"
  ip_range          = "0.0.0.0/0"

  protocol = {
    name = "tcp"
  }

  port_range = {
    min = 30000
    max = 32767
  }
}
