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

package netris

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
	api "github.com/netrisai/netriswebapi/v2"
	"github.com/netrisai/terraform-provider-netris/netris/acl"
	"github.com/netrisai/terraform-provider-netris/netris/allocation"
	"github.com/netrisai/terraform-provider-netris/netris/controller"
	"github.com/netrisai/terraform-provider-netris/netris/dynamicvpcgroup"
	"github.com/netrisai/terraform-provider-netris/netris/internal/create"
	"github.com/netrisai/terraform-provider-netris/netris/l4lb"
	"github.com/netrisai/terraform-provider-netris/netris/server"
	"github.com/netrisai/terraform-provider-netris/netris/servercluster"
	"github.com/netrisai/terraform-provider-netris/netris/softgate"
	"github.com/netrisai/terraform-provider-netris/netris/subnet"
	"github.com/netrisai/terraform-provider-netris/netris/sw"
	"github.com/netrisai/terraform-provider-netris/netris/vnet"
)

func setupCreateTest(t *testing.T, handler http.HandlerFunc) *api.Clientset {
	t.Helper()
	create.ResetClaimedForTest()
	restore := create.SetPollConfigForTest(
		[]time.Duration{time.Millisecond, time.Millisecond, time.Millisecond},
		func(time.Duration) {},
	)
	srv := httptest.NewServer(handler)
	t.Cleanup(func() {
		srv.Close()
		restore()
		create.ResetClaimedForTest()
	})
	clientset, err := api.Client(srv.URL, "admin", "secret", 5)
	if err != nil {
		t.Fatalf("failed to create clientset: %v", err)
	}
	return clientset
}

func dropConnection(t *testing.T, w http.ResponseWriter) {
	t.Helper()
	hj, ok := w.(http.Hijacker)
	if !ok {
		t.Fatalf("ResponseWriter does not implement http.Hijacker")
	}
	conn, _, err := hj.Hijack()
	if err != nil {
		t.Fatalf("Hijack failed: %v", err)
	}
	_ = conn.Close()
}

func writeJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func TestCreateReconcileVNet(t *testing.T) {
	t.Run("dropped connection EOF after commit reconciles VPC-scoped VNet", func(t *testing.T) {
		var (
			mu         sync.Mutex
			committed  bool
			vpcQueries []string
		)
		clientset := setupCreateTest(t, func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vnet":
				vpcQueries = append(vpcQueries, r.URL.Query().Get("filterByVpc"))
				items := []map[string]interface{}{
					{"id": 10, "name": "other-vnet", "vpc": map[string]interface{}{"id": 5}},
				}
				if committed {
					items = append(items, map[string]interface{}{
						"id": 101, "name": "firmus-vnet", "vpc": map[string]interface{}{"id": 5},
					})
				}
				writeJSON(w, http.StatusOK, map[string]interface{}{"isSuccess": true, "data": items})
			case r.Method == http.MethodPost && r.URL.Path == "/api/v2/vnet":
				committed = true
				dropConnection(t, w)
			default:
				http.NotFound(w, r)
			}
		})

		res := vnet.Resource()
		d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{
			"name":     "firmus-vnet",
			"tenantid": 1,
			"vpcid":    5,
			"state":    "active",
		})
		if err := res.Create(d, clientset); err != nil {
			t.Fatalf("expected VNet create to reconcile after EOF, got error: %v", err)
		}
		if d.Id() != "101" {
			t.Fatalf("expected d.Id() == 101, got %q", d.Id())
		}
		if len(vpcQueries) != 2 || vpcQueries[0] != "5" || vpcQueries[1] != "5" {
			t.Fatalf("expected VPC-scoped GETs with filterByVpc=5, got %v", vpcQueries)
		}
	})

	t.Run("HTTP 400 duplicate does not adopt pre-existing VNet and reports its ID", func(t *testing.T) {
		clientset := setupCreateTest(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vnet":
				writeJSON(w, http.StatusOK, map[string]interface{}{
					"isSuccess": true,
					"data": []map[string]interface{}{
						{"id": 77, "name": "existing-vnet", "vpc": map[string]interface{}{"id": 5}},
					},
				})
			case r.Method == http.MethodPost && r.URL.Path == "/api/v2/vnet":
				writeJSON(w, http.StatusBadRequest, map[string]interface{}{
					"isSuccess": false,
					"message":   "V-Net already exists",
				})
			default:
				http.NotFound(w, r)
			}
		})

		res := vnet.Resource()
		d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{
			"name":     "existing-vnet",
			"tenantid": 1,
			"vpcid":    5,
			"state":    "active",
		})
		err := res.Create(d, clientset)
		if err == nil {
			t.Fatalf("expected error on 400 duplicate, got id=%q", d.Id())
		}
		if d.Id() != "" {
			t.Fatalf("must not populate d.Id() on 400, got %q", d.Id())
		}
		if !strings.Contains(err.Error(), "existing netris_vnet id: 77") {
			t.Fatalf("expected existing ID 77 in error, got: %v", err)
		}
	})

	t.Run("pre-existing VNet with HTTP 504 is never adopted", func(t *testing.T) {
		clientset := setupCreateTest(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vnet":
				writeJSON(w, http.StatusOK, map[string]interface{}{
					"isSuccess": true,
					"data": []map[string]interface{}{
						{"id": 77, "name": "existing-vnet", "vpc": map[string]interface{}{"id": 5}},
					},
				})
			case r.Method == http.MethodPost && r.URL.Path == "/api/v2/vnet":
				writeJSON(w, http.StatusGatewayTimeout, map[string]interface{}{
					"isSuccess": false,
					"message":   "Gateway Timeout",
				})
			default:
				http.NotFound(w, r)
			}
		})

		res := vnet.Resource()
		d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{
			"name":     "existing-vnet",
			"tenantid": 1,
			"vpcid":    5,
			"state":    "active",
		})
		err := res.Create(d, clientset)
		if err == nil {
			t.Fatalf("expected 504 error without adoption, got id=%q", d.Id())
		}
		if d.Id() != "" {
			t.Fatalf("pre-existing VNet must not be adopted, got d.Id()=%q", d.Id())
		}
	})
}

