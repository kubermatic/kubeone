# ARM64 (Ampere Altra) VM sizes, Gen2 only
control_plane_vm_size = "Standard_D2pls_v5"
worker_vm_size        = "Standard_D2pls_v5"
image_references = {
  ubuntu = {
    # See https://documentation.ubuntu.com/azure/en/latest/azure-how-to/instances/find-ubuntu-images/
    image = {
      publisher = "Canonical"
      offer     = "ubuntu-24_04-lts"
      sku       = "server-arm64"
      version   = "latest"
    }
    plan         = []
    ssh_username = "ubuntu"
    worker_os    = "ubuntu"
  }
}
