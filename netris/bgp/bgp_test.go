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

package bgp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/terraform"
	api "github.com/netrisai/netriswebapi/v2"
)

func sampleBGP(overrides map[string]interface{}) map[string]interface{} {
	m := map[string]interface{}{
		"id":                15,
		"name":              "peer-1",
		"site_id":           1,
		"term_sw_name":      "sw1",
		"port":              map[string]interface{}{"id": 50},
		"vlan":              120,
		"untagged":          false,
		"local_ip":          "172.16.0.1",
		"remote_ip":         "172.16.0.2",
		"prefix_length":     30,
		"neighbor_as":       65100,
		"description":       "uplink",
		"localAsn":          "",
		"status":            "enabled",
		"default_originate": "disabled",
		"prefix_limit":      1000,
		"multihop":          0,
		"bfd":               "disabled",
		"local_preference":  100,
		"weight":            0,
		"prepend_inbound":   0,
		"prepend_outbound":  0,
		"allowas_in":        0,
		"removePrivateAs":   "enabled",
		"timers":            map[string]interface{}{"hello": 3, "hold": 10, "connect": 10},
		"vpc":               map[string]interface{}{"id": 1},
	}
	for k, v := range overrides {
		m[k] = v
	}
	return m
}

func TestBGPImportPreservesVlanIDLocalASNAndVPCID(t *testing.T) {
	for _, tc := range []struct {
		name           string
		apiVlan        int
		apiUntagged    bool
		apiLocalAsn    string
		configVlan     *int
		configUntagged *bool
		configLocalAsn *string
		configVpcID    *int
	}{
		{
			name:        "vlan neighbor without explicit localAsn (UI-created empty string)",
			apiVlan:     120,
			apiLocalAsn: "",
			configVlan:  intPtr(120),
		},
		{
			name:           "vlan neighbor with explicit public-as",
			apiVlan:        200,
			apiLocalAsn:    "public-as",
			configVlan:     intPtr(200),
			configLocalAsn: strPtr("public-as"),
		},
		{
			name:           "vlan neighbor with explicit empty localasn in config",
			apiVlan:        200,
			apiLocalAsn:    "",
			configVlan:     intPtr(200),
			configLocalAsn: strPtr(""),
		},
		{
			name:           "vlan neighbor with switch-local-as",
			apiVlan:        210,
			apiLocalAsn:    "switch-local-as",
			configVlan:     intPtr(210),
			configLocalAsn: strPtr("switch-local-as"),
		},
		{
			name:           "vlan neighbor with custom numeric localAsn",
			apiVlan:        220,
			apiLocalAsn:    "65500",
			configVlan:     intPtr(220),
			configLocalAsn: strPtr("65500"),
		},
		{
			name:        "vlan neighbor with vlanid omitted in config",
			apiVlan:     300,
			apiLocalAsn: "",
		},
		{
			name:           "untagged default vlan 1 neighbor with explicit vlanid = 0 in config",
			apiVlan:        1,
			apiUntagged:    true,
			apiLocalAsn:    "",
			configVlan:     intPtr(0),
			configUntagged: boolPtr(true),
		},
		{
			name:        "default VPC neighbor with explicit vpcid = 1 in config",
			apiVlan:     120,
			apiLocalAsn: "",
			configVlan:  intPtr(120),
			configVpcID: intPtr(1),
		},
		{
			name:        "default VPC neighbor with explicit vpcid = 0 in config",
			apiVlan:     120,
			apiLocalAsn: "",
			configVlan:  intPtr(120),
			configVpcID: intPtr(0),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/api/sites":
					_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":1,"name":"site-1"}]}`))
				case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ebgp":
					resp, _ := json.Marshal(map[string]interface{}{
						"isSuccess": true,
						"data": []map[string]interface{}{
							sampleBGP(map[string]interface{}{
								"vlan":     tc.apiVlan,
								"untagged": tc.apiUntagged,
								"localAsn": tc.apiLocalAsn,
							}),
						},
					})
					_, _ = w.Write(resp)
				case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vpc":
					_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":1,"name":"Default","isDefault":true}]}`))
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()

			cs, err := api.Client(srv.URL, "user", "pass", 5)
			if err != nil {
				t.Fatalf("api.Client: %v", err)
			}

			res := Resource()
			d := res.Data(nil)
			d.SetId("peer-1")
			imported, err := resourceImport(d, cs)
			if err != nil {
				t.Fatalf("resourceImport: %v", err)
			}
			if err := resourceRead(imported[0], cs); err != nil {
				t.Fatalf("resourceRead: %v", err)
			}

			if got := imported[0].Get("vlanid").(int); got != tc.apiVlan {
				t.Fatalf("vlanid = %d, want %d", got, tc.apiVlan)
			}
			if got := imported[0].Get("vpcid").(int); got != 1 {
				t.Fatalf("vpcid = %d, want 1", got)
			}
			wantLocalAsn := tc.apiLocalAsn
			if wantLocalAsn == "" {
				wantLocalAsn = "public-as"
			}
			if got := imported[0].Get("localasn").(string); got != wantLocalAsn {
				t.Fatalf("localasn = %q, want %q", got, wantLocalAsn)
			}

			cfg := map[string]interface{}{
				"name":        "peer-1",
				"siteid":      1,
				"hardware":    "sw1",
				"portid":      50,
				"localip":     "172.16.0.1/30",
				"remoteip":    "172.16.0.2/30",
				"neighboras":  65100,
				"description": "uplink",
				"state":       "enabled",
			}
			if tc.configVlan != nil {
				cfg["vlanid"] = *tc.configVlan
			}
			if tc.configUntagged != nil {
				cfg["untagged"] = *tc.configUntagged
			}
			if tc.configLocalAsn != nil {
				cfg["localasn"] = *tc.configLocalAsn
			}
			if tc.configVpcID != nil {
				cfg["vpcid"] = *tc.configVpcID
			}

			diff, err := res.Diff(imported[0].State(), terraform.NewResourceConfigRaw(cfg), nil)
			if err != nil {
				t.Fatalf("Diff: %v", err)
			}
			if !diff.Empty() {
				t.Fatalf("expected empty diff after import, got: %s", diff.GoString())
			}

			// Changing vpcid to a different non-zero VPC must still ForceNew.
			cfg["vpcid"] = 2
			diffMove, err := res.Diff(imported[0].State(), terraform.NewResourceConfigRaw(cfg), nil)
			if err != nil {
				t.Fatalf("Diff move VPC: %v", err)
			}
			if diffMove.Empty() || !diffMove.RequiresNew() {
				t.Fatalf("expected ForceNew diff when changing vpcid 1 -> 2, got: %s", diffMove.GoString())
			}
		})
	}
}

