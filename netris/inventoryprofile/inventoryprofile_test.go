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
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/terraform"
	ipapi "github.com/netrisai/netriswebapi/v1/types/inventoryprofile"
	api "github.com/netrisai/netriswebapi/v2"
)

const testUnknownValue = "74D93920-ED26-11E3-AC10-0800200C9A66"

type mockInventoryProfileServer struct {
	mu           sync.Mutex
	nextID       int
	profiles     map[int]*ipapi.Profile
	lastPostBody map[string]interface{}
	lastPutBody  map[string]interface{}
	postCount    int
	putCount     int
	server       *httptest.Server
}

func newMockInventoryProfileServer(t *testing.T) (*mockInventoryProfileServer, *api.Clientset) {
	t.Helper()
	m := &mockInventoryProfileServer{
		nextID:   1,
		profiles: make(map[int]*ipapi.Profile),
	}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)

	clientset, err := api.ClientWithCookie(m.server.URL, "test-session", 5)
	if err != nil {
		t.Fatalf("failed to create clientset: %v", err)
	}
	return m, clientset
}

func (m *mockInventoryProfileServer) handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path != "/api/inventoryProfiles" {
		http.NotFound(w, r)
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	switch r.Method {
	case http.MethodGet:
		list := make([]*ipapi.Profile, 0, len(m.profiles))
		for _, p := range m.profiles {
			cp := *p
			list = append(list, &cp)
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"isSuccess": true,
			"data":      list,
		})

	case http.MethodPost:
		var raw map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		m.lastPostBody = raw
		m.postCount++

		b, _ := json.Marshal(raw)
		var pw ipapi.ProfileW
		_ = json.Unmarshal(b, &pw)

		id := m.nextID
		m.nextID++
		m.profiles[id] = profileWToProfile(id, pw)

		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"isSuccess": true,
			"data":      map[string]interface{}{"id": id},
		})

	case http.MethodPut:
		var raw map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		m.lastPutBody = raw
		m.putCount++

		b, _ := json.Marshal(raw)
		var pw ipapi.ProfileW
		_ = json.Unmarshal(b, &pw)
		m.profiles[pw.ID] = profileWToProfile(pw.ID, pw)

		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"isSuccess": true,
			"data":      map[string]interface{}{"id": pw.ID},
		})

	case http.MethodDelete:
		var body struct {
			ID []int `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, id := range body.ID {
			delete(m.profiles, id)
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"isSuccess": true,
			"data":      map[string]interface{}{},
		})

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func profileWToProfile(id int, pw ipapi.ProfileW) *ipapi.Profile {
	fabricProps := pw.FabricProps
	if fabricProps.FabricType == "" {
		fabricProps.FabricType = "generic"
	}
	return &ipapi.Profile{
		ID:                 id,
		Name:               pw.Name,
		Description:        pw.Description,
		Ipv4SSH:            pw.Ipv4List,
		Ipv6SSH:            pw.Ipv6List,
		Timezone:           pw.Timezone.TzCode,
		NTPServers:         pw.NTPServers,
		DNSServers:         pw.DNSServers,
		CustomRules:        pw.CustomRules,
		FabricProps:        fabricProps,
		GpuClusterProps:    pw.GpuClusterProps,
		SNMPv2Props:        pw.SNMPv2Props,
		ZTPProps:           pw.ZTPProps,
		NetQProps:          pw.NetQProps,
		SyslogDestinations: pw.SyslogDestinations,
		AAAProps:           pw.AAAProps,
		LanzProps:          pw.LanzProps,
	}
}

func (m *mockInventoryProfileServer) seedProfile(p *ipapi.Profile) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *p
	m.profiles[cp.ID] = &cp
	if cp.ID >= m.nextID {
		m.nextID = cp.ID + 1
	}
}

func (m *mockInventoryProfileServer) lastWireUnderlay(t *testing.T, method string) bool {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()

	var body map[string]interface{}
	switch method {
	case http.MethodPost:
		body = m.lastPostBody
	case http.MethodPut:
		body = m.lastPutBody
	default:
		t.Fatalf("unexpected method %q", method)
	}
	if body == nil {
		t.Fatalf("no %s body recorded", method)
	}
	fp, ok := body["fabricProps"].(map[string]interface{})
	if !ok {
		t.Fatalf("%s body missing fabricProps: %#v", method, body)
	}
	val, ok := fp["unnumberedBgpUnderlay"].(bool)
	if !ok {
		t.Fatalf("%s fabricProps missing bool unnumberedBgpUnderlay: %#v", method, fp)
	}
	return val
}

func baseConfig(fabric map[string]interface{}) map[string]interface{} {
	cfg := map[string]interface{}{
		"name":        "test-profile",
		"description": "initial",
		"ipv4ssh":     []interface{}{"10.0.0.0/24"},
		"ntpservers":  []interface{}{"0.pool.ntp.org"},
		"dnsservers":  []interface{}{"1.1.1.1"},
	}
	if fabric != nil {
		cfg["fabricsettings"] = []interface{}{fabric}
	}
	return cfg
}

func applyConfig(t *testing.T, r *schema.Resource, clientset *api.Clientset, state *terraform.InstanceState, rawCfg map[string]interface{}) (*terraform.InstanceState, *terraform.InstanceDiff) {
	t.Helper()
	cfg := terraform.NewResourceConfigRaw(rawCfg)
	_, errs := r.Validate(cfg)
	if len(errs) > 0 {
		t.Fatalf("Validate failed unexpectedly: %v", errs)
	}
	diff, err := r.Diff(state, cfg, clientset)
	if err != nil {
		t.Fatalf("Diff failed: %v", err)
	}
	newState, err := r.Apply(state, diff, clientset)
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	return newState, diff
}

func assertNoDrift(t *testing.T, r *schema.Resource, clientset *api.Clientset, state *terraform.InstanceState, rawCfg map[string]interface{}) *terraform.InstanceState {
	t.Helper()
	refreshed, err := r.RefreshWithoutUpgrade(state, clientset)
	if err != nil {
		t.Fatalf("Refresh failed: %v", err)
	}
	diff, err := r.Diff(refreshed, terraform.NewResourceConfigRaw(rawCfg), clientset)
	if err != nil {
		t.Fatalf("Diff after refresh failed: %v", err)
	}
	if diff != nil && !diff.Empty() {
		t.Fatalf("expected zero drift after refresh, got diff: %#v", diff.Attributes)
	}
	return refreshed
}

func TestResourceAndDataSourceInternalValidate(t *testing.T) {
	if err := Resource().InternalValidate(nil, true); err != nil {
		t.Fatalf("Resource InternalValidate failed: %v", err)
	}
	if err := DataResource().InternalValidate(nil, false); err != nil {
		t.Fatalf("DataResource InternalValidate failed: %v", err)
	}
}

func TestFabricSettingsUnderlayConflictsWith(t *testing.T) {
	r := Resource()

	for _, tc := range []struct {
		name       string
		numbered   bool
		unnumbered bool
	}{
		{"true_true", true, true},
		{"true_false", true, false},
		{"false_true", false, true},
		{"false_false", false, false},
	} {
		t.Run("both_set_"+tc.name, func(t *testing.T) {
			cfg := terraform.NewResourceConfigRaw(baseConfig(map[string]interface{}{
				"numberedbgpunderlay":   tc.numbered,
				"unnumberedbgpunderlay": tc.unnumbered,
			}))
			_, errs := r.Validate(cfg)
			if len(errs) == 0 {
				t.Fatalf("expected ConflictsWith validation error when both attributes are set (%v, %v)", tc.numbered, tc.unnumbered)
			}
			joined := errs[0].Error()
			if !strings.Contains(joined, "conflicts with") {
				t.Fatalf("expected conflict error, got: %v", errs)
			}
		})
	}

	t.Run("only_numbered_valid_no_warnings", func(t *testing.T) {
		for _, v := range []bool{true, false} {
			cfg := terraform.NewResourceConfigRaw(baseConfig(map[string]interface{}{
				"numberedbgpunderlay": v,
			}))
			warns, errs := r.Validate(cfg)
			if len(errs) > 0 {
				t.Fatalf("unexpected validation errors for numberedbgpunderlay=%v: %v", v, errs)
			}
			if len(warns) > 0 {
				t.Fatalf("unexpected warnings for numberedbgpunderlay=%v: %v", v, warns)
			}
		}
	})

	t.Run("only_unnumbered_valid_with_deprecation_warning", func(t *testing.T) {
		for _, v := range []bool{true, false} {
			cfg := terraform.NewResourceConfigRaw(baseConfig(map[string]interface{}{
				"unnumberedbgpunderlay": v,
			}))
			warns, errs := r.Validate(cfg)
			if len(errs) > 0 {
				t.Fatalf("unexpected validation errors for unnumberedbgpunderlay=%v: %v", v, errs)
			}
			if len(warns) == 0 || !strings.Contains(warns[0], "DEPRECATED") {
				t.Fatalf("expected deprecation warning for unnumberedbgpunderlay=%v, got: %v", v, warns)
			}
		}
	})
}

func TestFabricSettingsUnderlayCreate(t *testing.T) {
	tests := []struct {
		name               string
		fabric             map[string]interface{}
		wantWire           bool
		wantStateAfterPost bool // whether fabricsettings is populated immediately after Create
	}{
		{
			name:               "numbered_true",
			fabric:             map[string]interface{}{"numberedbgpunderlay": true, "mclag": true, "fabrictype": "ew-plane1"},
			wantWire:           true,
			wantStateAfterPost: true,
		},
		{
			name:               "numbered_false",
			fabric:             map[string]interface{}{"numberedbgpunderlay": false, "mclag": true, "fabrictype": "ew-plane1"},
			wantWire:           false,
			wantStateAfterPost: true,
		},
		{
			name:               "unnumbered_true",
			fabric:             map[string]interface{}{"unnumberedbgpunderlay": true, "optimisebgpoverlay": true},
			wantWire:           true,
			wantStateAfterPost: true,
		},
		{
			name:               "unnumbered_false",
			fabric:             map[string]interface{}{"unnumberedbgpunderlay": false, "serverbasedesi": true},
			wantWire:           false,
			wantStateAfterPost: true,
		},
		{
			name:               "neither_set_in_fabricsettings",
			fabric:             map[string]interface{}{"mclag": true, "fabrictype": "ew"},
			wantWire:           false,
			wantStateAfterPost: true,
		},
		{
			name:               "fabricsettings_omitted",
			fabric:             nil,
			wantWire:           false,
			wantStateAfterPost: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mock, clientset := newMockInventoryProfileServer(t)
			r := Resource()
			rawCfg := baseConfig(tc.fabric)

			state, _ := applyConfig(t, r, clientset, nil, rawCfg)
			if got := mock.lastWireUnderlay(t, http.MethodPost); got != tc.wantWire {
				t.Fatalf("POST fabricProps.unnumberedBgpUnderlay = %v, want %v", got, tc.wantWire)
			}

			wantStr := "false"
			if tc.wantWire {
				wantStr = "true"
			}

			if tc.wantStateAfterPost {
				if got := state.Attributes["fabricsettings.0.numberedbgpunderlay"]; got != wantStr {
					t.Fatalf("post-Create numberedbgpunderlay = %q, want %q", got, wantStr)
				}
				if got := state.Attributes["fabricsettings.0.unnumberedbgpunderlay"]; got != wantStr {
					t.Fatalf("post-Create unnumberedbgpunderlay = %q, want %q", got, wantStr)
				}
				if tc.fabric["fabrictype"] != nil && state.Attributes["fabricsettings.0.fabrictype"] != tc.fabric["fabrictype"] {
					t.Fatalf("post-Create fabrictype = %q, want %v", state.Attributes["fabricsettings.0.fabrictype"], tc.fabric["fabrictype"])
				}
				if tc.fabric["mclag"] == true && state.Attributes["fabricsettings.0.mclag"] != "true" {
					t.Fatalf("post-Create mclag = %q, want true", state.Attributes["fabricsettings.0.mclag"])
				}
			}

			refreshed := assertNoDrift(t, r, clientset, state, rawCfg)
			if got := refreshed.Attributes["fabricsettings.0.numberedbgpunderlay"]; got != wantStr {
				t.Fatalf("post-Refresh numberedbgpunderlay = %q, want %q", got, wantStr)
			}
			if got := refreshed.Attributes["fabricsettings.0.unnumberedbgpunderlay"]; got != wantStr {
				t.Fatalf("post-Refresh unnumberedbgpunderlay = %q, want %q", got, wantStr)
			}
		})
	}
}

func TestFabricSettingsUnderlayPreUpgradeState(t *testing.T) {
	for _, initial := range []bool{true, false} {
		initialStr := "false"
		if initial {
			initialStr = "true"
		}

		t.Run("initial_"+initialStr, func(t *testing.T) {
			mock, clientset := newMockInventoryProfileServer(t)
			r := Resource()

			// Seed server with existing profile created before the provider upgrade.
			mock.seedProfile(&ipapi.Profile{
				ID:          42,
				Name:        "test-profile",
				Description: "initial",
				Ipv4SSH:     "10.0.0.0/24",
				NTPServers:  "0.pool.ntp.org",
				DNSServers:  "1.1.1.1",
				FabricProps: ipapi.FabricProps{
					FabricType:            "generic",
					UnnumberedBgpUnderlay: initial,
					MCLag:                 true,
				},
				AAAProps: defaultAAAProps(),
			})

			// Construct a realistic pre-upgrade InstanceState by taking a full
			// refreshed state and removing fabricsettings.0.numberedbgpunderlay
			// (which did not exist before the provider upgrade).
			baseRefreshed, err := r.RefreshWithoutUpgrade(&terraform.InstanceState{ID: "42"}, clientset)
			if err != nil {
				t.Fatalf("failed to seed baseline state: %v", err)
			}
			preUpgradeState := func() *terraform.InstanceState {
				cp := baseRefreshed.DeepCopy()
				delete(cp.Attributes, "fabricsettings.0.numberedbgpunderlay")
				return cp
			}

			legacyCfg := baseConfig(map[string]interface{}{
				"unnumberedbgpunderlay": initial,
				"mclag":                 true,
			})

			// 1. -refresh=false with legacy config -> ZERO DIFF.
			diffNoRefresh, err := r.Diff(preUpgradeState(), terraform.NewResourceConfigRaw(legacyCfg), clientset)
			if err != nil {
				t.Fatalf("Diff (-refresh=false, legacy) failed: %v", err)
			}
			if diffNoRefresh != nil && !diffNoRefresh.Empty() {
				t.Fatalf("expected zero diff on -refresh=false for pre-upgrade state, got: %#v", diffNoRefresh.Attributes)
			}

			// 2. -refresh=false with fabricsettings omitted -> ZERO DIFF.
			diffOmitted, err := r.Diff(preUpgradeState(), terraform.NewResourceConfigRaw(baseConfig(nil)), clientset)
			if err != nil {
				t.Fatalf("Diff (-refresh=false, omitted) failed: %v", err)
			}
			if diffOmitted != nil && !diffOmitted.Empty() {
				t.Fatalf("expected zero diff on -refresh=false when fabricsettings omitted, got: %#v", diffOmitted.Attributes)
			}

			// 3. -refresh=false updating unrelated description -> preserves pre-upgrade underlay value in PUT
			//    syncs numberedbgpunderlay to match the pre-upgrade unnumberedbgpunderlay value so SDK v1
			//    proto5 coercion does not synthesize numberedbgpunderlay=false and flip the controller value.
			unrelatedCfg := baseConfig(map[string]interface{}{
				"unnumberedbgpunderlay": initial,
				"mclag":                 true,
			})
			unrelatedCfg["description"] = "updated-no-refresh"
			stateAfterUnrelated, diffUnrelated := applyConfig(t, r, clientset, preUpgradeState(), unrelatedCfg)
			if initial && (diffUnrelated.Attributes["fabricsettings.0.numberedbgpunderlay"] == nil ||
				diffUnrelated.Attributes["fabricsettings.0.numberedbgpunderlay"].New != "true") {
				t.Fatalf("expected unrelated -refresh=false update to carry numberedbgpunderlay=\"true\" in diff, got: %#v",
					diffUnrelated.Attributes)
			}
			if got := mock.lastWireUnderlay(t, http.MethodPut); got != initial {
				t.Fatalf("PUT unnumberedBgpUnderlay = %v, want %v", got, initial)
			}
			if got := stateAfterUnrelated.Attributes["fabricsettings.0.numberedbgpunderlay"]; got != initialStr {
				t.Fatalf("post-Update state numberedbgpunderlay = %q, want %q", got, initialStr)
			}
			if stateAfterUnrelated.Attributes["fabricsettings.0.unnumberedbgpunderlay"] != initialStr {
				t.Fatalf("post-Update state unnumberedbgpunderlay = %q, want %q",
					stateAfterUnrelated.Attributes["fabricsettings.0.unnumberedbgpunderlay"], initialStr)
			}
			if diffAfterUnrelated, err := r.Diff(stateAfterUnrelated, terraform.NewResourceConfigRaw(unrelatedCfg), clientset); err != nil {
				t.Fatalf("Diff after unrelated -refresh=false update failed: %v", err)
			} else if diffAfterUnrelated != nil && !diffAfterUnrelated.Empty() {
				t.Fatalf("expected zero diff after unrelated -refresh=false update, got: %#v", diffAfterUnrelated.Attributes)
			}

			// Restore description on mock for subsequent sub-checks.
			mock.seedProfile(&ipapi.Profile{
				ID:          42,
				Name:        "test-profile",
				Description: "initial",
				Ipv4SSH:     "10.0.0.0/24",
				NTPServers:  "0.pool.ntp.org",
				DNSServers:  "1.1.1.1",
				FabricProps: ipapi.FabricProps{
					FabricType:            "generic",
					UnnumberedBgpUnderlay: initial,
					MCLag:                 true,
				},
				AAAProps: defaultAAAProps(),
			})

			// 4. WITH Read (normal refresh) + legacy config -> ZERO DIFF and both fields populated.
			refreshed := assertNoDrift(t, r, clientset, preUpgradeState(), legacyCfg)
			if refreshed.Attributes["fabricsettings.0.numberedbgpunderlay"] != initialStr ||
				refreshed.Attributes["fabricsettings.0.unnumberedbgpunderlay"] != initialStr {
				t.Fatalf("post-Read state underlay mismatch: numbered=%q unnumbered=%q want %q",
					refreshed.Attributes["fabricsettings.0.numberedbgpunderlay"],
					refreshed.Attributes["fabricsettings.0.unnumberedbgpunderlay"], initialStr)
			}

			// 5. -refresh=false migrating pre-upgrade unnumbered=true -> numbered=false cleanly syncs both.
			if initial {
				migrateFalseCfg := baseConfig(map[string]interface{}{
					"numberedbgpunderlay": false,
					"mclag":               true,
				})
				migratedState, migrateDiff := applyConfig(t, r, clientset, preUpgradeState(), migrateFalseCfg)
				if migrateDiff.Attributes["fabricsettings.0.unnumberedbgpunderlay"] == nil ||
					migrateDiff.Attributes["fabricsettings.0.unnumberedbgpunderlay"].New != "false" {
					t.Fatalf("expected unnumberedbgpunderlay synced to false in diff, got: %#v", migrateDiff.Attributes)
				}
				if got := mock.lastWireUnderlay(t, http.MethodPut); got != false {
					t.Fatalf("PUT unnumberedBgpUnderlay = %v, want false", got)
				}
				assertNoDrift(t, r, clientset, migratedState, migrateFalseCfg)
			}
		})
	}
}

func TestFabricSettingsUnderlayMigrationAndLifecycle(t *testing.T) {
	t.Run("migrate_unnumbered_true_to_numbered_true_zero_diff", func(t *testing.T) {
		mock, clientset := newMockInventoryProfileServer(t)
		r := Resource()

		cfgOld := baseConfig(map[string]interface{}{"unnumberedbgpunderlay": true, "mclag": true})
		state, _ := applyConfig(t, r, clientset, nil, cfgOld)
		state = assertNoDrift(t, r, clientset, state, cfgOld)

		cfgNew := baseConfig(map[string]interface{}{"numberedbgpunderlay": true, "mclag": true})
		assertNoDrift(t, r, clientset, state, cfgNew)
		if mock.putCount != 0 {
			t.Fatalf("expected zero PUT calls during same-value migration, got %d", mock.putCount)
		}
	})

	t.Run("migrate_unnumbered_true_to_numbered_false_clean_update", func(t *testing.T) {
		mock, clientset := newMockInventoryProfileServer(t)
		r := Resource()

		cfgOld := baseConfig(map[string]interface{}{"unnumberedbgpunderlay": true, "mclag": true})
		state, _ := applyConfig(t, r, clientset, nil, cfgOld)
		state = assertNoDrift(t, r, clientset, state, cfgOld)

		cfgNew := baseConfig(map[string]interface{}{"numberedbgpunderlay": false, "mclag": true})
		state, diff := applyConfig(t, r, clientset, state, cfgNew)
		if diff.Attributes["fabricsettings.0.numberedbgpunderlay"] == nil ||
			diff.Attributes["fabricsettings.0.numberedbgpunderlay"].New != "false" {
			t.Fatalf("expected numberedbgpunderlay diff to false, got: %#v", diff.Attributes)
		}
		if diff.Attributes["fabricsettings.0.unnumberedbgpunderlay"] == nil ||
			diff.Attributes["fabricsettings.0.unnumberedbgpunderlay"].New != "false" {
			t.Fatalf("expected unnumberedbgpunderlay synced to false in diff, got: %#v", diff.Attributes)
		}
		if got := mock.lastWireUnderlay(t, http.MethodPut); got != false {
			t.Fatalf("PUT unnumberedBgpUnderlay = %v, want false", got)
		}
		if state.Attributes["fabricsettings.0.numberedbgpunderlay"] != "false" ||
			state.Attributes["fabricsettings.0.unnumberedbgpunderlay"] != "false" {
			t.Fatalf("post-Update state mismatch: %#v", state.Attributes)
		}
		assertNoDrift(t, r, clientset, state, cfgNew)
	})

	t.Run("flip_false_true_unrelated_false", func(t *testing.T) {
		mock, clientset := newMockInventoryProfileServer(t)
		r := Resource()

		// Create with numberedbgpunderlay = false
		cfg := baseConfig(map[string]interface{}{"numberedbgpunderlay": false, "fabrictype": "ew-plane2"})
		state, _ := applyConfig(t, r, clientset, nil, cfg)
		if got := mock.lastWireUnderlay(t, http.MethodPost); got != false {
			t.Fatalf("POST unnumberedBgpUnderlay = %v, want false", got)
		}
		state = assertNoDrift(t, r, clientset, state, cfg)

		// Flip false -> true
		cfg = baseConfig(map[string]interface{}{"numberedbgpunderlay": true, "fabrictype": "ew-plane2"})
		state, diff := applyConfig(t, r, clientset, state, cfg)
		if diff.Attributes["fabricsettings.0.numberedbgpunderlay"].New != "true" ||
			diff.Attributes["fabricsettings.0.unnumberedbgpunderlay"].New != "true" {
			t.Fatalf("expected both underlay attrs to diff to true, got: %#v", diff.Attributes)
		}
		if got := mock.lastWireUnderlay(t, http.MethodPut); got != true {
			t.Fatalf("PUT unnumberedBgpUnderlay = %v, want true", got)
		}
		state = assertNoDrift(t, r, clientset, state, cfg)

		// Update unrelated description while numberedbgpunderlay = true
		cfg["description"] = "changed-description"
		state, diff = applyConfig(t, r, clientset, state, cfg)
		if _, ok := diff.Attributes["fabricsettings.0.numberedbgpunderlay"]; ok {
			t.Fatalf("unexpected underlay diff on unrelated description change: %#v", diff.Attributes)
		}
		if got := mock.lastWireUnderlay(t, http.MethodPut); got != true {
			t.Fatalf("PUT unnumberedBgpUnderlay after unrelated update = %v, want true", got)
		}
		if state.Attributes["fabricsettings.0.fabrictype"] != "ew-plane2" {
			t.Fatalf("fabrictype not preserved: %q", state.Attributes["fabricsettings.0.fabrictype"])
		}
		state = assertNoDrift(t, r, clientset, state, cfg)

		// Flip true -> false
		cfg = baseConfig(map[string]interface{}{"numberedbgpunderlay": false, "fabrictype": "ew-plane2"})
		cfg["description"] = "changed-description"
		state, diff = applyConfig(t, r, clientset, state, cfg)
		if diff.Attributes["fabricsettings.0.numberedbgpunderlay"].New != "false" ||
			diff.Attributes["fabricsettings.0.unnumberedbgpunderlay"].New != "false" {
			t.Fatalf("expected both underlay attrs to diff to false, got: %#v", diff.Attributes)
		}
		if got := mock.lastWireUnderlay(t, http.MethodPut); got != false {
			t.Fatalf("PUT unnumberedBgpUnderlay = %v, want false", got)
		}
		assertNoDrift(t, r, clientset, state, cfg)
	})

	t.Run("add_fabricsettings_to_existing_resource_without_block_in_state", func(t *testing.T) {
		mock, clientset := newMockInventoryProfileServer(t)
		r := Resource()

		state, _ := applyConfig(t, r, clientset, nil, baseConfig(nil))
		// Immediately add fabricsettings before a Refresh populated it in state.
		cfgWithFabric := baseConfig(map[string]interface{}{"numberedbgpunderlay": true})
		state, diff := applyConfig(t, r, clientset, state, cfgWithFabric)
		if diff.Attributes["fabricsettings.0.numberedbgpunderlay"].New != "true" ||
			diff.Attributes["fabricsettings.0.unnumberedbgpunderlay"].New != "true" {
			t.Fatalf("expected both underlay attrs synced to true when adding fabricsettings, got: %#v", diff.Attributes)
		}
		if got := mock.lastWireUnderlay(t, http.MethodPut); got != true {
			t.Fatalf("PUT unnumberedBgpUnderlay = %v, want true", got)
		}
		assertNoDrift(t, r, clientset, state, cfgWithFabric)
	})

	t.Run("add_fabricsettings_without_underlay_keys_plans_both_false", func(t *testing.T) {
		mock, clientset := newMockInventoryProfileServer(t)
		r := Resource()

		state, _ := applyConfig(t, r, clientset, nil, baseConfig(nil))
		// Add fabricsettings with neither underlay key set on an existing resource whose prior state had no fabricsettings.
		cfgWithFabric := baseConfig(map[string]interface{}{"mclag": true})
		state, diff := applyConfig(t, r, clientset, state, cfgWithFabric)
		if diff.Attributes["fabricsettings.0.numberedbgpunderlay"] == nil ||
			diff.Attributes["fabricsettings.0.numberedbgpunderlay"].New != "false" ||
			diff.Attributes["fabricsettings.0.numberedbgpunderlay"].NewComputed {
			t.Fatalf("expected numberedbgpunderlay planned as known false, got: %#v", diff.Attributes)
		}
		if diff.Attributes["fabricsettings.0.unnumberedbgpunderlay"] == nil ||
			diff.Attributes["fabricsettings.0.unnumberedbgpunderlay"].New != "false" ||
			diff.Attributes["fabricsettings.0.unnumberedbgpunderlay"].NewComputed {
			t.Fatalf("expected unnumberedbgpunderlay planned as known false, got: %#v", diff.Attributes)
		}
		if got := mock.lastWireUnderlay(t, http.MethodPut); got != false {
			t.Fatalf("PUT unnumberedBgpUnderlay = %v, want false", got)
		}
		if state.Attributes["fabricsettings.0.numberedbgpunderlay"] != "false" ||
			state.Attributes["fabricsettings.0.unnumberedbgpunderlay"] != "false" {
			t.Fatalf("post-Update state underlay mismatch: numbered=%q unnumbered=%q",
				state.Attributes["fabricsettings.0.numberedbgpunderlay"],
				state.Attributes["fabricsettings.0.unnumberedbgpunderlay"])
		}
		assertNoDrift(t, r, clientset, state, cfgWithFabric)
	})
}

func TestFabricSettingsUnderlayUnknownValues(t *testing.T) {
	r := Resource()

	t.Run("create_unknown_numbered", func(t *testing.T) {
		cfg := terraform.NewResourceConfigRaw(baseConfig(map[string]interface{}{
			"numberedbgpunderlay": testUnknownValue,
		}))
		diff, err := r.Diff(nil, cfg, nil)
		if err != nil {
			t.Fatalf("Diff failed for unknown create value: %v", err)
		}
		if diff.Attributes["fabricsettings.0.numberedbgpunderlay"] == nil || !diff.Attributes["fabricsettings.0.numberedbgpunderlay"].NewComputed {
			t.Fatalf("expected numberedbgpunderlay NewComputed, got: %#v", diff.Attributes)
		}
		if diff.Attributes["fabricsettings.0.unnumberedbgpunderlay"] == nil || !diff.Attributes["fabricsettings.0.unnumberedbgpunderlay"].NewComputed {
			t.Fatalf("expected unnumberedbgpunderlay NewComputed, got: %#v", diff.Attributes)
		}
	})

	existingState := &terraform.InstanceState{
		ID: "7",
		Attributes: map[string]string{
			"id":                                  "7",
			"name":                                "test-profile",
			"description":                         "initial",
			"ipv4ssh.#":                           "1",
			"ipv4ssh.0":                           "10.0.0.0/24",
			"ntpservers.#":                        "1",
			"ntpservers.0":                        "0.pool.ntp.org",
			"dnsservers.#":                        "1",
			"dnsservers.0":                        "1.1.1.1",
			"fabricsettings.#":                    "1",
			"fabricsettings.0.fabrictype":         "generic",
			"fabricsettings.0.optimisebgpoverlay": "false",
			"fabricsettings.0.optimisebgpoverlayhypervisor": "false",
			"fabricsettings.0.numberedbgpunderlay":          "true",
			"fabricsettings.0.unnumberedbgpunderlay":        "true",
			"fabricsettings.0.automaticlinkaggregation":     "false",
			"fabricsettings.0.mclag":                        "false",
			"fabricsettings.0.serverbasedesi":               "false",
		},
	}

	t.Run("update_unknown_numbered", func(t *testing.T) {
		cfg := terraform.NewResourceConfigRaw(baseConfig(map[string]interface{}{
			"numberedbgpunderlay": testUnknownValue,
		}))
		diff, err := r.Diff(existingState, cfg, nil)
		if err != nil {
			t.Fatalf("Diff failed for unknown update value: %v", err)
		}
		if diff.Attributes["fabricsettings.#"] == nil || !diff.Attributes["fabricsettings.#"].NewComputed {
			t.Fatalf("expected fabricsettings.# NewComputed, got: %#v", diff.Attributes)
		}
	})

	t.Run("update_unknown_unnumbered", func(t *testing.T) {
		cfg := terraform.NewResourceConfigRaw(baseConfig(map[string]interface{}{
			"unnumberedbgpunderlay": testUnknownValue,
		}))
		diff, err := r.Diff(existingState, cfg, nil)
		if err != nil {
			t.Fatalf("Diff failed for unknown legacy update value: %v", err)
		}
		if diff.Attributes["fabricsettings.#"] == nil || !diff.Attributes["fabricsettings.#"].NewComputed {
			t.Fatalf("expected fabricsettings.# NewComputed, got: %#v", diff.Attributes)
		}
	})

	t.Run("update_unknown_sibling_does_not_clobber", func(t *testing.T) {
		cfg := terraform.NewResourceConfigRaw(baseConfig(map[string]interface{}{
			"numberedbgpunderlay": false,
			"mclag":               testUnknownValue,
		}))
		diff, err := r.Diff(existingState, cfg, nil)
		if err != nil {
			t.Fatalf("Diff failed when sibling is unknown: %v", err)
		}
		if diff.Attributes["fabricsettings.#"] == nil || !diff.Attributes["fabricsettings.#"].NewComputed {
			t.Fatalf("expected fabricsettings.# NewComputed when sibling is unknown, got: %#v", diff.Attributes)
		}
	})

	existingEmptyFabricState := &terraform.InstanceState{
		ID: "8",
		Attributes: map[string]string{
			"id":               "8",
			"name":             "test-profile",
			"description":      "initial",
			"ipv4ssh.#":        "1",
			"ipv4ssh.0":        "10.0.0.0/24",
			"ntpservers.#":     "1",
			"ntpservers.0":     "0.pool.ntp.org",
			"dnsservers.#":     "1",
			"dnsservers.0":     "1.1.1.1",
			"fabricsettings.#": "0",
		},
	}

	for _, attr := range []string{"numberedbgpunderlay", "unnumberedbgpunderlay"} {
		t.Run("add_fabricsettings_unknown_"+attr, func(t *testing.T) {
			cfg := terraform.NewResourceConfigRaw(baseConfig(map[string]interface{}{
				attr: testUnknownValue,
			}))
			diff, err := r.Diff(existingEmptyFabricState, cfg, nil)
			if err != nil {
				t.Fatalf("Diff failed when adding fabricsettings with unknown %s: %v", attr, err)
			}
			if diff.Attributes["fabricsettings.#"] == nil || !diff.Attributes["fabricsettings.#"].NewComputed {
				t.Fatalf("expected fabricsettings.# NewComputed when adding fabricsettings with unknown %s, got: %#v", attr, diff.Attributes)
			}
		})
	}
}

func TestFabricSettingsUnderlayImportAndDataSource(t *testing.T) {
	for _, val := range []bool{true, false} {
		wantStr := "false"
		if val {
			wantStr = "true"
		}

		t.Run("value_"+wantStr, func(t *testing.T) {
			mock, clientset := newMockInventoryProfileServer(t)
			mock.seedProfile(&ipapi.Profile{
				ID:          99,
				Name:        "imported-profile",
				Description: "seeded",
				Ipv4SSH:     "10.0.0.0/24",
				NTPServers:  "0.pool.ntp.org",
				DNSServers:  "1.1.1.1",
				FabricProps: ipapi.FabricProps{
					FabricType:            "generic",
					UnnumberedBgpUnderlay: val,
					MCLag:                 true,
				},
				AAAProps: defaultAAAProps(),
			})

			// Import resource + Read
			r := Resource()
			d := r.TestResourceData()
			d.SetId("imported-profile")
			imported, err := r.Importer.State(d, clientset)
			if err != nil {
				t.Fatalf("Import failed: %v", err)
			}
			if len(imported) != 1 || imported[0].Id() != "99" {
				t.Fatalf("unexpected import result: %#v", imported)
			}
			refreshed, err := r.RefreshWithoutUpgrade(imported[0].State(), clientset)
			if err != nil {
				t.Fatalf("Refresh after import failed: %v", err)
			}
			if refreshed.Attributes["fabricsettings.0.numberedbgpunderlay"] != wantStr {
				t.Fatalf("imported numberedbgpunderlay = %q, want %q", refreshed.Attributes["fabricsettings.0.numberedbgpunderlay"], wantStr)
			}
			if refreshed.Attributes["fabricsettings.0.unnumberedbgpunderlay"] != wantStr {
				t.Fatalf("imported unnumberedbgpunderlay = %q, want %q", refreshed.Attributes["fabricsettings.0.unnumberedbgpunderlay"], wantStr)
			}

			// DataSource Read
			ds := DataResource()
			dsData := schema.TestResourceDataRaw(t, ds.Schema, map[string]interface{}{
				"name": "imported-profile",
			})
			if err := dataResourceRead(dsData, clientset); err != nil {
				t.Fatalf("dataResourceRead failed: %v", err)
			}
			fsSet := dsData.Get("fabricsettings").(*schema.Set).List()
			if len(fsSet) != 1 {
				t.Fatalf("expected 1 fabricsettings item in data source, got %d", len(fsSet))
			}
			fsMap := fsSet[0].(map[string]interface{})
			if fsMap["numberedbgpunderlay"] != val {
				t.Fatalf("datasource numberedbgpunderlay = %v, want %v", fsMap["numberedbgpunderlay"], val)
			}
			if fsMap["unnumberedbgpunderlay"] != val {
				t.Fatalf("datasource unnumberedbgpunderlay = %v, want %v", fsMap["unnumberedbgpunderlay"], val)
			}
		})
	}
}

func TestUpgradeStateV0(t *testing.T) {
	r := Resource()
	if err := r.InternalValidate(nil, true); err != nil {
		t.Fatalf("Resource().InternalValidate failed: %v", err)
	}
	v0Type := r.StateUpgraders[0].Type
	fsElem := v0Type.AttributeType("fabricsettings").ElementType()
	if fsElem.HasAttribute("numberedbgpunderlay") {
		t.Fatalf("v0 schema unexpectedly contains numberedbgpunderlay")
	}
	if !fsElem.HasAttribute("unnumberedbgpunderlay") {
		t.Fatalf("v0 schema missing unnumberedbgpunderlay")
	}
	if _, ok := r.Schema["fabricsettings"].Elem.(*schema.Resource).Schema["numberedbgpunderlay"]; !ok {
		t.Fatalf("resourceV0 mutated v1 schema")
	}

	got, err := upgradeStateV0(map[string]interface{}{
		"fabricsettings": []interface{}{
			map[string]interface{}{"unnumberedbgpunderlay": true},
		},
	}, nil)
	if err != nil {
		t.Fatalf("upgradeStateV0(true) failed: %v", err)
	}
	if block := got["fabricsettings"].([]interface{})[0].(map[string]interface{}); block["numberedbgpunderlay"] != true {
		t.Fatalf("numberedbgpunderlay = %v, want true", block["numberedbgpunderlay"])
	}

	gotNil, err := upgradeStateV0(map[string]interface{}{
		"fabricsettings": []interface{}{
			map[string]interface{}{"numberedbgpunderlay": nil, "unnumberedbgpunderlay": false},
		},
	}, nil)
	if err != nil {
		t.Fatalf("upgradeStateV0(false) failed: %v", err)
	}
	if block := gotNil["fabricsettings"].([]interface{})[0].(map[string]interface{}); block["numberedbgpunderlay"] != false {
		t.Fatalf("numberedbgpunderlay = %v, want false", block["numberedbgpunderlay"])
	}

	gotSet, err := upgradeStateV0(map[string]interface{}{
		"fabricsettings": []interface{}{
			map[string]interface{}{"numberedbgpunderlay": false, "unnumberedbgpunderlay": true},
		},
	}, nil)
	if err != nil {
		t.Fatalf("upgradeStateV0(existing) failed: %v", err)
	}
	if block := gotSet["fabricsettings"].([]interface{})[0].(map[string]interface{}); block["numberedbgpunderlay"] != false {
		t.Fatalf("existing numberedbgpunderlay overwritten: %v", block["numberedbgpunderlay"])
	}

	if _, err := upgradeStateV0(map[string]interface{}{}, nil); err != nil {
		t.Fatalf("upgradeStateV0(empty) failed: %v", err)
	}
}
