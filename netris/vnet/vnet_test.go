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
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/terraform"
	api "github.com/netrisai/netriswebapi/v2"
)

func newVNetTestServer(t *testing.T, vnetJSON string, vpcID int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vnet":
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":42,"name":"my-vnet"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vnet/42":
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":` + vnetJSON + `}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam/subnets":
			if got := r.URL.Query().Get("filterByVpc"); vpcID > 0 && got != fmt.Sprintf("%d", vpcID) {
				t.Errorf("GET /api/v2/ipam/subnets filterByVpc = %q, want %d", got, vpcID)
			}
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
				{"id":101,"type":"subnet","prefix":"10.10.0.0/24","sites":[{"id":1,"name":"dc1"}],"vpc":{"id":` + fmt.Sprintf("%d", vpcID) + `}},
				{"id":102,"type":"subnet","prefix":"10.20.0.0/24","sites":[{"id":1,"name":"dc1"}],"vpc":{"id":` + fmt.Sprintf("%d", vpcID) + `}},
				{"id":103,"type":"subnet","prefix":"2001:db8:acad::/64","sites":[{"id":1,"name":"dc1"}],"vpc":{"id":` + fmt.Sprintf("%d", vpcID) + `}}
			]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam/hosts/101":
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":1,"address":"10.10.0.1","subnetID":101}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam/hosts/102":
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":2,"address":"10.20.0.1","subnetID":102}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam/hosts/103":
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":3,"address":"2001:0db8:acad::1","subnetID":103}]}`))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func TestVNetImportPopulatesGatewaysPortsTagsAndVpcID(t *testing.T) {
	vnetJSON := `{
		"id": 42,
		"name": "my-vnet",
		"tenant": {"id": 1, "name": "Admin"},
		"state": "active",
		"ipFamily": "dual",
		"l3vpn": true,
		"dynamicVrf": false,
		"vlan": 0,
		"vxlanID": 10042,
		"vpc": {"id": 5, "name": "tenant-vpc"},
		"sites": [{"id": 1, "name": "dc1"}],
		"ports": [
			{"id": 158, "port": "swp1", "switchName": "sw01", "vlan": "2", "site": {"id": 1, "name": "dc1"}},
			{"id": 264, "port": "swp2", "switchName": "sw01", "vlan": "2", "site": {"id": 1, "name": "dc1"}},
			{"id": 267, "port": "swp3", "switchName": "sw02", "vlan": "10", "site": {"id": 1, "name": "dc1"}}
		],
		"gateways": [
			{
				"prefix": "10.10.0.1/24",
				"vlan": "",
				"dhcpEnabled": true,
				"dhcp": {"optionSet": {"id": 7, "name": "opt1"}, "start": "10.10.0.10", "end": "10.10.0.200"}
			},
			{
				"prefix": "10.20.0.1/24",
				"vlan": "",
				"dhcpEnabled": false
			},
			{
				"prefix": "2001:db8:acad::1/64",
				"vlan": "",
				"dhcpEnabled": false
			}
		],
		"portTags": [
			{"name": "zone1", "accessMode": true}
		],
		"tags": ["prod"]
	}`

	srv := newVNetTestServer(t, vnetJSON, 5)
	defer srv.Close()

	clientset, err := api.Client(srv.URL, "user", "pass", 5)
	if err != nil {
		t.Fatalf("api.Client: %v", err)
	}

	res := Resource()
	importData := res.Data(nil)
	importData.SetId("my-vnet")

	imported, err := resourceImport(importData, clientset)
	if err != nil {
		t.Fatalf("resourceImport: %v", err)
	}
	if len(imported) != 1 || imported[0].Id() != "42" {
		t.Fatalf("imported = %#v, want id 42", imported)
	}

	if err := resourceRead(imported[0], clientset); err != nil {
		t.Fatalf("resourceRead after import: %v", err)
	}

	state := imported[0].State()
	if got := imported[0].Get("vpcid").(int); got != 5 {
		t.Fatalf("vpcid = %d, want 5", got)
	}

	baseConfig := func(includeVpcID bool) map[string]interface{} {
		cfg := map[string]interface{}{
			"name":     "my-vnet",
			"tenantid": 1,
			"state":    "active",
			"ipfamily": "dual",
			"l3vpn":    true,
			"tags":     []interface{}{"prod"},
			"sites": []interface{}{
				map[string]interface{}{
					"id": 1,
					"ports": []interface{}{
						map[string]interface{}{"id": 158, "vlanid": "2"},
						map[string]interface{}{"id": 264, "vlanid": "2"},
						map[string]interface{}{"id": 267, "vlanid": "10"},
					},
					"gateways": []interface{}{
						map[string]interface{}{
							"prefix":          "10.10.0.1/24",
							"dhcp":            "enabled",
							"dhcpoptionsetid": 7,
							"dhcpstartip":     "10.10.0.10",
							"dhcpendip":       "10.10.0.200",
						},
						map[string]interface{}{
							"prefix": "10.20.0.1/24",
							"dhcp":   "disabled",
						},
						map[string]interface{}{
							"prefix": "2001:db8:acad::1/64",
						},
					},
					"interfacetag": []interface{}{
						map[string]interface{}{"tag": "zone1", "accessmode": true},
					},
				},
			},
		}
		if includeVpcID {
			cfg["vpcid"] = 5
		}
		return cfg
	}

	for _, includeVpcID := range []bool{true, false} {
		name := "with_vpcid"
		if !includeVpcID {
			name = "without_vpcid"
		}
		t.Run(name, func(t *testing.T) {
			diff, err := res.Diff(state, terraform.NewResourceConfigRaw(baseConfig(includeVpcID)), nil)
			if err != nil {
				t.Fatalf("Diff: %v", err)
			}
			if !diff.Empty() {
				t.Fatalf("expected empty diff after import, got: %s", diff.GoString())
			}
		})
	}
}

