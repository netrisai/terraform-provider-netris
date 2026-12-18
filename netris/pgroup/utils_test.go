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
	"strings"
	"testing"
)

func testPermLists(groups ...string) (hidden, readOnly []string) {
	exceptHidden, exceptReadOnly := makeExceptionList(parseGroups(strings.Join(groups, ",")), mappings.getMap())
	return makePermLists(exceptHidden, exceptReadOnly, sectionNames)
}

func testContains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func TestViewOnlyGroupMakesEverySectionReadOnly(t *testing.T) {
	_, readOnly := testPermLists(
		"services.instances:view",
		"services.vnet:view",
		"services.acl:view",
		"services.acl:external-acl",
		"services.acltwozero:view",
		"services.aclportgroups:view",
		"services.loadbalancer:view",
		"services.l4loadbalancer:view",
		"net:view",
		"net.topology:view",
		"net.inventory:view",
		"net.inventoryprofiles:view",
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
		"accounts:view",
		"accounts.users:view",
		"accounts.tenants:view",
		"accounts.userroles:view",
		"accounts.permissiongroups:view",
		"settings:view",
		"settings.general:view",
		"settings.whitelist:view",
		"settings.authentication:view",
		"settings.checks:view",
		"api.docs:view",
	)

	if !reflect.DeepEqual(readOnly, sectionNames) {
		t.Fatalf("readOnly = %v, want every section %v", readOnly, sectionNames)
	}
	for _, section := range []string{"INVENTORY", "SERVER_CLUSTER", "SERVER_CLUSTER_TEMPLATE", "PERMISSION_GROUPS"} {
		if !testContains(readOnly, section) {
			t.Errorf("readOnly = %v, want %s", readOnly, section)
		}
	}
}

func TestEveryKeyViewShowsEverySectionReadOnly(t *testing.T) {
	groups := []string{}
	for key := range mappings.getMap() {
		groups = append(groups, key+":view")
	}

	hidden, readOnly := testPermLists(groups...)

	if len(hidden) != 0 {
		t.Fatalf("hidden = %v, want none", hidden)
	}
	if !reflect.DeepEqual(readOnly, sectionNames) {
		t.Fatalf("readOnly = %v, want every section %v", readOnly, sectionNames)
	}
}

func TestEveryKeyEditLeavesNothingRestricted(t *testing.T) {
	groups := []string{}
	for key := range mappings.getMap() {
		groups = append(groups, key+":edit")
	}

	hidden, readOnly := testPermLists(groups...)

	if len(hidden) != 0 || len(readOnly) != 0 {
		t.Fatalf("hidden = %v, readOnly = %v, want none", hidden, readOnly)
	}
}

func TestSectionAccess(t *testing.T) {
	for _, test := range []struct {
		name         string
		groups       []string
		section      string
		wantHidden   bool
		wantReadOnly bool
	}{
		{"server cluster edit through services", []string{"services:edit"}, "SERVER_CLUSTER", false, false},
		{"server cluster template edit through services", []string{"services:edit"}, "SERVER_CLUSTER_TEMPLATE", false, false},
		{"dhcp edit through services", []string{"services:edit"}, "DHCP", false, false},
		{"server cluster view", []string{"services.servercluster:view"}, "SERVER_CLUSTER", false, true},
		{"server cluster not granted", []string{"services.vnet:edit"}, "SERVER_CLUSTER", true, true},
		{"vpc edit", []string{"net.vpc:edit"}, "VPC", false, false},
		{"vpc peering view", []string{"net.vpcpeering:view"}, "VPC_PEERING", false, true},
		{"dynamic vpc group edit", []string{"net.dynamicvpcgroup:edit"}, "DYNAMIC_VPC_GROUP", false, false},
		{"network links view", []string{"net.networklinks:view"}, "NETWORK_LINKS", false, true},
		{"remote commands edit", []string{"net.remotecommands:edit"}, "REMOTE_COMMANDS", false, false},
		{"license key edit", []string{"settings.licensekey:edit"}, "LICENSE_KEY", false, false},
		{"audit logs view", []string{"telescope.auditlogs:view"}, "AUDIT_LOGS", false, true},
		{"telescope view shows dashboard", []string{"telescope:view"}, "DASHBOARD", false, true},
		{"reboot edit", []string{"maintenance.reboot:edit"}, "MF_REBOOT", false, false},
		{"reboot edit leaves update restricted", []string{"maintenance.reboot:edit"}, "MF_UPDATE", true, true},
		{"maintenance edit allows reprovision", []string{"maintenance:edit"}, "MF_REPROVISION", false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			hidden, readOnly := testPermLists(test.groups...)

			if got := testContains(hidden, test.section); got != test.wantHidden {
				t.Errorf("%s hidden = %t, want %t", test.section, got, test.wantHidden)
			}
			if got := testContains(readOnly, test.section); got != test.wantReadOnly {
				t.Errorf("%s read-only = %t, want %t", test.section, got, test.wantReadOnly)
			}
		})
	}
}