func TestCreateReconcileAllocation(t *testing.T) {
	var (
		mu       sync.Mutex
		getCalls int
		posted   bool
	)
	clientset := setupCreateTest(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam":
			if r.URL.Query().Get("filterByVpc") != "7" {
				t.Errorf("expected filterByVpc=7, got %q", r.URL.Query().Get("filterByVpc"))
			}
			getCalls++
			items := []map[string]interface{}{
				{"id": 20, "type": "allocation", "name": "pool-a", "prefix": "10.0.0.0/16"},
			}
			// Delayed commit becomes visible on poll attempt 2 (getCalls == 3).
			if posted && getCalls >= 3 {
				items = append(items, map[string]interface{}{
					"id": 202, "type": "allocation", "name": "pool-a", "prefix": "10.1.0.0/16",
				})
			}
			writeJSON(w, http.StatusOK, map[string]interface{}{"isSuccess": true, "data": items})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/ipam/allocation":
			posted = true
			writeJSON(w, http.StatusGatewayTimeout, map[string]interface{}{"message": "Gateway Timeout"})
		default:
			http.NotFound(w, r)
		}
	})

	res := allocation.Resource()
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{
		"name":   "pool-a",
		"prefix": "10.1.0.0/16",
		"vpcid":  7,
	})
	if err := res.Create(d, clientset); err != nil {
		t.Fatalf("expected allocation create to reconcile after 504, got: %v", err)
	}
	if d.Id() != "202" {
		t.Fatalf("expected d.Id() == 202, got %q", d.Id())
	}
}

