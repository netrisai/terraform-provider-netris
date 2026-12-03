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
