/*
Copyright 2026. Netris, Inc.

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

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/terraform"
)

var controllerSections = []string{
	"INSTANCES",
	"VPC",
	"VPC_PEERING",
	"DYNAMIC_VPC_GROUP",
	"REMOTE_COMMANDS",
	"MF_UPDATE",
	"MF_REBOOT",
	"MF_COLLECT_TECH_SUPPORT",
	"MF_STOP_CONFIG_ENFORCEMENT",
	"MF_START_CONFIG_ENFORCEMENT",
	"MF_REPROVISION",
	"MF_RESTART_NETRIS_AGENT",
	"CIRCUITS",
	"DHCP",
	"ACL",
	"ACL_2.0",
	"ACL_PORT_GROUPS",
	"LOAD_BALANCER",
	"L4_LOAD_BALANCER",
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
	"USERS",
	"TENANTS",
	"USER_ROLES",
	"PERMISSION_GROUPS",
	"TRAFFIC_BOARDS",
	"AUDIT_LOGS",
	"EVENT_LOGS",
	"DASHBOARD",
	"NOS_IMAGES",
	"GS_GENERAL",
	"LICENSE_KEY",
	"SERVER_CLUSTER",
	"SERVER_CLUSTER_TEMPLATE",
	"LOGIN_WHITELIST",
	"AUTHENTICATION",
	"MONITORING_CHECK_THRESHOLDS",
	"API_DOCS",
	"PKEY_LEDGER",
}

var parentSections = []string{
	"SERVICES",
	"NET",
	"ACCOUNTS",
	"TELESCOPE",
	"MAINTENANCE_FUNCTIONS",
	"GLOBAL_SETTINGS",
	"GENERAL",
}

func groupsErrors(groups ...interface{}) []error {
	_, errs := Resource().Validate(terraform.NewResourceConfigRaw(map[string]interface{}{
		"name":   "test-group",
		"groups": groups,
	}))
	return errs
}

func sorted(sections []string) []string {
	result := append([]string{}, sections...)
	sort.Strings(result)
	return result
}

func TestSectionNamesMatchControllerSections(t *testing.T) {
	want := sorted(append(append([]string{}, controllerSections...), parentSections...))
	if got := sorted(sectionNames); !reflect.DeepEqual(got, want) {
		t.Fatalf("sectionNames = %v, want %v", got, want)
	}
}

func TestEverySectionHasOneKey(t *testing.T) {
	mapped := []string{}
	for _, subkeys := range mappings.getMap() {
		for _, section := range subkeys {
			mapped = append(mapped, section)
		}
	}
	if got, want := sorted(mapped), sorted(sectionNames); !reflect.DeepEqual(got, want) {
		t.Fatalf("mapped sections = %v, want %v", got, want)
	}
}

func TestGroupsAcceptEveryMappedKey(t *testing.T) {
	for key, subkeys := range mappings.getMap() {
		for subkey := range subkeys {
			for _, action := range []string{"view", "edit"} {
				group := key + "." + subkey + ":" + action
				if errs := groupsErrors(group); len(errs) != 0 {
					t.Errorf("%s: unexpected errors %v", group, errs)
				}
			}
		}
	}
}

func TestGroupsAcceptSupportedForms(t *testing.T) {
	for _, group := range []string{"net:view", "services:edit", "services.acl:external-acl", "net.vpc:view,net.nat:edit", "net.vpc:view, net.nat:edit"} {
		if errs := groupsErrors(group); len(errs) != 0 {
			t.Errorf("%q: unexpected errors %v", group, errs)
		}
	}
}

func TestGroupsRejectInvalidEntries(t *testing.T) {
	for _, test := range []struct {
		group string
		want  string
	}{
		{"net.inventoryprofiles:view", "unknown key"},
		{"net.bogus:edit", "unknown key"},
		{"bogus:view", "unknown key"},
		{"net.vpc:view,net.bogus:view", "unknown key"},
		{"net.vpc:admin", "unsupported action"},
		{"net.vpc:external-acl", "unsupported action"},
		{"net.vpc", "must have the format"},
		{"net.vpc-net:edit", "must have the format"},
		{"", "must have the format"},
	} {
		errs := groupsErrors("services:view", test.group)
		if len(errs) != 1 || !strings.Contains(errs[0].Error(), test.want) {
			t.Errorf("%q: errors = %v, want one containing %q", test.group, errs, test.want)
		}
	}
}
