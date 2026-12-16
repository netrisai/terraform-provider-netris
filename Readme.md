<a href="https://terraform.io">
    <img src=".github/terraform_logo.svg" alt="Terraform logo" title="Terraform" align="right" height="50" />
</a>

# Terraform Provider for Netris

[![GitHub release](https://img.shields.io/github/tag/netrisai/terraform-provider-netris.svg?label=release)](https://github.com/netrisai/terraform-provider-netris/releases/latest)
[![Actions Status](https://github.com/netrisai/terraform-provider-netris/workflows/release/badge.svg)](https://github.com/netrisai/terraform-provider-netris/actions)

The Netris provider manages [Netris](https://www.netris.ai/) resources through the Netris-Controller API.

- Provider documentation: https://registry.terraform.io/providers/netrisai/netris/latest/docs
- Netris documentation: https://www.netris.ai/docs/

## Requirements

- [Terraform](https://developer.hashicorp.com/terraform/install) 0.13+
- A Netris-Controller compatible with the provider version (see [Compatibility](#compatibility-with-netris-controller))
- [Go](https://go.dev/doc/install) 1.26+ (only to build the provider)

## Quick Start

```hcl
terraform {
  required_providers {
    netris = {
      source  = "netrisai/netris"
      version = ">= 3.7.0"
    }
  }
  required_version = ">= 0.13"
}

provider "netris" {}

data "netris_tenant" "admin" {
  name = "Admin"
}
```

Choose the provider version that matches your controller in the [compatibility table](#compatibility-with-netris-controller).

The provider reads its credentials from these environment variables. They can also be set as `address`, `login` and `password` arguments in the `provider` block.

```sh
export NETRIS_ADDRESS=https://netris.example.com
export NETRIS_LOGIN=<login>
export NETRIS_PASSWORD=<password>
```

```sh
terraform init
terraform plan
```

See the [provider documentation](https://registry.terraform.io/providers/netrisai/netris/latest/docs) for all resources and data sources, and the [examples](examples/) directory for a runnable example of each resource.

## Compatibility with Netris-Controller

  | Provider version | Controller version |
  | -----------------| -------------------|
  | `v1.X`           | `v3.0`             |
  | `v2.X`           | `v3.1+`            |
  | `v3.2`           | `v4.0+`            |
  | `v3.5`           | `v4.3+`            |
  | `v3.6`           | `v4.4+`            |
  | `v3.6.8`         | `v4.9.0+`          |
  | `v3.6.9`         | `v4.10.0+`         |
  | `v3.6.13+`       | `v4.11.0+`         |
  | `v3.6.15+`       | `v4.12.0+`         |
  | `v3.6.19+`       | `v4.13.0+`         |
  | `v3.6.21+`       | `v4.14.0+`         |
  | `v3.6.22+`       | `v4.16.0+`         |
  | `v3.6.23+`       | `v4.18.0+`         |
  | `v3.6.24+`       | `v4.19.0+`         |
  | `v3.6.25+`       | `v4.21.0+`         |
  | `v3.7.0+`        | `v4.23.0+`         |

The same table is published in [docs/index.md](docs/index.md). Update both when adding a row.

## Development

### Repository Layout

| Path        | Contents                                                    |
| ----------- | ----------------------------------------------------------- |
| `netris/`   | Provider, resources and data sources                        |
| `docs/`     | Documentation published to the Terraform Registry           |
| `examples/` | Example configurations, one file per resource               |

### Build and Install

```sh
make build
```

`make install` builds the provider and moves the binary into the local plugin directory, where `terraform init` picks it up:

```
~/.terraform.d/plugins/registry.terraform.io/netrisai/netris/<VERSION>/<OS_ARCH>/
```

`VERSION` and `OS_ARCH` default to the values in the [Makefile](Makefile). Override them for your platform:

```sh
make install OS_ARCH=linux_amd64
```

The `version` constraint in your configuration must allow the installed `VERSION`.

### Run the Examples

The `init`, `plan`, `apply` and `destroy` targets install the provider and run Terraform in the [examples](examples/) directory against the controller configured in [examples/terraform.tf](examples/terraform.tf):

```sh
make plan
make apply
make destroy
```

### Tests

```sh
make test
```

### Release

Pushing a `v*` tag runs the [release workflow](.github/workflows/release.yml), which builds and publishes the provider with GoReleaser. Update `VERSION` in the [Makefile](Makefile) and the compatibility tables before tagging.
