// packer {
//   required_plugins {
//     veertu-anka = {
//       version = "= v3.2.1"
//       source = "github.com/veertuinc/veertu-anka"
//     }
//   }
// }

variable "source_vm_name" {
  type = string
  default = "anka-packer-base-macos"
}

variable "source_vm_tag" {
  type = string
  default = ""
}

variable "vm_name" {
  type = string
  default = "anka-packer-from-source"
}

variable "always_fetch" {
  type    = bool
  default = false
}

variable "shrink" {
  type    = bool
  default = false
}

variable "remote" {
  type    = string
  default = ""
}

source "veertu-anka-vm-clone" "anka-packer-from-source" {
  vm_name        = "${var.vm_name}"
  source_vm_name = "${var.source_vm_name}"
  source_vm_tag  = "${var.source_vm_tag}"
  always_fetch   = var.always_fetch
  shrink         = var.shrink
  remote         = var.remote
}

build {
  sources = [
    "source.veertu-anka-vm-clone.anka-packer-from-source",
  ]

  provisioner "shell" {
    inline = [
      "echo hello world",
      "echo llamas rock"
    ]
  }
}