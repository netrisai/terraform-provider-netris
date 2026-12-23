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

package l4lb

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/terraform"
	api "github.com/netrisai/netriswebapi/v2"
)

type request struct {
	method string
	path   string
	body   map[string]interface{}
}

func newL4LBServer(t *testing.T, requests *[]request) *api.Clientset {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"id":5,"name":"lb","tenant":{"id":1},"site":{"id":22},"vpc":{"id":3},"status":"enable",
				"protocol":"TCP","ip":"203.0.113.7","port":6443,"healthcheck":{"TCP":{"timeOut":"3000","requestPath":""}},"backendIps":[{"ip":"10.0.0.1","port":"6443"}]}}`))
			return
		}
		data, _ := io.ReadAll(r.Body)
		req := request{method: r.Method, path: r.URL.Path}
		_ = json.Unmarshal(data, &req.body)
		*requests = append(*requests, req)
		if r.Method == http.MethodPost {
			if req.body["tenant"] == nil {
				w.WriteHeader(http.StatusMethodNotAllowed)
				_, _ = w.Write([]byte(`{"data":null,"errors":{"tenant":"Please select tenant"},"message":"Please select tenant","isSuccess":false}`))
				return
			}
			_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"id":5,"ip":"203.0.113.7"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"isSuccess":true,"data":{}}`))
	}))
	t.Cleanup(srv.Close)
	cs, err := api.Client(srv.URL, "user", "pass", 5)
	if err != nil {
		t.Fatalf("api.Client: %v", err)
	}
	return cs
}

func TestL4LBSendsTenantAndSiteObjects(t *testing.T) {
	for name, tt := range map[string]struct {
		vpcID interface{}
		want  interface{}
	}{
		"default vpc": {nil, nil},
		"custom vpc":  {3, map[string]interface{}{"id": float64(3)}},
	} {
		t.Run(name, func(t *testing.T) {
			var requests []request
			cs := newL4LBServer(t, &requests)
			res := Resource()
			cfg := map[string]interface{}{
				"name": "lb", "tenantid": 1, "siteid": 22, "protocol": "tcp", "port": 6443,
				"backend": []interface{}{"10.0.0.1:6443"},
				"check":   map[string]interface{}{"type": "tcp", "timeout": "3000", "requestPath": "/"},
			}
			if tt.vpcID != nil {
				cfg["vpcid"] = tt.vpcID
			}

			step := func(state *terraform.InstanceState) *terraform.InstanceState {
				diff, err := res.Diff(state, terraform.NewResourceConfigRaw(cfg), cs)
				if err != nil {
					t.Fatalf("Diff: %v", err)
				}
				if state, err = res.Apply(state, diff, cs); err != nil {
					t.Fatalf("Apply: %v", err)
				}
				if state, err = res.Refresh(state, cs); err != nil {
					t.Fatalf("Refresh: %v", err)
				}
				return state
			}
			state := step(nil)
			cfg["port"] = 6444
			state = step(state)
			if _, err := res.Apply(state, &terraform.InstanceDiff{Destroy: true}, cs); err != nil {
				t.Fatalf("Destroy: %v", err)
			}

			if len(requests) != 3 || requests[0].method != http.MethodPost || requests[1].method != http.MethodPut || requests[2].method != http.MethodDelete {
				t.Fatalf("unexpected requests %+v", requests)
			}
			for _, req := range requests[:2] {
				if want := map[string]interface{}{"id": float64(1)}; !reflect.DeepEqual(req.body["tenant"], want) {
					t.Errorf("%s tenant = %v, want %v", req.method, req.body["tenant"], want)
				}
				if want := map[string]interface{}{"id": float64(22)}; !reflect.DeepEqual(req.body["site"], want) {
					t.Errorf("%s site = %v, want %v", req.method, req.body["site"], want)
				}
			}
			if !reflect.DeepEqual(requests[0].body["vpc"], tt.want) {
				t.Errorf("vpc = %v, want %v", requests[0].body["vpc"], tt.want)
			}
		})
	}
}
