---
page_title: "netris_controller Resource - terraform-provider-netris"
subcategory: ""
description: |-
  Creates and manages controllers
---

# netris_controller

Creates and manages a Netris Controller inventory unit.

## Example Usages

```hcl
data "netris_site" "santa-clara" {
  name = "Santa Clara"
}

data "netris_tenant" "admin" {
  name = "Admin"
}

resource "netris_controller" "my-controller" {
  name        = "my-controller"
  tenantid    = data.netris_tenant.admin.id
  siteid      = data.netris_site.santa-clara.id
  description = "Primary Controller"
  mainip      = "auto"
}
```

## Schema

### Required

- **name** (String) User assigned name of controllers.
- **tenantid** (Number) ID of tenant. Users of this tenant will be permitted to edit this unit.
- **siteid** (Number) The site ID where this controller belongs.
- **mainip** (String) A unique IP address which will be used as a loopback address of this unit. Valid value is ip address (example `198.51.100.10`) or `auto`. If set `auto` the controller will assign an ip address automatically from subnets with relevant purpose.

### Optional

- **description** (String) Controller description.

### Read-Only

- **id** (String) The ID of this resource.

## Import

Controllers can be imported by controller name:

```sh
terraform import netris_controller.my-controller my-controller
```
