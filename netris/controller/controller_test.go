package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	api "github.com/netrisai/netriswebapi/v2"
)

func fakeInventory(t *testing.T, hw map[string]interface{}) *api.Clientset {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data interface{} = map[string]interface{}{}
		if r.Method == http.MethodPost {
			http.SetCookie(w, &http.Cookie{Name: "connect.sid", Value: "test"})
		} else if r.URL.Path == "/api/v2/hw/4871" && hw != nil {
			data = hw
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"data": data, "isSuccess": true, "meta": map[string]interface{}{"statusCode": 200},
		})
	}))
	t.Cleanup(srv.Close)
	cs, err := api.Client(srv.URL, "netris", "pw", 10)
	if err != nil {
		t.Fatal(err)
	}
	if err := cs.Client.LoginUser(); err != nil {
		t.Fatal(err)
	}
	return cs
}

func TestReadDropsStaleID(t *testing.T) {
	cases := map[string]struct {
		hw     map[string]interface{}
		exists bool
	}{
		"missing":            {hw: nil, exists: false},
		"reused by softgate": {hw: map[string]interface{}{"id": 4871, "type": "softgate", "name": "other"}, exists: false},
		"controller":         {hw: map[string]interface{}{"id": 4871, "type": "controller", "name": "mine"}, exists: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			cs := fakeInventory(t, tc.hw)
			d := Resource().TestResourceData()
			d.SetId("4871")

			exists, err := resourceExists(d, cs)
			if err != nil || exists != tc.exists {
				t.Fatalf("exists = %v, %v; want %v", exists, err, tc.exists)
			}
			if err := resourceRead(d, cs); err != nil {
				t.Fatal(err)
			}
			if tc.exists {
				if d.Id() != "4871" || d.Get("name").(string) != "mine" {
					t.Fatalf("id %q name %v", d.Id(), d.Get("name"))
				}
			} else if d.Id() != "" {
				t.Fatalf("id = %q, want cleared", d.Id())
			}
		})
	}
}
