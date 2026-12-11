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
					"interface": []interface{}{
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

	for refresh := 0; refresh <= 2; refresh++ {
		if refresh > 0 {
			if err := resourceRead(imported[0], clientset); err != nil {
				t.Fatalf("refresh %d resourceRead: %v", refresh, err)
			}
			state = imported[0].State()
		}
		sites := imported[0].Get("sites").([]interface{})
		if len(sites) != 1 {
			t.Fatalf("refresh %d: sites len = %d, want 1", refresh, len(sites))
		}
		sm := sites[0].(map[string]interface{})
		if got := len(sm["interface"].(*schema.Set).List()); got != 3 {
			t.Fatalf("refresh %d: sites.0.interface len = %d, want 3", refresh, got)
		}
		if got := len(sm["ports"].(*schema.Set).List()); got != 0 {
			t.Fatalf("refresh %d: sites.0.ports len = %d, want 0", refresh, got)
		}
		for _, includeVpcID := range []bool{true, false} {
			name := fmt.Sprintf("refresh_%d_with_vpcid", refresh)
			if !includeVpcID {
				name = fmt.Sprintf("refresh_%d_without_vpcid", refresh)
			}
			t.Run(name, func(t *testing.T) {
				diff, err := res.Diff(state, terraform.NewResourceConfigRaw(baseConfig(includeVpcID)), nil)
				if err != nil {
					t.Fatalf("Diff: %v", err)
				}
				if !diff.Empty() {
					t.Fatalf("expected empty diff after import (refresh %d), got: %s", refresh, diff.GoString())
				}
			})
		}
	}
}

