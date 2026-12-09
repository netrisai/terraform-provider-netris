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

package portbulk

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/terraform"
	api "github.com/netrisai/netriswebapi/v2"
	"github.com/netrisai/terraform-provider-netris/netris/bulk"
	"github.com/netrisai/terraform-provider-netris/netris/bulk/fake"
)

func init() {
	bulk.Backoff = func(int) time.Duration { return time.Millisecond }
}

type harness struct {
	t     *testing.T
	r     *schema.Resource
	c     *fake.Controller
	meta  *api.Clientset
	state *terraform.InstanceState
}

func newHarness(t *testing.T, switches, ports int) *harness {
	c := fake.New(t, switches, ports)
	return &harness{t: t, r: Resource(), c: c, meta: c.Client(t)}
}

func cfg(ports []map[string]interface{}, extra map[string]interface{}) *terraform.ResourceConfig {
	list := make([]interface{}, len(ports))
	for i, p := range ports {
		list[i] = p
	}
	raw := map[string]interface{}{"port": list}
	for k, v := range extra {
		raw[k] = v
	}
	return terraform.NewResourceConfigRaw(raw)
}

func prt(sw, n int, kv ...interface{}) map[string]interface{} {
	m := map[string]interface{}{"name": fmt.Sprintf("swp%d", n), "switchid": sw, "tenantid": 1, "description": fmt.Sprintf("p%d-%d", sw, n)}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}

func many(n int) []map[string]interface{} {
	out := make([]map[string]interface{}, n)
	for i := range out {
		out[i] = prt(1, i+1)
	}
	return out
}

func (h *harness) plan(c *terraform.ResourceConfig) *terraform.InstanceDiff {
	h.t.Helper()
	diff, err := h.r.Diff(h.state, c, h.meta)
	if err != nil {
		h.t.Fatalf("plan: %s", err)
	}
	return diff
}

func (h *harness) apply(c *terraform.ResourceConfig) error {
	diff, err := h.r.Diff(h.state, c, h.meta)
	if err != nil {
		return err
	}
	if diff == nil || diff.Empty() {
		return nil
	}
	st, err := h.r.Apply(h.state, diff, h.meta)
	h.state = st
	return err
}

func (h *harness) refresh() {
	h.t.Helper()
	st, err := h.r.RefreshWithoutUpgrade(h.state, h.meta)
	if err != nil {
		h.t.Fatalf("refresh: %s", err)
	}
	h.state = st
}

func (h *harness) destroy() error {
	st, err := h.r.Apply(h.state, &terraform.InstanceDiff{Destroy: true}, h.meta)
	h.state = st
	return err
}

func (h *harness) noChanges(c *terraform.ResourceConfig) {
	h.t.Helper()
	if diff := h.plan(c); diff != nil && !diff.Empty() {
		h.t.Fatalf("expected no changes, got %v", diff.Attributes)
	}
}

func (h *harness) port(sw, n int) *fake.Port {
	return h.c.Ports[h.c.PortID(fmt.Sprintf("swp%d@sw%d", n, sw))]
}

func (h *harness) ids() int {
	if h.state == nil {
		return 0
	}
	n := 0
	fmt.Sscanf(h.state.Attributes["port_ids.%"], "%d", &n)
	return n
}

