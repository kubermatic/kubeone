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

# Cluster Variables
variable "cluster_name" {
  description = "Name of the cluster"
  type        = string

  validation {
    condition     = can(regex("^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$", var.cluster_name))
    error_message = "Value of cluster_name should be lowercase and can only contain alphanumeric characters and hyphens(-)."
  }
}

variable "apiserver_alternative_names" {
  description = "subject alternative names for the API Server signing cert."
  default     = []
  type        = list(string)
}

variable "apiserver_allowed_ip_ranges" {
  description = "IP ranges allowed to access the kube-apiserver load balancer"
  default     = ["0.0.0.0/0"]
  type        = list(string)
}

# STACKIT Variables
variable "project_id" {
  description = "STACKIT project ID"
  type        = string
}

variable "region" {
  description = "STACKIT region, also used as global.region in the cloudConfig"
  default     = "eu01"
  type        = string
}

variable "availability_zone" {
  description = "STACKIT availability zone for all servers"
  default     = "eu01-1"
  type        = string
}

variable "os" {
  description = "Operating system, used to select the image (unless image_id is set) and the SSH user (unless ssh_username is set)"
  default     = "ubuntu"
  type        = string

  validation {
    condition     = contains(["ubuntu", "rockylinux", "flatcar"], var.os)
    error_message = "Must be one of: ubuntu, rockylinux, flatcar."
  }
}

variable "image_references" {
  description = "Image name regex and SSH user per operating system. There is no public Flatcar image, the regex matches images shared with the organization"
  type = map(object({
    image_name_regex = string
    ssh_username     = string
  }))
  default = {
    ubuntu = {
      image_name_regex = "^Ubuntu 24\\.04$"
      ssh_username     = "ubuntu"
    }
    rockylinux = {
      image_name_regex = "^Rocky Linux 9$"
      ssh_username     = "rocky"
    }
    flatcar = {
      image_name_regex = "^flatcar-stable-"
      ssh_username     = "core"
    }
  }
}

variable "image_id" {
  description = "ID of the image to use for all servers (see `stackit image list`). Empty (default) selects the image by os"
  default     = ""
  type        = string
}

variable "disable_auto_update" {
  description = "Disable automatic Flatcar updates (and reboots) via Ignition user data. Only for Flatcar images"
  default     = false
  type        = bool
}

variable "boot_volume_size" {
  description = "Size of the boot volume of all servers in GB"
  default     = 50
  type        = number
}

# Network Variables
variable "subnet_cidr" {
  default     = "192.168.1.0/24"
  description = "STACKIT network IPv4 prefix"
  type        = string

  validation {
    condition     = can(cidrhost(var.subnet_cidr, 32))
    error_message = "Must be valid IPv4 CIDR."
  }
}

variable "subnet_dns_servers" {
  type    = list(string)
  default = ["8.8.8.8", "8.8.4.4"]

  validation {
    condition = alltrue([
      for a in var.subnet_dns_servers : can(regex("^(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\\.(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\\.(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\\.(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)$", a))
    ])
    error_message = "All elements must be a valid IPv4 address."
  }
}

# Controlplane Variables
variable "control_plane_vm_count" {
  description = "number of control plane instances"
  default     = 3
  type        = number
}

variable "control_plane_machine_type" {
  description = "STACKIT machine type for the control plane nodes"
  default     = "g2i.2"
  type        = string
}

variable "control_plane_affinity_group_policy" {
  description = <<-EOT
    Affinity group policy for the control plane nodes: hard-affinity, hard-anti-affinity,
    soft-affinity or soft-anti-affinity. Empty (default) disables the affinity group.
    soft-anti-affinity is recommended: it spreads nodes across compute nodes when
    possible, without failing when it isn't.
    Changing this on an existing cluster recreates all control plane VMs!
  EOT
  default     = ""
  type        = string

  validation {
    condition     = contains(["", "hard-affinity", "hard-anti-affinity", "soft-affinity", "soft-anti-affinity"], var.control_plane_affinity_group_policy)
    error_message = "Must be one of: \"\" (disabled), hard-affinity, hard-anti-affinity, soft-affinity, soft-anti-affinity."
  }
}

# Bastion Variables
variable "enable_bastion_host" {
  description = "Create a bastion host with a public IP. Without it (default), KubeOne connects to the private addresses of the nodes directly, so it must run in a network that can reach them"
  default     = false
  type        = bool
}

variable "bastion_port" {
  description = "Bastion SSH port"
  default     = 22
  type        = number
}

variable "bastion_user" {
  description = "Bastion SSH username, empty (default) uses the SSH user"
  default     = ""
  type        = string
}

variable "bastion_host_key" {
  description = "Bastion SSH host public key"
  default     = null
  type        = string
}

variable "bastion_machine_type" {
  description = "STACKIT machine type for the bastion host"
  default     = "g2i.1"
  type        = string
}

# SSH Variables
variable "ssh_private_key_file" {
  description = "SSH private key file used to access instances"
  default     = ""
  type        = string
}

variable "ssh_public_key_file" {
  description = "SSH public key file"
  default     = "~/.ssh/id_rsa.pub"
  type        = string
}

variable "ssh_hosts_keys" {
  description = "A list of SSH hosts public keys to verify"
  default     = null
  type        = list(string)
}

variable "ssh_port" {
  description = "SSH port to be used to provision instances"
  default     = 22
  type        = number
}

variable "ssh_username" {
  description = "SSH user, used only in output, empty (default) derives it from os"
  default     = ""
  type        = string
}

variable "ssh_agent_socket" {
  description = "SSH Agent socket, default to grab from $SSH_AUTH_SOCK"
  default     = "env:SSH_AUTH_SOCK"
  type        = string
}
