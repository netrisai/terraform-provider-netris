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

package subnet

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/terraform"
	api "github.com/netrisai/netriswebapi/v2"
)

func TestSubnetImportAndUpgradeVpcID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam/subnets":
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
				{
					"id": 10,
					"type": "subnet",
					"name": "sys-sub",
					"prefix": "10.0.0.0/24",
					"purpose": "common",
					"tenant": {"id": 1, "name": "Admin"},
					"sites": [{"id": 1, "name": "dc1"}],
					"vpc": {"id": 1, "name": "Default"},
					"globalRouting": true
				},
				{
					"id": 20,
					"type": "subnet",
					"name": "guest-sub",
					"prefix": "10.20.0.0/24",
					"purpose": "common",
					"tenant": {"id": 1, "name": "Admin"},
					"sites": [{"id": 1, "name": "dc1"}],
					"vpc": {"id": 5, "name": "tenant-vpc"},
					"globalRouting": true
				}
			]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vpc/1":
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"id":1,"name":"Default","vrfName":"Vrf_1","isSystem":true}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vpc/5":
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"id":5,"name":"tenant-vpc","vrfName":"Vrf_5","isSystem":false}}`))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	clientset, err := api.Client(srv.URL, "user", "pass", 5)
	if err != nil {
		t.Fatalf("api.Client: %v", err)
	}

	res := Resource()

	t.Run("import guest vpc subnet with explicit and omitted vpcid", func(t *testing.T) {
		d := res.Data(nil)
		d.SetId("10.20.0.0/24")
		imported, err := resourceImport(d, clientset)
		if err != nil {
			t.Fatalf("resourceImport: %v", err)
		}
		if err := resourceRead(imported[0], clientset); err != nil {
			t.Fatalf("resourceRead: %v", err)
		}
		if got := imported[0].Get("vpcid").(int); got != 5 {
			t.Fatalf("vpcid = %d, want 5", got)
		}
		if got := imported[0].Get("globalrouting").(bool); !got {
			t.Fatalf("globalrouting = %v, want true", got)
		}

		for _, includeVpc := range []bool{true, false} {
			cfg := map[string]interface{}{
				"name":          "guest-sub",
				"prefix":        "10.20.0.0/24",
				"tenantid":      1,
				"purpose":       "common",
				"siteids":       []interface{}{1},
				"globalrouting": true,
			}
			if includeVpc {
				cfg["vpcid"] = 5
			}
			diff, err := res.Diff(imported[0].State(), terraform.NewResourceConfigRaw(cfg), nil)
			if err != nil {
				t.Fatalf("Diff: %v", err)
			}
			if !diff.Empty() {
				t.Fatalf("includeVpc=%v: expected empty diff, got %s", includeVpc, diff.GoString())
			}
		}
	})

	t.Run("existing system vpc state leaves vpcid unset on read and plans no changes across refreshes", func(t *testing.T) {
		cfg := map[string]interface{}{
			"name":     "sys-sub",
			"prefix":   "10.0.0.0/24",
			"tenantid": 1,
			"purpose":  "common",
			"siteids":  []interface{}{1},
		}
		d := res.Data(&terraform.InstanceState{
			ID: "10",
			Attributes: map[string]string{
				"id":        "10",
				"name":      "sys-sub",
				"prefix":    "10.0.0.0/24",
				"tenantid":  "1",
				"purpose":   "common",
				"siteids.#": "1",
				"siteids.0": "1",
			},
		})

		for i := 1; i <= 2; i++ {
			if err := resourceRead(d, clientset); err != nil {
				t.Fatalf("refresh %d: resourceRead: %v", i, err)
			}
			if got := d.Get("vpcid").(int); got != 0 {
				t.Fatalf("refresh %d: vpcid = %d, want 0 (unset)", i, got)
			}
			if got, ok := d.State().Attributes["vpcid"]; ok && got != "" {
				t.Fatalf("refresh %d: state vpcid = %q, want unset", i, got)
			}
			diff, err := res.Diff(d.State(), terraform.NewResourceConfigRaw(cfg), nil)
			if err != nil {
				t.Fatalf("refresh %d: Diff: %v", i, err)
			}
			if !diff.Empty() {
				t.Fatalf("refresh %d: expected empty diff, got %s", i, diff.GoString())
			}
		}

		// Existing config with explicit vpcid = 0 must not trigger ForceNew destroy/recreate.
		cfgZero := map[string]interface{}{
			"name":     "sys-sub",
			"prefix":   "10.0.0.0/24",
			"tenantid": 1,
			"purpose":  "common",
			"siteids":  []interface{}{1},
			"vpcid":    0,
		}
		diff, err := res.Diff(d.State(), terraform.NewResourceConfigRaw(cfgZero), nil)
		if err != nil {
			t.Fatalf("Diff(vpcid=0): %v", err)
		}
		if !diff.Empty() {
			t.Fatalf("expected empty diff with explicit vpcid=0, got %s", diff.GoString())
		}

		// Changing vpcid to a non-zero VPC must still trigger ForceNew.
		cfgOther := map[string]interface{}{
			"name":     "sys-sub",
			"prefix":   "10.0.0.0/24",
			"tenantid": 1,
			"purpose":  "common",
			"siteids":  []interface{}{1},
			"vpcid":    5,
		}
		diff, err = res.Diff(d.State(), terraform.NewResourceConfigRaw(cfgOther), nil)
		if err != nil {
			t.Fatalf("Diff(vpcid=5): %v", err)
		}
		if diff.Empty() || !diff.Attributes["vpcid"].RequiresNew {
			t.Fatalf("expected ForceNew diff for vpcid unset->5, got %s", diff.GoString())
		}
	})
}

func TestSubnetReadPropagatesVPCLookupError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam/subnets":
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{
				"id": 10,
				"type": "subnet",
				"name": "sys-sub",
				"prefix": "10.0.0.0/24",
				"purpose": "common",
				"tenant": {"id": 1, "name": "Admin"},
				"sites": [{"id": 1, "name": "dc1"}],
				"vpc": {"id": 1, "name": "Default"},
				"globalRouting": true
			}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vpc/1":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"isSuccess":false,"message":"vpc unavailable"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	clientset, err := api.Client(srv.URL, "user", "pass", 5)
	if err != nil {
		t.Fatalf("api.Client: %v", err)
	}

	res := Resource()
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{
		"name":     "sys-sub",
		"prefix":   "10.0.0.0/24",
		"tenantid": 1,
		"purpose":  "common",
		"siteids":  []interface{}{1},
	})
	d.SetId("10")

	if err := resourceRead(d, clientset); err == nil {
		t.Fatalf("expected resourceRead to return VPC lookup error, got nil")
	}
	if d.Get("globalrouting").(bool) {
		t.Fatalf("expected globalrouting to remain false on VPC lookup error")
	}
}

func TestSubnetReadUsesEmbeddedIsSystemWithoutVPCLookup(t *testing.T) {
	vpcCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam/subnets":
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{
				"id": 10,
				"type": "subnet",
				"name": "sys-sub",
				"prefix": "10.0.0.0/24",
				"purpose": "common",
				"tenant": {"id": 2, "name": "TenantA"},
				"sites": [{"id": 1, "name": "dc1"}],
				"vpc": {"id": 1, "name": "Default", "isSystem": true},
				"globalRouting": true
			}]}`))
		case strings.HasPrefix(r.URL.Path, "/api/v2/vpc/"):
			vpcCalls++
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"isSuccess":false,"message":"VPC with id(1) is not found."}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	clientset, err := api.Client(srv.URL, "user", "pass", 5)
	if err != nil {
		t.Fatalf("api.Client: %v", err)
	}

	res := Resource()
	cfg := map[string]interface{}{
		"name":     "sys-sub",
		"prefix":   "10.0.0.0/24",
		"tenantid": 2,
		"purpose":  "common",
		"siteids":  []interface{}{1},
	}
	d := schema.TestResourceDataRaw(t, res.Schema, cfg)
	d.SetId("10")

	for i := 1; i <= 2; i++ {
		if err := resourceRead(d, clientset); err != nil {
			t.Fatalf("refresh %d: resourceRead failed: %v", i, err)
		}
		if d.Get("globalrouting").(bool) {
			t.Fatalf("refresh %d: expected globalrouting to stay false for system VPC", i)
		}
		diff, err := res.Diff(d.State(), terraform.NewResourceConfigRaw(cfg), nil)
		if err != nil {
			t.Fatalf("refresh %d: Diff: %v", i, err)
		}
		if !diff.Empty() {
			t.Fatalf("refresh %d: expected empty diff, got %s", i, diff.GoString())
		}
	}
	if vpcCalls != 0 {
		t.Fatalf("expected 0 calls to /api/v2/vpc/* when vpc.isSystem is in /api/v2/ipam/subnets, got %d", vpcCalls)
	}
}