func TestCreateNoopAndReorder(t *testing.T) {
	h := newHarness(t, 2, 8)
	ports := []map[string]interface{}{prt(1, 1, "mtu", 1500), prt(1, 2, "speed", "100g", "fec", "rs"), prt(2, 1, "autoneg", "on")}
	if err := h.apply(cfg(ports, nil)); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(h.c.Batches["POST /api/v2/ports/bulk"]); got != "[3]" {
		t.Fatalf("expected one create request with 3 ports, got %s", got)
	}
	if p := h.port(1, 1); p.Mtu != 1500 || p.Description != "p1-1" {
		t.Fatalf("settings not applied: %+v", p)
	}
	if p := h.port(1, 2); p.Speed != "100000" || p.Fec != "rs" {
		t.Fatalf("speed/fec not applied: %+v", p)
	}
	if p := h.port(2, 1); p.AutoNeg != "on" {
		t.Fatalf("autoneg not applied: %+v", p)
	}
	h.c.Reset()
	h.refresh()
	if h.c.Requests["GET /api/v2/ports"] != 1 || h.c.Writes != 0 {
		t.Fatalf("refresh should be one read: %v", h.c.Requests)
	}
	h.noChanges(cfg(ports, nil))
	h.c.Reset()
	reordered := cfg([]map[string]interface{}{ports[2], ports[0], ports[1]}, nil)
	if err := h.apply(reordered); err != nil {
		t.Fatal(err)
	}
	if h.c.Writes != 0 || len(h.c.Batches) != 0 {
		t.Fatalf("reordering blocks must not call the API: %v", h.c.Batches)
	}
	h.noChanges(reordered)
}

func TestUpdateAddRemove(t *testing.T) {
	h := newHarness(t, 1, 8)
	if err := h.apply(cfg(many(3), nil)); err != nil {
		t.Fatal(err)
	}
	h.c.Reset()
	next := many(3)
	next[0] = prt(1, 1, "mtu", 2000)
	next[2] = prt(1, 5)
	if err := h.apply(cfg(next, nil)); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(h.c.Batches["PUT /api/v2/ports/bulk"], h.c.Batches["DELETE /api/v2/ports/bulk"], h.c.Batches["POST /api/v2/ports/bulk"]); got != "[1] [1] [1]" {
		t.Fatalf("expected one update, one reset and one create: %v", h.c.Batches)
	}
	if h.port(1, 1).Mtu != 2000 || h.port(1, 3).Mtu != 9000 || h.port(1, 3).Description != "swp3" || h.port(1, 5).Description != "p1-5" {
		t.Fatal("unexpected backend state")
	}
	h.refresh()
	h.noChanges(cfg(next, nil))
}

func TestDriftAndOutOfBandRemoval(t *testing.T) {
	h := newHarness(t, 1, 8)
	if err := h.apply(cfg(many(3), nil)); err != nil {
		t.Fatal(err)
	}
	h.port(1, 2).Mtu = 1400
	delete(h.c.Ports, h.c.PortID("swp3@sw1"))
	h.refresh()
	if h.ids() != 2 {
		t.Fatalf("missing port should leave the state: %v", h.state.Attributes)
	}
	if diff := h.plan(cfg(many(2), nil)); diff == nil || diff.Empty() {
		t.Fatal("expected the MTU drift to show")
	}
	if err := h.apply(cfg(many(2), nil)); err != nil {
		t.Fatal(err)
	}
	if h.port(1, 2).Mtu != 9000 {
		t.Fatal("drift not corrected")
	}
}

func TestLargeCollectionIsBatched(t *testing.T) {
	h := newHarness(t, 1, 1200)
	if err := h.apply(cfg(many(1200), nil)); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(h.c.Batches["POST /api/v2/ports/bulk"]); got != "[500 500 200]" {
		t.Fatalf("got %s", got)
	}
	h.c.Reset()
	h.refresh()
	if h.c.Requests["GET /api/v2/ports"] != 6 {
		t.Fatalf("expected reads in chunks of %d: %v", readChunk, h.c.Requests)
	}
	h.noChanges(cfg(many(1200), nil))
	if err := h.destroy(); err != nil || h.state != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(h.c.Batches["DELETE /api/v2/ports/bulk"]); got != "[500 500 200]" {
		t.Fatalf("got %s", got)
	}
}

