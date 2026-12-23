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

	"github.com/hashicorp/terraform-plugin-sdk/terraform"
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

const (
	importedVNetSubnets = `{"isSuccess":true,"data":[
		{"id":31,"prefix":"10.0.0.0/24","type":"subnet","sites":[{"id":1}],"vpc":{"id":2}},
		{"id":32,"prefix":"10.0.1.0/24","type":"subnet","sites":[{"id":1}],"vpc":{"id":2}},
		{"id":33,"prefix":"2001:db8::/64","type":"subnet","sites":[{"id":1}],"vpc":{"id":2}}
	]}`
	importedVNetTagged = `{"isSuccess":true,"data":{
		"id":22,"name":"imported","state":"active","ipFamily":"dual","vlan":0,"vxlanID":5000,
		"tenant":{"id":1},"vpc":{"id":2},"sites":[{"id":1,"name":"s1"}],
		"ports":[
			{"id":101,"port":"swp1","switchName":"sw1","site":{"id":1},"vlan":"100","untagged":false},
			{"id":102,"port":"swp2","switchName":"sw1","site":{"id":1},"vlan":"1","untagged":true},
			{"id":103,"port":"swp3","switchName":"sw2","site":{"id":1},"vlan":"200","untagged":true}
		],
		"gateways":[
			{"prefix":"10.0.0.1/24","vlan":"","dhcpEnabled":true,"dhcp":{"start":"10.0.0.10","end":"10.0.0.20","optionSet":{"id":4}}},
			{"prefix":"10.0.1.1/24","vlan":"","dhcpEnabled":false},
			{"prefix":"2001:db8::1/64","vlan":"","dhcpEnabled":false}
		],
		"portTags":[{"name":"zone1","accessMode":true}]
	}}`
	importedVNetGlobalVlan = `{"isSuccess":true,"data":{
		"id":22,"name":"imported","state":"active","ipFamily":"dual","vlan":300,"vxlanID":5000,
		"tenant":{"id":1},"vpc":{"id":2},"sites":[{"id":1,"name":"s1"}],
		"ports":[
			{"id":101,"port":"swp1","switchName":"sw1","site":{"id":1},"vlan":"300","untagged":true},
			{"id":102,"port":"swp2","switchName":"sw1","site":{"id":1},"vlan":"300","untagged":false}
		],
		"gateways":[]
	}}`
)

