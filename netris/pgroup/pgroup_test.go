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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/terraform"
	api "github.com/netrisai/netriswebapi/v2"
)

func TestMappingsMatchBackendSections(t *testing.T) {
	// Authoritative section keys from controller/web-service-backend
	// apps/api/src/services/Auth/permissionsOfSections.js (v4.23.0).
	backendSections := []string{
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

	sectionSet := make(map[string]bool, len(sectionNames))
	for _, s := range sectionNames {
		if sectionSet[s] {
			t.Fatalf("duplicate section in sectionNames: %s", s)
		}
		sectionSet[s] = true
	}

	mappedSet := make(map[string]bool)
	for group, subs := range mappings.getMap() {
		if _, ok := subs["main"]; !ok {
			t.Errorf("mapping group %q is missing \"main\" entry", group)
		}
		for sub, sec := range subs {
			if sec == "" {
				t.Errorf("empty section name for %s.%s", group, sub)
			}
			if !sectionSet[sec] {
				t.Errorf("mapped section %q (%s.%s) missing from sectionNames", sec, group, sub)
			}
			mappedSet[sec] = true
		}
	}

	for _, s := range sectionNames {
		if !mappedSet[s] {
			t.Errorf("sectionNames entry %q has no key in mappings", s)
		}
	}

	for _, s := range backendSections {
		if !sectionSet[s] {
			t.Errorf("backend section %q missing from sectionNames", s)
		}
		if !mappedSet[s] {
			t.Errorf("backend section %q missing from mappings", s)
		}
	}
}

func TestValidateGroupPlanTime(t *testing.T) {
	valid := []string{
		"services:view",
		"services:edit",
		"services.acl:external-acl",
		"services.dhcp:view",
		"services.servercluster:view",
		"services.serverclustertemplate:edit",
		"net:view",
		"net.vpc:view",
		"net.vpcpeering:edit",
		"net.dynamicvpcgroup:view",
		"net.networklinks:view",
		"net.remotecommands:view",
		"net.pkeyledger:view",
		"telescope:view",
		"telescope.trafficboards:view",
		"telescope.auditlogs:view",
		"telescope.eventlogs:view",
		"telescope.dashboard:view",
		"maintenancefunctions:view",
		"maintenancefunctions.update:edit",
		"maintenancefunctions.reboot:view",
		"settings.licensekey:view",
		"settings.nosimages:view",
		"api.docs:view",
	}

	for _, entry := range valid {
		t.Run("valid/"+entry, func(t *testing.T) {
			cfg := terraform.NewResourceConfigRaw(map[string]interface{}{
				"name":   "test-group",
				"groups": []interface{}{entry},
			})
			_, errs := Resource().Validate(cfg)
			if len(errs) > 0 {
				t.Fatalf("expected valid entry %q, got errors: %v", entry, errs)
			}
		})
	}

	invalid := []string{
		"net.inventoryprofiles:view",
		"net.unknown:view",
		"unknown:view",
		"net.vpc:external-acl",
		"net.vpc:admin",
		"net.vpc",
		"net.vpc:view,net.nat:view",
		"",
	}

	for _, entry := range invalid {
		t.Run("invalid/"+entry, func(t *testing.T) {
			cfg := terraform.NewResourceConfigRaw(map[string]interface{}{
				"name":   "test-group",
				"groups": []interface{}{entry},
			})
			_, errs := Resource().Validate(cfg)
			if len(errs) == 0 {
				t.Fatalf("expected validation error for %q, got none", entry)
			}
		})
	}
}

func TestViewOnlyBlocksWriteOn4xSections(t *testing.T) {
	groups := []string{"services:view", "net:view"}
	params := parseGroups(strings.Join(groups, ","))
	exceptHidden, exceptReadOnly := makeExceptionList(params, mappings.getMap())
	hidden, readOnly := makePermLists(exceptHidden, exceptReadOnly, sectionNames)

	mustBeReadOnly := []string{
		"VPC",
		"VPC_PEERING",
		"DYNAMIC_VPC_GROUP",
		"NETWORK_LINKS",
		"REMOTE_COMMANDS",
		"PKEY_LEDGER",
		"SERVER_CLUSTER",
		"SERVER_CLUSTER_TEMPLATE",
		"DHCP",
		"LICENSE_KEY",
		"NOS_IMAGES",
		"AUDIT_LOGS",
		"EVENT_LOGS",
		"DASHBOARD",
		"TRAFFIC_BOARDS",
		"MF_UPDATE",
		"MF_REBOOT",
	}
	for _, sec := range mustBeReadOnly {
		if !slices.Contains(readOnly, sec) {
			t.Errorf("expected %s in readOnly list for %v", sec, groups)
		}
	}

	mustBeVisible := []string{"VPC", "VPC_PEERING", "NETWORK_LINKS", "SERVER_CLUSTER", "SERVER_CLUSTER_TEMPLATE", "DHCP", "DYNAMIC_VPC_GROUP"}
	for _, sec := range mustBeVisible {
		if slices.Contains(hidden, sec) {
			t.Errorf("expected %s to be visible (not hidden) for %v", sec, groups)
		}
	}

	mustBeHidden := []string{"LICENSE_KEY", "NOS_IMAGES", "AUDIT_LOGS", "EVENT_LOGS", "DASHBOARD", "TRAFFIC_BOARDS", "USERS", "MF_REBOOT"}
	for _, sec := range mustBeHidden {
		if !slices.Contains(hidden, sec) {
			t.Errorf("expected %s in hidden list for %v", sec, groups)
		}
	}
}

func TestUpdateKeepsNewSectionsReadOnly(t *testing.T) {
	var putBody struct {
		Hidden   []string `json:"hidden"`
		ReadOnly []string `json:"readOnly"`
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			if err := json.NewDecoder(r.Body).Decode(&putBody); err != nil {
				t.Errorf("decode PUT body: %v", err)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"id":42}}`))
	}))
	defer srv.Close()

	clientset, err := api.Client(srv.URL, "user", "pass", 5)
	if err != nil {
		t.Fatalf("api.Client: %v", err)
	}

	d := schema.TestResourceDataRaw(t, Resource().Schema, map[string]interface{}{
		"name":        "read-only-example",
		"description": "updated description",
		"groups":      []interface{}{"services:view", "net:view"},
	})
	d.SetId("42")

	if err := resourceUpdate(d, clientset); err != nil {
		t.Fatalf("resourceUpdate: %v", err)
	}

	for _, sec := range []string{"VPC", "VPC_PEERING", "NETWORK_LINKS", "SERVER_CLUSTER", "SERVER_CLUSTER_TEMPLATE", "LICENSE_KEY"} {
		if !slices.Contains(putBody.ReadOnly, sec) {
			t.Errorf("PUT readOnly missing %s; update would wipe read-only setting", sec)
		}
	}
}
