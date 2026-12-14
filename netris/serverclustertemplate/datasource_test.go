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

package serverclustertemplate

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
	api "github.com/netrisai/netriswebapi/v2"
)

func newTestClientset(t *testing.T, handler http.HandlerFunc) *api.Clientset {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	cs, err := api.Client(srv.URL, "test", "test", 5)
	if err != nil {
		t.Fatalf("failed to create clientset: %v", err)
	}
	return cs
}

func TestDataResourceSchemaValidate(t *testing.T) {
	if err := DataResource().InternalValidate(nil, false); err != nil {
		t.Fatalf("DataResource schema invalid: %v", err)
	}
}

func TestDataResourceRead_Found(t *testing.T) {
	cs := newTestClientset(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v2/server-cluster-template" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"isSuccess": true,
			"data": [
				{"id": 1, "name": "other", "vnets": []},
				{"id": 42, "name": "gpu-template", "vnets": [
					{"id": 100, "postfix": "access", "type": "l3vpn", "vlan": "untagged", "vlanID": "auto", "serverNics": ["eth0"]}
				]}
			]
		}`))
	})

	d := schema.TestResourceDataRaw(t, DataResource().Schema, map[string]interface{}{
		"name": "gpu-template",
	})

	if err := dataResourceRead(d, cs); err != nil {
		t.Fatalf("dataResourceRead returned unexpected error: %v", err)
	}

	if d.Id() != "42" {
		t.Fatalf("expected id 42, got %q", d.Id())
	}
	if got := d.Get("name").(string); got != "gpu-template" {
		t.Fatalf("expected name gpu-template, got %q", got)
	}

	var parsed []map[string]interface{}
	if err := json.Unmarshal([]byte(d.Get("vnets").(string)), &parsed); err != nil {
		t.Fatalf("vnets is not valid JSON array: %v", err)
	}
	if len(parsed) != 1 {
		t.Fatalf("expected 1 vnet, got %d", len(parsed))
	}
	if _, hasID := parsed[0]["id"]; hasID {
		t.Fatalf("expected id field to be stripped from vnet object, got %v", parsed[0])
	}
	if parsed[0]["postfix"] != "access" {
		t.Fatalf("expected postfix access, got %v", parsed[0]["postfix"])
	}
}

func TestDataResourceRead_NotFound(t *testing.T) {
	cs := newTestClientset(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"isSuccess": true, "data": [{"id": 1, "name": "existing", "vnets": []}]}`))
	})

	d := schema.TestResourceDataRaw(t, DataResource().Schema, map[string]interface{}{
		"name": "missing-template",
	})

	err := dataResourceRead(d, cs)
	if err == nil {
		t.Fatalf("expected error for missing template, got nil")
	}
	if !strings.Contains(err.Error(), "server cluster template 'missing-template' not found") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDataResourceRead_APIError(t *testing.T) {
	cs := newTestClientset(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"isSuccess": false, "message": "internal error"}`))
	})

	d := schema.TestResourceDataRaw(t, DataResource().Schema, map[string]interface{}{
		"name": "any-template",
	})

	if err := dataResourceRead(d, cs); err == nil {
		t.Fatalf("expected API error to propagate, got nil")
	}
}

func TestDataResourceRead_RejectsMalformedFailureAndForbiddenResponses(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
	}{
		{
			name:   "200 null body does not panic",
			status: http.StatusOK,
			body:   `null`,
		},
		{
			name:   "200 isSuccess false with populated data is rejected",
			status: http.StatusOK,
			body:   `{"isSuccess": false, "data": [{"id": 35, "name": "gpu-template", "vnets": []}]}`,
		},
		{
			name:   "200 isSuccess true with null data is rejected",
			status: http.StatusOK,
			body:   `{"isSuccess": true, "data": null}`,
		},
		{
			name:   "200 matched item with non-positive ID is rejected",
			status: http.StatusOK,
			body:   `{"isSuccess": true, "data": [{"id": 0, "name": "gpu-template", "vnets": []}]}`,
		},
		{
			name:   "403 forbidden returns error in data source",
			status: http.StatusForbidden,
			body:   `{"isSuccess": false, "message": "forbidden"}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cs := newTestClientset(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})

			d := schema.TestResourceDataRaw(t, DataResource().Schema, map[string]interface{}{
				"name": "gpu-template",
			})

			err := dataResourceRead(d, cs)
			if err == nil {
				t.Fatalf("expected error for %s, got nil (id=%q)", tc.name, d.Id())
			}
			if d.Id() != "" {
				t.Fatalf("expected empty id on error for %s, got %q", tc.name, d.Id())
			}
		})
	}
}

func TestDataResourceRead_EmptyAndNilVnets(t *testing.T) {
	cs := newTestClientset(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"isSuccess": true, "data": [{"id": 7, "name": "empty-template", "vnets": null}]}`))
	})

	d := schema.TestResourceDataRaw(t, DataResource().Schema, map[string]interface{}{
		"name": "empty-template",
	})

	if err := dataResourceRead(d, cs); err != nil {
		t.Fatalf("dataResourceRead returned unexpected error: %v", err)
	}
	if d.Id() != "7" {
		t.Fatalf("expected id 7, got %q", d.Id())
	}
	if got := d.Get("vnets").(string); got != "[]" {
		t.Fatalf("expected empty JSON array \"[]\", got %q", got)
	}
}

func TestResourceCreate_NonArrayVnets(t *testing.T) {
	called := false
	cs := newTestClientset(t, func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})

	d := schema.TestResourceDataRaw(t, Resource().Schema, map[string]interface{}{
		"name":  "bad-template",
		"vnets": `{"postfix": "access"}`,
	})

	err := resourceCreate(d, cs)
	if err == nil {
		t.Fatalf("expected error for non-array vnets, got nil")
	}
	if err.Error() != "vnets must be a JSON array" {
		t.Fatalf("unexpected error: %v", err)
	}
	if called {
		t.Fatalf("expected no API request to be made on invalid vnets")
	}
}

func TestResourceUpdate_NonArrayVnets(t *testing.T) {
	called := false
	cs := newTestClientset(t, func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})

	d := schema.TestResourceDataRaw(t, Resource().Schema, map[string]interface{}{
		"name":  "bad-template",
		"vnets": `"not-an-array"`,
	})
	d.SetId("10")

	err := resourceUpdate(d, cs)
	if err == nil {
		t.Fatalf("expected error for non-array vnets, got nil")
	}
	if err.Error() != "vnets must be a JSON array" {
		t.Fatalf("unexpected error: %v", err)
	}
	if called {
		t.Fatalf("expected no API request to be made on invalid vnets")
	}
}