func TestCreateReconcileSubnet(t *testing.T) {
	var (
		mu        sync.Mutex
		committed bool
	)
	clientset := setupCreateTest(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam/subnets":
			if r.URL.Query().Get("filterByVpc") != "9" {
				t.Errorf("expected filterByVpc=9, got %q", r.URL.Query().Get("filterByVpc"))
			}
			children := []map[string]interface{}{
				{"id": 30, "type": "subnet", "name": "sub-a", "prefix": "10.1.0.0/24", "purpose": "common"},
			}
			if committed {
				children = append(children, map[string]interface{}{
					"id": 303, "type": "subnet", "name": "sub-a", "prefix": "10.1.1.0/24", "purpose": "common",
				})
			}
			writeJSON(w, http.StatusOK, map[string]interface{}{
				"isSuccess": true,
				"data": []map[string]interface{}{
					{"id": 1, "type": "allocation", "name": "root", "prefix": "10.1.0.0/16", "children": children},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/ipam/subnet":
			committed = true
			dropConnection(t, w)
		default:
			http.NotFound(w, r)
		}
	})

	res := subnet.Resource()
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{
		"name":     "sub-a",
		"prefix":   "10.1.1.0/24",
		"tenantid": 1,
		"purpose":  "common",
		"vpcid":    9,
	})
	if err := res.Create(d, clientset); err != nil {
		t.Fatalf("expected subnet create to reconcile after EOF, got: %v", err)
	}
	if d.Id() != "303" {
		t.Fatalf("expected d.Id() == 303, got %q", d.Id())
	}
}

func TestCreateReconcileL4LB(t *testing.T) {
	t.Run("automatic frontend object ID and 504 reconciliation", func(t *testing.T) {
		var (
			mu        sync.Mutex
			committed bool
		)
		clientset := setupCreateTest(t, func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/l4lb":
				items := []map[string]interface{}{}
				if committed {
					items = append(items, map[string]interface{}{
						"id":       404,
						"name":     "lb-auto",
						"site":     map[string]interface{}{"id": 2},
						"protocol": "TCP",
						"port":     443,
						"ip":       "198.51.100.10",
					})
				}
				writeJSON(w, http.StatusOK, map[string]interface{}{"isSuccess": true, "data": items})
			case r.Method == http.MethodPost && r.URL.Path == "/api/v2/l4lb":
				committed = true
				writeJSON(w, http.StatusGatewayTimeout, map[string]interface{}{"message": "Gateway Timeout"})
			default:
				http.NotFound(w, r)
			}
		})

		res := l4lb.Resource()
		d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{
			"name":     "lb-auto",
			"tenantid": 1,
			"siteid":   2,
			"protocol": "tcp",
			"port":     443,
			"backend":  []interface{}{"10.0.0.2:443"},
		})
		if err := res.Create(d, clientset); err != nil {
			t.Fatalf("expected L4LB create to reconcile after 504, got: %v", err)
		}
		if d.Id() != "404" {
			t.Fatalf("expected d.Id() == 404, got %q", d.Id())
		}
	})

	t.Run("manual frontend bare int ID succeeds cleanly on 200", func(t *testing.T) {
		clientset := setupCreateTest(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/l4lb":
				writeJSON(w, http.StatusOK, map[string]interface{}{"isSuccess": true, "data": []interface{}{}})
			case r.Method == http.MethodPost && r.URL.Path == "/api/v2/l4lb":
				writeJSON(w, http.StatusOK, map[string]interface{}{"isSuccess": true, "data": 405})
			default:
				http.NotFound(w, r)
			}
		})

		res := l4lb.Resource()
		d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{
			"name":     "lb-manual",
			"tenantid": 1,
			"siteid":   2,
			"protocol": "tcp",
			"frontend": "198.51.100.20",
			"port":     80,
			"backend":  []interface{}{"10.0.0.2:80"},
		})
		if err := res.Create(d, clientset); err != nil {
			t.Fatalf("unexpected error on manual L4LB create: %v", err)
		}
		if d.Id() != "405" {
			t.Fatalf("expected d.Id() == 405, got %q", d.Id())
		}
	})
}