func TestCreateFailureRestoresEarlierBatches(t *testing.T) {
	h := newHarness(t, 1, 10)
	h.c.Fail["swp5@sw1"] = "bad port"
	err := h.apply(cfg(many(6), map[string]interface{}{"batch_size": 2}))
	if err == nil || !strings.Contains(err.Error(), "bad port") || !strings.Contains(err.Error(), "The 4 port(s) configured before the failure were restored to their previous settings") {
		t.Fatalf("got %v", err)
	}
	if h.state != nil {
		t.Fatal("no state expected")
	}
	for n := 1; n <= 6; n++ {
		if p := h.port(1, n); p.Description != fmt.Sprintf("swp%d", n) || p.Mtu != 9216 {
			t.Fatalf("swp%d should be back at its previous settings: %+v", n, p)
		}
	}
	if got := fmt.Sprint(h.c.Batches["PUT /api/v2/ports/bulk"], h.c.Batches["DELETE /api/v2/ports/bulk"]); got != "[2 2] []" {
		t.Fatalf("expected the restore in batches of 2 and no reset: %s", got)
	}
}

func TestAmbiguousCreateFailureRestoresTheBatch(t *testing.T) {
	h := newHarness(t, 1, 4)
	h.port(1, 1).Mtu = 1500
	h.c.Ambiguous["POST /api/v2/ports/bulk"] = bulk.MaxAttempts()
	err := h.apply(cfg(many(2), nil))
	if err == nil || !strings.Contains(err.Error(), "restored to their previous settings") {
		t.Fatalf("got %v", err)
	}
	if p := h.port(1, 1); p.Description != "swp1" || p.Mtu != 1500 {
		t.Fatalf("a create with an unclear outcome must be undone: %+v", p)
	}
}

func TestDescriptionLengthIsValidated(t *testing.T) {
	h := newHarness(t, 1, 4)
	if _, errs := h.r.Validate(cfg([]map[string]interface{}{prt(1, 1, "description", strings.Repeat("x", 256))}, nil)); len(errs) == 0 {
		t.Fatal("a 256 character description should be rejected")
	}
	if _, errs := h.r.Validate(cfg([]map[string]interface{}{prt(1, 1, "description", strings.Repeat("x", 255))}, nil)); len(errs) != 0 {
		t.Fatal(errs)
	}
}

func TestBreakoutAcceptsEveryBackendValue(t *testing.T) {
	h := newHarness(t, 1, 4)
	for _, v := range []string{"off", "disabled", "1x10", "1x800", "2x400", "4x25", "8x100", "2x800", "4x400", "8x200"} {
		if _, errs := h.r.Validate(cfg([]map[string]interface{}{prt(1, 1, "breakout", v)}, nil)); len(errs) != 0 {
			t.Fatalf("%s: %v", v, errs)
		}
	}
	if _, errs := h.r.Validate(cfg([]map[string]interface{}{prt(1, 1, "breakout", "3x10")}, nil)); len(errs) == 0 {
		t.Fatal("3x10 should be rejected")
	}
}

func TestPortIDsKnownOnReorderAndEdit(t *testing.T) {
	h := newHarness(t, 1, 4)
	if err := h.apply(cfg([]map[string]interface{}{prt(1, 1), prt(1, 2)}, nil)); err != nil {
		t.Fatal(err)
	}
	diff := h.plan(cfg([]map[string]interface{}{prt(1, 2, "mtu", 1500), prt(1, 1)}, nil))
	if a := diff.Attributes["port_ids.%"]; a != nil && a.NewComputed {
		t.Fatalf("port_ids must stay known when the set of ports is unchanged: %#v", a)
	}
}

