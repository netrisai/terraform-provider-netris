---
page_title: "netris_port Data Source - terraform-provider-netris"
subcategory: ""
description: |-
  Data Source: Switch Ports
---

# Data Source: netris_port

Switch Port data.

## Example Usages

```hcl
data "netris_port" "swp5_sw1" {
  name       = "swp5@sw1"
  depends_on = [netris_switch.sw1]
}
```

## Schema

### Argument Reference

- **name** (String) Port's exact name in `<port>@<switch>` format (for example, `swp5@sw1`).

### Attribute Reference

- **id** (String) The ID of this resource.
- **autoneg** (String) Toggle auto negotiation.
- **breakout** (String) Toggle breakout.
- **description** (String) Port desired description
- **extension** (Map of String) Port extension configurations (`extensionname`, `vlanrange`).
- **fec** (String) Forward Error Correction (FEC) mode for the port.
- **mtu** (Number) MTU must be integer between 68 and 9216.
- **speed** (String) Toggle interface speed, make sure that current switch supports the configured speed.
- **switchid** (Number) The switch ID to whom this port belongs
- **tenantid** (Number) ID of tenant. Users of this tenant will be permitted to manage port