func TestCreateReconcileServerCluster(t *testing.T) {
	t.Run("HTTP 504 after commit reconciles servercluster ID", func(t *testing.T) {
		var (
			mu        sync.Mutex
			committed bool
		)
		clientset := setupCreateTest(t, func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/server-cluster":
				items := []map[string]interface{}{
					{"id": 50, "name": "other-cluster"},
				}
				if committed {
					items = append(items, map[string]interface{}{
						"id": 505, "name": "gpu-cluster-1",
					})
				}
				writeJSON(w, http.StatusOK, map[string]interface{}{"isSuccess": true, "data": items})
			case r.Method == http.MethodPost && r.URL.Path == "/api/v2/server-cluster":
				committed = true
				writeJSON(w, http.StatusGatewayTimeout, map[string]interface{}{"message": "Gateway Timeout"})
			default:
				http.NotFound(w, r)
			}
		})

		res := servercluster.Resource()
		d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{
			"name":       "gpu-cluster-1",
			"adminid":    1,
			"siteid":     2,
			"vpcid":      3,
			"templateid": 4,
			"servers":    []interface{}{10, 11},
		})
		if err := res.Create(d, clientset); err != nil {
			t.Fatalf("expected servercluster create to reconcile after 504, got: %v", err)
		}
		if d.Id() != "505" {
			t.Fatalf("expected d.Id() == 505, got %q", d.Id())
		}
	})

	t.Run("HTTP 409 duplicate does not adopt and reports existing ID", func(t *testing.T) {
		clientset := setupCreateTest(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/server-cluster":
				writeJSON(w, http.StatusOK, map[string]interface{}{
					"isSuccess": true,
					"data": []map[string]interface{}{
						{"id": 506, "name": "gpu-cluster-dup"},
					},
				})
			case r.Method == http.MethodPost && r.URL.Path == "/api/v2/server-cluster":
				writeJSON(w, http.StatusConflict, map[string]interface{}{
					"isSuccess": false,
					"message":   "Server cluster already exists",
				})
			default:
				http.NotFound(w, r)
			}
		})

		res := servercluster.Resource()
		d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{
			"name":       "gpu-cluster-dup",
			"adminid":    1,
			"siteid":     2,
			"vpcid":      3,
			"templateid": 4,
			"servers":    []interface{}{10, 11},
		})
		err := res.Create(d, clientset)
		if err == nil {
			t.Fatalf("expected error on 409 duplicate, got id=%q", d.Id())
		}
		if d.Id() != "" {
			t.Fatalf("must not populate d.Id() on 409, got %q", d.Id())
		}
		if !strings.Contains(err.Error(), "existing netris_servercluster id: 506") {
			t.Fatalf("expected existing ID 506 in error, got: %v", err)
		}
	})
}