func TestBGPVNetAndUntaggedUpdateVlanHandling(t *testing.T) {
	t.Run("vnet BGP zeros stale vlanid on Read and Update", func(t *testing.T) {
		var lastPut map[string]interface{}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/sites":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":1,"name":"site-1"}]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ebgp":
				resp, _ := json.Marshal(map[string]interface{}{
					"isSuccess": true,
					"data": []map[string]interface{}{
						sampleBGP(map[string]interface{}{
							"port": map[string]interface{}{"id": 0},
							"vnet": map[string]interface{}{"id": float64(42)},
							"vlan": 10, // stale vlan from backend
						}),
					},
				})
				_, _ = w.Write(resp)
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vpc":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":1,"name":"Default","isDefault":true}]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/hw":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":7,"name":"sw1"}]}`))
			case r.Method == http.MethodPut && r.URL.Path == "/api/v2/ebgp/15":
				if err := json.NewDecoder(r.Body).Decode(&lastPut); err != nil {
					t.Errorf("decode PUT: %v", err)
				}
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"id":15}}`))
			default:
				t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		cs, err := api.Client(srv.URL, "user", "pass", 5)
		if err != nil {
			t.Fatalf("api.Client: %v", err)
		}

		res := Resource()
		d := res.Data(nil)
		d.SetId("peer-1")
		imported, err := resourceImport(d, cs)
		if err != nil {
			t.Fatalf("resourceImport: %v", err)
		}
		if err := resourceRead(imported[0], cs); err != nil {
			t.Fatalf("resourceRead: %v", err)
		}
		if got := imported[0].Get("vlanid").(int); got != 0 {
			t.Fatalf("vnet BGP vlanid = %d, want 0", got)
		}

		cfg := map[string]interface{}{
			"name":        "peer-1",
			"siteid":      1,
			"hardware":    "sw1",
			"vnetid":      42,
			"localip":     "172.16.0.1/30",
			"remoteip":    "172.16.0.2/30",
			"neighboras":  65100,
			"description": "updated-desc",
			"state":       "enabled",
		}
		diff, err := res.Diff(imported[0].State(), terraform.NewResourceConfigRaw(cfg), nil)
		if err != nil {
			t.Fatalf("Diff: %v", err)
		}
		dUpd, err := schema.InternalMap(res.Schema).Data(imported[0].State(), diff)
		if err != nil {
			t.Fatalf("Data: %v", err)
		}
		if err := resourceUpdate(dUpd, cs); err != nil {
			t.Fatalf("resourceUpdate: %v", err)
		}
		if vlan, ok := lastPut["vlan"]; ok && vlan.(float64) != 0 {
			t.Fatalf("vnet BGP PUT sent vlan=%v, want 0/omitted", vlan)
		}
	})

	t.Run("untagged port BGP preserves backend-assigned vlanid on Update", func(t *testing.T) {
		var lastPut map[string]interface{}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/sites":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":1,"name":"site-1"}]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ebgp":
				resp, _ := json.Marshal(map[string]interface{}{
					"isSuccess": true,
					"data": []map[string]interface{}{
						sampleBGP(map[string]interface{}{
							"untagged": true,
							"vlan":     1234,
						}),
					},
				})
				_, _ = w.Write(resp)
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vpc":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":1,"name":"Default","isDefault":true}]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/hw":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":7,"name":"sw1"}]}`))
			case r.Method == http.MethodPut && r.URL.Path == "/api/v2/ebgp/15":
				if err := json.NewDecoder(r.Body).Decode(&lastPut); err != nil {
					t.Errorf("decode PUT: %v", err)
				}
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"id":15}}`))
			default:
				t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		cs, err := api.Client(srv.URL, "user", "pass", 5)
		if err != nil {
			t.Fatalf("api.Client: %v", err)
		}

		res := Resource()
		d := res.Data(nil)
		d.SetId("peer-1")
		imported, err := resourceImport(d, cs)
		if err != nil {
			t.Fatalf("resourceImport: %v", err)
		}
		if err := resourceRead(imported[0], cs); err != nil {
			t.Fatalf("resourceRead: %v", err)
		}
		if got := imported[0].Get("vlanid").(int); got != 1234 {
			t.Fatalf("untagged BGP vlanid = %d, want 1234", got)
		}

		cfg := map[string]interface{}{
			"name":        "peer-1",
			"siteid":      1,
			"hardware":    "sw1",
			"portid":      50,
			"untagged":    true,
			"localip":     "172.16.0.1/30",
			"remoteip":    "172.16.0.2/30",
			"neighboras":  65100,
			"description": "updated-untagged",
			"state":       "enabled",
		}
		diff, err := res.Diff(imported[0].State(), terraform.NewResourceConfigRaw(cfg), nil)
		if err != nil {
			t.Fatalf("Diff: %v", err)
		}
		dUpd, err := schema.InternalMap(res.Schema).Data(imported[0].State(), diff)
		if err != nil {
			t.Fatalf("Data: %v", err)
		}
		if err := resourceUpdate(dUpd, cs); err != nil {
			t.Fatalf("resourceUpdate: %v", err)
		}
		if int(lastPut["vlan"].(float64)) != 1234 {
			t.Fatalf("untagged BGP PUT sent vlan=%v, want 1234", lastPut["vlan"])
		}
		if lastPut["localAsn"].(string) != "public-as" {
			t.Fatalf("PUT sent localAsn=%v, want public-as", lastPut["localAsn"])
		}
	})

	t.Run("vnetid > 0 suppresses stale vlanid diff when config sets vlanid = 0", func(t *testing.T) {
		res := Resource()
		state := &terraform.InstanceState{
			ID: "15",
			Attributes: map[string]string{
				"name":                 "peer-1",
				"siteid":               "1",
				"hardware":             "sw1",
				"vnetid":               "42",
				"vlanid":               "10",
				"localip":              "172.16.0.1/30",
				"remoteip":             "172.16.0.2/30",
				"neighboras":           "65100",
				"state":                "enabled",
				"localasn":             "public-as",
				"removeprivateas":      "enabled",
				"bfd":                  "disabled",
				"hellotimer":           "3",
				"holdtimer":            "10",
				"connecttimer":         "10",
				"prefixlistinbound.#":  "0",
				"prefixlistoutbound.#": "0",
				"sendbgpcommunity.#":   "0",
			},
		}
		cfg := map[string]interface{}{
			"name":       "peer-1",
			"siteid":     1,
			"hardware":   "sw1",
			"vnetid":     42,
			"vlanid":     0,
			"localip":    "172.16.0.1/30",
			"remoteip":   "172.16.0.2/30",
			"neighboras": 65100,
			"state":      "enabled",
		}
		diff, err := res.Diff(state, terraform.NewResourceConfigRaw(cfg), nil)
		if err != nil {
			t.Fatalf("Diff: %v", err)
		}
		if !diff.Empty() {
			t.Fatalf("expected empty diff for vnetid > 0 with vlanid = 0, got: %s", diff.GoString())
		}
	})

	t.Run("port BGP with vlanid 1 and untagged true suppresses explicit vlanid = 0", func(t *testing.T) {
		res := Resource()
		state := &terraform.InstanceState{
			ID: "15",
			Attributes: map[string]string{
				"name":                 "peer-1",
				"siteid":               "1",
				"hardware":             "sw1",
				"portid":               "50",
				"vlanid":               "1",
				"untagged":             "true",
				"localip":              "172.16.0.1/30",
				"remoteip":             "172.16.0.2/30",
				"neighboras":           "65100",
				"state":                "enabled",
				"localasn":             "public-as",
				"removeprivateas":      "enabled",
				"bfd":                  "disabled",
				"hellotimer":           "3",
				"holdtimer":            "10",
				"connecttimer":         "10",
				"prefixlistinbound.#":  "0",
				"prefixlistoutbound.#": "0",
				"sendbgpcommunity.#":   "0",
			},
		}
		cfg := map[string]interface{}{
			"name":       "peer-1",
			"siteid":     1,
			"hardware":   "sw1",
			"portid":     50,
			"vlanid":     0,
			"untagged":   true,
			"localip":    "172.16.0.1/30",
			"remoteip":   "172.16.0.2/30",
			"neighboras": 65100,
			"state":      "enabled",
		}
		diff, err := res.Diff(state, terraform.NewResourceConfigRaw(cfg), nil)
		if err != nil {
			t.Fatalf("Diff: %v", err)
		}
		if !diff.Empty() {
			t.Fatalf("expected empty diff for untagged port vlanid 1 with config vlanid = 0, got: %s", diff.GoString())
		}
	})

	t.Run("tagged port BGP reset to vlanid = 0 with untagged = true is not suppressed and sends vlan 0", func(t *testing.T) {
		var lastPut map[string]interface{}
		apiVlan := 100
		apiUntagged := false
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/sites":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":1,"name":"site-1"}]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ebgp":
				resp, _ := json.Marshal(map[string]interface{}{
					"isSuccess": true,
					"data": []map[string]interface{}{
						sampleBGP(map[string]interface{}{
							"vlan":     apiVlan,
							"untagged": apiUntagged,
						}),
					},
				})
				_, _ = w.Write(resp)
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/hw":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":7,"name":"sw1"}]}`))
			case r.Method == http.MethodPut && r.URL.Path == "/api/v2/ebgp/15":
				if err := json.NewDecoder(r.Body).Decode(&lastPut); err != nil {
					t.Errorf("decode PUT: %v", err)
				}
				// Controller normalizes untagged vlan 0 to vlan 1 on port-based sessions.
				apiVlan = 1
				apiUntagged = true
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"id":15}}`))
			default:
				t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		cs, err := api.Client(srv.URL, "user", "pass", 5)
		if err != nil {
			t.Fatalf("api.Client: %v", err)
		}

		res := Resource()
		d := res.Data(nil)
		d.SetId("15")
		if err := resourceRead(d, cs); err != nil {
			t.Fatalf("resourceRead: %v", err)
		}

		cfg := map[string]interface{}{
			"name":        "peer-1",
			"siteid":      1,
			"hardware":    "sw1",
			"portid":      50,
			"vlanid":      0,
			"untagged":    true,
			"localip":     "172.16.0.1/30",
			"remoteip":    "172.16.0.2/30",
			"neighboras":  65100,
			"description": "uplink",
			"state":       "enabled",
		}
		diff, err := res.Diff(d.State(), terraform.NewResourceConfigRaw(cfg), nil)
		if err != nil {
			t.Fatalf("Diff: %v", err)
		}
		vlanDiff, ok := diff.Attributes["vlanid"]
		if !ok || vlanDiff.Old != "100" || vlanDiff.New != "0" {
			t.Fatalf("expected vlanid diff 100 -> 0, got: %s", diff.GoString())
		}

		dUpd, err := schema.InternalMap(res.Schema).Data(d.State(), diff)
		if err != nil {
			t.Fatalf("Data: %v", err)
		}
		if err := resourceUpdate(dUpd, cs); err != nil {
			t.Fatalf("resourceUpdate: %v", err)
		}
		rawVlan, present := lastPut["vlan"]
		if !present || int(rawVlan.(float64)) != 0 {
			t.Fatalf("PUT vlan = %v (present=%v), want 0", rawVlan, present)
		}
		if untagged, _ := lastPut["untagged"].(bool); !untagged {
			t.Fatalf("PUT untagged = %v, want true", lastPut["untagged"])
		}

		// Subsequent refresh receiving normalized vlan=1 must stay diff-free against vlanid=0.
		if err := resourceRead(dUpd, cs); err != nil {
			t.Fatalf("post-update resourceRead: %v", err)
		}
		afterDiff, err := res.Diff(dUpd.State(), terraform.NewResourceConfigRaw(cfg), nil)
		if err != nil {
			t.Fatalf("post-update Diff: %v", err)
		}
		if !afterDiff.Empty() {
			t.Fatalf("expected empty diff after controller normalized vlan to 1, got: %s", afterDiff.GoString())
		}
	})

	t.Run("native-vlan untagged port BGP keeps explicit vlanid = 100 diff-free", func(t *testing.T) {
		res := Resource()
		state := &terraform.InstanceState{
			ID: "15",
			Attributes: map[string]string{
				"name":                 "peer-1",
				"siteid":               "1",
				"hardware":             "sw1",
				"portid":               "50",
				"vlanid":               "100",
				"untagged":             "true",
				"localip":              "172.16.0.1/30",
				"remoteip":             "172.16.0.2/30",
				"neighboras":           "65100",
				"state":                "enabled",
				"localasn":             "public-as",
				"removeprivateas":      "enabled",
				"bfd":                  "disabled",
				"hellotimer":           "3",
				"holdtimer":            "10",
				"connecttimer":         "10",
				"prefixlistinbound.#":  "0",
				"prefixlistoutbound.#": "0",
				"sendbgpcommunity.#":   "0",
			},
		}
		cfg := map[string]interface{}{
			"name":       "peer-1",
			"siteid":     1,
			"hardware":   "sw1",
			"portid":     50,
			"vlanid":     100,
			"untagged":   true,
			"localip":    "172.16.0.1/30",
			"remoteip":   "172.16.0.2/30",
			"neighboras": 65100,
			"state":      "enabled",
		}
		diff, err := res.Diff(state, terraform.NewResourceConfigRaw(cfg), nil)
		if err != nil {
			t.Fatalf("Diff: %v", err)
		}
		if !diff.Empty() {
			t.Fatalf("expected empty diff for native-vlan untagged trunk, got: %s", diff.GoString())
		}
	})

	t.Run("switching portid to vnetid clears stale vlanid in state", func(t *testing.T) {
		var lastPut map[string]interface{}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/sites":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":1,"name":"site-1"}]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ebgp":
				resp, _ := json.Marshal(map[string]interface{}{
					"isSuccess": true,
					"data":      []map[string]interface{}{sampleBGP(map[string]interface{}{"vlan": 120})},
				})
				_, _ = w.Write(resp)
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/hw":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":7,"name":"sw1"}]}`))
			case r.Method == http.MethodPut && r.URL.Path == "/api/v2/ebgp/15":
				if err := json.NewDecoder(r.Body).Decode(&lastPut); err != nil {
					t.Errorf("decode PUT: %v", err)
				}
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"id":15}}`))
			default:
				t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		cs, err := api.Client(srv.URL, "user", "pass", 5)
		if err != nil {
			t.Fatalf("api.Client: %v", err)
		}

		res := Resource()
		d := res.Data(nil)
		d.SetId("15")
		if err := resourceRead(d, cs); err != nil {
			t.Fatalf("resourceRead: %v", err)
		}
		if got := d.Get("vlanid").(int); got != 120 {
			t.Fatalf("initial vlanid = %d, want 120", got)
		}

		cfg := map[string]interface{}{
			"name":        "peer-1",
			"siteid":      1,
			"hardware":    "sw1",
			"vnetid":      42,
			"localip":     "172.16.0.1/30",
			"remoteip":    "172.16.0.2/30",
			"neighboras":  65100,
			"description": "uplink",
			"state":       "enabled",
		}
		diff, err := res.Diff(d.State(), terraform.NewResourceConfigRaw(cfg), nil)
		if err != nil {
			t.Fatalf("Diff: %v", err)
		}
		dUpd, err := schema.InternalMap(res.Schema).Data(d.State(), diff)
		if err != nil {
			t.Fatalf("Data: %v", err)
		}
		if err := resourceUpdate(dUpd, cs); err != nil {
			t.Fatalf("resourceUpdate: %v", err)
		}
		if rawVlan, present := lastPut["vlan"]; !present || int(rawVlan.(float64)) != 0 {
			t.Fatalf("PUT vlan = %v (present=%v), want 0", rawVlan, present)
		}
		if got := dUpd.Get("vlanid").(int); got != 0 {
			t.Fatalf("state vlanid after portid -> vnetid update = %d, want 0", got)
		}
		if got := dUpd.State().Attributes["vlanid"]; got != "0" {
			t.Fatalf("state attribute vlanid = %q, want \"0\"", got)
		}
	})
}