func TestVNetNonImportReadPreservesLegacyPorts(t *testing.T) {
	vnetJSON := `{
		"id": 42,
		"name": "legacy-vnet",
		"tenant": {"id": 1, "name": "Admin"},
		"state": "active",
		"ipFamily": "ipv4",
		"l3vpn": true,
		"dynamicVrf": false,
		"vlan": 0,
		"vxlanID": 10042,
		"vpc": {"id": 1, "name": "System"},
		"sites": [{"id": 1, "name": "dc1"}],
		"ports": [
			{"id": 158, "port": "swp1", "switchName": "sw01", "vlan": "2", "site": {"id": 1, "name": "dc1"}}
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
	cfg := map[string]interface{}{
		"name":     "legacy-vnet",
		"tenantid": 1,
		"state":    "active",
		"ipfamily": "ipv4",
		"l3vpn":    true,
		"sites": []interface{}{
			map[string]interface{}{
				"id": 1,
				"ports": []interface{}{
					map[string]interface{}{"id": 158, "vlanid": "2"},
				},
			},
		},
	}
	d := schema.TestResourceDataRaw(t, res.Schema, cfg)
	d.SetId("42")

	for refresh := 1; refresh <= 2; refresh++ {
		if err := resourceRead(d, clientset); err != nil {
			t.Fatalf("refresh %d resourceRead: %v", refresh, err)
		}
		sm := d.Get("sites").([]interface{})[0].(map[string]interface{})
		if got := len(sm["ports"].(*schema.Set).List()); got != 1 {
			t.Fatalf("refresh %d: sites.0.ports len = %d, want 1", refresh, got)
		}
		if got := len(sm["interface"].(*schema.Set).List()); got != 0 {
			t.Fatalf("refresh %d: sites.0.interface len = %d, want 0", refresh, got)
		}
		diff, err := res.Diff(d.State(), terraform.NewResourceConfigRaw(cfg), nil)
		if err != nil {
			t.Fatalf("refresh %d Diff: %v", refresh, err)
		}
		if !diff.Empty() {
			t.Fatalf("refresh %d expected empty diff for legacy ports state, got: %s", refresh, diff.GoString())
		}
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
	raw := schema.TestResourceDataRaw(t, res.Schema, cfg)
	raw.SetId("42")
	initState := raw.State()
	delete(initState.Attributes, "vpcid")
	d := res.Data(initState)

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
		t.Fatalf("expected empty diff after provider upgrade without vpcid, got: %s", diff.GoString())
	}

	// Explicit vpcid = 0 in existing config must not trigger ForceNew destroy/recreate.
	cfgZero := map[string]interface{}{
		"name":     "my-vnet",
		"tenantid": 1,
		"state":    "active",
		"ipfamily": "dual",
		"l3vpn":    true,
		"vpcid":    0,
		"sites":    cfg["sites"],
	}
	diff, err = res.Diff(d.State(), terraform.NewResourceConfigRaw(cfgZero), nil)
	if err != nil {
		t.Fatalf("Diff(vpcid=0): %v", err)
	}
	if !diff.Empty() {
		t.Fatalf("expected empty diff with explicit vpcid=0, got: %s", diff.GoString())
	}

	// Changing vpcid to a non-zero VPC must still trigger ForceNew.
	cfgOther := map[string]interface{}{
		"name":     "my-vnet",
		"tenantid": 1,
		"state":    "active",
		"ipfamily": "dual",
		"l3vpn":    true,
		"vpcid":    5,
		"sites":    cfg["sites"],
	}
	diff, err = res.Diff(d.State(), terraform.NewResourceConfigRaw(cfgOther), nil)
	if err != nil {
		t.Fatalf("Diff(vpcid=5): %v", err)
	}
	if diff.Empty() || !diff.Attributes["vpcid"].RequiresNew {
		t.Fatalf("expected ForceNew diff for vpcid unset->5, got: %s", diff.GoString())
	}
}

func TestVNetMultiSiteDoesNotDuplicateGateways(t *testing.T) {
	vnetJSON := `{
		"id": 42,
		"name": "multi-site-vnet",
		"tenant": {"id": 1, "name": "Admin"},
		"state": "active",
		"ipFamily": "ipv4",
		"l3vpn": true,
		"dynamicVrf": false,
		"vlan": 0,
		"vxlanID": 10042,
		"vpc": {"id": 1, "name": "System"},
		"sites": [{"id": 1, "name": "dc1"}, {"id": 2, "name": "dc2"}],
		"ports": [
			{"id": 158, "port": "swp1", "switchName": "sw01", "vlan": "2", "site": {"id": 1, "name": "dc1"}},
			{"id": 258, "port": "swp1", "switchName": "sw02", "vlan": "2", "site": {"id": 2, "name": "dc2"}}
		],
		"gateways": [
			{"prefix": "10.10.0.1/24", "vlan": "", "dhcpEnabled": false}
		],
		"portTags": [{"name": "zone1", "accessMode": true}],
		"tags": []
	}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vnet":
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":42,"name":"multi-site-vnet"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vnet/42":
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":` + vnetJSON + `}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam/subnets":
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[
				{"id":101,"type":"subnet","prefix":"10.10.0.0/24","sites":[{"id":1,"name":"dc1"},{"id":2,"name":"dc2"}],"vpc":{"id":1}}
			]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam/hosts/101":
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"address":"10.10.0.1"}]}`))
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

	for _, gwSiteID := range []int{1, 2} {
		t.Run(fmt.Sprintf("refresh_gateway_configured_on_site_%d", gwSiteID), func(t *testing.T) {
			site1 := map[string]interface{}{
				"id": 1,
				"interface": []interface{}{
					map[string]interface{}{"name": "swp1@sw01", "vlanid": "2"},
				},
			}
			site2 := map[string]interface{}{
				"id": 2,
				"interface": []interface{}{
					map[string]interface{}{"name": "swp1@sw02", "vlanid": "2"},
				},
			}
			gwBlock := []interface{}{
				map[string]interface{}{"prefix": "10.10.0.1/24", "dhcp": "disabled"},
			}
			if gwSiteID == 1 {
				site1["gateways"] = gwBlock
			} else {
				site2["gateways"] = gwBlock
			}
			cfg := map[string]interface{}{
				"name":     "multi-site-vnet",
				"tenantid": 1,
				"state":    "active",
				"ipfamily": "ipv4",
				"l3vpn":    true,
				"sites":    []interface{}{site1, site2},
			}
			d := schema.TestResourceDataRaw(t, res.Schema, cfg)
			d.SetId("42")

			if err := resourceRead(d, clientset); err != nil {
				t.Fatalf("resourceRead: %v", err)
			}

			totalGWs := 0
			for _, rawSite := range d.Get("sites").([]interface{}) {
				sm := rawSite.(map[string]interface{})
				gws := sm["gateways"].(*schema.Set).List()
				totalGWs += len(gws)
				if sm["id"].(int) == gwSiteID && len(gws) != 1 {
					t.Fatalf("site %d gateways = %d, want 1", gwSiteID, len(gws))
				}
				if sm["id"].(int) != gwSiteID && len(gws) != 0 {
					t.Fatalf("site %d gateways = %d, want 0 (duplicated)", sm["id"].(int), len(gws))
				}
			}
			if totalGWs != 1 {
				t.Fatalf("total gateways across sites = %d, want 1", totalGWs)
			}

			diff, err := res.Diff(d.State(), terraform.NewResourceConfigRaw(cfg), nil)
			if err != nil {
				t.Fatalf("Diff: %v", err)
			}
			if !diff.Empty() {
				t.Fatalf("expected empty diff for multi-site V-Net, got: %s", diff.GoString())
			}
		})
	}

	t.Run("import_multi_site_places_gateway_and_porttag_once_across_refreshes", func(t *testing.T) {
		d := res.Data(nil)
		d.SetId("multi-site-vnet")
		imported, err := resourceImport(d, clientset)
		if err != nil {
			t.Fatalf("resourceImport: %v", err)
		}
		// Run import read plus TWO consecutive refreshes to ensure interface, tags, and gateways do not drift or duplicate.
		for refresh := 1; refresh <= 3; refresh++ {
			if err := resourceRead(imported[0], clientset); err != nil {
				t.Fatalf("refresh %d resourceRead: %v", refresh, err)
			}
			totalGWs := 0
			totalTags := 0
			for _, rawSite := range imported[0].Get("sites").([]interface{}) {
				sm := rawSite.(map[string]interface{})
				if got := len(sm["interface"].(*schema.Set).List()); got != 1 {
					t.Fatalf("refresh %d: site %d interface len = %d, want 1", refresh, sm["id"].(int), got)
				}
				if got := len(sm["ports"].(*schema.Set).List()); got != 0 {
					t.Fatalf("refresh %d: site %d ports len = %d, want 0", refresh, sm["id"].(int), got)
				}
				totalGWs += len(sm["gateways"].(*schema.Set).List())
				totalTags += len(sm["interfacetag"].(*schema.Set).List())
			}
			if totalGWs != 1 {
				t.Fatalf("refresh %d: total gateways = %d, want 1", refresh, totalGWs)
			}
			if totalTags != 1 {
				t.Fatalf("refresh %d: total interfacetags = %d, want 1", refresh, totalTags)
			}
		}
	})

	t.Run("refresh_interfacetag_configured_on_site_2_not_duplicated", func(t *testing.T) {
		cfg := map[string]interface{}{
			"name":     "multi-site-vnet",
			"tenantid": 1,
			"state":    "active",
			"ipfamily": "ipv4",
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
				map[string]interface{}{
					"id": 2,
					"interface": []interface{}{
						map[string]interface{}{"name": "swp1@sw02", "vlanid": "2"},
					},
					"interfacetag": []interface{}{
						map[string]interface{}{"tag": "zone1", "accessmode": true},
					},
				},
			},
		}
		d := schema.TestResourceDataRaw(t, res.Schema, cfg)
		d.SetId("42")

		for refresh := 1; refresh <= 2; refresh++ {
			if err := resourceRead(d, clientset); err != nil {
				t.Fatalf("refresh %d resourceRead: %v", refresh, err)
			}
			for _, rawSite := range d.Get("sites").([]interface{}) {
				sm := rawSite.(map[string]interface{})
				tags := sm["interfacetag"].(*schema.Set).List()
				if sm["id"].(int) == 1 && len(tags) != 0 {
					t.Fatalf("refresh %d: site 1 tags = %d, want 0", refresh, len(tags))
				}
				if sm["id"].(int) == 2 && len(tags) != 1 {
					t.Fatalf("refresh %d: site 2 tags = %d, want 1", refresh, len(tags))
				}
			}
			diff, err := res.Diff(d.State(), terraform.NewResourceConfigRaw(cfg), nil)
			if err != nil {
				t.Fatalf("refresh %d Diff: %v", refresh, err)
			}
			if !diff.Empty() {
				t.Fatalf("refresh %d expected empty diff, got: %s", refresh, diff.GoString())
			}
		}
	})
}

func TestVNetMigrateExistingToDynamicVPCGroup(t *testing.T) {
	vnetJSON := `{
		"id": 42,
		"name": "my-vnet",
		"tenant": {"id": 1, "name": "Admin"},
		"state": "active",
		"ipFamily": "ipv4",
		"l3vpn": true,
		"dynamicVrf": false,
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
	cfgBefore := map[string]interface{}{
		"name":     "my-vnet",
		"tenantid": 1,
		"state":    "active",
		"ipfamily": "ipv4",
		"l3vpn":    true,
		"sites": []interface{}{
			map[string]interface{}{
				"id": 1,
				"interface": []interface{}{
					map[string]interface{}{"name": "swp1@sw01", "vlanid": "1", "untagged": "yes"},
				},
			},
		},
	}
	d := schema.TestResourceDataRaw(t, res.Schema, cfgBefore)
	d.SetId("42")
	if err := resourceRead(d, clientset); err != nil {
		t.Fatalf("resourceRead: %v", err)
	}
	if got := d.Get("vpcid").(int); got != 0 {
		t.Fatalf("vpcid = %d, want 0 (unset)", got)
	}

	// User edits config to add dynamicvpcgroupid (without specifying vpcid).
	cfgAfter := map[string]interface{}{
		"name":              "my-vnet",
		"tenantid":          1,
		"state":             "active",
		"ipfamily":          "ipv4",
		"l3vpn":             true,
		"dynamicvpcgroupid": 9,
		"sites":             cfgBefore["sites"],
	}
	diff, err := res.Diff(d.State(), terraform.NewResourceConfigRaw(cfgAfter), nil)
	if err != nil {
		t.Fatalf("Diff migrating to dynamicvpcgroupid failed: %v", err)
	}
	if diff.Empty() || !diff.Attributes["dynamicvpcgroupid"].RequiresNew {
		t.Fatalf("expected ForceNew diff for dynamicvpcgroupid, got: %s", diff.GoString())
	}

	// Also verify an imported/explicit-vpcid V-Net can still migrate to dynamicvpcgroupid.
	cfgBeforeWithVpc := map[string]interface{}{
		"name":     "my-vnet",
		"tenantid": 1,
		"state":    "active",
		"ipfamily": "ipv4",
		"l3vpn":    true,
		"vpcid":    1,
		"sites":    cfgBefore["sites"],
	}
	dWithVpc := schema.TestResourceDataRaw(t, res.Schema, cfgBeforeWithVpc)
	dWithVpc.SetId("42")
	if err := resourceRead(dWithVpc, clientset); err != nil {
		t.Fatalf("resourceRead(vpcid=1): %v", err)
	}
	if got := dWithVpc.Get("vpcid").(int); got != 1 {
		t.Fatalf("vpcid = %d, want 1", got)
	}
	diff, err = res.Diff(dWithVpc.State(), terraform.NewResourceConfigRaw(cfgAfter), nil)
	if err != nil {
		t.Fatalf("Diff migrating vpcid=1 state to dynamicvpcgroupid failed: %v", err)
	}
	if diff.Empty() || !diff.Attributes["dynamicvpcgroupid"].RequiresNew {
		t.Fatalf("expected ForceNew diff for dynamicvpcgroupid from vpcid=1 state, got: %s", diff.GoString())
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
	importData := res.Data(nil)
	importData.SetId("my-vnet")
	imported, err := resourceImport(importData, clientset)
	if err != nil {
		t.Fatalf("resourceImport: %v", err)
	}
	if err := resourceRead(imported[0], clientset); err != nil {
		t.Fatalf("resourceRead: %v", err)
	}
	if got := imported[0].Get("vpcid").(int); got != 0 {
		t.Fatalf("vpcid = %d, want 0 when dynamicvpcgroupid is set", got)
	}
	if got := imported[0].Get("dynamicvpcgroupid").(int); got != 9 {
		t.Fatalf("dynamicvpcgroupid = %d, want 9", got)
	}
}