func newVNetReadServer(t *testing.T, vnetJSON string) *api.Clientset {
	t.Helper()
	hosts := map[string]string{
		"/api/v2/ipam/hosts/31": `{"isSuccess":true,"data":[{"id":1,"address":"10.0.0.1","subnetID":31}]}`,
		"/api/v2/ipam/hosts/32": `{"isSuccess":true,"data":[{"id":2,"address":"10.0.1.1","subnetID":32}]}`,
		"/api/v2/ipam/hosts/33": `{"isSuccess":true,"data":[{"id":3,"address":"2001:db8::1","subnetID":33}]}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v2/vnet/22":
			_, _ = w.Write([]byte(vnetJSON))
		case r.URL.Path == "/api/v2/ipam/subnets" && r.URL.Query().Get("filterByVpc") == "2":
			_, _ = w.Write([]byte(importedVNetSubnets))
		case hosts[r.URL.Path] != "":
			_, _ = w.Write([]byte(hosts[r.URL.Path]))
		default:
			t.Errorf("unexpected request: %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	cs, err := api.Client(srv.URL, "user", "pass", 5)
	if err != nil {
		t.Fatalf("api.Client: %v", err)
	}
	return cs
}

func readImportedVNet(t *testing.T, cs *api.Clientset) *terraform.InstanceState {
	t.Helper()
	d := Resource().Data(nil)
	d.SetId("22")
	if err := resourceRead(d, cs); err != nil {
		t.Fatalf("resourceRead: %v", err)
	}
	return d.State()
}

func assertNoDiff(t *testing.T, state *terraform.InstanceState, cfg map[string]interface{}) {
	t.Helper()
	diff, err := Resource().Diff(state, terraform.NewResourceConfigRaw(cfg), nil)
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	if !diff.Empty() {
		t.Fatalf("expected empty diff after import, got: %s", diff.GoString())
	}
}

func TestVNetImportReadsPortsGatewaysAndTags(t *testing.T) {
	state := readImportedVNet(t, newVNetReadServer(t, importedVNetTagged))

	attrs := state.Attributes
	if attrs["vpcid"] != "2" {
		t.Fatalf("vpcid = %q, want 2", attrs["vpcid"])
	}
	if attrs["sites.0.interface.#"] != "3" || attrs["sites.0.gateways.#"] != "3" || attrs["sites.0.interfacetag.#"] != "1" {
		t.Fatalf("got interfaces=%s gateways=%s tags=%s, want 3/3/1", attrs["sites.0.interface.#"], attrs["sites.0.gateways.#"], attrs["sites.0.interfacetag.#"])
	}

	assertNoDiff(t, state, map[string]interface{}{
		"name":     "imported",
		"tenantid": 1,
		"vpcid":    2,
		"sites": []interface{}{
			map[string]interface{}{
				"id": 1,
				"interface": []interface{}{
					map[string]interface{}{"id": 101, "vlanid": "100"},
					map[string]interface{}{"id": 102},
					map[string]interface{}{"id": 103, "vlanid": "200", "untagged": "yes"},
				},
				"gateways": []interface{}{
					map[string]interface{}{"prefix": "10.0.0.1/24", "dhcp": "enabled", "dhcpoptionsetid": 4, "dhcpstartip": "10.0.0.10", "dhcpendip": "10.0.0.20"},
					map[string]interface{}{"prefix": "10.0.1.1/24"},
					map[string]interface{}{"prefix": "2001:db8::1/64"},
				},
				"interfacetag": []interface{}{
					map[string]interface{}{"tag": "zone1", "accessmode": true},
				},
			},
		},
	})
}

func TestVNetImportMapsGlobalVlanPorts(t *testing.T) {
	state := readImportedVNet(t, newVNetReadServer(t, importedVNetGlobalVlan))

	assertNoDiff(t, state, map[string]interface{}{
		"name":     "imported",
		"tenantid": 1,
		"vlanid":   "300",
		"sites": []interface{}{
			map[string]interface{}{
				"id": 1,
				"interface": []interface{}{
					map[string]interface{}{"id": 101},
					map[string]interface{}{"id": 102, "untagged": "no"},
				},
			},
		},
	})
}

func TestVNetImportMatchesPortsBlocks(t *testing.T) {
	state := readImportedVNet(t, newVNetReadServer(t, importedVNetGlobalVlan))
	config := func(ports ...interface{}) map[string]interface{} {
		return map[string]interface{}{
			"name":     "imported",
			"tenantid": 1,
			"vlanid":   "300",
			"sites":    []interface{}{map[string]interface{}{"id": 1, "ports": ports}},
		}
	}
	access := map[string]interface{}{"id": 101}
	trunk := map[string]interface{}{"id": 102, "untagged": "no"}

	assertNoDiff(t, state, config(access, trunk))

	for name, ports := range map[string][]interface{}{
		"port removed":  {access},
		"port added":    {access, trunk, map[string]interface{}{"id": 103}},
		"port changed":  {access, map[string]interface{}{"id": 102}},
		"port replaced": {access, map[string]interface{}{"id": 103, "untagged": "no"}},
	} {
		t.Run(name, func(t *testing.T) {
			diff, err := Resource().Diff(state, terraform.NewResourceConfigRaw(config(ports...)), nil)
			if err != nil {
				t.Fatalf("Diff: %v", err)
			}
			if diff.Empty() {
				t.Fatal("expected a diff")
			}
			if got := diff.Attributes["sites.0.interface.#"]; got == nil || got.New != "0" {
				t.Fatalf("sites.0.interface.# = %v, want removal", got)
			}
		})
	}
}
