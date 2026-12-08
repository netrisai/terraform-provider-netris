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

package allocation

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/terraform"
	api "github.com/netrisai/netriswebapi/v2"
)

func TestAllocationImportAndUpgradeVpcID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam":
			switch r.URL.Query().Get("filterByVpc") {
			case "", "1":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
					{"id":10,"type":"allocation","name":"default-alloc","prefix":"10.0.0.0/16","vpc":{"id":1,"name":"System"}}
				]}`))
			case "5":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
					{"id":20,"type":"allocation","name":"guest-alloc","prefix":"10.20.0.0/16","vpc":{"id":5,"name":"tenant-vpc"}}
				]}`))
			default:
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[]}`))
			}
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vpc":
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
				{"id":1,"name":"System","isDefault":true},
				{"id":5,"name":"tenant-vpc","isDefault":false}
			]}`))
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

	t.Run("import non-default vpc allocation", func(t *testing.T) {
		d := res.Data(nil)
		d.SetId("10.20.0.0/16")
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

		for _, includeVpc := range []bool{true, false} {
			cfg := map[string]interface{}{
				"name":   "guest-alloc",
				"prefix": "10.20.0.0/16",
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

	t.Run("existing default vpc state upgrade plans no changes", func(t *testing.T) {
		cfg := map[string]interface{}{
			"name":   "default-alloc",
			"prefix": "10.0.0.0/16",
		}
		d := schema.TestResourceDataRaw(t, res.Schema, cfg)
		d.SetId("10")

		if err := resourceRead(d, clientset); err != nil {
			t.Fatalf("resourceRead: %v", err)
		}
		if got := d.Get("vpcid").(int); got != 1 {
			t.Fatalf("vpcid = %d, want 1", got)
		}

		diff, err := res.Diff(d.State(), terraform.NewResourceConfigRaw(cfg), nil)
		if err != nil {
			t.Fatalf("Diff: %v", err)
		}
		if !diff.Empty() {
			t.Fatalf("expected empty diff after upgrade without vpcid, got %s", diff.GoString())
		}

		// Existing config with explicit vpcid = 0 must not trigger ForceNew destroy/recreate.
		cfgZero := map[string]interface{}{
			"name":   "default-alloc",
			"prefix": "10.0.0.0/16",
			"vpcid":  0,
		}
		diff, err = res.Diff(d.State(), terraform.NewResourceConfigRaw(cfgZero), nil)
		if err != nil {
			t.Fatalf("Diff(vpcid=0): %v", err)
		}
		if !diff.Empty() {
			t.Fatalf("expected empty diff with explicit vpcid=0, got %s", diff.GoString())
		}

		// Changing vpcid to another non-zero VPC must still trigger ForceNew.
		cfgOther := map[string]interface{}{
			"name":   "default-alloc",
			"prefix": "10.0.0.0/16",
			"vpcid":  5,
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

func TestAllocationImportPropagatesVPCErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam":
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vpc":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"isSuccess":false,"message":"vpc lookup failed"}`))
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
	d := res.Data(nil)
	d.SetId("10.20.0.0/16")
	_, err = resourceImport(d, clientset)
	if err == nil {
		t.Fatalf("expected error from VPC lookup failure, got nil")
	}
	if err.Error() == "allocation '10.20.0.0/16' not found" {
		t.Fatalf("expected underlying VPC error to propagate, got not-found error: %v", err)
	}
}

func TestAllocationImportOverlappingPrefixesAndDisambiguation(t *testing.T) {
	vpcListCalled := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam":
			switch r.URL.Query().Get("filterByVpc") {
			case "", "1":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
					{"id":10,"type":"allocation","name":"alloc-v1","prefix":"10.0.0.0/16","vpc":{"id":1,"name":"System"}},
					{"id":11,"type":"allocation","name":"v6-v1","prefix":"2001:db8::/32","vpc":{"id":1,"name":"System"}}
				]}`))
			case "5":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
					{"id":20,"type":"allocation","name":"alloc-v5","prefix":"10.0.0.0/16","vpc":{"id":5,"name":"tenant-vpc"}},
					{"id":21,"type":"allocation","name":"v6-v5","prefix":"2001:db8::/32","vpc":{"id":5,"name":"tenant-vpc"}}
				]}`))
			default:
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[]}`))
			}
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vpc":
			vpcListCalled++
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
				{"id":1,"name":"System","isDefault":true},
				{"id":5,"name":"tenant-vpc","isDefault":false}
			]}`))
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

	t.Run("bare overlapping prefix fails with ambiguity error", func(t *testing.T) {
		d := res.Data(nil)
		d.SetId("10.0.0.0/16")
		_, err := resourceImport(d, clientset)
		if err == nil {
			t.Fatalf("expected ambiguity error, got nil")
		}
		if !strings.Contains(err.Error(), "multiple allocations") || !strings.Contains(err.Error(), "[1 5]") {
			t.Fatalf("unexpected ambiguity error: %v", err)
		}
	})

	t.Run("explicit vpcid,prefix imports IPv4 without calling VPC list", func(t *testing.T) {
		vpcListCalled = 0
		d := res.Data(nil)
		d.SetId("5,10.0.0.0/16")
		imported, err := resourceImport(d, clientset)
		if err != nil {
			t.Fatalf("resourceImport: %v", err)
		}
		if imported[0].Id() != "20" || imported[0].Get("vpcid").(int) != 5 {
			t.Fatalf("got id=%s vpcid=%d, want id=20 vpcid=5", imported[0].Id(), imported[0].Get("vpcid").(int))
		}
		if vpcListCalled != 0 {
			t.Fatalf("expected 0 calls to GET /api/v2/vpc, got %d", vpcListCalled)
		}
	})

	t.Run("explicit vpcid,prefix works for IPv6 CIDR", func(t *testing.T) {
		d := res.Data(nil)
		d.SetId("5,2001:db8::/32")
		imported, err := resourceImport(d, clientset)
		if err != nil {
			t.Fatalf("resourceImport IPv6: %v", err)
		}
		if imported[0].Id() != "21" || imported[0].Get("vpcid").(int) != 5 {
			t.Fatalf("got id=%s vpcid=%d, want id=21 vpcid=5", imported[0].Id(), imported[0].Get("vpcid").(int))
		}
	})

	t.Run("invalid vpcid,prefix returns format error", func(t *testing.T) {
		for _, bad := range []string{"abc,10.0.0.0/16", "0,10.0.0.0/16", "5,"} {
			d := res.Data(nil)
			d.SetId(bad)
			if _, err := resourceImport(d, clientset); err == nil {
				t.Fatalf("expected error for %q, got nil", bad)
			}
		}
	})
}
