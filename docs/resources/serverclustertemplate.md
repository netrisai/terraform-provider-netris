---
page_title: "netris_serverclustertemplate Resource - terraform-provider-netris"
subcategory: ""
description: |-
  Creates and manages ServerClusterTemplate
---

# netris_serverclustertemplate

Creates and manages a Server Cluster Template defining the V-Nets and fabric services provisioned for each Server Cluster created from it.

~> **Note:** A Server Cluster Template cannot be updated or deleted while it is in use by an existing Server Cluster.

## Example Usages

```hcl
resource "netris_serverclustertemplate" "example" {
  name = "example-template"
  vnets = jsonencode([
    {
      postfix    = "access"
      type       = "l3vpn"
      vlan       = "untagged"
      vlanID     = "auto"
      serverNics = ["eth0"]
      ipFamily   = "ipv4"
    },
    {
      postfix         = "storage"
      type            = "l2vpn"
      vlan            = "tagged"
      vlanID          = "specify"
      serverNics      = ["eth1"]
      ipv4Gateway     = "10.10.0.1/24"
      ipv4DhcpEnabled = false
      ipFamily        = "ipv4"
    }
  ])
}
```

## Schema

### Required

- **name** (String) User assigned name of ServerClusterTemplate.
- **vnets** (String) JSON-encoded array of Server Cluster V-Net / service template objects. Use Terraform's `jsonencode([...])` to construct this value.

### Read-Only

- **id** (String) The ID of this resource.

## `vnets` Object Schema and Configuration Rules

Each element in the `vnets` JSON array defines one service object provisioned per Server Cluster:

- **postfix** (String, Required) Unique postfix appended to the cluster name (for example, `<cluster>-<postfix>`). Duplicate postfixes within a template are not allowed.
- **type** (String, Required) Service type. Possible values: `l2vpn`, `l3vpn`, `infiniband`, `netris-ufm`, `netris-nvlink`.
- **vlan** (String) VLAN mode: `tagged` or `untagged`. Required for `l2vpn` and `l3vpn`; forbidden for `netris-ufm` and `netris-nvlink`.
- **vlanID** (String) VLAN ID assignment mode. Required for `l2vpn` (`auto`, `dynamic`, `specify`) and `l3vpn` (`auto`, `dynamic`); forbidden for `netris-ufm` and `netris-nvlink`. When set to `specify`, the VLAN ID is supplied on `netris_servercluster` via `vlan` blocks.
- **serverNics** (List of String) Server NIC names to attach (for example, `["eth0", "eth1"]`). Required for `l2vpn` and `l3vpn`; forbidden for `netris-ufm` and `netris-nvlink`.
- **ipFamily** (String, Optional) IP address family: `dual`, `ipv4`, or `ipv6`. Allowed for `l2vpn` and `l3vpn`; forbidden for `infiniband`, `netris-ufm`, and `netris-nvlink`.
- **ipv4Gateway** (String or Object, Optional) Allowed only for `l2vpn` (required if `ipv4DhcpEnabled` is specified). Accepts an IPv4 CIDR string (for example, `"10.10.0.1/24"`), `"specify"`, or an auto-allocation object `{"assignType": "auto", "allocation": "<ipv4/cidr>", "childSubnetPrefixLength": <1-32>, "hostnum": <int >= 1>}`.
- **ipv4DhcpEnabled** (Boolean, Optional) Enables DHCP for the IPv4 gateway. Allowed only for `l2vpn` together with `ipv4Gateway`.
- **ipv6Gateway** (String or Object, Optional) Allowed only for `l2vpn`. Accepts an IPv6 CIDR string, `"specify"`, or an auto-allocation object `{"assignType": "auto", "allocation": "<ipv6/cidr>", "childSubnetPrefixLength": <1-128>, "hostnum": <int >= 1>}`.
- **ufm** (String) UFM instance name. Required for `netris-ufm`; forbidden for `l2vpn`, `l3vpn`, and `netris-nvlink`.
- **pkey** (String) Partition key mode (`auto`). Required for `netris-ufm`; forbidden for `l2vpn`, `l3vpn`, and `netris-nvlink`.
- **partition** (String) NVLink partition mode (`auto`). Required for `netris-nvlink`; forbidden for `l2vpn`, `l3vpn`, and `netris-ufm`.

## Import

Server Cluster Templates can be imported by template name:

```sh
terraform import netris_serverclustertemplate.example example-template
```
