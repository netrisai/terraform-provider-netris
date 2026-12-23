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

package inventoryprofile

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/terraform"
	api "github.com/netrisai/netriswebapi/v2"
)

const spxVersionAttribute = "gpuclustersettings.0.spxversion"

func newUpdateServer(t *testing.T) (*api.Clientset, *map[string]interface{}) {
	t.Helper()
	sent := map[string]interface{}{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPut || r.URL.Path != "/api/inventoryProfiles" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		body := struct {
			GpuClusterProps map[string]interface{} `json:"gpuClusterProps"`
		}{}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		sent = body.GpuClusterProps
		_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"id":7}}`))
	}))
	t.Cleanup(srv.Close)

	cs, err := api.Client(srv.URL, "user", "pass", 5)
	if err != nil {
		t.Fatalf("api.Client: %v", err)
	}
	return cs, &sent
}

func TestUpdateSpxVersion(t *testing.T) {
	cases := []struct {
		name       string
		stored     string
		configured string
		wantDiff   bool
		wantSent   interface{}
	}{
		{name: "omitted keeps the stored release", stored: "2.4", wantSent: "2.4"},
		{name: "omitted keeps default", stored: "default", wantSent: "default"},
		{name: "omitted is not sent when the controller does not return it", stored: "", wantSent: nil},
		{name: "explicit default resets the stored release", stored: "2.4", configured: "default", wantDiff: true, wantSent: "default"},
		{name: "explicit release replaces the stored one", stored: "2.4", configured: "2.3.2", wantDiff: true, wantSent: "2.3.2"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cs, sent := newUpdateServer(t)
			state := &terraform.InstanceState{
				ID: "7",
				Attributes: map[string]string{
					"id":                              "7",
					"name":                            "profile",
					"description":                     "before",
					"gpuclustersettings.#":            "1",
					"gpuclustersettings.0.qosandroce": "true",
					"gpuclustersettings.0.refarch":    "none",
					spxVersionAttribute:               tc.stored,
				},
			}
			settings := map[string]interface{}{"qosandroce": true, "refarch": "none"}
			if tc.configured != "" {
				settings["spxversion"] = tc.configured
			}
			config := terraform.NewResourceConfigRaw(map[string]interface{}{
				"name":               "profile",
				"description":        "after",
				"gpuclustersettings": []interface{}{settings},
			})

			diff, err := Resource().Diff(state, config, cs)
			if err != nil {
				t.Fatalf("Diff: %v", err)
			}
			if _, changed := diff.Attributes[spxVersionAttribute]; changed != tc.wantDiff {
				t.Errorf("spxversion in plan = %v, want %v", changed, tc.wantDiff)
			}

			if _, err := Resource().Apply(state, diff, cs); err != nil {
				t.Fatalf("Apply: %v", err)
			}
			if got := (*sent)["spxVersion"]; got != tc.wantSent {
				t.Errorf("sent spxVersion = %v, want %v", got, tc.wantSent)
			}
		})
	}
}
