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

package vnet

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	api "github.com/netrisai/netriswebapi/v2"
)

func newVNetListServer(t *testing.T) *api.Clientset {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet || r.URL.Path != "/api/v2/vnet" {
			t.Errorf("unexpected request: %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch r.URL.Query().Get("filterByVpc") {
		case "":
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":11,"name":"default-vnet","vpc":{"id":1,"name":"Default"}}]}`))
		case "2":
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":22,"name":"guest-vnet","vpc":{"id":2,"name":"Guest"}}]}`))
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

func TestVNetImportFromNonDefaultVPC(t *testing.T) {
	cs := newVNetListServer(t)

	d := Resource().Data(nil)
	d.SetId("2,guest-vnet")
	imported, err := resourceImport(d, cs)
	if err != nil {
		t.Fatalf("resourceImport: %v", err)
	}
	if imported[0].Id() != "22" || imported[0].Get("vpcid").(int) != 2 {
		t.Fatalf("got id=%s vpcid=%d, want id=22 vpcid=2", imported[0].Id(), imported[0].Get("vpcid").(int))
	}
}

func TestVNetImportByNameUsesDefaultList(t *testing.T) {
	cs := newVNetListServer(t)

	d := Resource().Data(nil)
	d.SetId("default-vnet")
	imported, err := resourceImport(d, cs)
	if err != nil {
		t.Fatalf("resourceImport: %v", err)
	}
	if imported[0].Id() != "11" || imported[0].Get("vpcid").(int) != 0 {
		t.Fatalf("got id=%s vpcid=%d, want id=11 vpcid=0", imported[0].Id(), imported[0].Get("vpcid").(int))
	}
}

func TestVNetImportErrors(t *testing.T) {
	cs := newVNetListServer(t)

	for _, tc := range []struct {
		importID string
		wantErr  string
	}{
		{importID: "3,guest-vnet", wantErr: "vnet 'guest-vnet' not found in VPC 3"},
		{importID: "abc,guest-vnet", wantErr: "invalid vnet import ID"},
		{importID: "0,guest-vnet", wantErr: "invalid vnet import ID"},
		{importID: "2,", wantErr: "invalid vnet import ID"},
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