func TestPartialUpdateKeepsAccurateState(t *testing.T) {
	h := newHarness(t, 1, 8)
	if err := h.apply(cfg(many(3), nil)); err != nil {
		t.Fatal(err)
	}
	h.c.Fail["swp2@sw1"] = "locked"
	next := []map[string]interface{}{prt(1, 1, "mtu", 2000), prt(1, 2, "mtu", 2000), prt(1, 3, "mtu", 2000)}
	err := h.apply(cfg(next, nil))
	if err == nil || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("got %v", err)
	}
	if h.port(1, 1).Mtu != 2000 || h.port(1, 3).Mtu != 2000 || h.port(1, 2).Mtu == 2000 {
		t.Fatal("best-effort update expected")
	}
	if !strings.Contains(fmt.Sprint(h.state.Attributes), "9000") {
		t.Fatal("the failed port should keep its old settings in the state")
	}
	delete(h.c.Fail, "swp2@sw1")
	h.c.Reset()
	if err := h.apply(cfg(next, nil)); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(h.c.Batches["PUT /api/v2/ports/bulk"]) != "[1]" {
		t.Fatalf("only the failed port should be retried: %v", h.c.Batches)
	}
}

func TestUnknownPortFailsCreate(t *testing.T) {
	h := newHarness(t, 1, 4)
	err := h.apply(cfg([]map[string]interface{}{prt(1, 1), prt(1, 99)}, nil))
	if err == nil || !strings.Contains(err.Error(), "1/swp99") {
		t.Fatalf("got %v", err)
	}
	if h.port(1, 1).Description != "swp1" {
		t.Fatal("atomic create must not touch the valid port")
	}
}

func TestDuplicatesAreRejected(t *testing.T) {
	h := newHarness(t, 1, 4)
	err := h.apply(cfg([]map[string]interface{}{prt(1, 1), prt(1, 1, "mtu", 1500)}, nil))
	if err == nil || !strings.Contains(err.Error(), "more than once") {
		t.Fatalf("got %v", err)
	}
	if len(h.c.Batches) != 0 {
		t.Fatal("nothing should be sent")
	}
}

func TestTransientErrorsAreRetried(t *testing.T) {
	h := newHarness(t, 1, 4)
	h.c.Transient["POST /api/v2/ports/bulk"] = 1
	h.c.Ambiguous["PUT /api/v2/ports/bulk"] = 1
	if err := h.apply(cfg(many(2), nil)); err != nil {
		t.Fatal(err)
	}
	next := []map[string]interface{}{prt(1, 1, "mtu", 1600), prt(1, 2)}
	if err := h.apply(cfg(next, nil)); err != nil {
		t.Fatal(err)
	}
	if h.c.Requests["POST /api/v2/ports/bulk"] != 2 || h.c.Requests["PUT /api/v2/ports/bulk"] != 2 || h.port(1, 1).Mtu != 1600 {
		t.Fatalf("retries: %v", h.c.Requests)
	}
}

func TestImportAndBreakout(t *testing.T) {
	h := newHarness(t, 1, 4)
	h.port(1, 1).Breakout = "4x25"
	h.port(1, 2).Mtu = 1500
	d := h.r.Data(&terraform.InstanceState{ID: fmt.Sprintf("%d,%d", h.c.PortID("swp1@sw1"), h.c.PortID("swp2@sw1"))})
	out, err := h.r.Importer.State(d, h.meta)
	if err != nil {
		t.Fatal(err)
	}
	h.state = out[0].State()
	h.refresh()
	ports := []map[string]interface{}{
		{"name": "swp1", "switchid": 1, "tenantid": 1, "description": "swp1", "breakout": "4x25"},
		{"name": "swp2", "switchid": 1, "tenantid": 1, "description": "swp2", "mtu": 1500},
	}
	h.noChanges(cfg(ports, nil))
}

func TestPartialDestroy(t *testing.T) {
	h := newHarness(t, 1, 4)
	if err := h.apply(cfg(many(3), nil)); err != nil {
		t.Fatal(err)
	}
	h.c.Fail["swp2@sw1"] = "busy"
	if err := h.destroy(); err == nil || h.ids() != 1 {
		t.Fatalf("the failed port must stay in the state: %v", err)
	}
	delete(h.c.Fail, "swp2@sw1")
	if err := h.destroy(); err != nil || h.state != nil {
		t.Fatal(err)
	}
}

