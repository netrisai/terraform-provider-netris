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
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/terraform"
)

func timezoneErrors(timezone string) []error {
	timezoneSchema := map[string]*schema.Schema{"timezone": Resource().Schema["timezone"]}
	_, errs := (&schema.Resource{Schema: timezoneSchema}).Validate(terraform.NewResourceConfigRaw(map[string]interface{}{"timezone": timezone}))
	return errs
}

func TestTimezoneAcceptsTZDatabaseNames(t *testing.T) {
	for _, timezone := range []string{
		"",
		"Australia/Melbourne",
		"Australia/Victoria",
		"Australia/Sydney",
		"America/Los_Angeles",
		"America/Argentina/Ushuaia",
		"America/Port-au-Prince",
		"Etc/GMT+5",
		"UTC",
	} {
		if errs := timezoneErrors(timezone); len(errs) != 0 {
			t.Errorf("timezone %q: unexpected errors %v", timezone, errs)
		}
	}
}

func TestTimezoneRejectsUnknownNames(t *testing.T) {
	for _, timezone := range []string{
		"Australia/Melbourn",
		"australia/melbourne",
		"Australia",
		"Factory",
		"Local",
		"+10:00",
	} {
		if errs := timezoneErrors(timezone); len(errs) != 1 {
			t.Errorf("timezone %q: errors = %v, want one", timezone, errs)
		}
	}
}
