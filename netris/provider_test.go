/*
Copyright 2021. Netris, Inc.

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
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/terraform"
)

var (
	testAccProviders map[string]terraform.ResourceProvider
	testAccProvider  *schema.Provider
)

func init() {
	testAccProvider = Provider().(*schema.Provider)
	testAccProviders = map[string]terraform.ResourceProvider{
		"netris": testAccProvider,
	}
}

func TestProvider(t *testing.T) {
	if err := Provider().(*schema.Provider).InternalValidate(); err != nil {
		t.Fatalf("err: %s", err)
	}
}

func TestBulkResourcesSitAlongsideSingleOnes(t *testing.T) {
	resources := Provider().(*schema.Provider).ResourcesMap
	for _, name := range []string{"netris_link", "netris_port", "netris_network_interface", "netris_link_bulk", "netris_port_bulk"} {
		if resources[name] == nil {
			t.Fatalf("resource %s is not registered", name)
		}
	}
	for _, name := range []string{"netris_link", "netris_port"} {
		if _, ok := resources[name].Schema["batch_size"]; ok {
			t.Fatalf("%s must keep its single-item schema", name)
		}
	}
}

func TestProviderRetrySettings(t *testing.T) {
	const maintenancePage = `<html><body><h1>Netris controller is inaccessible due to maintenance.</h1></body></html>`

	for name, tt := range map[string]struct {
		config    map[string]interface{}
		wantCalls int32
		wantErr   bool
	}{
		"retries by default": {map[string]interface{}{"retry_max_wait": 1}, 2, false},
		"retries disabled":   {map[string]interface{}{"max_retries": 0}, 1, true},
	} {
		t.Run(name, func(t *testing.T) {
			var calls int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if atomic.AddInt32(&calls, 1) == 1 {
					w.WriteHeader(http.StatusServiceUnavailable)
					_, _ = w.Write([]byte(maintenancePage))
				}
			}))
			defer srv.Close()

			tt.config["address"] = srv.URL
			tt.config["login"] = "user"
			tt.config["password"] = "pass"
			err := Provider().Configure(terraform.NewResourceConfigRaw(tt.config))
			if (err != nil) != tt.wantErr {
				t.Fatalf("Configure error = %v, want error %v", err, tt.wantErr)
			}
			if got := atomic.LoadInt32(&calls); got != tt.wantCalls {
				t.Fatalf("calls = %d, want %d", got, tt.wantCalls)
			}
		})
	}
}
