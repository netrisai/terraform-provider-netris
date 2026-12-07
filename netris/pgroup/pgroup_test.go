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

	// Previously accepted formats: comma-separated entries and legacy docs key net.inventoryprofiles.
	compat := []string{
		"net.vpc:view,net.nat:view",
		"services.acl:view, services.acl:external-acl",
	}
	for _, entry := range compat {
		t.Run("compat/"+entry, func(t *testing.T) {
			cfg := terraform.NewResourceConfigRaw(map[string]interface{}{
				"name":   "test-group",
				"groups": []interface{}{entry},
			})
			_, errs := Resource().Validate(cfg)
			if len(errs) > 0 {
				t.Fatalf("expected backward-compatible entry %q to pass, got errors: %v", entry, errs)
			}
		})
	}

	for _, entry := range []string{"net.inventoryprofiles:view", "net.inventoryprofiles:edit"} {
		t.Run("deprecated/"+entry, func(t *testing.T) {
			cfg := terraform.NewResourceConfigRaw(map[string]interface{}{
				"name":   "test-group",
				"groups": []interface{}{entry},
			})
			warns, errs := Resource().Validate(cfg)
			if len(errs) > 0 {
				t.Fatalf("expected deprecated entry %q to pass without error, got: %v", entry, errs)
			}
			if len(warns) == 0 {
				t.Fatalf("expected deprecation warning for %q, got none", entry)
			}
		})
	}

	invalid := []string{
		"net.inventoryprofiles:admin",
		"net.unknown:view",
		"unknown:view",
		"net.vpc:external-acl",
		"net.vpc:admin",
		"net.vpc",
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

func TestUpdateKeepsNewSectionsReadOnlyAndPreservesExistingAccess(t *testing.T) {
	var putBody struct {
		Hidden   []string `json:"hidden"`
		ReadOnly []string `json:"readOnly"`
	}
	existingHiddenJSON := `[]`
	existingReadOnlyJSON := `["MF_REBOOT","TRAFFIC_BOARDS"]`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			resp, _ := json.Marshal(map[string]interface{}{
				"isSuccess": true,
				"data": []map[string]interface{}{{
					"id":       42,
					"name":     "existing-group",
					"hidden":   existingHiddenJSON,
					"readonly": existingReadOnlyJSON,
				}},
			})
			_, _ = w.Write(resp)
		case http.MethodPut:
			putBody.Hidden = nil
			putBody.ReadOnly = nil
			if err := json.NewDecoder(r.Body).Decode(&putBody); err != nil {
				t.Errorf("decode PUT body: %v", err)
			}
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"id":42}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	clientset, err := api.Client(srv.URL, "user", "pass", 5)
	if err != nil {
		t.Fatalf("api.Client: %v", err)
	}

	t.Run("read-only update keeps 4x sections read-only and preserves UI restrictions on new top-level groups", func(t *testing.T) {
		d := schema.TestResourceDataRaw(t, Resource().Schema, map[string]interface{}{
			"name":        "read-only-example",
			"description": "updated description",
			"groups":      []interface{}{"services:view", "net:view"},
		})
		d.SetId("42")

		if err := resourceUpdate(d, clientset); err != nil {
			t.Fatalf("resourceUpdate: %v", err)
		}

		for _, sec := range []string{"VPC", "VPC_PEERING", "NETWORK_LINKS", "SERVER_CLUSTER", "SERVER_CLUSTER_TEMPLATE", "LICENSE_KEY", "MF_REBOOT", "TRAFFIC_BOARDS"} {
			if !slices.Contains(putBody.ReadOnly, sec) {
				t.Errorf("PUT readOnly missing %s; update would wipe read-only setting", sec)
			}
		}
	})

	t.Run("existing full-edit config does not silently lose telescope or maintenance access on update", func(t *testing.T) {
		existingHiddenJSON = `[]`
		existingReadOnlyJSON = `[]`

		d := schema.TestResourceDataRaw(t, Resource().Schema, map[string]interface{}{
			"name":        "legacy-admin",
			"description": "updated description",
			"groups":      []interface{}{"services:edit", "net:edit", "accounts:edit", "settings:edit", "api:edit", "net.inventoryprofiles:view"},
		})
		d.SetId("42")

		if err := resourceUpdate(d, clientset); err != nil {
			t.Fatalf("resourceUpdate: %v", err)
		}

		for _, sec := range []string{"TELESCOPE", "DASHBOARD", "TRAFFIC_BOARDS", "AUDIT_LOGS", "EVENT_LOGS", "MAINTENANCE_FUNCTIONS", "MF_UPDATE", "MF_REBOOT", "MF_COLLECT_TECH_SUPPORT"} {
			if slices.Contains(putBody.Hidden, sec) {
				t.Errorf("PUT hidden unexpectedly contains %s; existing group would lose access", sec)
			}
			if slices.Contains(putBody.ReadOnly, sec) {
				t.Errorf("PUT readOnly unexpectedly contains %s; existing group would lose edit access", sec)
			}
		}
	})

	t.Run("explicitly configured telescope or maintenancefunctions is applied on update", func(t *testing.T) {
		existingHiddenJSON = `[]`
		existingReadOnlyJSON = `[]`

		d := schema.TestResourceDataRaw(t, Resource().Schema, map[string]interface{}{
			"name":        "explicit-telescope-ro",
			"description": "updated description",
			"groups":      []interface{}{"services:edit", "net:edit", "telescope:view", "maintenancefunctions.reboot:view"},
		})
		d.SetId("42")

		if err := resourceUpdate(d, clientset); err != nil {
			t.Fatalf("resourceUpdate: %v", err)
		}

		if slices.Contains(putBody.Hidden, "TRAFFIC_BOARDS") || !slices.Contains(putBody.ReadOnly, "TRAFFIC_BOARDS") {
			t.Errorf("expected TRAFFIC_BOARDS visible and read-only, hidden=%v readOnly=%v", putBody.Hidden, putBody.ReadOnly)
		}
		if !slices.Contains(putBody.Hidden, "MF_UPDATE") || !slices.Contains(putBody.ReadOnly, "MF_UPDATE") {
			t.Errorf("expected MF_UPDATE hidden and read-only when maintenancefunctions configured without update")
		}
		if slices.Contains(putBody.Hidden, "MF_REBOOT") || !slices.Contains(putBody.ReadOnly, "MF_REBOOT") {
			t.Errorf("expected MF_REBOOT visible and read-only")
		}
	})
}
