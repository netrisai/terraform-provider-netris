resource "netris_permission_group" "my-group" {
  name        = "my-group"
  description = "Terraform Test Permission group"
  groups = [
    "services:edit",
    "services.instances:edit",
    "services.vnet:view",
    "services.dhcp:view",
    "services.acl:view",
    "services.acl:external-acl",
    "services.acltwozero:view",
    "services.aclportgroups:view",
    "services.loadbalancer:view",
    "services.l4loadbalancer:view",
    "services.servercluster:view",
    "services.serverclustertemplate:view",

    "net:view",
    "net.topology:view",
    "net.networklinks:view",
    "net.inventory:view",
    "net.switchports:view",
    "net.sites:view",
    "net.ebgp:view",
    "net.ebgpobjects:view",
    "net.ebgproutemaps:view",
    "net.ipam:view",
    "net.nat:view",
    "net.vpn:view",
    "net.routes:view",
    "net.lookinglass:view",
    "net.vpc:view",
    "net.vpcpeering:view",
    "net.dynamicvpcgroup:view",
    "net.pkeyledger:view",

    "accounts:view",
    "accounts.users:view",
    "accounts.tenants:view",
    "accounts.userroles:view",
    "accounts.permissiongroups:view",

    "settings:view",
    "settings.general:view",
    "settings.licensekey:view",
    "settings.whitelist:view",
    "settings.authentication:view",
    "settings.checks:view",

    "api.docs:view",
  ]
}