func TestVNetExistingStateUpgradeWithoutVpcIDAndNormalRefresh(t *testing.T) {
	vnetJSON := `{
		"id": 42,
		"name": "my-vnet",
		"tenant": {"id": 1, "name": "Admin"},
		"state": "active",
		"ipFamily": "dual",
		"l3vpn": true,
		"dynamicVrf": false,
		"vlan": 0,
		"vxlanID": 10042,
		"vpc": {"id": 1, "name": "System"},
		"sites": [{"id": 1, "name": "dc1"}],
		"ports": [
			{"id": 158, "port": "swp1", "switchName": "sw01", "vlan": "2", "site": {"id": 1, "name": "dc1"}}
		],
		"gateways": [
			{"prefix": "10.10.0.1/24", "vlan": "", "dhcpEnabled": false}
		],
		"portTags": [],
		"tags": []
	}`

	srv := newVNetTestServer(t, vnetJSON, 1)
	defer srv.Close()

	clientset, err := api.Client(srv.URL, "user", "pass", 5)
	if err != nil {
		t.Fatalf("api.Client: %v", err)
	}

	res := Resource()
	cfg := map[string]interface{}{
		"name":     "my-vnet",
		"tenantid": 1,
		"state":    "active",
		"ipfamily": "dual",
		"l3vpn":    true,
		"sites": []interface{}{
			map[string]interface{}{
				"id": 1,
				"interface": []interface{}{
					map[string]interface{}{"name": "swp1@sw01", "vlanid": "2"},
				},
				"gateways": []interface{}{
					map[string]interface{}{"prefix": "10.10.0.1/24", "dhcp": "disabled"},
				},
			},
		},
	}

	// Simulate existing state created by an older provider where vpcid was unset.
	d := schema.TestResourceDataRaw(t, res.Schema, cfg)
	d.SetId("42")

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
		t.Fatalf("expected empty diff after provider upgrade without vpcid, got: %s", diff.GoString())
	}
}

func TestVNetDynamicVPCGroupKeepsVpcIDUnset(t *testing.T) {
	vnetJSON := `{
		"id": 42,
		"name": "my-vnet",
		"tenant": {"id": 1, "name": "Admin"},
		"state": "active",
		"ipFamily": "dual",
		"l3vpn": true,
		"dynamicVpcGroup": {"id": 9, "name": "grp1"},
		"dynamicVrf": true,
		"vlan": 0,
		"vxlanID": 10042,
		"vpc": {"id": 1, "name": "System"},
		"sites": [{"id": 1, "name": "dc1"}],
		"ports": [
			{"id": 158, "port": "swp1", "switchName": "sw01", "vlan": "1", "untagged": true, "site": {"id": 1, "name": "dc1"}}
		],
		"gateways": [],
		"portTags": [],
		"tags": []
	}`

	srv := newVNetTestServer(t, vnetJSON, 1)
	defer srv.Close()

	clientset, err := api.Client(srv.URL, "user", "pass", 5)
	if err != nil {
		t.Fatalf("api.Client: %v", err)
	}

	res := Resource()
	d := res.Data(nil)
	d.SetId("42")

	if err := resourceRead(d, clientset); err != nil {
		t.Fatalf("resourceRead: %v", err)
	}
	if got := d.Get("vpcid").(int); got != 0 {
		t.Fatalf("vpcid = %d, want 0 when dynamicvpcgroupid is set", got)
	}
	if got := d.Get("dynamicvpcgroupid").(int); got != 9 {
		t.Fatalf("dynamicvpcgroupid = %d, want 9", got)
	}
}
