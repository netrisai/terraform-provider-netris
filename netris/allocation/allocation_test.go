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

	"github.com/hashicorp/terraform-plugin-sdk/terraform"
	api "github.com/netrisai/netriswebapi/v2"
)

const (
	defaultVPCAllocations = `{"isSuccess":true,"data":[{"id":11,"name":"default-alloc","prefix":"10.10.0.0/16","type":"allocation","vpc":{"id":1,"name":"Default"}}]}`
	guestVPCAllocations   = `{"isSuccess":true,"data":[{"id":22,"name":"guest-alloc","prefix":"10.50.0.0/16","type":"allocation","vpc":{"id":2,"name":"Guest"}}]}`
)

func newIPAMServer(t *testing.T) *api.Clientset {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet || r.URL.Path != "/api/v2/ipam" {
			t.Errorf("unexpected request: %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch r.URL.Query().Get("filterByVpc") {
		case "":
			_, _ = w.Write([]byte(defaultVPCAllocations))
		case "2":
			_, _ = w.Write([]byte(guestVPCAllocations))
		default:
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[]}`))
		}
	}))
	t.Cleanup(srv.Close)

	cs, err := api.Client(srv.URL, "user", "pass", 5)
	if err != nil {
		t.Fatalf("api.Client: %v", err)
	}
	return cs
}

func TestAllocationImportFromNonDefaultVPC(t *testing.T) {
	cs := newIPAMServer(t)
	res := Resource()

	d := res.Data(nil)
	d.SetId("2,10.50.0.0/16")
	imported, err := resourceImport(d, cs)
	if err != nil {
		t.Fatalf("resourceImport: %v", err)
	}
	if imported[0].Id() != "22" || imported[0].Get("vpcid").(int) != 2 {
		t.Fatalf("got id=%s vpcid=%d, want id=22 vpcid=2", imported[0].Id(), imported[0].Get("vpcid").(int))
	}

	if err := resourceRead(imported[0], cs); err != nil {
		t.Fatalf("resourceRead: %v", err)
	}
	if got := imported[0].Get("vpcid").(int); got != 2 {
		t.Fatalf("vpcid after Read = %d, want 2", got)
	}

	cfg := map[string]interface{}{
		"name":   "guest-alloc",
		"prefix": "10.50.0.0/16",
		"vpcid":  2,
	}
	diff, err := res.Diff(imported[0].State(), terraform.NewResourceConfigRaw(cfg), nil)
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	if !diff.Empty() {
		t.Fatalf("expected empty diff after import, got: %s", diff.GoString())
	}
}

func TestAllocationImportByPrefixUsesDefaultVPC(t *testing.T) {
	cs := newIPAMServer(t)
	res := Resource()

	d := res.Data(nil)
	d.SetId("10.10.0.0/16")
	imported, err := resourceImport(d, cs)
	if err != nil {
		t.Fatalf("resourceImport: %v", err)
	}
	if imported[0].Id() != "11" || imported[0].Get("vpcid").(int) != 0 {
		t.Fatalf("got id=%s vpcid=%d, want id=11 vpcid=0", imported[0].Id(), imported[0].Get("vpcid").(int))
	}

	if err := resourceRead(imported[0], cs); err != nil {
		t.Fatalf("resourceRead: %v", err)
	}
	if got := imported[0].Get("vpcid").(int); got != 1 {
		t.Fatalf("vpcid after Read = %d, want 1", got)
	}

	for name, cfg := range map[string]map[string]interface{}{
		"explicit vpcid": {"name": "default-alloc", "prefix": "10.10.0.0/16", "vpcid": 1},
		"omitted vpcid":  {"name": "default-alloc", "prefix": "10.10.0.0/16"},
	} {
		t.Run(name, func(t *testing.T) {
			diff, err := res.Diff(imported[0].State(), terraform.NewResourceConfigRaw(cfg), nil)
			if err != nil {
				t.Fatalf("Diff: %v", err)
			}
			if !diff.Empty() {
				t.Fatalf("expected empty diff after import, got: %s", diff.GoString())
			}
		})
	}
}

func TestAllocationImportErrors(t *testing.T) {
	cs := newIPAMServer(t)

	for _, tc := range []struct {
		importID string
		wantErr  string
	}{
		{importID: "10.50.0.0/16", wantErr: "allocation '10.50.0.0/16' not found"},
		{importID: "3,10.50.0.0/16", wantErr: "allocation '10.50.0.0/16' not found in VPC 3"},
		{importID: "abc,10.50.0.0/16", wantErr: "invalid allocation import ID"},
		{importID: "0,10.50.0.0/16", wantErr: "invalid allocation import ID"},
		{importID: "2,", wantErr: "invalid allocation import ID"},
	} {
		t.Run(tc.importID, func(t *testing.T) {
			d := Resource().Data(nil)
			d.SetId(tc.importID)
			if _, err := resourceImport(d, cs); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got: %v", tc.wantErr, err)
			}
		})
	}
}
