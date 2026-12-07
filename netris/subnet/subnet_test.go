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

	t.Run("existing system vpc state upgrade plans no changes across refreshes", func(t *testing.T) {
		cfg := map[string]interface{}{
			"name":     "sys-sub",
			"prefix":   "10.0.0.0/24",
			"tenantid": 1,
			"purpose":  "common",
			"siteids":  []interface{}{1},
		}
		d := schema.TestResourceDataRaw(t, res.Schema, cfg)
		d.SetId("10")

		for i := 1; i <= 2; i++ {
			if err := resourceRead(d, clientset); err != nil {
				t.Fatalf("refresh %d: resourceRead: %v", i, err)
			}
			if got := d.Get("vpcid").(int); got != 1 {
				t.Fatalf("refresh %d: vpcid = %d, want 1", i, got)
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

		// Changing vpcid to another non-zero VPC must still trigger ForceNew.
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
			t.Fatalf("expected ForceNew diff for vpcid 1->5, got %s", diff.GoString())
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
