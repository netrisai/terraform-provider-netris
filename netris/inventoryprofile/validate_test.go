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

import "testing"

func TestValidateTimeZone(t *testing.T) {
	valid := []struct {
		name string
		val  interface{}
	}{
		{"Australia/Melbourne", "Australia/Melbourne"},
		{"Australia/Victoria", "Australia/Victoria"},
		{"UTC", "UTC"},
		{"Etc/UTC", "Etc/UTC"},
		{"Europe/Kyiv", "Europe/Kyiv"},
		{"Asia/Ho_Chi_Minh", "Asia/Ho_Chi_Minh"},
		{"America/Los_Angeles", "America/Los_Angeles"},
		{"America/Argentina/Buenos_Aires", "America/Argentina/Buenos_Aires"},
		{"America/Indiana/Knox", "America/Indiana/Knox"},
		{"America/Port-au-Prince", "America/Port-au-Prince"},
		{"Etc/GMT+12", "Etc/GMT+12"},
		{"Etc/GMT-5", "Etc/GMT-5"},
		{"Europe/Kiev", "Europe/Kiev"},
		{"Asia/Saigon", "Asia/Saigon"},
		{"empty string", ""},
		{"nil", nil},
	}
	for _, tc := range valid {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			warns, errs := validateTimeZone(tc.val, "timezone")
			if len(warns) != 0 || len(errs) != 0 {
				t.Fatalf("validateTimeZone(%#v) = warns %v, errs %v; want valid", tc.val, warns, errs)
			}
		})
	}

	invalid := []struct {
		name string
		val  interface{}
	}{
		{"Local", "Local"},
		{"LOCAL", "LOCAL"},
		{"Factory", "Factory"},
		{"FACTORY", "FACTORY"},
		{"Nowhere/Land", "Nowhere/Land"},
		{"offset +10:00", "+10:00"},
		{"all lowercase", "australia/melbourne"},
		{"lowercase city segment", "Australia/melbourne"},
		{"leading dot segment", "./UTC"},
		{"middle dot segment", "America/./New_York"},
	}
	for _, tc := range invalid {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			_, errs := validateTimeZone(tc.val, "timezone")
			if len(errs) == 0 {
				t.Fatalf("validateTimeZone(%#v) returned no errors; want error", tc.val)
			}
		})
	}
}

func TestEffectiveTimezoneForState(t *testing.T) {
	for _, tc := range []struct {
		name     string
		apiField string
		want     string
	}{
		{
			name:     "Australia/Melbourne",
			apiField: `{"label":"Australia/Melbourne","offset":"","tzCode":"Australia/Melbourne"}`,
			want:     "Australia/Melbourne",
		},
		{
			name:     "Australia/Victoria",
			apiField: `{"label":"Australia/Victoria","offset":"","tzCode":"Australia/Victoria"}`,
			want:     "Australia/Victoria",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := effectiveTimezoneForState(tc.apiField)
			if got != tc.want {
				t.Fatalf("effectiveTimezoneForState(%q) = %q, want %q", tc.apiField, got, tc.want)
			}
		})
	}
}