func TestCreateFailureRestoresEarlierBatchesSettings(t *testing.T) {
	h := newHarness(t, 1, 10)
	p := h.port(1, 1)
	p.Description = "uplink-to-core (set in UI)"
	p.Mtu = 9216
	h.c.Fail["swp2@sw1"] = "bad port"
	err := h.apply(cfg([]map[string]interface{}{prt(1, 1), prt(1, 2)}, map[string]interface{}{"batch_size": 1}))
	if err == nil || !strings.Contains(err.Error(), "bad port") {
		t.Fatalf("got %v", err)
	}
	if h.state != nil {
		t.Fatal("no state expected")
	}
	if p := h.port(1, 1); p.Description != "uplink-to-core (set in UI)" || p.Mtu != 9216 {
		t.Fatalf("a failed create must leave swp1 as it was before, got description=%q mtu=%d", p.Description, p.Mtu)
	}
}

func TestPortIDsUnknownWhenPortAdded(t *testing.T) {
	h := newHarness(t, 1, 4)
	if err := h.apply(cfg([]map[string]interface{}{prt(1, 1)}, nil)); err != nil {
		t.Fatal(err)
	}
	diff := h.plan(cfg([]map[string]interface{}{prt(1, 1), prt(1, 2)}, nil))
	a := diff.Attributes["port_ids.%"]
	if a == nil || !a.NewComputed {
		t.Fatalf("port_ids must be known after apply when a port is added, got %#v", a)
	}
}

func TestCreateSnapshotsAllSwitchesInOneRead(t *testing.T) {
	h := newHarness(t, 5, 4)
	var ports []map[string]interface{}
	for sw := 1; sw <= 5; sw++ {
		ports = append(ports, prt(sw, 1, "mtu", 1500), prt(sw, 2, "mtu", 1500))
	}
	if err := h.apply(cfg(ports, nil)); err != nil {
		t.Fatal(err)
	}
	if n := h.c.Requests["GET /api/v2/ports"]; n != 1 {
		t.Fatalf("expected the 5 switches to be read in one request, got %d: %v", n, h.c.Requests)
	}
	if p := h.port(5, 2); p.Mtu != 1500 {
		t.Fatalf("settings not applied: %+v", p)
	}
}

func TestCreateSnapshotFallsBackToOneSwitchPerRead(t *testing.T) {
	h := newHarness(t, 5, 4)
	h.c.OneSwitch = true
	var ports []map[string]interface{}
	for sw := 1; sw <= 5; sw++ {
		ports = append(ports, prt(sw, 1, "mtu", 1500))
	}
	if err := h.apply(cfg(ports, nil)); err != nil {
		t.Fatal(err)
	}
	// one rejected multi-switch read, then one read per switch
	if n := h.c.Requests["GET /api/v2/ports"]; n != 6 {
		t.Fatalf("expected 1 + 5 reads, got %d: %v", n, h.c.Requests)
	}
	if p := h.port(3, 1); p.Mtu != 1500 {
		t.Fatalf("settings not applied: %+v", p)
	}
}

func TestCreateFailureRestoresWithBatchedSnapshot(t *testing.T) {
	h := newHarness(t, 3, 4)
	before := *h.port(2, 1)
	h.c.Fail["swp1@sw3"] = "boom"
	ports := []map[string]interface{}{prt(1, 1, "mtu", 1500), prt(2, 1, "mtu", 1500), prt(3, 1, "mtu", 1500)}
	if err := h.apply(cfg(ports, map[string]interface{}{"batch_size": 2})); err == nil {
		t.Fatal("expected the create to fail")
	}
	if p := h.port(2, 1); p.Mtu != before.Mtu {
		t.Fatalf("port of the first batch not restored: %+v", p)
	}
}