func TestSubnetReadFallbackToleratesTenantScoped404And403(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusForbidden} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam/subnets":
					_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{
						"id": 10,
						"type": "subnet",
						"name": "sys-sub",
						"prefix": "10.0.0.0/24",
						"purpose": "common",
						"tenant": {"id": 2, "name": "TenantA"},
						"sites": [{"id": 1, "name": "dc1"}],
						"vpc": {"id": 1, "name": "Default"},
						"globalRouting": true
					}]}`))
				case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vpc/1":
					w.WriteHeader(status)
					_, _ = w.Write([]byte(`{"isSuccess":false,"message":"not found or forbidden"}`))
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()

			clientset, err := api.Client(srv.URL, "user", "pass", 5)
			if err != nil {
				t.Fatalf("api.Client: %v", err)
			}

			res := Resource()
			d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{
				"name":     "sys-sub",
				"prefix":   "10.0.0.0/24",
				"tenantid": 2,
				"purpose":  "common",
				"siteids":  []interface{}{1},
			})
			d.SetId("10")

			if err := resourceRead(d, clientset); err != nil {
				t.Fatalf("expected tenant-scoped %d on VPC lookup not to break refresh, got: %v", status, err)
			}
			if d.Get("globalrouting").(bool) {
				t.Fatalf("expected globalrouting to stay false when VPC lookup returns %d for unconfigured vpcid", status)
			}
		})
	}
}

func TestSubnetImportOverlappingPrefixesAndDisambiguation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("filterByVpc") {
		case "":
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
				{"id":10,"type":"subnet","name":"sub-v1","prefix":"10.0.0.0/24","vpc":{"id":1,"name":"System"}},
				{"id":20,"type":"subnet","name":"sub-v5","prefix":"10.0.0.0/24","vpc":{"id":5,"name":"tenant-vpc"}},
				{"id":21,"type":"subnet","name":"sub6-v5","prefix":"2001:db8:1::/64","vpc":{"id":5,"name":"tenant-vpc"}}
			]}`))
		case "5":
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
				{"id":20,"type":"subnet","name":"sub-v5","prefix":"10.0.0.0/24","vpc":{"id":5,"name":"tenant-vpc"}},
				{"id":21,"type":"subnet","name":"sub6-v5","prefix":"2001:db8:1::/64","vpc":{"id":5,"name":"tenant-vpc"}}
			]}`))
		default:
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[]}`))
		}
	}))
	defer srv.Close()

	clientset, err := api.Client(srv.URL, "user", "pass", 5)
	if err != nil {
		t.Fatalf("api.Client: %v", err)
	}
	res := Resource()

	d := res.Data(nil)
	d.SetId("10.0.0.0/24")
	if _, err := resourceImport(d, clientset); err == nil || !strings.Contains(err.Error(), "multiple subnets") {
		t.Fatalf("expected ambiguity error for overlapping subnet prefix, got: %v", err)
	}

	d2 := res.Data(nil)
	d2.SetId("5,10.0.0.0/24")
	imported, err := resourceImport(d2, clientset)
	if err != nil {
		t.Fatalf("resourceImport 5,10.0.0.0/24: %v", err)
	}
	if imported[0].Id() != "20" || imported[0].Get("vpcid").(int) != 5 {
		t.Fatalf("got id=%s vpcid=%d, want id=20 vpcid=5", imported[0].Id(), imported[0].Get("vpcid").(int))
	}

	d3 := res.Data(nil)
	d3.SetId("5,2001:db8:1::/64")
	imported, err = resourceImport(d3, clientset)
	if err != nil {
		t.Fatalf("resourceImport IPv6: %v", err)
	}
	if imported[0].Id() != "21" || imported[0].Get("vpcid").(int) != 5 {
		t.Fatalf("got id=%s vpcid=%d, want id=21 vpcid=5", imported[0].Id(), imported[0].Get("vpcid").(int))
	}
}

