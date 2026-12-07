---
page_title: "netris_port_bulk Resource - terraform-provider-netris"
subcategory: ""
description: |-
  Manages the settings of a collection of switch ports with the bulk port API
---

# netris_port_bulk

Manages the settings of many switch ports as one Terraform resource, through `/api/v2/ports/bulk` in requests of up to 500 ports. The fields are the same as `netris_port`, which keeps working unchanged.

Ports are not created or deleted by Terraform: they come from the switch inventory. Creating the resource applies the settings to existing ports (found by `switchid` and `name`); destroying it resets them to the same defaults `netris_port` leaves on destroy (description = port name, breakout `off`, MTU 9000, auto-negotiation `default`, speed `auto`, FEC `auto`, duplex `full`, admin up, no port extension). The tenant, LACP and link-training settings are kept, and links or services that use the port are not touched.

~> **Note:** Requires a Netris Controller with the bulk port API (`POST/PUT/DELETE /api/v2/ports/bulk`). The existing `PUT /api/v2/ports` endpoint is unchanged.

~> **Note:** Do not manage the same port with both `netris_port` (or `netris_network_interface`) and `netris_port_bulk`.

## Example Usage

```hcl
data "netris_tenant" "admin" {
  name = "Admin"
}

locals {
  leaf_ids = [for s in netris_switch.leaf : s.id]
  ports = flatten([
    for sw in local.leaf_ids : [
      for p in range(1, 49) : { switchid = sw, name = "swp${p}" }
    ]
  ])
}

resource "netris_port_bulk" "server_ports" {
  dynamic "port" {
    for_each = local.ports
    content {
      name        = port.value.name
      switchid    = port.value.switchid
      tenantid    = data.netris_tenant.admin.id
      description = "server ${port.value.name}"
      mtu         = 9000
      speed       = "100g"
    }
  }
}

resource "netris_link_bulk" "fabric" {
  depends_on = [netris_port_bulk.server_ports]
  # ...
}
```

## Behaviour

- **Identity.** A port is identified by `switchid` and `name`. `port` is a set: the order of the blocks does not matter, and the plan lists only the ports whose settings change.
- **Fields sent.** Only the settings of the `port` block are sent (description, tenant, breakout, and for ports that are not broken out MTU, auto-negotiation, speed and FEC, plus duplex `full` when auto-negotiation is `off`, as `netris_port` does). On create and update the controller keeps everything else as it is, including the admin state, a port extension, LACP and MC-LAG settings. Destroy is different: it resets the port, see above.
- **Batching, atomicity, retries, refresh and partial failures** work as for [`netris_link_bulk`](link_bulk.md): create is all-or-nothing: before each request the provider reads the current settings of the ports' switches, and if a later request fails, the ports configured by earlier requests (and those of a request whose outcome is unclear) are restored to the settings they had before, in requests of `batch_size`; update and destroy are best-effort with an accurate state; refresh reads ports by ID in requests of 200; ports removed from the inventory are dropped from the state. Port edits are idempotent, so transient errors are simply retried. A result without a port ID is treated as a failure for that port. `port_ids` is shown as known after apply in the plan whenever ports are added or removed.
- **Breakout.** Changing `breakout` creates or removes the breakout sub-ports on the controller. The sub-ports can be managed by another `netris_port_bulk` resource that `depends_on` this one.
- **Speed settings of a broken-out port.** When `breakout` is anything other than `off`, `mtu`, `autoneg`, `speed` and `fec` do not apply to the port and are not sent. Changing them still shows in the plan and is saved in the state, but nothing is sent to the controller, and refresh does not compare them. Set them on the breakout sub-ports instead.

## Import

```shell
terraform import netris_port_bulk.server_ports 2134,2135,2136
```

## Migrating from `netris_port`

Nothing is migrated automatically and `netris_port` keeps working. Never manage the same port with `netris_port`, `netris_network_interface` and `netris_port_bulk` at the same time: each would overwrite the others' settings, and destroying one resets the port. To move ports: remove the `netris_port` resources from the state (`terraform state rm`, or a `removed` block with `destroy = false`), import the port IDs into `netris_port_bulk`, and check that `terraform plan` shows no reset.

## Limitations

- Port extensions (`extension` in `netris_port`) cannot be managed here; an existing extension is left unchanged by create and update, and removed by destroy. Use `netris_port` to manage one.
- `mtu`, `autoneg`, `speed` and `fec` are ignored on a broken-out port (see Behaviour).
- Ports with a breakout change, a tenant change, an extension, MC-LAG settings or breakout sub-ports are applied by the controller one at a time inside the bulk request (same rules as `PUT /api/v2/ports/{id}`), so they are slower than plain setting changes.

<!-- schema generated by tfplugindocs -->
## Schema

### Required

- **port** (Block Set, Min: 1) Settings of one switch port. (see [below for nested schema](#nestedblock--port))

### Optional

- **batch_size** (Number) Number of ports sent in one bulk API request. Between 1 and 500, default 500.

### Read-Only

- **id** (String) The ID of this resource.
- **port_ids** (Map of String) Port IDs, keyed by `<switchid>/<name>`.

<a id="nestedblock--port"></a>
### Nested Schema for `port`

Required:

- **name** (String) Port's exact name, such as `swp1`
- **switchid** (Number) The switch ID to whom this port belongs
- **tenantid** (Number) ID of tenant. Users of this tenant will be permitted to manage port

Optional:

- **description** (String) Port desired description, at most 255 characters
- **breakout** (String) Toggle breakout. Same values as `netris_network_interface`, such as `off`, `disabled`, `4x100`, `2x400`, `4x200`, `8x100`, `2x800`, `4x400`, `8x200`. Default value is `off`
- **mtu** (Number) Between 68 and 9216. Default `9000`. Not sent, and ignored, when `breakout` is anything other than `off`.
- **autoneg** (String) `default`, `on` or `off`. Default `default`. Not sent, and ignored, when `breakout` is anything other than `off`.
- **speed** (String) `auto`, `1g`, `10g`, `25g`, `40g`, `50g`, `100g`, `200g` or `400g`. Default `auto`. Not sent, and ignored, when `breakout` is anything other than `off`.
- **fec** (String) `auto`, `base-r`, `rs` or `off`. Default `auto`. Not sent, and ignored, when `breakout` is anything other than `off`.