func TestCreateReconcileHardwareTypeFilter(t *testing.T) {
	cases := []struct {
		name      string
		hwType    string
		otherType string
		postPath  string
		resource  func() *schema.Resource
		raw       map[string]interface{}
	}{
		{
			name:      "controller",
			hwType:    "controller",
			otherType: "server",
			postPath:  "/api/v2/hw/controller",
			resource:  controller.Resource,
			raw: map[string]interface{}{
				"name":     "node-1",
				"tenantid": 1,
				"siteid":   2,
				"mainip":   "auto",
			},
		},
		{
			name:      "server",
			hwType:    "server",
			otherType: "switch",
			postPath:  "/api/v2/hw/server",
			resource:  server.Resource,
			raw: map[string]interface{}{
				"name":      "node-1",
				"tenantid":  1,
				"siteid":    2,
				"asnumber":  "auto",
				"mainip":    "auto",
				"mgmtip":    "auto",
				"portcount": 2,
			},
		},
		{
			name:      "softgate",
			hwType:    "softgate",
			otherType: "server",
			postPath:  "/api/v2/hw/softgate",
			resource:  softgate.Resource,
			raw: map[string]interface{}{
				"name":     "node-1",
				"tenantid": 1,
				"siteid":   2,
				"mainip":   "auto",
				"mgmtip":   "auto",
			},
		},
		{
			name:      "switch",
			hwType:    "switch",
			otherType: "server",
			postPath:  "/api/v2/hw/switch",
			resource:  sw.Resource,
			raw: map[string]interface{}{
				"name":      "node-1",
				"tenantid":  1,
				"siteid":    2,
				"nos":       "cumulus_linux",
				"asnumber":  "auto",
				"mainip":    "auto",
				"mgmtip":    "auto",
				"portcount": 32,
				"role":      "leaf",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name+" ignores different hardware type on 504", func(t *testing.T) {
			var (
				mu        sync.Mutex
				committed bool
			)
			clientset := setupCreateTest(t, func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/api/v2/hw/nos":
					writeJSON(w, http.StatusOK, map[string]interface{}{
						"isSuccess": true,
						"data":      []map[string]interface{}{{"id": 1, "tag": "cumulus_linux"}},
					})
				case r.Method == http.MethodGet && r.URL.Path == "/api/v2/hw":
					items := []map[string]interface{}{}
					if committed {
						items = append(items, map[string]interface{}{"id": 42, "name": "node-1", "type": tc.otherType})
					}
					writeJSON(w, http.StatusOK, map[string]interface{}{"isSuccess": true, "data": items})
				case r.Method == http.MethodPost && r.URL.Path == tc.postPath:
					committed = true
					writeJSON(w, http.StatusGatewayTimeout, map[string]interface{}{"message": "Gateway Timeout"})
				default:
					http.NotFound(w, r)
				}
			})

			res := tc.resource()
			d := schema.TestResourceDataRaw(t, res.Schema, tc.raw)
			if err := res.Create(d, clientset); err == nil {
				t.Fatalf("expected error instead of adopting %s id %q", tc.otherType, d.Id())
			}
			if d.Id() != "" {
				t.Fatalf("must not adopt wrong hardware type, got d.Id()=%q", d.Id())
			}
		})

		t.Run(tc.name+" adopts matching hardware type on 504", func(t *testing.T) {
			var (
				mu        sync.Mutex
				committed bool
			)
			clientset := setupCreateTest(t, func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/api/v2/hw/nos":
					writeJSON(w, http.StatusOK, map[string]interface{}{
						"isSuccess": true,
						"data":      []map[string]interface{}{{"id": 1, "tag": "cumulus_linux"}},
					})
				case r.Method == http.MethodGet && r.URL.Path == "/api/v2/hw":
					items := []map[string]interface{}{
						{"id": 42, "name": "node-1", "type": tc.otherType},
					}
					if committed {
						items = append(items, map[string]interface{}{"id": 43, "name": "node-1", "type": tc.hwType})
					}
					writeJSON(w, http.StatusOK, map[string]interface{}{"isSuccess": true, "data": items})
				case r.Method == http.MethodPost && r.URL.Path == tc.postPath:
					committed = true
					writeJSON(w, http.StatusGatewayTimeout, map[string]interface{}{"message": "Gateway Timeout"})
				default:
					http.NotFound(w, r)
				}
			})

			res := tc.resource()
			d := schema.TestResourceDataRaw(t, res.Schema, tc.raw)
			if err := res.Create(d, clientset); err != nil {
				t.Fatalf("expected reconciliation for matching %s, got: %v", tc.hwType, err)
			}
			if d.Id() != "43" {
				t.Fatalf("expected d.Id() == 43, got %q", d.Id())
			}
		})
	}
}

