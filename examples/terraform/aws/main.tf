/*
Copyright 2019 The KubeOne Authors.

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

provider "aws" {
  region = var.aws_region
}

locals {
  kube_cluster_tag      = "kubernetes.io/cluster/${var.cluster_name}"
  ami                   = var.ami == "" ? data.aws_ami.ami.id : var.ami
  zoneA                 = data.aws_availability_zones.available.names[0]
  zoneB                 = data.aws_availability_zones.available.names[1]
  zoneC                 = data.aws_availability_zones.available.names[2]
  vpc_mask              = parseint(split("/", data.aws_vpc.selected.cidr_block)[1], 10)
  subnet_total          = pow(2, var.subnets_cidr - local.vpc_mask)
  subnet_newbits        = var.subnets_cidr - (32 - local.vpc_mask)
  worker_os             = var.worker_os == "" ? var.ami_filters[var.os].worker_os : var.worker_os
  worker_deploy_ssh_key = var.worker_deploy_ssh_key ? [aws_key_pair.deployer.public_key] : []
  ssh_username          = var.ssh_username == "" ? var.ami_filters[var.os].ssh_username : var.ssh_username
  bastion_user          = var.bastion_user == "" ? var.ami_filters[var.os].ssh_username : var.bastion_user
  loadbalancer_count    = var.disable_kubeapi_loadbalancer ? 0 : 1

  # IPv6-only mode: machines live in IPv6-only subnets, while the bastion, the kube-apiserver NLB and the NAT64
  # gateway live in dual-stack "edge" subnets (all of them require IPv4 addresses).
  ipv6_only  = var.ip_family == "IPv6"
  ipv6_count = local.ipv6_only ? 1 : 0
  elb_count  = local.ipv6_only ? 0 : local.loadbalancer_count
  nlb_count  = local.ipv6_only ? local.loadbalancer_count : 0

  # Every IPv6 subnet is a /64
  vpc_ipv6_cidr       = try([for assoc in data.aws_vpc.selected.ipv6_cidr_block_associations : assoc.ipv6_cidr_block if assoc.state == "associated"][0], "")
  ipv6_vpc_mask       = local.ipv6_only ? try(parseint(split("/", local.vpc_ipv6_cidr)[1], 10), 56) : 0
  ipv6_subnet_newbits = 64 - local.ipv6_vpc_mask
  ipv6_subnet_total   = local.ipv6_only ? pow(2, local.ipv6_subnet_newbits) : 1

  kubeapi_endpoint = (
    var.disable_kubeapi_loadbalancer ? (
      local.ipv6_only ? aws_instance.control_plane[0].ipv6_addresses[0] : aws_instance.control_plane[0].private_ip
      ) : (
      local.ipv6_only ? aws_lb.control_plane[0].dns_name : aws_elb.control_plane[0].dns_name
    )
  )

  # Addresses used by KubeOne to SSH (through the bastion) to the machines
  control_plane_addresses  = [for vm in aws_instance.control_plane : local.ipv6_only ? vm.ipv6_addresses[0] : vm.private_ip]
  static_workers_addresses = [for vm in aws_instance.static_workers1 : local.ipv6_only ? vm.ipv6_addresses[0] : vm.private_ip]

  initial_machinedeployment_spotinstances = var.initial_machinedeployment_spotinstances_max_price > 0

  cluster_autoscaler_min_replicas = var.cluster_autoscaler_min_replicas > 0 ? var.cluster_autoscaler_min_replicas : var.initial_machinedeployment_replicas
  cluster_autoscaler_max_replicas = var.cluster_autoscaler_max_replicas > 0 ? var.cluster_autoscaler_max_replicas : var.initial_machinedeployment_replicas

  subnets = {
    (local.zoneA) = length(aws_subnet.public.*.id) > 0 ? aws_subnet.public[0].id : ""
    (local.zoneB) = length(aws_subnet.public.*.id) > 0 ? aws_subnet.public[1].id : ""
    (local.zoneC) = length(aws_subnet.public.*.id) > 0 ? aws_subnet.public[2].id : ""
  }
}

################################# DATA SOURCES #################################

data "aws_availability_zones" "available" {
  state = "available"
}

data "aws_ami" "ami" {
  most_recent = true
  owners      = var.ami_filters[var.os].owners

  filter {
    name   = "name"
    values = var.ami_filters[var.os].image_name
  }

  filter {
    name   = "virtualization-type"
    values = ["hvm"]
  }

  filter {
    name   = "architecture"
    values = [var.ami_architecture]
  }
}

data "aws_vpc" "selected" {
  id = var.vpc_id == "default" ? aws_default_vpc.default.id : var.vpc_id
}

data "aws_internet_gateway" "default" {
  filter {
    name   = "attachment.vpc-id"
    values = [data.aws_vpc.selected.id]
  }
}

resource "aws_default_vpc" "default" {
  # request an Amazon-provided IPv6 CIDR block for the default VPC in IPv6 mode, leave it untouched otherwise
  assign_generated_ipv6_cidr_block = local.ipv6_only && var.vpc_id == "default" ? true : null
}

resource "random_integer" "cidr_block" {
  min = 0
  max = local.subnet_total - 1
}

resource "random_integer" "ipv6_cidr_block" {
  count = local.ipv6_count

  min = 0
  max = local.ipv6_subnet_total - 1
}

############################### NETWORKING SETUP ###############################

resource "aws_subnet" "public" {
  count                   = 3
  availability_zone       = data.aws_availability_zones.available.names[count.index]
  map_public_ip_on_launch = local.ipv6_only ? false : true
  vpc_id                  = data.aws_vpc.selected.id

  cidr_block = local.ipv6_only ? null : cidrsubnet(
    data.aws_vpc.selected.cidr_block,
    local.subnet_newbits,
    (random_integer.cidr_block.result + count.index) % local.subnet_total,
  )

  # IPv6-only subnet settings, all left unset in IPv4 mode
  ipv6_native = local.ipv6_only ? true : null
  ipv6_cidr_block = local.ipv6_only ? cidrsubnet(
    local.vpc_ipv6_cidr,
    local.ipv6_subnet_newbits,
    (random_integer.ipv6_cidr_block[0].result + count.index) % local.ipv6_subnet_total,
  ) : null
  assign_ipv6_address_on_creation                = local.ipv6_only ? true : null
  enable_dns64                                   = local.ipv6_only ? true : null
  enable_resource_name_dns_aaaa_record_on_launch = local.ipv6_only ? true : null
  private_dns_hostname_type_on_launch            = local.ipv6_only ? "resource-name" : null

  tags = tomap({
    "Name"                   = "${var.cluster_name}-${data.aws_availability_zones.available.names[count.index]}",
    "Cluster"                = var.cluster_name,
    (local.kube_cluster_tag) = "shared",
  })

  lifecycle {
    precondition {
      condition     = !local.ipv6_only || local.vpc_ipv6_cidr != ""
      error_message = "ip_family = \"IPv6\" requires a VPC with an IPv6 CIDR block associated."
    }
  }
}

# Dual-stack subnets (IPv6 mode only) for things that can't run in IPv6-only subnets: the bastion (to stay
# reachable over IPv4), the kube-apiserver NLB and the NAT gateway used for NAT64.
resource "aws_subnet" "edge" {
  count                   = local.ipv6_only ? 3 : 0
  availability_zone       = data.aws_availability_zones.available.names[count.index]
  map_public_ip_on_launch = true
  vpc_id                  = data.aws_vpc.selected.id

  cidr_block = cidrsubnet(
    data.aws_vpc.selected.cidr_block,
    local.subnet_newbits,
    (random_integer.cidr_block.result + count.index) % local.subnet_total,
  )

  ipv6_cidr_block = cidrsubnet(
    local.vpc_ipv6_cidr,
    local.ipv6_subnet_newbits,
    (random_integer.ipv6_cidr_block[0].result + 3 + count.index) % local.ipv6_subnet_total,
  )

  assign_ipv6_address_on_creation = true

  tags = tomap({
    "Name"                   = "${var.cluster_name}-edge-${data.aws_availability_zones.available.names[count.index]}",
    "Cluster"                = var.cluster_name,
    (local.kube_cluster_tag) = "shared",
    # subnet discovery of the AWS Load Balancer Controller for internet-facing load balancers
    "kubernetes.io/role/elb" = "1",
  })
}

# NAT64: lets IPv6-only machines reach IPv4-only endpoints (e.g. github.com, AWS API endpoints), together with DNS64
# enabled on the IPv6-only subnets.
resource "aws_eip" "nat64" {
  count  = local.ipv6_count
  domain = "vpc"

  tags = tomap({
    "Name"    = "${var.cluster_name}-nat64",
    "Cluster" = var.cluster_name,
  })
}

resource "aws_nat_gateway" "nat64" {
  count         = local.ipv6_count
  allocation_id = aws_eip.nat64[0].id
  subnet_id     = aws_subnet.edge[0].id

  tags = tomap({
    "Name"    = "${var.cluster_name}-nat64",
    "Cluster" = var.cluster_name,
  })
}

resource "aws_route_table" "ipv6" {
  count  = local.ipv6_count
  vpc_id = data.aws_vpc.selected.id

  route {
    cidr_block = "0.0.0.0/0"
    gateway_id = data.aws_internet_gateway.default.id
  }

  route {
    ipv6_cidr_block = "::/0"
    gateway_id      = data.aws_internet_gateway.default.id
  }

  route {
    ipv6_cidr_block = "64:ff9b::/96"
    nat_gateway_id  = aws_nat_gateway.nat64[0].id
  }

  tags = tomap({
    "Name"    = "${var.cluster_name}-ipv6",
    "Cluster" = var.cluster_name,
  })
}

resource "aws_route_table_association" "public" {
  count          = local.ipv6_only ? 3 : 0
  subnet_id      = aws_subnet.public[count.index].id
  route_table_id = aws_route_table.ipv6[0].id
}

resource "aws_route_table_association" "edge" {
  count          = local.ipv6_only ? 3 : 0
  subnet_id      = aws_subnet.edge[count.index].id
  route_table_id = aws_route_table.ipv6[0].id
}

################################### FIREWALL ###################################

resource "aws_security_group" "common" {
  name        = "${var.cluster_name}-common"
  description = "cluster common rules"
  vpc_id      = data.aws_vpc.selected.id

  tags = tomap({
    "Cluster"                = var.cluster_name,
    (local.kube_cluster_tag) = "shared",
  })
}

resource "aws_security_group_rule" "ingress_self_allow_all" {
  type              = "ingress"
  security_group_id = aws_security_group.common.id

  description = "allow all incoming traffic from members of this group"
  from_port   = 0
  to_port     = 0
  protocol    = "-1"
  self        = true
}

resource "aws_security_group_rule" "egress_allow_all" {
  type              = "egress"
  security_group_id = aws_security_group.common.id

  description      = "allow all outgoing traffic"
  from_port        = 0
  to_port          = 0
  protocol         = "-1"
  cidr_blocks      = ["0.0.0.0/0"]
  ipv6_cidr_blocks = local.ipv6_only ? ["::/0"] : null
}

resource "aws_security_group_rule" "nodeports" {
  type              = "ingress"
  security_group_id = aws_security_group.common.id

  description      = "open nodeports"
  from_port        = 30000
  to_port          = 32767
  protocol         = "tcp"
  cidr_blocks      = ["0.0.0.0/0"]
  ipv6_cidr_blocks = local.ipv6_only ? ["::/0"] : null
}

resource "aws_security_group" "elb" {
  name        = "${var.cluster_name}-api-lb"
  description = "kube-api firewall"
  vpc_id      = data.aws_vpc.selected.id

  egress {
    description      = "allow all outgoing traffic"
    from_port        = 0
    to_port          = 0
    protocol         = "-1"
    cidr_blocks      = ["0.0.0.0/0"]
    ipv6_cidr_blocks = local.ipv6_only ? ["::/0"] : null
  }

  ingress {
    description      = "allow anyone to connect to tcp/6443"
    from_port        = 6443
    to_port          = 6443
    protocol         = "tcp"
    cidr_blocks      = ["0.0.0.0/0"]
    ipv6_cidr_blocks = local.ipv6_only ? ["::/0"] : null
  }

  tags = tomap({
    "Cluster" = var.cluster_name,
  })
}

resource "aws_security_group" "ssh" {
  name        = "${var.cluster_name}-ssh"
  description = "ssh access"
  vpc_id      = data.aws_vpc.selected.id

  ingress {
    description      = "allow incoming SSH"
    from_port        = var.ssh_port
    to_port          = var.ssh_port
    protocol         = "tcp"
    cidr_blocks      = ["0.0.0.0/0"]
    ipv6_cidr_blocks = local.ipv6_only ? ["::/0"] : null
  }

  tags = tomap({
    "Cluster" = var.cluster_name,
  })
}

################################## KUBE-API LB #################################

# classic ELB, used in IPv4 mode
resource "aws_elb" "control_plane" {
  count = local.elb_count

  name            = "${var.cluster_name}-api-lb"
  internal        = var.internal_api_lb
  subnets         = aws_subnet.public.*.id
  security_groups = [aws_security_group.elb.id, aws_security_group.common.id]
  instances       = aws_instance.control_plane.*.id
  idle_timeout    = 600

  listener {
    instance_port     = 6443
    instance_protocol = "tcp"
    lb_port           = 6443
    lb_protocol       = "tcp"
  }

  health_check {
    healthy_threshold   = 2
    unhealthy_threshold = 2
    timeout             = 3
    target              = "HTTPS:6443/healthz"
    interval            = 30
  }

  tags = tomap({
    "Cluster"                = var.cluster_name,
    (local.kube_cluster_tag) = "shared",
  })
}

# dual-stack Network Load Balancer with IPv6 targets, used in IPv6 mode (classic ELB doesn't support IPv6)
resource "aws_lb" "control_plane" {
  count = local.nlb_count

  name                             = "${var.cluster_name}-api-lb"
  internal                         = var.internal_api_lb
  load_balancer_type               = "network"
  ip_address_type                  = "dualstack"
  subnets                          = aws_subnet.edge.*.id
  security_groups                  = [aws_security_group.elb.id, aws_security_group.common.id]
  enable_cross_zone_load_balancing = true

  tags = tomap({
    "Cluster"                = var.cluster_name,
    (local.kube_cluster_tag) = "shared",
  })
}

resource "aws_lb_target_group" "control_plane" {
  count = local.nlb_count

  name            = "${var.cluster_name}-api-tg"
  port            = 6443
  protocol        = "TCP"
  target_type     = "ip"
  ip_address_type = "ipv6"
  vpc_id          = data.aws_vpc.selected.id

  health_check {
    protocol            = "HTTPS"
    port                = "6443"
    path                = "/healthz"
    healthy_threshold   = 2
    unhealthy_threshold = 2
    interval            = 30
  }

  tags = tomap({
    "Cluster" = var.cluster_name,
  })
}

resource "aws_lb_listener" "control_plane" {
  count = local.nlb_count

  load_balancer_arn = aws_lb.control_plane[0].arn
  port              = 6443
  protocol          = "TCP"

  default_action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.control_plane[0].arn
  }
}

resource "aws_lb_target_group_attachment" "control_plane" {
  count = local.nlb_count > 0 ? var.control_plane_vm_count : 0

  target_group_arn = aws_lb_target_group.control_plane[0].arn
  target_id        = aws_instance.control_plane[count.index].ipv6_addresses[0]
  port             = 6443
}

#################################### SSH KEY ###################################
resource "aws_key_pair" "deployer" {
  key_name   = "${var.cluster_name}-deployer-key"
  public_key = file(var.ssh_public_key_file)
}

##################################### IAM ######################################
resource "aws_iam_role" "role" {
  name = "${var.cluster_name}-host"

  assume_role_policy = jsonencode({
    Version = "2012-10-17",
    Statement = [
      {
        Effect = "Allow",
        Principal = {
          Service = "ec2.amazonaws.com"
        },
        Action = "sts:AssumeRole"
      }
    ]
  })
}

resource "aws_iam_instance_profile" "profile" {
  name = "${var.cluster_name}-host"
  role = aws_iam_role.role.name
}

resource "aws_iam_role_policy" "policy" {
  name = "${var.cluster_name}-host"
  role = aws_iam_role.role.id

  policy = jsonencode({
    Version = "2012-10-17",
    Statement = [
      {
        Effect   = "Allow",
        Action   = ["ec2:*"],
        Resource = ["*"]
      },
      {
        Effect   = "Allow",
        Action   = ["elasticloadbalancing:*"],
        Resource = ["*"]
      }
    ]
  })
}

############################ CONTROL PLANE INSTANCES ###########################

resource "aws_instance" "control_plane" {
  count                  = var.control_plane_vm_count
  instance_type          = var.control_plane_type
  iam_instance_profile   = aws_iam_instance_profile.profile.name
  ami                    = local.ami
  key_name               = aws_key_pair.deployer.key_name
  vpc_security_group_ids = [aws_security_group.common.id]
  availability_zone      = data.aws_availability_zones.available.names[count.index]
  subnet_id              = local.subnets[data.aws_availability_zones.available.names[count.index]]
  ebs_optimized          = true

  root_block_device {
    volume_type = "gp2"
    volume_size = var.control_plane_volume_size
  }

  metadata_options {
    http_endpoint               = "enabled"
    http_put_response_hop_limit = var.control_plane_http_put_max_hops
    http_protocol_ipv6          = local.ipv6_only ? "enabled" : null
  }

  # NLB target groups with IPv6 targets accept instances (registered by the AWS Load Balancer Controller) only if they
  # have a primary IPv6 address
  enable_primary_ipv6 = local.ipv6_only ? true : null

  user_data = var.disable_auto_update ? file("./userdata_flatcar_upgrades.json") : null

  tags = tomap({
    "Name"                   = "${var.cluster_name}-cp-${count.index + 1}",
    (local.kube_cluster_tag) = "shared",
  })
}

resource "aws_instance" "static_workers1" {
  count                  = var.static_workers_count
  instance_type          = var.worker_type
  iam_instance_profile   = aws_iam_instance_profile.profile.name
  ami                    = local.ami
  key_name               = aws_key_pair.deployer.key_name
  vpc_security_group_ids = [aws_security_group.common.id]
  availability_zone      = data.aws_availability_zones.available.names[count.index % length(data.aws_availability_zones.available.names)]
  subnet_id              = local.subnets[data.aws_availability_zones.available.names[count.index % length(data.aws_availability_zones.available.names)]]
  ebs_optimized          = true

  root_block_device {
    volume_type = "gp2"
    volume_size = 50
  }

  metadata_options {
    http_endpoint               = "enabled"
    http_put_response_hop_limit = var.static_workers_http_put_max_hops
    http_protocol_ipv6          = local.ipv6_only ? "enabled" : null
  }

  # NLB target groups with IPv6 targets accept instances (registered by the AWS Load Balancer Controller) only if they
  # have a primary IPv6 address
  enable_primary_ipv6 = local.ipv6_only ? true : null

  user_data = var.disable_auto_update ? file("./userdata_flatcar_upgrades.json") : null

  tags = tomap({
    "Name"                   = "${var.cluster_name}-workers1-${count.index + 1}",
    (local.kube_cluster_tag) = "shared",
  })
}

#################################### BASTION ###################################

resource "aws_instance" "bastion" {
  instance_type               = var.bastion_type
  ami                         = local.ami
  key_name                    = aws_key_pair.deployer.key_name
  vpc_security_group_ids      = [aws_security_group.common.id, aws_security_group.ssh.id]
  availability_zone           = data.aws_availability_zones.available.names[0]
  subnet_id                   = local.ipv6_only ? aws_subnet.edge[0].id : local.subnets[local.zoneA]
  associate_public_ip_address = true

  root_block_device {
    volume_type = "gp2"
    volume_size = 100
  }

  user_data = var.disable_auto_update ? file("./userdata_flatcar_upgrades.json") : null

  tags = tomap({
    "Cluster"                = var.cluster_name,
    "Name"                   = "${var.cluster_name}-bastion",
    (local.kube_cluster_tag) = "shared",
  })
}
