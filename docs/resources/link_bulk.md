---
page_title: "netris_link_bulk Resource - terraform-provider-netris"
subcategory: ""
description: |-
  Creates and manages a collection of Links with the bulk link API
---

# netris_link_bulk

Manages many links as one Terraform resource. Links are created, edited and deleted through `/api/v2/link/bulk` in requests of up to 500 links, instead of one request per link. Use it for large fabrics; `netris_link` keeps working unchanged for individual links.

~> **Note:** Requires a Netris Controller with the bulk link API (`POST/PUT/DELETE /api/v2/link/bulk`). Links require the hardware (and any port breakout) to exist first: use `depends_on`.

~> **Note:** Do not manage the same link with both `netris_link` and `netris_link_bulk`. Creating a link that already exists fails with an "already exists" error that tells you to import it.

## Example Usage

```hcl
resource "netris_link_bulk" "fabric" {
  link {
    local  = "swp1@leaf1"
    remote = "swp1@spine1"
  }
  link {
    local       = "swp2@leaf1"
    remote      = "swp1@spine2"
    local_ipv4  = "10.0.0.0/31"
    remote_ipv4 = "10.0.0.1/31"
    underlay    = "enabled"
  }

  depends_on = [netris_switch.leaf1, netris_switch.spine1, netris_switch.spine2]
}
```

Hundreds of links from a variable:

```hcl
variable "leaves" { default = 32 }
variable "spines" { default = 16 }

locals {
  links = flatten([
    for l in range(1, var.leaves + 1) : [
      for s in range(1, var.spines + 1) : {
        local  = "swp${s}@leaf${l}"
        remote = "swp${l}@spine${s}"
      }
    ]
  ])
}

resource "netris_link_bulk" "fabric" {
  dynamic "link" {
    for_each = local.links
    content {
      local  = link.value.local
      remote = link.value.remote
    }
  }
}
```

`terraform apply` creates the 512 links with two requests (500 + 12); `terraform destroy` deletes them with two requests.

## Behaviour

- **Identity.** A link is identified by its pair of ports. Swapping `local` and `remote` (together with their addresses) is not a change. Moving `link` blocks around shows an in-place update in the plan but sends no API request.
- **Batching.** Items are sent in requests of `batch_size` (default and maximum 500). 1,200 links are created with three requests of 500, 500 and 200.
- **Create** is all-or-nothing: every request runs atomically on the controller, and if a later request fails, the links created by earlier requests are deleted again (in requests of `batch_size`), together with any link of the failed request that shows up on the controller with the configured settings, so the resource is never left half-created or tainted. Links that already exist on the controller are reported before anything is sent.
- **Update** applies only what changed, in this order: deletes, edits (addresses and underlay), creates. Each request is best-effort: links that succeed are recorded in the state, links that fail are reported in the error and keep their previous state, so the next `apply` retries only those.
- **Delete** removes only the links recorded in `link_ids`; links created outside this resource are never touched. Links already deleted outside Terraform (the API answers `404 Link not found.` for them) are ignored. Links that fail to delete stay in the state.
- **`link_ids`** is shown as known after apply in the plan whenever links are added or removed; reordering blocks or editing addresses and underlay keeps the IDs known.
- **Refresh** looks up only the links in `link_ids`, with one `POST /api/v2/link/lookup` per 2,500 links (controllers without the lookup API get one full `GET /api/v2/link` instead). Links deleted outside Terraform are dropped from the state (and re-created on the next apply); changed addresses or underlay show as drift. A link without an underlay value on the controller is read as `enabled`.
- **Retries.** Requests that fail with HTTP 429, 502, 503, 504 or a network error are retried up to 4 times with backoff. Link lookups are retried the same way. When a create request fails in a way where it may still have been committed (timeout, 502, 504), the provider reads the links back and records the ones that exist instead of creating them twice. If the retried request then fails because the first one was committed late, the links are looked up again (with backoff) and the ones whose ports and settings match the configuration are recorded. A result without a link ID is treated as a failure for that link.
- **Validation.** `local` and `remote` must have the form `port@switch`; this is checked at plan time. Duplicate links and ports used by two links are rejected before any request is sent.

## Import

Import takes a comma-separated list of link IDs (as shown by the Netris API or by `netris_link`):

```shell
terraform import netris_link_bulk.fabric 1849212,1849377,1849610
```

## Migrating from `netris_link`

Nothing is migrated automatically: existing `netris_link` resources and their state keep working, and `netris_link_bulk` is opt-in. Never manage the same link with both resources. If you try, `netris_link_bulk` refuses to create a link that already exists (`link ... already exists (id N); import it or remove it from the configuration`), but a link listed in both would still be deleted by whichever resource is destroyed first.

To move links into a bulk resource without re-creating them:

1. Replace the `netris_link` blocks with `link` blocks in one `netris_link_bulk` resource.
2. Stop managing the old resources without deleting the links, either with `terraform state rm netris_link.<name>` or, on Terraform 1.7+, with a `removed` block:

   ```hcl
   removed {
     from = netris_link.fabric
     lifecycle { destroy = false }
   }
   ```

3. Import the link IDs into the bulk resource, with `terraform import netris_link_bulk.fabric <id>,<id>,...` or an `import` block (`id = "1849212,1849377"`).
4. `terraform plan` must show no create or destroy. The first plan after an import may show an in-place update that only reorders `link` blocks; it sends no API request.

## Limitations

- MC-LAG peer links are not supported; use `netris_link` for them.
- Ports are referenced by name (`port@switch`). Renaming a switch changes the link identity: the next plan deletes and re-creates those links.
- Plan-time validation of duplicates is limited by the Terraform SDK; duplicates are rejected at apply time, before any API request.

<!-- schema generated by tfplugindocs -->
## Schema

### Required

- **link** (Block List, Min: 1) A link between two ports. (see [below for nested schema](#nestedblock--link))

### Optional

- **batch_size** (Number) Number of links sent in one bulk API request. Between 1 and 500, default 500.

### Read-Only

- **id** (String) The ID of this resource.
- **link_ids** (Map of String) Link IDs, keyed by the two port names sorted and joined with `|`.

<a id="nestedblock--link"></a>
### Nested Schema for `link`

Required:

- **local** (String) One end of the link, such as `swp1@leaf1`.
- **remote** (String) The other end of the link, such as `swp1@spine1`.

Optional:

- **local_ipv4** (String) IPv4 address with prefix length on the `local` port.
- **remote_ipv4** (String) IPv4 address with prefix length on the `remote` port.
- **local_ipv6** (String) IPv6 address with prefix length on the `local` port.
- **remote_ipv6** (String) IPv6 address with prefix length on the `remote` port.
- **underlay** (String) Use EVPN/BGP underlay for VXLAN transport on this link. `enabled` or `disabled`, default `enabled`.
