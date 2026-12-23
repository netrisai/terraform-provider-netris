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

	"github.com/hashicorp/terraform-plugin-sdk/terraform"
	api "github.com/netrisai/netriswebapi/v2"
)

const (
	defaultVPCSubnets = `{"isSuccess":true,"data":[{"id":11,"name":"default-subnet","prefix":"10.10.1.0/24","type":"subnet","purpose":"common","tenant":{"id":1},"sites":[{"id":1}],"vpc":{"id":1,"name":"Default"}}]}`
	guestVPCSubnets   = `{"isSuccess":true,"data":[{"id":22,"name":"guest-subnet","prefix":"10.50.1.0/24","type":"subnet","purpose":"common","tenant":{"id":1},"sites":[{"id":1}],"vpc":{"id":2,"name":"Guest"}}]}`
)

func newSubnetServer(t *testing.T) *api.Clientset {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet || r.URL.Path != "/api/v2/ipam/subnets" {
			t.Errorf("unexpected request: %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch r.URL.Query().Get("filterByVpc") {
		case "":
			_, _ = w.Write([]byte(defaultVPCSubnets))
		case "2":
			_, _ = w.Write([]byte(guestVPCSubnets))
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

func TestSubnetImportFromNonDefaultVPC(t *testing.T) {
	cs := newSubnetServer(t)
	res := Resource()

	d := res.Data(nil)
	d.SetId("2,10.50.1.0/24")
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
		"name":     "guest-subnet",
		"prefix":   "10.50.1.0/24",
		"tenantid": 1,
		"purpose":  "common",
		"siteids":  []interface{}{1},
		"vpcid":    2,
	}
	diff, err := res.Diff(imported[0].State(), terraform.NewResourceConfigRaw(cfg), nil)
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	if !diff.Empty() {
		t.Fatalf("expected empty diff after import, got: %s", diff.GoString())
	}
}

func TestSubnetImportByPrefixUsesDefaultVPC(t *testing.T) {
	cs := newSubnetServer(t)
	res := Resource()

	d := res.Data(nil)
	d.SetId("10.10.1.0/24")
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
		"explicit vpcid": {"name": "default-subnet", "prefix": "10.10.1.0/24", "tenantid": 1, "purpose": "common", "siteids": []interface{}{1}, "vpcid": 1},
		"omitted vpcid":  {"name": "default-subnet", "prefix": "10.10.1.0/24", "tenantid": 1, "purpose": "common", "siteids": []interface{}{1}},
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

func TestSubnetImportErrors(t *testing.T) {
	cs := newSubnetServer(t)

	for _, tc := range []struct {
		importID string
		wantErr  string
	}{
		{importID: "10.50.1.0/24", wantErr: "subnet '10.50.1.0/24' not found"},
		{importID: "3,10.50.1.0/24", wantErr: "subnet '10.50.1.0/24' not found in VPC 3"},
		{importID: "abc,10.50.1.0/24", wantErr: "invalid subnet import ID"},
		{importID: "-1,10.50.1.0/24", wantErr: "invalid subnet import ID"},
		{importID: "2, ", wantErr: "invalid subnet import ID"},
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
