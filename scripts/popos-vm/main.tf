# A Pop!_OS 26.04 test VM in incus: Ubuntu 26.04 (Pop!_OS's base) made into Pop!_OS by playbook.yml, with Pop's own
# repository and COSMIC desktop. Used through ../popos-vm.sh, which runs this, the playbook, and the snapshots.
terraform {
  required_providers {
    incus = {
      source  = "lxc/incus"
      version = "~> 1.0"
    }
  }
}

variable "name" {
  type    = string
  default = "hamstack-test-popos" # hamstack-test-*: the only instances the test scripts may touch
}

variable "image" {
  type    = string
  default = "images:ubuntu/26.04" # or the local template popos-vm.sh publishes, hamstack-popos-26.04
}

variable "cpus" {
  type    = number
  default = 4
}

variable "memory" {
  type    = string
  default = "8GiB"
}

resource "incus_instance" "popos" {
  name  = var.name
  # The plain image, not ".../cloud": incus 7.5.1 reboots cloud VM images in a loop a few seconds into boot (fixed
  # upstream in lxc/incus PR #4087). popos-vm.sh makes the test account through the incus agent instead of cloud-init.
  image = var.image
  type  = "virtual-machine"

  config = {
    "limits.cpu"    = tostring(var.cpus)
    "limits.memory" = var.memory
  }

  device {
    name = "root"
    type = "disk"
    properties = {
      path = "/"
      pool = "default"
      size = "40GiB"
    }
  }
}

output "ipv4" {
  value = incus_instance.popos.ipv4_address
}