func TestCreateReconcileSubnetDefaultVPC(t *testing.T) {
	t.Run("omitted vpcid filters strictly to default VPC", func(t *testing.T) {
		var (
			mu        sync.Mutex
			committed bool
		)
		clientset := setupCreateTest(t, func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vpc":
				writeJSON(w, http.StatusOK, map[string]interface{}{
					"isSuccess": true,
					"data": []map[string]interface{}{
						{"id": 1, "name": "my-vpc", "isDefault": true},
						{"id": 2, "name": "other-vpc", "isDefault": false},
					},
				})
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam/subnets":
				items := []map[string]interface{}{}
				if committed {
					items = append(items,
						map[string]interface{}{"id": 99, "type": "subnet", "name": "app", "prefix": "10.0.1.0/24", "purpose": "common", "vpc": map[string]interface{}{"id": 2}},
					)
				}
				writeJSON(w, http.StatusOK, map[string]interface{}{"isSuccess": true, "data": items})
			case r.Method == http.MethodPost && r.URL.Path == "/api/v2/ipam/subnet":
				committed = true
				writeJSON(w, http.StatusGatewayTimeout, map[string]interface{}{"message": "Gateway Timeout"})
			default:
				http.NotFound(w, r)
			}
		})

		res := subnet.Resource()
		d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{
			"name":     "app",
			"prefix":   "10.0.1.0/24",
			"tenantid": 1,
			"purpose":  "common",
		})
		if err := res.Create(d, clientset); err == nil {
			t.Fatalf("expected error instead of adopting VPC 2 subnet %q", d.Id())
		}
		if d.Id() != "" {
			t.Fatalf("must not adopt subnet from non-default VPC, got %q", d.Id())
		}
	})

	t.Run("omitted vpcid skips reconcile when default VPC lookup finds none", func(t *testing.T) {
		var (
			mu        sync.Mutex
			committed bool
		)
		clientset := setupCreateTest(t, func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vpc":
				writeJSON(w, http.StatusOK, map[string]interface{}{
					"isSuccess": true,
					"data":      []map[string]interface{}{{"id": 2, "name": "other-vpc", "isDefault": false}},
				})
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam/subnets":
				items := []map[string]interface{}{}
				if committed {
					items = append(items, map[string]interface{}{"id": 99, "type": "subnet", "name": "app", "prefix": "10.0.1.0/24", "purpose": "common", "vpc": map[string]interface{}{"id": 2}})
				}
				writeJSON(w, http.StatusOK, map[string]interface{}{"isSuccess": true, "data": items})
			case r.Method == http.MethodPost && r.URL.Path == "/api/v2/ipam/subnet":
				committed = true
				writeJSON(w, http.StatusGatewayTimeout, map[string]interface{}{"message": "Gateway Timeout"})
			default:
				http.NotFound(w, r)
			}
		})

		res := subnet.Resource()
		d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{
			"name":     "app",
			"prefix":   "10.0.1.0/24",
			"tenantid": 1,
			"purpose":  "common",
		})
		if err := res.Create(d, clientset); err == nil || !strings.Contains(err.Error(), "Gateway Timeout") {
			t.Fatalf("expected original 504 error, got id=%q err=%v", d.Id(), err)
		}
	})

	t.Run("omitted vpcid adopts matching subnet in default VPC while ignoring other VPC", func(t *testing.T) {
		var (
			mu        sync.Mutex
			committed bool
		)
		clientset := setupCreateTest(t, func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/vpc":
				writeJSON(w, http.StatusOK, map[string]interface{}{
					"isSuccess": true,
					"data": []map[string]interface{}{
						{"id": 1, "name": "my-vpc", "isDefault": true},
						{"id": 2, "name": "other-vpc", "isDefault": false},
					},
				})
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/ipam/subnets":
				items := []map[string]interface{}{}
				if committed {
					items = append(items,
						map[string]interface{}{"id": 99, "type": "subnet", "name": "app", "prefix": "10.0.1.0/24", "purpose": "common", "vpc": map[string]interface{}{"id": 2}},
						map[string]interface{}{"id": 100, "type": "subnet", "name": "app", "prefix": "10.0.1.0/24", "purpose": "common", "vpc": map[string]interface{}{"id": 1}},
					)
				}
				writeJSON(w, http.StatusOK, map[string]interface{}{"isSuccess": true, "data": items})
			case r.Method == http.MethodPost && r.URL.Path == "/api/v2/ipam/subnet":
				committed = true
				writeJSON(w, http.StatusGatewayTimeout, map[string]interface{}{"message": "Gateway Timeout"})
			default:
				http.NotFound(w, r)
			}
		})

		res := subnet.Resource()
		d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{
			"name":     "app",
			"prefix":   "10.0.1.0/24",
			"tenantid": 1,
			"purpose":  "common",
		})
		if err := res.Create(d, clientset); err != nil {
			t.Fatalf("expected default-VPC subnet adoption, got: %v", err)
		}
		if d.Id() != "100" {
			t.Fatalf("expected d.Id() == 100, got %q", d.Id())
		}
	})
}