func TestBGPImportMultiVPCAndErrorHandling(t *testing.T) {
	t.Run("imports peer from non-default VPC by bare name", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/sites":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":1,"name":"site-1"}]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ebgp" && r.URL.Query().Get("filterByVpc") == "":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vpc":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":1,"name":"Default","isDefault":true},{"id":2,"name":"Guest","isDefault":false}]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ebgp" && r.URL.Query().Get("filterByVpc") == "2":
				resp, _ := json.Marshal(map[string]interface{}{
					"isSuccess": true,
					"data": []map[string]interface{}{
						sampleBGP(map[string]interface{}{"id": 22, "name": "guest-peer", "vpc": map[string]interface{}{"id": 2}}),
					},
				})
				_, _ = w.Write(resp)
			default:
				t.Errorf("unexpected request: %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		cs, _ := api.Client(srv.URL, "user", "pass", 5)
		res := Resource()
		d := res.Data(nil)
		d.SetId("guest-peer")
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
		if imported[0].Get("vpcid").(int) != 2 {
			t.Fatalf("vpcid after Read = %d, want 2", imported[0].Get("vpcid").(int))
		}
	})

	t.Run("ambiguous name across VPCs errors and vpcid,name disambiguates without listing VPCs", func(t *testing.T) {
		vpcListCalls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/sites":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":1,"name":"site-1"}]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ebgp" && r.URL.Query().Get("filterByVpc") == "":
				resp, _ := json.Marshal(map[string]interface{}{
					"isSuccess": true,
					"data": []map[string]interface{}{
						sampleBGP(map[string]interface{}{"id": 11, "name": "shared-name", "vpc": map[string]interface{}{"id": 1}}),
					},
				})
				_, _ = w.Write(resp)
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vpc":
				vpcListCalls++
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":1,"name":"Default","isDefault":true},{"id":2,"name":"Guest","isDefault":false}]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ebgp" && r.URL.Query().Get("filterByVpc") == "2":
				resp, _ := json.Marshal(map[string]interface{}{
					"isSuccess": true,
					"data": []map[string]interface{}{
						sampleBGP(map[string]interface{}{"id": 22, "name": "shared-name", "vpc": map[string]interface{}{"id": 2}}),
					},
				})
				_, _ = w.Write(resp)
			default:
				t.Errorf("unexpected request: %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		cs, _ := api.Client(srv.URL, "user", "pass", 5)
		res := Resource()

		// Bare name -> ambiguity error
		d := res.Data(nil)
		d.SetId("shared-name")
		_, err := resourceImport(d, cs)
		if err == nil || !strings.Contains(err.Error(), `"<vpcid>,shared-name"`) {
			t.Fatalf("expected ambiguity error, got: %v", err)
		}

		// Disambiguated "2,shared-name" -> direct lookup, no /api/v2/vpc call
		vpcCallsBefore := vpcListCalls
		d2 := res.Data(nil)
		d2.SetId("2,shared-name")
		imported, err := resourceImport(d2, cs)
		if err != nil {
			t.Fatalf("disambiguated import failed: %v", err)
		}
		if vpcListCalls != vpcCallsBefore {
			t.Fatalf("disambiguated import should not call /api/v2/vpc")
		}
		if imported[0].Id() != "22" || imported[0].Get("vpcid").(int) != 2 {
			t.Fatalf("got id=%s vpcid=%d, want id=22 vpcid=2", imported[0].Id(), imported[0].Get("vpcid").(int))
		}
	})

	t.Run("tenant-scoped 403 on VPC list still imports default VPC peer", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/sites":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":1,"name":"site-1"}]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ebgp":
				resp, _ := json.Marshal(map[string]interface{}{
					"isSuccess": true,
					"data":      []map[string]interface{}{sampleBGP(nil)},
				})
				_, _ = w.Write(resp)
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vpc":
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"isSuccess":false,"message":"forbidden"}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		cs, _ := api.Client(srv.URL, "user", "pass", 5)
		d := Resource().Data(nil)
		d.SetId("peer-1")
		imported, err := resourceImport(d, cs)
		if err != nil {
			t.Fatalf("expected tenant-scoped import to succeed, got: %v", err)
		}
		if imported[0].Id() != "15" || imported[0].Get("vpcid").(int) != 1 {
			t.Fatalf("got id=%s vpcid=%d, want id=15 vpcid=1", imported[0].Id(), imported[0].Get("vpcid").(int))
		}
	})

	t.Run("not found, invalid format, server error, and deleted Read clear state", func(t *testing.T) {
		vpcStatus := http.StatusOK
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/sites":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":1,"name":"site-1"}]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ebgp":
				_, _ = w.Write([]byte(`{"isSuccess":true,"data":[]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vpc":
				w.WriteHeader(vpcStatus)
				if vpcStatus == http.StatusOK {
					_, _ = w.Write([]byte(`{"isSuccess":true,"data":[{"id":1,"name":"Default","isDefault":true}]}`))
				} else {
					_, _ = w.Write([]byte(`{"isSuccess":false,"message":"internal error"}`))
				}
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		cs, _ := api.Client(srv.URL, "user", "pass", 5)
		res := Resource()

		// Not found returns error
		d := res.Data(nil)
		d.SetId("missing-peer")
		if _, err := resourceImport(d, cs); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("expected not found error, got: %v", err)
		}

		// Invalid "<vpcid>,<name>" format returns error
		dBad := res.Data(nil)
		dBad.SetId("abc,peer")
		if _, err := resourceImport(dBad, cs); err == nil || !strings.Contains(err.Error(), "invalid bgp import ID") {
			t.Fatalf("expected invalid format error, got: %v", err)
		}

		// 500 on /api/v2/vpc propagates error
		vpcStatus = http.StatusInternalServerError
		dErr := res.Data(nil)
		dErr.SetId("peer-1")
		if _, err := resourceImport(dErr, cs); err == nil {
			t.Fatalf("expected 500 error from /api/v2/vpc to propagate")
		}

		// Deleted peer clears ID in resourceRead
		dRead := res.Data(nil)
		dRead.SetId("999")
		if err := resourceRead(dRead, cs); err != nil {
			t.Fatalf("resourceRead on deleted peer returned error: %v", err)
		}
		if dRead.Id() != "" {
			t.Fatalf("expected empty ID after Read of deleted peer, got %q", dRead.Id())
		}
	})
}

func boolPtr(v bool) *bool    { return &v }
func intPtr(v int) *int       { return &v }
func strPtr(v string) *string { return &v }
