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

package acl

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/terraform"
	api "github.com/netrisai/netriswebapi/v2"
)

type aclServer struct {
	proto string
	port  int
	body  map[string]interface{}
}

func (s *aclServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.URL.Path == "/api/acl" && r.Method == http.MethodGet:
		_, _ = fmt.Fprintf(w, `{"isSuccess":true,"data":[{"id":7,"name":"rule","action":"permit","protocol":%q,"reverse":"yes",
			"src_prefix":"10.0.0.0","src_length":24,"dst_prefix":"0.0.0.0","dst_length":0,
			"src_port_from":%[2]d,"src_port_to":%[2]d,"dst_port_from":%[2]d,"dst_port_to":%[2]d}]}`, s.proto, s.port)
	case r.URL.Path == "/api/acl":
		data, _ := io.ReadAll(r.Body)
		s.body = nil
		_ = json.Unmarshal(data, &s.body)
		s.proto = s.body["proto"].(string)
		s.port = 0
		if s.proto == "icmp" || s.proto == "icmpv6" {
			s.port = 255
			if icmpType, ok := s.body["icmp_type"]; ok {
				s.port = int(icmpType.(float64))
			}
		}
		_, _ = w.Write([]byte(`{"isSuccess":true,"data":{"id":7}}`))
	default:
		_, _ = w.Write([]byte(`{"isSuccess":true,"data":[]}`))
	}
}

func newACLServer(t *testing.T) (*aclServer, *api.Clientset) {
	t.Helper()
	s := &aclServer{}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	cs, err := api.Client(srv.URL, "user", "pass", 5)
	if err != nil {
		t.Fatalf("api.Client: %v", err)
	}
	return s, cs
}

func aclConfig(proto string, icmpType interface{}) map[string]interface{} {
	cfg := map[string]interface{}{"name": "rule", "action": "permit", "proto": proto, "srcprefix": "10.0.0.0/24", "dstprefix": "0.0.0.0/0"}
	if icmpType != nil {
		cfg["icmptype"] = icmpType
	}
	return cfg
}

func apply(t *testing.T, cs *api.Clientset, state *terraform.InstanceState, cfg map[string]interface{}) *terraform.InstanceState {
	t.Helper()
	res := Resource()
	diff, err := res.Diff(state, terraform.NewResourceConfigRaw(cfg), cs)
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	if diff.Empty() {
		t.Fatal("expected a diff")
	}
	state, err = res.Apply(state, diff, cs)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	state, err = res.Refresh(state, cs)
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	return state
}

func assertPlan(t *testing.T, cs *api.Clientset, state *terraform.InstanceState, cfg map[string]interface{}, wantEmpty bool) {
	t.Helper()
	diff, err := Resource().Diff(state, terraform.NewResourceConfigRaw(cfg), cs)
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	if diff.Empty() != wantEmpty {
		t.Fatalf("empty plan = %v, want %v: %v", diff.Empty(), wantEmpty, diff)
	}
}

func TestICMPTypeSentToController(t *testing.T) {
	for name, tt := range map[string]struct {
		proto    string
		icmpType interface{}
		want     interface{}
	}{
		"icmp all by default":   {"icmp", nil, nil},
		"icmp all explicitly":   {"icmp", -1, nil},
		"icmpv6 all by default": {"icmpv6", nil, nil},
		"echo reply":            {"icmp", 0, float64(0)},
		"echo request":          {"icmp", 8, float64(8)},
		"udp":                   {"udp", nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			s, cs := newACLServer(t)
			cfg := aclConfig(tt.proto, tt.icmpType)
			state := apply(t, cs, nil, cfg)

			if got := s.body["icmp_type"]; got != tt.want {
				t.Fatalf("icmp_type = %v, want %v", got, tt.want)
			}
			assertPlan(t, cs, state, cfg, true)
		})
	}
}

func TestICMPTypeUpdates(t *testing.T) {
	s, cs := newACLServer(t)
	state := apply(t, cs, nil, aclConfig("icmp", nil))

	state = apply(t, cs, state, aclConfig("icmp", 0))
	if got := s.body["icmp_type"]; got != float64(0) {
		t.Fatalf("icmp_type = %v, want 0", got)
	}
	assertPlan(t, cs, state, aclConfig("icmp", 0), true)

	state = apply(t, cs, state, aclConfig("icmp", nil))
	if got, ok := s.body["icmp_type"]; ok {
		t.Fatalf("icmp_type = %v, want it omitted", got)
	}
	assertPlan(t, cs, state, aclConfig("icmp", nil), true)

	state = apply(t, cs, state, aclConfig("udp", nil))
	state = apply(t, cs, state, aclConfig("icmp", nil))
	assertPlan(t, cs, state, aclConfig("icmp", nil), true)
}

func TestICMPTypeInExistingState(t *testing.T) {
	for name, tt := range map[string]struct {
		proto     string
		icmpType  interface{}
		wantEmpty bool
	}{
		"echo reply kept with explicit type": {"icmp", 0, true},
		"echo reply changes to icmp all":     {"icmp", nil, false},
		"other protocols are not affected":   {"udp", nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			s, cs := newACLServer(t)
			s.proto = tt.proto
			state := &terraform.InstanceState{ID: "7", Attributes: map[string]string{
				"id": "7", "name": "rule", "action": "permit", "comment": "", "established": "1", "icmptype": "0", "proto": tt.proto,
				"reverse": "true", "srcprefix": "10.0.0.0/24", "dstprefix": "0.0.0.0/0",
			}}
			state, err := Resource().Refresh(state, cs)
			if err != nil {
				t.Fatalf("Refresh: %v", err)
			}
			assertPlan(t, cs, state, aclConfig(tt.proto, tt.icmpType), tt.wantEmpty)
		})
	}
}

func TestICMPTypeImport(t *testing.T) {
	s, cs := newACLServer(t)
	s.proto, s.port = "icmp", 255
	d := schema.TestResourceDataRaw(t, Resource().Schema, nil)
	d.SetId("7")
	if err := resourceRead(d, cs); err != nil {
		t.Fatalf("resourceRead: %v", err)
	}
	if got := d.Get("icmptype").(int); got != allICMPTypes {
		t.Fatalf("icmptype = %d, want %d", got, allICMPTypes)
	}
}

func TestValidateICMP(t *testing.T) {
	for value, valid := range map[int]bool{-2: false, -1: true, 0: true, 36: true, 37: false} {
		if _, errs := validateICMP(value, "icmptype"); (len(errs) == 0) != valid {
			t.Errorf("validateICMP(%d) errors = %v, want valid %v", value, errs, valid)
		}
	}
}
