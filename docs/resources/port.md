---
page_title: "netris_port Resource - terraform-provider-netris"
subcategory: ""
description: |-
  Manages Switch Ports
---

# netris_port

Switch Ports can be managed by this resource.

~> **WARNING:** This resource does not create new switch ports. It configures existing switch ports. For new configurations, prefer `netris_network_interface`, which is the newer generalized resource for managing ports across switches, SoftGates, and servers.

## Example Usages

```hcl
data "netris_tenant" "admin" {
  name = "Admin"
}

resource "netris_port" "swp10_my-switch" {
  name        = "swp10"
  description = "swp10 - Some description"
  switchid    = netris_switch.my-switch.id
  tenantid    = data.netris_tenant.admin.id
  # breakout  = "4x10"
  mtu         = 9000
  autoneg     = "on"
  speed       = "10g"
  fec         = "auto"
  # extension = {
  #   extensionname = "vlans10-14"
  #   vlanrange     = "10-14"
  # }
}
```

## Schema

### Required

- **name** (String) Port's exact name
- **switchid** (Number) The switch ID to whom this port belongs
- **tenantid** (Number) ID of tenant. Users of this tenant will be permitted to manage port

### Optional

- **autoneg** (String) Toggle auto negotiation. Possible values: `default`, `on`, `off`. Default value is `default`
- **breakout** (String) Toggle breakout. Possible values: `off`, `4x10`, `4x25`, `4x100`, `manual`. Default value is `off`
- **description** (String) Port desired description
- **extension** (Map of String) Port extension configurations. Supported keys: `extensionname` (Name for new extension) and `vlanrange` (VLAN ID range for new extension port, example: `10-15`).
- **fec** (String) Forward Error Correction (FEC) mode. Possible values: `auto`, `base-r`, `rs`, `off`. Default value is `auto`. FEC cannot be configured on aggregated (LAG) ports, extension sub-ports, or broken-out ports.
- **mtu** (Number) MTU must be integer between 68 and 9216. Default value is `9000`
- **speed** (String) Toggle interface speed, make sure that current switch supports the configured speed. Possible values: `auto`, `1g`, `10g`, `25g`, `40g`, `50g`, `100g`, `200g`, `400g`. Default value is `auto`

### Read-Only

- **id** (String) The ID of this resource.
