disable_kubeapi_loadbalancer = true
subnets_cidr                 = 27

# Use smaller ARM64 (Graviton) instances in Ireland for E2E tests
aws_region                = "eu-west-1"
ami_architecture          = "arm64"
control_plane_type        = "t4g.medium"
control_plane_volume_size = 25
worker_type               = "t4g.medium"
worker_volume_size        = 25
bastion_type              = "t4g.small"
ami_filters = {
  ubuntu = {
    owners       = ["099720109477"] # Canonical
    image_name   = ["ubuntu/images/hvm-ssd-gp3/ubuntu-noble-24.04-arm64-server-*"]
    ssh_username = "ubuntu"
    worker_os    = "ubuntu"
  }
}