func TestCreateReconcileACLMatchFields(t *testing.T) {
	baseRaw := func(proto string, reverse bool, established, srcFrom, srcTo, dstFrom, dstTo int) map[string]interface{} {
		return map[string]interface{}{
			"name":        "rule-1",
			"action":      "permit",
			"proto":       proto,
			"reverse":     reverse,
			"established": established,
			"srcprefix":   "10.0.0.0/24",
			"srcportfrom": srcFrom,
			"srcportto":   srcTo,
			"dstprefix":   "10.0.1.0/24",
			"dstportfrom": dstFrom,
			"dstportto":   dstTo,
		}
	}

	cases := []struct {
		name     string
		raw      map[string]interface{}
		nonMatch map[string]interface{}
		match    map[string]interface{}
	}{
		{
			name: "reverse must match",
			raw:  baseRaw("tcp", false, 1, 1024, 65535, 443, 443),
			nonMatch: map[string]interface{}{
				"id": 601, "name": "rule-1", "action": "permit", "protocol": "tcp",
				"reverse": "yes", "established": 1,
				"src_prefix": "10.0.0.0", "src_length": 24, "src_port_from": 1024, "src_port_to": 65535,
				"dst_prefix": "10.0.1.0", "dst_length": 24, "dst_port_from": 443, "dst_port_to": 443,
			},
			match: map[string]interface{}{
				"id": 602, "name": "rule-1", "action": "permit", "protocol": "tcp",
				"reverse": "no", "established": 1,
				"src_prefix": "10.0.0.0", "src_length": 24, "src_port_from": 1024, "src_port_to": 65535,
				"dst_prefix": "10.0.1.0", "dst_length": 24, "dst_port_from": 443, "dst_port_to": 443,
			},
		},
		{
			name: "tcp established must match",
			raw:  baseRaw("tcp", true, 0, 1024, 65535, 443, 443),
			nonMatch: map[string]interface{}{
				"id": 603, "name": "rule-1", "action": "permit", "protocol": "tcp",
				"reverse": "yes", "established": 1,
				"src_prefix": "10.0.0.0", "src_length": 24, "src_port_from": 1024, "src_port_to": 65535,
				"dst_prefix": "10.0.1.0", "dst_length": 24, "dst_port_from": 443, "dst_port_to": 443,
			},
			match: map[string]interface{}{
				"id": 604, "name": "rule-1", "action": "permit", "protocol": "tcp",
				"reverse": "yes", "established": 0,
				"src_prefix": "10.0.0.0", "src_length": 24, "src_port_from": 1024, "src_port_to": 65535,
				"dst_prefix": "10.0.1.0", "dst_length": 24, "dst_port_from": 443, "dst_port_to": 443,
			},
		},
		{
			name: "proto ip compares port protocol-number ranges",
			raw:  baseRaw("ip", true, 0, 47, 47, 50, 50),
			nonMatch: map[string]interface{}{
				"id": 605, "name": "rule-1", "action": "permit", "protocol": "ip",
				"reverse": "yes", "established": 0,
				"src_prefix": "10.0.0.0", "src_length": 24, "src_port_from": 41, "src_port_to": 41,
				"dst_prefix": "10.0.1.0", "dst_length": 24, "dst_port_from": 41, "dst_port_to": 41,
			},
			match: map[string]interface{}{
				"id": 606, "name": "rule-1", "action": "permit", "protocol": "ip",
				"reverse": "yes", "established": 0,
				"src_prefix": "10.0.0.0", "src_length": 24, "src_port_from": 47, "src_port_to": 47,
				"dst_prefix": "10.0.1.0", "dst_length": 24, "dst_port_from": 50, "dst_port_to": 50,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var (
				mu        sync.Mutex
				committed bool
			)
			clientset := setupCreateTest(t, func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/api/acl":
					items := []map[string]interface{}{}
					if committed {
						items = append(items, tc.nonMatch, tc.match)
					}
					writeJSON(w, http.StatusOK, map[string]interface{}{"isSuccess": true, "data": items})
				case r.Method == http.MethodPost && r.URL.Path == "/api/acl":
					committed = true
					writeJSON(w, http.StatusGatewayTimeout, map[string]interface{}{"message": "Gateway Timeout"})
				default:
					http.NotFound(w, r)
				}
			})

			res := acl.Resource()
			d := schema.TestResourceDataRaw(t, res.Schema, tc.raw)
			if err := res.Create(d, clientset); err != nil {
				t.Fatalf("expected ACL create to adopt exact match, got: %v", err)
			}
			wantID := strconv.Itoa(tc.match["id"].(int))
			if d.Id() != wantID {
				t.Fatalf("expected d.Id() == %s, got %q", wantID, d.Id())
			}
		})
	}
}

