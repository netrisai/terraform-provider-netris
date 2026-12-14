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

package servercluster

import (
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

func baseClusterData(t *testing.T, templateID int) *schema.ResourceData {
	t.Helper()
	return schema.TestResourceDataRaw(t, Resource().Schema, map[string]interface{}{
		"name":       "test-cluster",
		"adminid":    1,
		"siteid":     2,
		"templateid": templateID,
		"servers":    []interface{}{101},
	})
}

func TestTemplateIDValidation(t *testing.T) {
	validate := Resource().Schema["templateid"].ValidateFunc
	if validate == nil {
		t.Fatalf("expected ValidateFunc on templateid")
	}

	for _, invalid := range []int{-5, 0} {
		_, errs := validate(invalid, "templateid")
		if len(errs) == 0 {
			t.Fatalf("expected validation error for templateid=%d, got none", invalid)
		}
	}

	_, errs := validate(1, "templateid")
	if len(errs) != 0 {
		t.Fatalf("expected templateid=1 to pass validation, got %v", errs)
	}
}

func TestResourceCreate_NonexistentTemplateRejectedBeforePost(t *testing.T) {
	postCalled := false
	getByIDCalled := false

	cs := newTestClientset(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/server-cluster-template":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"isSuccess": true, "data": [{"id": 10, "name": "t10", "vnets": []}]}`))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/v2/server-cluster-template/"):
			getByIDCalled = true
			w.WriteHeader(http.StatusInternalServerError)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/server-cluster":
			postCalled = true
			w.WriteHeader(http.StatusOK)
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	d := baseClusterData(t, 999)
	err := resourceCreate(d, cs)
	if err == nil {
		t.Fatalf("expected error for nonexistent templateid, got nil")
	}
	if !strings.Contains(err.Error(), "server cluster template with ID 999 not found") {
		t.Fatalf("unexpected error: %v", err)
	}
	if postCalled {
		t.Fatalf("expected POST /api/v2/server-cluster NOT to be called")
	}
	if getByIDCalled {
		t.Fatalf("expected GET /api/v2/server-cluster-template/:id NOT to be called")
	}
}

func TestResourceCreate_ValidTemplateProceedsToPost(t *testing.T) {
	postCalled := false

	cs := newTestClientset(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/server-cluster-template":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"isSuccess": true, "data": [{"id": 10, "name": "t10", "vnets": []}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/server-cluster":
			postCalled = true
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"isSuccess": true, "data": {"id": 55}}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	d := baseClusterData(t, 10)
	if err := resourceCreate(d, cs); err != nil {
		t.Fatalf("resourceCreate returned unexpected error: %v", err)
	}
	if !postCalled {
		t.Fatalf("expected POST /api/v2/server-cluster to be called")
	}
	if d.Id() != "55" {
		t.Fatalf("expected cluster ID 55, got %q", d.Id())
	}
}

func TestResourceCreate_TemplateList403FallsThrough(t *testing.T) {
	postCalled := false

	cs := newTestClientset(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/server-cluster-template":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"isSuccess": false, "message": "Forbidden"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/server-cluster":
			postCalled = true
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"isSuccess": true, "data": {"id": 77}}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	d := baseClusterData(t, 10)
	if err := resourceCreate(d, cs); err != nil {
		t.Fatalf("expected 403 on template list to fall through, got error: %v", err)
	}
	if !postCalled {
		t.Fatalf("expected POST /api/v2/server-cluster to be called after 403 fallthrough")
	}
	if d.Id() != "77" {
		t.Fatalf("expected cluster ID 77, got %q", d.Id())
	}
}

func TestResourceCreate_TemplateList500ReturnsError(t *testing.T) {
	postCalled := false

	cs := newTestClientset(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/server-cluster-template":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"isSuccess": false, "message": "db error"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/server-cluster":
			postCalled = true
			w.WriteHeader(http.StatusOK)
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	d := baseClusterData(t, 10)
	err := resourceCreate(d, cs)
	if err == nil {
		t.Fatalf("expected error on 500 from template list, got nil")
	}
	if !strings.Contains(err.Error(), "db error") {
		t.Fatalf("unexpected error: %v", err)
	}
	if postCalled {
		t.Fatalf("expected POST /api/v2/server-cluster NOT to be called after 500")
	}
}

func TestResourceCreate_TemplateList200NullOrFailureBody(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{
			name: "null body",
			body: `null`,
			want: "failed to list server cluster templates: null",
		},
		{
			name: "isSuccess false",
			body: `{"isSuccess":false,"message":"boom"}`,
			want: `failed to list server cluster templates: {"isSuccess":false,"message":"boom"}`,
		},
		{
			name: "isSuccess true with null data",
			body: `{"isSuccess":true,"data":null}`,
			want: "failed to list server cluster templates: unexpected response data",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			postCalled := false
			cs := newTestClientset(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/api/v2/server-cluster-template":
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte(tc.body))
				case r.Method == http.MethodPost && r.URL.Path == "/api/v2/server-cluster":
					postCalled = true
					w.WriteHeader(http.StatusOK)
				default:
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
			})

			d := baseClusterData(t, 10)
			err := resourceCreate(d, cs)
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if err.Error() != tc.want {
				t.Fatalf("expected %q, got %q", tc.want, err.Error())
			}
			if strings.Contains(err.Error(), "not found") {
				t.Fatalf("error must not be misreported as not found: %v", err)
			}
			if postCalled {
				t.Fatalf("expected POST /api/v2/server-cluster NOT to be called")
			}
		})
	}
}

func TestResourceCreate_Non200PostReturnsRawBodyBeforeParse(t *testing.T) {
	cs := newTestClientset(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/server-cluster-template":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"isSuccess": true, "data": [{"id": 10, "name": "t10", "vnets": []}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/server-cluster":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"isSuccess": false, "errors": {"srvClusterTemplate": "Server cluster template (id: 10) not found."}}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	d := baseClusterData(t, 10)
	err := resourceCreate(d, cs)
	if err == nil {
		t.Fatalf("expected error on 400 POST response, got nil")
	}
	if !strings.Contains(err.Error(), "Server cluster template (id: 10) not found.") {
		t.Fatalf("expected raw API error body, got: %v", err)
	}
}

func TestResourceReadAndUpdate_NoTemplateListCall(t *testing.T) {
	templateListCalled := false

	cs := newTestClientset(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v2/server-cluster-template") {
			templateListCalled = true
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/server-cluster/55":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"isSuccess": true,
				"data": {
					"id": 55,
					"name": "test-cluster",
					"admin": {"id": 1, "name": "Admin"},
					"site": {"id": 2, "name": "Site"},
					"vpc": {"id": 3, "name": "VPC"},
					"srvClusterTemplate": {"id": 10, "name": "t10"},
					"tags": ["a"],
					"servers": [{"id": 101}]
				}
			}`))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v2/server-cluster/55":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"isSuccess": true, "data": {"id": 55}}`))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	d := baseClusterData(t, 10)
	d.SetId("55")

	if err := resourceRead(d, cs); err != nil {
		t.Fatalf("resourceRead returned unexpected error: %v", err)
	}
	if err := resourceUpdate(d, cs); err != nil {
		t.Fatalf("resourceUpdate returned unexpected error: %v", err)
	}
	if templateListCalled {
		t.Fatalf("expected Read/Update not to call template list endpoint")
	}
}
