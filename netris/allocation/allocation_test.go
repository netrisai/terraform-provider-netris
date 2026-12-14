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

	t.Run("existing default vpc state leaves vpcid unset on read and plans no changes", func(t *testing.T) {
		cfg := map[string]interface{}{
			"name":   "default-alloc",
			"prefix": "10.0.0.0/16",
		}
		d := res.Data(&terraform.InstanceState{
			ID: "10",
			Attributes: map[string]string{
				"id":     "10",
				"name":   "default-alloc",
				"prefix": "10.0.0.0/16",
			},
		})

		if err := resourceRead(d, clientset); err != nil {
			t.Fatalf("resourceRead: %v", err)
		}
		if got := d.Get("vpcid").(int); got != 0 {
			t.Fatalf("vpcid = %d, want 0 (unset)", got)
		}
		if got, ok := d.State().Attributes["vpcid"]; ok && got != "" {
			t.Fatalf("state vpcid = %q, want unset", got)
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

		// Changing vpcid to a non-zero VPC must still trigger ForceNew.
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
			t.Fatalf("expected ForceNew diff for vpcid unset->5, got %s", diff.GoString())
		}

		// State that already tracks vpcid = 1 keeps it on read and still suppresses vpcid = 0.
		dWithVpc := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{
			"name":   "default-alloc",
			"prefix": "10.0.0.0/16",
			"vpcid":  1,
		})
		dWithVpc.SetId("10")
		if err := resourceRead(dWithVpc, clientset); err != nil {
			t.Fatalf("resourceRead(vpcid=1): %v", err)
		}
		if got := dWithVpc.Get("vpcid").(int); got != 1 {
			t.Fatalf("vpcid = %d, want 1", got)
		}
		diff, err = res.Diff(dWithVpc.State(), terraform.NewResourceConfigRaw(cfgZero), nil)
		if err != nil {
			t.Fatalf("Diff(state vpcid=1, cfg vpcid=0): %v", err)
		}
		if !diff.Empty() {
			t.Fatalf("expected empty diff for state vpcid=1 with cfg vpcid=0, got %s", diff.GoString())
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

func TestAllocationImportAbortsOnMalformedOrDeniedVPCList(t *testing.T) {
	t.Run("200 isSuccess false null data on VPC list aborts import without adopting default VPC match", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
					{"id":12,"type":"allocation","name":"default-alloc","prefix":"10.0.0.0/16","vpc":{"id":1,"name":"System"}}
				]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vpc":
				_, _ = w.Write([]byte(`{"isSuccess":false,"data":null,"message":"vpc list failed"}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		clientset, err := api.Client(srv.URL, "user", "pass", 5)
		if err != nil {
			t.Fatalf("api.Client: %v", err)
		}

		d := Resource().Data(nil)
		d.SetId("10.0.0.0/16")
		imported, err := resourceImport(d, clientset)
		if err == nil {
			t.Fatalf("expected error on isSuccess=false VPC list, got imported=%v", imported)
		}
		if len(imported) != 0 {
			t.Fatalf("expected nil/empty imported slice on error, got %v", imported)
		}
		if d.Id() == "12" {
			t.Fatalf("must not write matched allocation ID 12 when VPC scan failed")
		}
	})

	t.Run("403 on VPC list returns hint to use vpcid,prefix", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
					{"id":12,"type":"allocation","name":"default-alloc","prefix":"10.0.0.0/16","vpc":{"id":1,"name":"System"}}
				]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vpc":
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"isSuccess":false,"message":"forbidden"}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		clientset, err := api.Client(srv.URL, "user", "pass", 5)
		if err != nil {
			t.Fatalf("api.Client: %v", err)
		}

		d := Resource().Data(nil)
		d.SetId("10.0.0.0/16")
		_, err = resourceImport(d, clientset)
		if err == nil {
			t.Fatalf("expected error on 403 VPC list, got nil")
		}
		if !strings.Contains(err.Error(), `"<vpcid>,10.0.0.0/16"`) {
			t.Fatalf("expected error to suggest <vpcid>,<prefix>, got: %v", err)
		}
	})

	t.Run("200 isSuccess false on secondary VPC IPAM aborts import", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam":
				if r.URL.Query().Get("filterByVpc") == "5" {
					_, _ = w.Write([]byte(`{"isSuccess":false,"data":null,"message":"ipam lookup failed"}`))
					return
				}
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
					{"id":12,"type":"allocation","name":"default-alloc","prefix":"10.0.0.0/16","vpc":{"id":1,"name":"System"}}
				]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vpc":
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

		d := Resource().Data(nil)
		d.SetId("10.0.0.0/16")
		_, err = resourceImport(d, clientset)
		if err == nil {
			t.Fatalf("expected error when secondary VPC IPAM returned isSuccess=false, got nil")
		}
	})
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

func TestAllocationImportValidationEdgeCases(t *testing.T) {
	t.Run("explicit vpcid,prefix rejects mismatched VPC when controller ignores filterByVpc", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
				{"id":12,"type":"allocation","name":"default-alloc","prefix":"10.0.0.0/16","vpc":{"id":1,"name":"System"}}
			]}`))
		}))
		defer srv.Close()

		clientset, err := api.Client(srv.URL, "user", "pass", 5)
		if err != nil {
			t.Fatalf("api.Client: %v", err)
		}

		d := Resource().Data(nil)
		d.SetId("2,10.0.0.0/16")
		imported, err := resourceImport(d, clientset)
		if err == nil {
			t.Fatalf("expected error when VPC 1 was returned for requested VPC 2, got imported=%v", imported)
		}
		if len(imported) != 0 {
			t.Fatalf("expected empty imported slice on error, got %v", imported)
		}
		if d.Id() == "12" {
			t.Fatalf("must not import VPC 1 allocation when VPC 2 was requested")
		}
	})

	t.Run("explicit vpcid,prefix picks matching VPC when unfiltered list contains multiple VPCs", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
				{"id":12,"type":"allocation","name":"v1-alloc","prefix":"10.0.0.0/16","vpc":{"id":1,"name":"System"}},
				{"id":22,"type":"allocation","name":"v2-alloc","prefix":"10.0.0.0/16","vpc":{"id":2,"name":"tenant-vpc"}}
			]}`))
		}))
		defer srv.Close()

		clientset, err := api.Client(srv.URL, "user", "pass", 5)
		if err != nil {
			t.Fatalf("api.Client: %v", err)
		}

		d := Resource().Data(nil)
		d.SetId("2,10.0.0.0/16")
		imported, err := resourceImport(d, clientset)
		if err != nil {
			t.Fatalf("resourceImport: %v", err)
		}
		if imported[0].Id() != "22" || imported[0].Get("vpcid").(int) != 2 {
			t.Fatalf("got id=%s vpcid=%d, want id=22 vpcid=2", imported[0].Id(), imported[0].Get("vpcid").(int))
		}
	})

	t.Run("rejects matched allocation with non-positive ID", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/api/v2/ipam":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
					{"id":0,"type":"allocation","name":"bad-alloc","prefix":"10.0.0.0/16","vpc":{"id":2,"name":"tenant-vpc"}}
				]}`))
			case "/api/v2/vpc":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":1,"name":"System","isDefault":true}]}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		clientset, err := api.Client(srv.URL, "user", "pass", 5)
		if err != nil {
			t.Fatalf("api.Client: %v", err)
		}

		for _, importID := range []string{"2,10.0.0.0/16", "10.0.0.0/16"} {
			d := Resource().Data(nil)
			d.SetId(importID)
			imported, err := resourceImport(d, clientset)
			if err == nil {
				t.Fatalf("import %q: expected error for id=0, got imported=%v", importID, imported)
			}
			if !strings.Contains(err.Error(), "invalid allocation ID 0") {
				t.Fatalf("import %q: unexpected error: %v", importID, err)
			}
		}
	})

	t.Run("rejects null IPAM entries and null nested children without panic", func(t *testing.T) {
		cases := []struct {
			name string
			body string
		}{
			{
				name: "top-level null element",
				body: `{"isSuccess":true,"data":[null]}`,
			},
			{
				name: "nested null child",
				body: `{"isSuccess":true,"data":[{"id":10,"type":"allocation","prefix":"10.0.0.0/8","vpc":{"id":2},"children":[null]}]}`,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(tc.body))
				}))
				defer srv.Close()

				clientset, err := api.Client(srv.URL, "user", "pass", 5)
				if err != nil {
					t.Fatalf("api.Client: %v", err)
				}

				for _, importID := range []string{"2,10.0.0.0/16", "10.0.0.0/16"} {
					d := Resource().Data(nil)
					d.SetId(importID)
					if _, err := resourceImport(d, clientset); err == nil {
						t.Fatalf("import %q: expected error on %s, got nil", importID, tc.name)
					}
				}
			})
		}
	})

	t.Run("aborts bare import on null or non-positive VPC entry", func(t *testing.T) {
		cases := []struct {
			name    string
			vpcBody string
		}{
			{
				name:    "null VPC entry",
				vpcBody: `{"isSuccess":true,"data":[{"id":1,"name":"System","isDefault":true},null]}`,
			},
			{
				name:    "zero ID VPC entry",
				vpcBody: `{"isSuccess":true,"data":[{"id":1,"name":"System","isDefault":true},{"id":0,"name":"corrupt","isDefault":false}]}`,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					switch r.URL.Path {
					case "/api/v2/ipam":
						_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
							{"id":12,"type":"allocation","name":"default-alloc","prefix":"10.0.0.0/16","vpc":{"id":1,"name":"System"}}
						]}`))
					case "/api/v2/vpc":
						_, _ = w.Write([]byte(tc.vpcBody))
					default:
						w.WriteHeader(http.StatusNotFound)
					}
				}))
				defer srv.Close()

				clientset, err := api.Client(srv.URL, "user", "pass", 5)
				if err != nil {
					t.Fatalf("api.Client: %v", err)
				}

				d := Resource().Data(nil)
				d.SetId("10.0.0.0/16")
				imported, err := resourceImport(d, clientset)
				if err == nil {
					t.Fatalf("%s: expected error aborting bare import, got imported=%v", tc.name, imported)
				}
				if d.Id() == "12" {
					t.Fatalf("%s: must not adopt default VPC match when VPC list is corrupted", tc.name)
				}
			})
		}
	})

	t.Run("explicit vpcid,prefix rejects multiple distinct IDs and deduplicates identical IDs", func(t *testing.T) {
		for _, body := range []string{
			`{"isSuccess":true,"data":[{"id":51,"type":"allocation","name":"a1","prefix":"10.0.0.0/16","vpc":{"id":2}},{"id":81,"type":"allocation","name":"a2","prefix":"10.0.0.0/16","vpc":{"id":2}}]}`,
			`{"isSuccess":true,"data":[{"id":81,"type":"allocation","name":"a2","prefix":"10.0.0.0/16","vpc":{"id":2}},{"id":51,"type":"allocation","name":"a1","prefix":"10.0.0.0/16","vpc":{"id":2}}]}`,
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
			d.SetId("2,10.0.0.0/16")
			_, err = resourceImport(d, clientset)
			srv.Close()
			if err == nil || !strings.Contains(err.Error(), "multiple allocations") || !strings.Contains(err.Error(), "[51 81]") {
				t.Fatalf("expected ambiguity error for [51 81], got: %v", err)
			}
		}

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":51,"type":"allocation","name":"a1","prefix":"10.0.0.0/16","vpc":{"id":2}},{"id":51,"type":"allocation","name":"a1","prefix":"10.0.0.0/16","vpc":{"id":2}}]}`))
		}))
		defer srv.Close()
		clientset, err := api.Client(srv.URL, "user", "pass", 5)
		if err != nil {
			t.Fatalf("api.Client: %v", err)
		}
		d := Resource().Data(nil)
		d.SetId("2,10.0.0.0/16")
		imported, err := resourceImport(d, clientset)
		if err != nil || imported[0].Id() != "51" {
			t.Fatalf("expected deduplicated ID 51, got imported=%v err=%v", imported, err)
		}
	})

	t.Run("bare import rejects missing VPC ID, filtered wrong VPC, and same ID across different VPCs", func(t *testing.T) {
		t.Run("missing vpc id", func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/v2/ipam":
					_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":12,"type":"allocation","name":"a1","prefix":"10.0.0.0/16"}]}`))
				case "/api/v2/vpc":
					_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":1,"name":"System","isDefault":true}]}`))
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()
			clientset, err := api.Client(srv.URL, "user", "pass", 5)
			if err != nil {
				t.Fatalf("api.Client: %v", err)
			}
			d := Resource().Data(nil)
			d.SetId("10.0.0.0/16")
			if _, err := resourceImport(d, clientset); err == nil || !strings.Contains(err.Error(), "missing VPC ID") {
				t.Fatalf("expected missing VPC ID error, got: %v", err)
			}
		})

		t.Run("filtered scan ignores wrong VPC response", func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/v2/ipam":
					if r.URL.Query().Get("filterByVpc") == "2" {
						_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":12,"type":"allocation","name":"a1","prefix":"10.0.0.0/16","vpc":{"id":1}}]}`))
						return
					}
					_, _ = w.Write([]byte(`{"isSuccess":true,"data":[]}`))
				case "/api/v2/vpc":
					_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":1,"name":"System","isDefault":true},{"id":2,"name":"v2","isDefault":false}]}`))
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()
			clientset, err := api.Client(srv.URL, "user", "pass", 5)
			if err != nil {
				t.Fatalf("api.Client: %v", err)
			}
			d := Resource().Data(nil)
			d.SetId("10.0.0.0/16")
			if _, err := resourceImport(d, clientset); err == nil {
				t.Fatalf("expected error when filtered VPC 2 scan returns VPC 1 entry, got nil")
			}
		})

		t.Run("same ID with inconsistent VPC IDs", func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/v2/ipam":
					if r.URL.Query().Get("filterByVpc") == "2" {
						_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":12,"type":"allocation","name":"a1","prefix":"10.0.0.0/16","vpc":{"id":2}}]}`))
						return
					}
					_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":12,"type":"allocation","name":"a1","prefix":"10.0.0.0/16","vpc":{"id":1}}]}`))
				case "/api/v2/vpc":
					_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":1,"name":"System","isDefault":true},{"id":2,"name":"v2","isDefault":false}]}`))
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()
			clientset, err := api.Client(srv.URL, "user", "pass", 5)
			if err != nil {
				t.Fatalf("api.Client: %v", err)
			}
			d := Resource().Data(nil)
			d.SetId("10.0.0.0/16")
			if _, err := resourceImport(d, clientset); err == nil || !strings.Contains(err.Error(), "inconsistent VPC IDs") {
				t.Fatalf("expected inconsistent VPC IDs error, got: %v", err)
			}
		})
	})
}
