---
page_title: "netris_serverclustertemplate Data Source - terraform-provider-netris"
subcategory: ""
description: |-
  Data Source: ServerClusterTemplate
---

# Data Source: netris_serverclustertemplate

Looks up an existing Server Cluster Template by exact name.

## Example Usages

```hcl
data "netris_serverclustertemplate" "example" {
  name = "example-template"
}

resource "netris_servercluster" "example" {
  name       = "example-cluster"
  adminid    = 1
  siteid     = 1
  templateid = data.netris_serverclustertemplate.example.id
  servers    = [101, 102]
}
```

## Schema

### Argument Reference

- **name** (String) Exact name of the Server Cluster Template.

### Attribute Reference

- **id** (String) The ID of this resource.
- **vnets** (String) Server Cluster VNets Template serialized as a JSON array.
