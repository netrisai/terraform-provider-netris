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

func TestMappingsMatchInScopeBackendSections(t *testing.T) {
	// In-scope active sections under existing top-level groups
	// (services, net, accounts, settings, api) from controller/web-service-backend
	// apps/api/src/services/Auth/permissionsOfSections.js (v4.23.0).
	inScopeSections := []string{
		"INSTANCES",
		"VPC",
		"VPC_PEERING",
		"DYNAMIC_VPC_GROUP",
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

	// Intentionally deferred out of this PR so existing groups keep Telescope,
	// Maintenance Functions, and Remote Commands access until a dedicated PR
	// defines their permission model and migration.
	deferredSections := []string{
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
		"REMOTE_COMMANDS",
		"NOS_IMAGES",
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

	for _, s := range inScopeSections {
		if !sectionSet[s] {
			t.Errorf("in-scope backend section %q missing from sectionNames", s)
		}
		if !mappedSet[s] {
			t.Errorf("in-scope backend section %q missing from mappings", s)
		}
	}

	for _, s := range deferredSections {
		if sectionSet[s] || mappedSet[s] {
			t.Errorf("deferred section %q must not be emitted in this PR", s)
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
		"net.pkeyledger:view",
		"settings.licensekey:view",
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

	// Previously accepted comma-separated format.
	for _, entry := range []string{
		"net.vpc:view,net.nat:view",
		"services.acl:view, services.acl:external-acl",
	} {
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

	// Legacy docs key "net.inventoryprofiles" emits deprecation warning without error.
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

	// Legacy "<parent>.main:{view,edit}" parent keys emit deprecation warnings without error.
	deprecatedMain := []struct {
		entry       string
		replacement string
	}{
		{"net.main:view", "net:view"},
		{"net.main:edit", "net:edit"},
		{"services.main:view", "services:view"},
		{"services.main:edit", "services:edit"},
		{"accounts.main:view", "accounts:view"},
		{"settings.main:edit", "settings:edit"},
		{"api.main:view", "api:view"},
	}
	for _, tc := range deprecatedMain {
		t.Run("deprecated-main/"+tc.entry, func(t *testing.T) {
			cfg := terraform.NewResourceConfigRaw(map[string]interface{}{
				"name":   "test-group",
				"groups": []interface{}{tc.entry},
			})
			warns, errs := Resource().Validate(cfg)
			if len(errs) > 0 {
				t.Fatalf("expected deprecated parent key %q to pass without error, got: %v", tc.entry, errs)
			}
			if len(warns) == 0 {
				t.Fatalf("expected deprecation warning for %q, got none", tc.entry)
			}
			if !strings.Contains(warns[0], tc.replacement) {
				t.Fatalf("expected warning for %q to mention %q, got: %s", tc.entry, tc.replacement, warns[0])
			}
		})
	}

	invalid := []string{
		"foo.main:view",
		"unknown.main:edit",
		"net.main:admin",
		"services.main:external-acl",
		"net.bogus:view",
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
			warns, errs := Resource().Validate(cfg)
			if len(errs) == 0 {
				t.Fatalf("expected validation error for %q, got none", entry)
			}
			if len(warns) > 0 {
				t.Fatalf("expected no warnings for invalid entry %q, got: %v", entry, warns)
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
		"PKEY_LEDGER",
		"SERVER_CLUSTER",
		"SERVER_CLUSTER_TEMPLATE",
		"DHCP",
		"LICENSE_KEY",
	}
	for _, sec := range mustBeReadOnly {
		if !slices.Contains(readOnly, sec) {
			t.Errorf("expected %s in readOnly list for %v", sec, groups)
		}
	}

	mustBeVisible := []string{"VPC", "VPC_PEERING", "NETWORK_LINKS", "SERVER_CLUSTER", "SERVER_CLUSTER_TEMPLATE", "DHCP", "DYNAMIC_VPC_GROUP", "PKEY_LEDGER"}
	for _, sec := range mustBeVisible {
		if slices.Contains(hidden, sec) {
			t.Errorf("expected %s to be visible (not hidden) for %v", sec, groups)
		}
	}

	mustBeHidden := []string{"LICENSE_KEY", "USERS"}
	for _, sec := range mustBeHidden {
		if !slices.Contains(hidden, sec) {
			t.Errorf("expected %s in hidden list for %v", sec, groups)
		}
	}

	// Deferred sections must never be emitted so existing groups keep their access.
	for _, sec := range []string{"TELESCOPE", "DASHBOARD", "TRAFFIC_BOARDS", "AUDIT_LOGS", "EVENT_LOGS", "REMOTE_COMMANDS", "MF_REBOOT", "MF_UPDATE"} {
		if slices.Contains(hidden, sec) || slices.Contains(readOnly, sec) {
			t.Errorf("deferred section %s must not be in hidden or readOnly", sec)
		}
	}
}

func TestDeprecatedMainKeysMatchParentPermissions(t *testing.T) {
	cases := []struct {
		name      string
		legacy    []string
		canonical []string
	}{
		{
			name:      "net.main:view matches net:view",
			legacy:    []string{"net.main:view"},
			canonical: []string{"net:view"},
		},
		{
			name:      "services.main:edit matches services:edit",
			legacy:    []string{"services.main:edit"},
			canonical: []string{"services:edit"},
		},
		{
			name:      "combined legacy main keys match canonical parent keys",
			legacy:    []string{"net.main:view", "services.main:edit"},
			canonical: []string{"net:view", "services:edit"},
		},
		{
			name:      "all parent main keys match canonical parent keys",
			legacy:    []string{"accounts.main:view", "api.main:view", "net.main:view", "services.main:edit", "settings.main:edit"},
			canonical: []string{"accounts:view", "api:view", "net:view", "services:edit", "settings:edit"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			legacyEH, legacyERO := makeExceptionList(parseGroups(strings.Join(tc.legacy, ",")), mappings.getMap())
			legacyHidden, legacyReadOnly := makePermLists(legacyEH, legacyERO, sectionNames)

			canonEH, canonERO := makeExceptionList(parseGroups(strings.Join(tc.canonical, ",")), mappings.getMap())
			canonHidden, canonReadOnly := makePermLists(canonEH, canonERO, sectionNames)

			if !slices.Equal(legacyHidden, canonHidden) {
				t.Fatalf("hidden mismatch for %v vs %v:\nlegacy: %v\ncanon:  %v", tc.legacy, tc.canonical, legacyHidden, canonHidden)
			}
			if !slices.Equal(legacyReadOnly, canonReadOnly) {
				t.Fatalf("readOnly mismatch for %v vs %v:\nlegacy: %v\ncanon:  %v", tc.legacy, tc.canonical, legacyReadOnly, canonReadOnly)
			}
		})
	}

	// Verify end-to-end resourceCreate sends the exact same payload for legacy .main keys.
	type payload struct {
		Hidden   []string `json:"hidden"`
		ReadOnly []string `json:"readOnly"`
	}
	var payloads []payload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var body payload
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode POST body: %v", err)
		}
		payloads = append(payloads, body)
		_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"id":61}}`))
	}))
	defer srv.Close()

	clientset, err := api.Client(srv.URL, "user", "pass", 5)
	if err != nil {
		t.Fatalf("api.Client: %v", err)
	}

	for _, groups := range [][]interface{}{
		{"net.main:view", "services.main:edit"},
		{"net:view", "services:edit"},
	} {
		d := schema.TestResourceDataRaw(t, Resource().Schema, map[string]interface{}{
			"name":   "compat-group",
			"groups": groups,
		})
		if err := resourceCreate(d, clientset); err != nil {
			t.Fatalf("resourceCreate(%v): %v", groups, err)
		}
	}

	if len(payloads) != 2 {
		t.Fatalf("expected 2 POST payloads, got %d", len(payloads))
	}
	if !slices.Equal(payloads[0].Hidden, payloads[1].Hidden) {
		t.Fatalf("POST hidden differs:\nlegacy: %v\ncanon:  %v", payloads[0].Hidden, payloads[1].Hidden)
	}
	if !slices.Equal(payloads[0].ReadOnly, payloads[1].ReadOnly) {
		t.Fatalf("POST readOnly differs:\nlegacy: %v\ncanon:  %v", payloads[0].ReadOnly, payloads[1].ReadOnly)
	}
	if !slices.Contains(payloads[0].ReadOnly, "NET") || slices.Contains(payloads[0].Hidden, "NET") {
		t.Fatalf("expected NET to be visible and read-only, got hidden=%v readOnly=%v", payloads[0].Hidden, payloads[0].ReadOnly)
	}
	if slices.Contains(payloads[0].Hidden, "SERVICES") || slices.Contains(payloads[0].ReadOnly, "SERVICES") {
		t.Fatalf("expected SERVICES to be editable (neither hidden nor readOnly), got hidden=%v readOnly=%v", payloads[0].Hidden, payloads[0].ReadOnly)
	}
}

func TestDeprecatedInventoryProfilesIsCleanNoOp(t *testing.T) {
	params := parseGroups("net.inventoryprofiles:view")
	exceptHidden, exceptReadOnly := makeExceptionList(params, mappings.getMap())
	if len(exceptHidden) != 0 || len(exceptReadOnly) != 0 {
		t.Fatalf("expected empty exception maps for deprecated no-op key, got hidden=%v readOnly=%v", exceptHidden, exceptReadOnly)
	}
}

func TestFullEditEmitsEmptyArraysNotNull(t *testing.T) {
	groups := []string{"services:edit", "net:edit", "accounts:edit", "settings:edit", "api:edit"}
	params := parseGroups(strings.Join(groups, ","))
	exceptHidden, exceptReadOnly := makeExceptionList(params, mappings.getMap())
	hidden, readOnly := makePermLists(exceptHidden, exceptReadOnly, sectionNames)

	if hidden == nil || len(hidden) != 0 {
		t.Fatalf("expected non-nil empty hidden slice, got %#v", hidden)
	}
	if readOnly == nil || len(readOnly) != 0 {
		t.Fatalf("expected non-nil empty readOnly slice, got %#v", readOnly)
	}
	b, _ := json.Marshal(map[string][]string{"hidden": hidden, "readOnly": readOnly})
	if string(b) != `{"hidden":[],"readOnly":[]}` {
		t.Fatalf("unexpected JSON for full-edit group: %s", string(b))
	}
}

func TestCreateAndUpdateProduceIdenticalPermissions(t *testing.T) {
	type payload struct {
		Hidden   []string `json:"hidden"`
		ReadOnly []string `json:"readOnly"`
	}
	var postBody, putBody payload

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodPost:
			if err := json.NewDecoder(r.Body).Decode(&postBody); err != nil {
				t.Errorf("decode POST body: %v", err)
			}
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"id":42}}`))
		case http.MethodPut:
			if err := json.NewDecoder(r.Body).Decode(&putBody); err != nil {
				t.Errorf("decode PUT body: %v", err)
			}
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"id":42}}`))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	clientset, err := api.Client(srv.URL, "user", "pass", 5)
	if err != nil {
		t.Fatalf("api.Client: %v", err)
	}

	rawCfg := map[string]interface{}{
		"name":        "read-only-example",
		"description": "desc",
		"groups":      []interface{}{"services:view", "net:view", "net.inventoryprofiles:view"},
	}
	dCreate := schema.TestResourceDataRaw(t, Resource().Schema, rawCfg)
	if err := resourceCreate(dCreate, clientset); err != nil {
		t.Fatalf("resourceCreate: %v", err)
	}

	dUpdate := schema.TestResourceDataRaw(t, Resource().Schema, rawCfg)
	dUpdate.SetId("42")
	if err := resourceUpdate(dUpdate, clientset); err != nil {
		t.Fatalf("resourceUpdate: %v", err)
	}

	if !slices.Equal(postBody.Hidden, putBody.Hidden) {
		t.Fatalf("Create and Update hidden differ:\nPOST: %v\nPUT:  %v", postBody.Hidden, putBody.Hidden)
	}
	if !slices.Equal(postBody.ReadOnly, putBody.ReadOnly) {
		t.Fatalf("Create and Update readOnly differ:\nPOST: %v\nPUT:  %v", postBody.ReadOnly, putBody.ReadOnly)
	}
	for _, sec := range []string{"VPC", "VPC_PEERING", "NETWORK_LINKS", "SERVER_CLUSTER", "SERVER_CLUSTER_TEMPLATE", "LICENSE_KEY", "DHCP", "DYNAMIC_VPC_GROUP", "PKEY_LEDGER"} {
		if !slices.Contains(putBody.ReadOnly, sec) {
			t.Errorf("PUT readOnly missing %s", sec)
		}
	}
}

func TestUpdatePropagatesHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"isSuccess":false,"message":"permission denied"}`))
	}))
	defer srv.Close()

	clientset, err := api.Client(srv.URL, "user", "pass", 5)
	if err != nil {
		t.Fatalf("api.Client: %v", err)
	}

	d := schema.TestResourceDataRaw(t, Resource().Schema, map[string]interface{}{
		"name":   "read-only-example",
		"groups": []interface{}{"services:view", "net:view"},
	})
	d.SetId("42")

	if err := resourceUpdate(d, clientset); err == nil {
		t.Fatalf("expected error on HTTP 403 from PUT, got nil")
	}
}