func TestSubnetImportValidationEdgeCases(t *testing.T) {
	t.Run("explicit vpcid,prefix rejects mismatched VPC when controller ignores filterByVpc", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
				{"id":12,"type":"subnet","name":"sub-v1","prefix":"10.0.0.0/24","vpc":{"id":1,"name":"System"}}
			]}`))
		}))
		defer srv.Close()

		clientset, err := api.Client(srv.URL, "user", "pass", 5)
		if err != nil {
			t.Fatalf("api.Client: %v", err)
		}

		d := Resource().Data(nil)
		d.SetId("2,10.0.0.0/24")
		imported, err := resourceImport(d, clientset)
		if err == nil {
			t.Fatalf("expected error when VPC 1 was returned for requested VPC 2, got imported=%v", imported)
		}
		if len(imported) != 0 {
			t.Fatalf("expected empty imported slice on error, got %v", imported)
		}
		if d.Id() == "12" {
			t.Fatalf("must not import VPC 1 subnet when VPC 2 was requested")
		}
	})

	t.Run("explicit vpcid,prefix picks matching VPC when unfiltered list contains multiple VPCs", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
				{"id":12,"type":"subnet","name":"sub-v1","prefix":"10.0.0.0/24","vpc":{"id":1,"name":"System"}},
				{"id":22,"type":"subnet","name":"sub-v2","prefix":"10.0.0.0/24","vpc":{"id":2,"name":"tenant-vpc"}}
			]}`))
		}))
		defer srv.Close()

		clientset, err := api.Client(srv.URL, "user", "pass", 5)
		if err != nil {
			t.Fatalf("api.Client: %v", err)
		}

		d := Resource().Data(nil)
		d.SetId("2,10.0.0.0/24")
		imported, err := resourceImport(d, clientset)
		if err != nil {
			t.Fatalf("resourceImport: %v", err)
		}
		if imported[0].Id() != "22" || imported[0].Get("vpcid").(int) != 2 {
			t.Fatalf("got id=%s vpcid=%d, want id=22 vpcid=2", imported[0].Id(), imported[0].Get("vpcid").(int))
		}
	})

	t.Run("rejects matched subnet with non-positive ID", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
				{"id":0,"type":"subnet","name":"bad-sub","prefix":"10.0.0.0/24","vpc":{"id":2,"name":"tenant-vpc"}}
			]}`))
		}))
		defer srv.Close()

		clientset, err := api.Client(srv.URL, "user", "pass", 5)
		if err != nil {
			t.Fatalf("api.Client: %v", err)
		}

		for _, importID := range []string{"2,10.0.0.0/24", "10.0.0.0/24"} {
			d := Resource().Data(nil)
			d.SetId(importID)
			imported, err := resourceImport(d, clientset)
			if err == nil {
				t.Fatalf("import %q: expected error for id=0, got imported=%v", importID, imported)
			}
			if !strings.Contains(err.Error(), "invalid subnet ID 0") {
				t.Fatalf("import %q: unexpected error: %v", importID, err)
			}
		}
	})

	t.Run("rejects null entries, null children, and isSuccess=false without panic", func(t *testing.T) {
		cases := []struct {
			name   string
			status int
			body   string
		}{
			{
				name:   "top-level null element",
				status: http.StatusOK,
				body:   `{"isSuccess":true,"data":[null]}`,
			},
			{
				name:   "nested null child",
				status: http.StatusOK,
				body:   `{"isSuccess":true,"data":[{"id":10,"type":"allocation","prefix":"10.0.0.0/16","vpc":{"id":2},"children":[null]}]}`,
			},
			{
				name:   "200 isSuccess false null data",
				status: http.StatusOK,
				body:   `{"isSuccess":false,"data":null,"message":"failed"}`,
			},
			{
				name:   "HTTP 500",
				status: http.StatusInternalServerError,
				body:   `{"isSuccess":false,"message":"server error"}`,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(tc.body))
				}))
				defer srv.Close()

				clientset, err := api.Client(srv.URL, "user", "pass", 5)
				if err != nil {
					t.Fatalf("api.Client: %v", err)
				}

				for _, importID := range []string{"2,10.0.0.0/24", "10.0.0.0/24"} {
					d := Resource().Data(nil)
					d.SetId(importID)
					_, err := resourceImport(d, clientset)
					if err == nil {
						t.Fatalf("import %q (%s): expected error, got nil", importID, tc.name)
					}
					if strings.Contains(err.Error(), "not found") {
						t.Fatalf("import %q (%s): expected diagnostic error, not not-found: %v", importID, tc.name, err)
					}
				}
			})
		}
	})

	t.Run("explicit vpcid,prefix rejects multiple distinct IDs and deduplicates identical IDs", func(t *testing.T) {
		for _, body := range []string{
			`{"isSuccess":true,"data":[{"id":51,"type":"subnet","name":"s1","prefix":"10.0.0.0/24","vpc":{"id":2}},{"id":81,"type":"subnet","name":"s2","prefix":"10.0.0.0/24","vpc":{"id":2}}]}`,
			`{"isSuccess":true,"data":[{"id":81,"type":"subnet","name":"s2","prefix":"10.0.0.0/24","vpc":{"id":2}},{"id":51,"type":"subnet","name":"s1","prefix":"10.0.0.0/24","vpc":{"id":2}}]}`,
		} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(body))
			}))
			clientset, err := api.Client(srv.URL, "user", "pass", 5)
			if err != nil {
				srv.Close()
				t.Fatalf("api.Client: %v", err)
			}
			d := Resource().Data(nil)
			d.SetId("2,10.0.0.0/24")
			_, err = resourceImport(d, clientset)
			srv.Close()
			if err == nil || !strings.Contains(err.Error(), "multiple subnets") || !strings.Contains(err.Error(), "[51 81]") {
				t.Fatalf("expected ambiguity error for [51 81], got: %v", err)
			}
		}

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":51,"type":"subnet","name":"s1","prefix":"10.0.0.0/24","vpc":{"id":2}},{"id":51,"type":"subnet","name":"s1","prefix":"10.0.0.0/24","vpc":{"id":2}}]}`))
		}))
		defer srv.Close()
		clientset, err := api.Client(srv.URL, "user", "pass", 5)
		if err != nil {
			t.Fatalf("api.Client: %v", err)
		}
		d := Resource().Data(nil)
		d.SetId("2,10.0.0.0/24")
		imported, err := resourceImport(d, clientset)
		if err != nil || imported[0].Id() != "51" {
			t.Fatalf("expected deduplicated ID 51, got imported=%v err=%v", imported, err)
		}
	})

	t.Run("bare import rejects missing VPC ID and same ID across different VPCs", func(t *testing.T) {
		t.Run("missing vpc id", func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":12,"type":"subnet","name":"s1","prefix":"10.0.0.0/24"}]}`))
			}))
			defer srv.Close()
			clientset, err := api.Client(srv.URL, "user", "pass", 5)
			if err != nil {
				t.Fatalf("api.Client: %v", err)
			}
			d := Resource().Data(nil)
			d.SetId("10.0.0.0/24")
			if _, err := resourceImport(d, clientset); err == nil || !strings.Contains(err.Error(), "missing VPC ID") {
				t.Fatalf("expected missing VPC ID error, got: %v", err)
			}
		})

		t.Run("same ID with inconsistent VPC IDs", func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":12,"type":"subnet","name":"s1","prefix":"10.0.0.0/24","vpc":{"id":1}},{"id":12,"type":"subnet","name":"s1","prefix":"10.0.0.0/24","vpc":{"id":2}}]}`))
			}))
			defer srv.Close()
			clientset, err := api.Client(srv.URL, "user", "pass", 5)
			if err != nil {
				t.Fatalf("api.Client: %v", err)
			}
			d := Resource().Data(nil)
			d.SetId("10.0.0.0/24")
			if _, err := resourceImport(d, clientset); err == nil || !strings.Contains(err.Error(), "inconsistent VPC IDs") {
				t.Fatalf("expected inconsistent VPC IDs error, got: %v", err)
			}
		})
	})
}