func TestCreateReconcileDynamicVPCGroup(t *testing.T) {
	t.Run("unnamed group skips FindMatches lookup on 504", func(t *testing.T) {
		var (
			mu       sync.Mutex
			getCalls int
		)
		clientset := setupCreateTest(t, func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/dynamic-vpc-group":
				getCalls++
				writeJSON(w, http.StatusOK, map[string]interface{}{
					"isSuccess": true,
					"data": []map[string]interface{}{
						{"id": 701, "name": "", "resourceGroup": map[string]interface{}{"id": 1}, "radiusServer": "netris-hosted", "memberCount": 1},
					},
				})
			case r.Method == http.MethodPost && r.URL.Path == "/api/v2/dynamic-vpc-group":
				writeJSON(w, http.StatusGatewayTimeout, map[string]interface{}{"message": "Gateway Timeout"})
			default:
				http.NotFound(w, r)
			}
		})

		res := dynamicvpcgroup.Resource()
		d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{
			"resourcegroupid": 1,
			"radiusserver":    "netris-hosted",
			"member": []interface{}{
				map[string]interface{}{"vpcid": 10},
			},
		})
		err := res.Create(d, clientset)
		if err == nil || d.Id() != "" {
			t.Fatalf("expected unnamed group 504 not to adopt, got id=%q err=%v", d.Id(), err)
		}
		if getCalls != 0 {
			t.Fatalf("expected 0 list GET calls for unnamed group, got %d", getCalls)
		}
	})

	t.Run("named group matches resourceGroup, radiusServer, memberCount, and serverCount", func(t *testing.T) {
		var (
			mu        sync.Mutex
			committed bool
		)
		clientset := setupCreateTest(t, func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/dynamic-vpc-group":
				items := []map[string]interface{}{}
				if committed {
					items = append(items,
						map[string]interface{}{"id": 801, "name": "dvpc-a", "resourceGroup": map[string]interface{}{"id": 1}, "radiusServer": "netris-hosted", "memberCount": 2, "serverCount": 0},
						map[string]interface{}{"id": 802, "name": "dvpc-a", "resourceGroup": map[string]interface{}{"id": 1}, "radiusServer": "netris-hosted", "memberCount": 1, "serverCount": 0},
					)
				}
				writeJSON(w, http.StatusOK, map[string]interface{}{"isSuccess": true, "data": items})
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/dynamic-vpc-group/802":
				writeJSON(w, http.StatusOK, map[string]interface{}{
					"isSuccess": true,
					"data": map[string]interface{}{
						"id":            802,
						"name":          "dvpc-a",
						"resourceGroup": map[string]interface{}{"id": 1},
						"radiusServer":  "netris-hosted",
						"members":       []map[string]interface{}{{"vpc": map[string]interface{}{"id": 10}}},
					},
				})
			case r.Method == http.MethodPost && r.URL.Path == "/api/v2/dynamic-vpc-group":
				committed = true
				writeJSON(w, http.StatusGatewayTimeout, map[string]interface{}{"message": "Gateway Timeout"})
			default:
				http.NotFound(w, r)
			}
		})

		res := dynamicvpcgroup.Resource()
		d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{
			"name":            "dvpc-a",
			"resourcegroupid": 1,
			"radiusserver":    "netris-hosted",
			"member": []interface{}{
				map[string]interface{}{"vpcid": 10},
			},
		})
		if err := res.Create(d, clientset); err != nil {
			t.Fatalf("expected named group create to reconcile ID 802, got: %v", err)
		}
		if d.Id() != "802" {
			t.Fatalf("expected d.Id() == 802, got %q", d.Id())
		}
	})
}
