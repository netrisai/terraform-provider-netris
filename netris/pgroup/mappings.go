/*
Copyright 2021. Netris, Inc.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package pgroup

type mapping struct {
	m map[string]map[string]string
}

var mappings = &mapping{
	m: map[string]map[string]string{
		"accounts": {
			"main":             "ACCOUNTS",
			"permissiongroups": "PERMISSION_GROUPS",
			"tenants":          "TENANTS",
			"userroles":        "USER_ROLES",
			"users":            "USERS",
		},
		"api": {
			"main": "GENERAL",
			"docs": "API_DOCS",
		},
		"maintenancefunctions": {
			"main":                   "MAINTENANCE_FUNCTIONS",
			"collecttechsupport":     "MF_COLLECT_TECH_SUPPORT",
			"reboot":                 "MF_REBOOT",
			"reprovision":            "MF_REPROVISION",
			"restartnetrisagent":     "MF_RESTART_NETRIS_AGENT",
			"startconfigenforcement": "MF_START_CONFIG_ENFORCEMENT",
			"stopconfigenforcement":  "MF_STOP_CONFIG_ENFORCEMENT",
			"update":                 "MF_UPDATE",
		},
		"net": {
			"main":            "NET",
			"dynamicvpcgroup": "DYNAMIC_VPC_GROUP",
			"ebgp":            "E_BGP",
			"ebgpobjects":     "E_BGP_OBJECTS",
			"ebgproutemaps":   "E_BGP_ROUTE_MAPS",
			"inventory":       "INVENTORY",
			"ipam":            "SUBNETS",
			"lookinglass":     "LOOKING_GLASS",
			"nat":             "NAT",
			"networklinks":    "NETWORK_LINKS",
			"pkeyledger":      "PKEY_LEDGER",
			"remotecommands":  "REMOTE_COMMANDS",
			"routes":          "ROUTES",
			"sites":           "SITES",
			"switchports":     "SWITCH_PORTS",
			"topology":        "TOPOLOGY",
			"vpc":             "VPC",
			"vpcpeering":      "VPC_PEERING",
			"vpn":             "VPN",
		},
		"services": {
			"main":                  "SERVICES",
			"acl":                   "ACL",
			"aclportgroups":         "ACL_PORT_GROUPS",
			"acltwozero":            "ACL_2.0",
			"dhcp":                  "DHCP",
			"instances":             "INSTANCES",
			"l4loadbalancer":        "L4_LOAD_BALANCER",
			"loadbalancer":          "LOAD_BALANCER",
			"servercluster":         "SERVER_CLUSTER",
			"serverclustertemplate": "SERVER_CLUSTER_TEMPLATE",
			"vnet":                  "CIRCUITS",
		},
		"settings": {
			"authentication": "AUTHENTICATION",
			"checks":         "MONITORING_CHECK_THRESHOLDS",
			"general":        "GS_GENERAL",
			"licensekey":     "LICENSE_KEY",
			"main":           "GLOBAL_SETTINGS",
			"nosimages":      "NOS_IMAGES",
			"whitelist":      "LOGIN_WHITELIST",
		},
		"telescope": {
			"main":          "TELESCOPE",
			"auditlogs":     "AUDIT_LOGS",
			"dashboard":     "DASHBOARD",
			"eventlogs":     "EVENT_LOGS",
			"trafficboards": "TRAFFIC_BOARDS",
		},
	},
}

func (m *mapping) getMap() map[string]map[string]string {
	return m.m
}

var sectionNames = []string{
	"SERVICES",
	"INSTANCES",
	"CIRCUITS",
	"DHCP",
	"ACL",
	"ACL_2.0",
	"ACL_PORT_GROUPS",
	"LOAD_BALANCER",
	"L4_LOAD_BALANCER",
	"SERVER_CLUSTER",
	"SERVER_CLUSTER_TEMPLATE",
	"NET",
	"TOPOLOGY",
	"NETWORK_LINKS",
	"INVENTORY",
	"SWITCH_PORTS",
	"SITES",
	"E_BGP",
	"E_BGP_OBJECTS",
	"E_BGP_ROUTE_MAPS",
	"SUBNETS",
	"NAT",
	"VPN",
	"ROUTES",
	"LOOKING_GLASS",
	"VPC",
	"VPC_PEERING",
	"DYNAMIC_VPC_GROUP",
	"REMOTE_COMMANDS",
	"PKEY_LEDGER",
	"ACCOUNTS",
	"USERS",
	"TENANTS",
	"USER_ROLES",
	"PERMISSION_GROUPS",
	"TELESCOPE",
	"TRAFFIC_BOARDS",
	"AUDIT_LOGS",
	"EVENT_LOGS",
	"DASHBOARD",
	"MAINTENANCE_FUNCTIONS",
	"MF_UPDATE",
	"MF_REBOOT",
	"MF_COLLECT_TECH_SUPPORT",
	"MF_STOP_CONFIG_ENFORCEMENT",
	"MF_START_CONFIG_ENFORCEMENT",
	"MF_REPROVISION",
	"MF_RESTART_NETRIS_AGENT",
	"GLOBAL_SETTINGS",
	"GS_GENERAL",
	"LICENSE_KEY",
	"NOS_IMAGES",
	"LOGIN_WHITELIST",
	"AUTHENTICATION",
	"GENERAL",
	"API_DOCS",
	"MONITORING_CHECK_THRESHOLDS",
}
