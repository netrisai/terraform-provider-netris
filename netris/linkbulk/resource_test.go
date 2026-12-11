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

package linkbulk

import (
	"fmt"
	"sort"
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

func cfg(links []map[string]interface{}, extra map[string]interface{}) *terraform.ResourceConfig {
	raw := map[string]interface{}{}
	list := make([]interface{}, len(links))
	for i, l := range links {
		list[i] = l
	}
	raw["link"] = list
	for k, v := range extra {
		raw[k] = v
	}
	return terraform.NewResourceConfigRaw(raw)
}

func lnk(a, b string, kv ...interface{}) map[string]interface{} {
	m := map[string]interface{}{"local": a, "remote": b}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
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
	h.t.Helper()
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

func (h *harness) ids() map[string]string {
	out := map[string]string{}
	if h.state == nil {
		return out
	}
	for k, v := range h.state.Attributes {
		if strings.HasPrefix(k, "link_ids.") && k != "link_ids.%" {
			out[strings.TrimPrefix(k, "link_ids.")] = v
		}
	}
	return out
}

func (h *harness) links() int {
	if h.state == nil {
		return 0
	}
	n := 0
	fmt.Sscanf(h.state.Attributes["link.#"], "%d", &n)
	return n
}

func many(n int) []map[string]interface{} {
	out := make([]map[string]interface{}, n)
	for i := 0; i < n; i++ {
		out[i] = lnk(fmt.Sprintf("swp%d@sw1", i+1), fmt.Sprintf("swp%d@sw2", i+1))
	}
	return out
}

func base() []map[string]interface{} {
	return []map[string]interface{}{
		lnk("swp1@sw1", "swp1@sw2"),
		lnk("swp2@sw1", "swp2@sw2", "local_ipv4", "10.0.0.0/31", "remote_ipv4", "10.0.0.1/31"),
		lnk("swp3@sw2", "swp3@sw1", "underlay", "disabled"),
	}
}

func TestCreateNoopAndRefresh(t *testing.T) {
	h := newHarness(t, 2, 8)
	if err := h.apply(cfg(base(), nil)); err != nil {
		t.Fatal(err)
	}
	if got := h.c.Batches["POST /api/v2/link/bulk"]; len(got) != 1 || got[0] != 3 {
		t.Fatalf("expected one create request with 3 links, got %v", got)
	}
	if len(h.c.Links) != 3 || len(h.ids()) != 3 {
		t.Fatalf("links %d ids %v", len(h.c.Links), h.ids())
	}
	l := h.c.Link("swp2@sw1", "swp2@sw2")
	if l.V4A == "" || l.V4B == "" {
		t.Fatalf("addresses not sent: %+v", l)
	}
	if l := h.c.Link("swp3@sw1", "swp3@sw2"); l.Underlay != "disabled" {
		t.Fatalf("underlay not sent: %+v", l)
	}

	h.c.Reset()
	h.refresh()
	if diff := h.plan(cfg(base(), nil)); diff != nil && !diff.Empty() {
		t.Fatalf("expected no changes after refresh, got %v", diff)
	}
	if h.c.Writes != 0 || h.c.Requests["POST /api/v2/link/lookup"] != 1 || h.c.Requests["GET /api/v2/link"] != 0 {
		t.Fatalf("refresh should cost one lookup request and no writes: %v", h.c.Requests)
	}
}

func TestReorderIsNoop(t *testing.T) {
	h := newHarness(t, 2, 8)
	if err := h.apply(cfg(base(), nil)); err != nil {
		t.Fatal(err)
	}
	h.refresh()
	h.c.Reset()
	b := base()
	reordered := []map[string]interface{}{b[2], b[0], b[1]}
	if err := h.apply(cfg(reordered, nil)); err != nil {
		t.Fatal(err)
	}
	if h.c.Writes != 0 || len(h.c.Batches) != 0 {
		t.Fatalf("reordering blocks must not call the API: %v", h.c.Batches)
	}
	if diff := h.plan(cfg(reordered, nil)); diff != nil && !diff.Empty() {
		t.Fatalf("expected no changes after the reorder, got %v", diff)
	}
	flipped := []map[string]interface{}{b[2], lnk("swp1@sw2", "swp1@sw1"), lnk("swp2@sw2", "swp2@sw1", "local_ipv4", "10.0.0.1/31", "remote_ipv4", "10.0.0.0/31")}
	if diff := h.plan(cfg(flipped, nil)); diff != nil && !diff.Empty() {
		t.Fatalf("swapping the two ports of a link must not show a change: %v", diff.Attributes)
	}
	if err := h.apply(cfg(flipped, nil)); err != nil {
		t.Fatal(err)
	}
	if h.c.Writes != 0 || len(h.c.Batches) != 0 {
		t.Fatalf("flipping the ports of a link must not call the API: %v", h.c.Batches)
	}
	if diff := h.plan(cfg(flipped, nil)); diff != nil && !diff.Empty() {
		t.Fatalf("expected no changes, got %v", diff)
	}
}

func TestUpdateOneItemAddAndRemove(t *testing.T) {
	h := newHarness(t, 2, 8)
	if err := h.apply(cfg(base(), nil)); err != nil {
		t.Fatal(err)
	}
	before := h.ids()
	h.c.Reset()

	next := base()
	next[0] = lnk("swp1@sw1", "swp1@sw2", "underlay", "disabled")
	next[2] = lnk("swp4@sw1", "swp4@sw2")
	if err := h.apply(cfg(next, nil)); err != nil {
		t.Fatal(err)
	}
	if got := h.c.Batches; fmt.Sprint(got["PUT /api/v2/link/bulk"], got["DELETE /api/v2/link/bulk"], got["POST /api/v2/link/bulk"]) != "[1] [1] [1]" {
		t.Fatalf("expected one update, one delete and one create of one link each: %v", got)
	}
	if h.c.Link("swp1@sw1", "swp1@sw2").Underlay != "disabled" {
		t.Fatal("underlay not updated")
	}
	if h.c.Link("swp3@sw1", "swp3@sw2") != nil || h.c.Link("swp4@sw1", "swp4@sw2") == nil {
		t.Fatal("link not replaced")
	}
	after := h.ids()
	if after["swp1@sw1|swp1@sw2"] != before["swp1@sw1|swp1@sw2"] || after["swp2@sw1|swp2@sw2"] != before["swp2@sw1|swp2@sw2"] {
		t.Fatalf("unchanged links must keep their ids: %v -> %v", before, after)
	}
	h.refresh()
	if diff := h.plan(cfg(next, nil)); diff != nil && !diff.Empty() {
		t.Fatalf("expected no changes, got %v", diff)
	}
}

func TestAddressesFollowPortOrder(t *testing.T) {
	h := newHarness(t, 2, 8)
	links := []map[string]interface{}{lnk("swp1@sw2", "swp1@sw1", "local_ipv4", "10.0.0.2/31", "remote_ipv4", "10.0.0.3/31")}
	if err := h.apply(cfg(links, nil)); err != nil {
		t.Fatal(err)
	}
	l := h.c.Link("swp1@sw1", "swp1@sw2")
	addr := map[int]string{l.A: l.V4A, l.B: l.V4B}
	if addr[h.c.PortID("swp1@sw2")] != "10.0.0.2/31" || addr[h.c.PortID("swp1@sw1")] != "10.0.0.3/31" {
		t.Fatalf("addresses swapped: %+v", l)
	}
	h.refresh()
	if diff := h.plan(cfg(links, nil)); diff != nil && !diff.Empty() {
		t.Fatalf("expected no changes, got %v", diff)
	}
	links[0] = lnk("swp1@sw2", "swp1@sw1", "local_ipv4", "10.0.0.4/31", "remote_ipv4", "10.0.0.5/31")
	if err := h.apply(cfg(links, nil)); err != nil {
		t.Fatal(err)
	}
	l = h.c.Link("swp1@sw1", "swp1@sw2")
	addr = map[int]string{l.A: l.V4A, l.B: l.V4B}
	if addr[h.c.PortID("swp1@sw2")] != "10.0.0.4/31" || addr[h.c.PortID("swp1@sw1")] != "10.0.0.5/31" {
		t.Fatalf("addresses swapped on update: %+v", l)
	}
}

func TestCreateKeepsConfiguredLocalPort(t *testing.T) {
	h := newHarness(t, 2, 8)
	links := []map[string]interface{}{lnk("swp1@sw2", "swp1@sw1"), lnk("swp2@sw1", "swp2@sw2")}
	if err := h.apply(cfg(links, nil)); err != nil {
		t.Fatal(err)
	}
	for _, want := range [][2]string{{"swp1@sw2", "swp1@sw1"}, {"swp2@sw1", "swp2@sw2"}} {
		l := h.c.Link(want[0], want[1])
		if l == nil || l.A != h.c.PortID(want[0]) || l.B != h.c.PortID(want[1]) {
			t.Fatalf("link %s|%s created as %+v, want local %s", want[0], want[1], l, want[0])
		}
	}
	created := h.ids()
	h.refresh()
	if diff := h.plan(cfg(links, nil)); diff != nil && !diff.Empty() {
		t.Fatalf("expected no changes, got %v", diff)
	}
	if after := h.ids(); fmt.Sprint(after) != fmt.Sprint(created) {
		t.Fatalf("link_ids changed on refresh: %v -> %v", created, after)
	}
}

func TestDriftDetection(t *testing.T) {
	h := newHarness(t, 2, 8)
	if err := h.apply(cfg(base(), nil)); err != nil {
		t.Fatal(err)
	}
	h.c.RemoveLink("swp1@sw1", "swp1@sw2")
	h.c.Link("swp2@sw1", "swp2@sw2").Underlay = "disabled"
	h.refresh()
	if h.links() != 2 || len(h.ids()) != 2 {
		t.Fatalf("deleted link should leave the state: %v", h.state.Attributes)
	}
	diff := h.plan(cfg(base(), nil))
	if diff == nil || diff.Empty() {
		t.Fatal("expected a diff after drift")
	}
	h.c.Reset()
	if err := h.apply(cfg(base(), nil)); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(h.c.Batches["POST /api/v2/link/bulk"], h.c.Batches["PUT /api/v2/link/bulk"]) != "[1] [1]" {
		t.Fatalf("expected the deleted link re-created and the changed one updated: %v", h.c.Batches)
	}
	if h.c.Link("swp2@sw1", "swp2@sw2").Underlay != "enabled" {
		t.Fatal("drift not corrected")
	}
}

func TestAllLinksDeletedOutsideTerraform(t *testing.T) {
	h := newHarness(t, 2, 8)
	if err := h.apply(cfg(base(), nil)); err != nil {
		t.Fatal(err)
	}
	for _, l := range base() {
		h.c.RemoveLink(l["local"].(string), l["remote"].(string))
	}
	h.refresh()
	if h.state != nil {
		t.Fatalf("resource should be gone from the state, got %v", h.state)
	}
}

func TestLargeCollectionIsBatched(t *testing.T) {
	h := newHarness(t, 2, 1200)
	if err := h.apply(cfg(many(1200), nil)); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(h.c.Batches["POST /api/v2/link/bulk"]); got != "[500 500 200]" {
		t.Fatalf("expected batches of 500, 500, 200, got %s", got)
	}
	if len(h.c.Links) != 1200 || len(h.ids()) != 1200 {
		t.Fatalf("links %d ids %d", len(h.c.Links), len(h.ids()))
	}
	h.c.Reset()
	h.refresh()
	if h.c.Requests["POST /api/v2/link/lookup"] != 1 || h.c.Requests["GET /api/v2/link"] != 0 {
		t.Fatalf("refresh should look its links up once, without the full list: %v", h.c.Requests)
	}
	if diff := h.plan(cfg(many(1200), nil)); diff != nil && !diff.Empty() {
		t.Fatal("expected no changes")
	}
	if err := h.destroy(); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(h.c.Batches["DELETE /api/v2/link/bulk"]); got != "[500 500 200]" {
		t.Fatalf("expected delete batches of 500, 500, 200, got %s", got)
	}
	if len(h.c.Links) != 0 || h.state != nil {
		t.Fatal("destroy left links behind")
	}
}

func TestBatchSizeSetting(t *testing.T) {
	h := newHarness(t, 2, 10)
	if err := h.apply(cfg(many(7), map[string]interface{}{"batch_size": 3})); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(h.c.Batches["POST /api/v2/link/bulk"]); got != "[3 3 1]" {
		t.Fatalf("got %s", got)
	}
	h.c.Reset()
	if err := h.apply(cfg(many(7), map[string]interface{}{"batch_size": 5})); err != nil {
		t.Fatal(err)
	}
	if h.c.Writes != 0 || len(h.c.Batches) != 0 {
		t.Fatal("changing batch_size alone must not call the API")
	}
	if _, errs := h.r.Validate(cfg(many(1), map[string]interface{}{"batch_size": 501})); len(errs) == 0 {
		t.Fatal("batch_size 501 should be rejected")
	}
	if _, errs := h.r.Validate(cfg(many(1), map[string]interface{}{"batch_size": 500})); len(errs) != 0 {
		t.Fatalf("batch_size 500 should be accepted: %v", errs)
	}
}

func TestCreateFailureRollsBackEarlierBatches(t *testing.T) {
	h := newHarness(t, 2, 10)
	h.c.Fail["swp6@sw1"] = "port is broken"
	err := h.apply(cfg(many(7), map[string]interface{}{"batch_size": 3}))
	if err == nil || !strings.Contains(err.Error(), "port is broken") || !strings.Contains(err.Error(), "deleted again") {
		t.Fatalf("expected the item error and the rollback note, got %v", err)
	}
	if h.state != nil {
		t.Fatalf("no state expected after a rolled-back create, got %v", h.state.Attributes)
	}
	if len(h.c.Links) != 0 {
		t.Fatalf("links left behind: %d", len(h.c.Links))
	}
	if fmt.Sprint(h.c.Batches["POST /api/v2/link/bulk"]) != "[3 3]" {
		t.Fatalf("third batch must not be sent: %v", h.c.Batches)
	}
}

func TestCreateRejectsExistingLinks(t *testing.T) {
	h := newHarness(t, 2, 8)
	h.c.AddLink("swp1@sw2", "swp1@sw1", "enabled")
	err := h.apply(cfg(base(), nil))
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected a conflict, got %v", err)
	}
	if len(h.c.Batches) != 0 {
		t.Fatal("nothing should be sent")
	}
}

func TestDuplicatesAreRejectedBeforeAnyRequest(t *testing.T) {
	h := newHarness(t, 2, 8)
	dup := []map[string]interface{}{lnk("swp1@sw1", "swp1@sw2"), lnk("swp1@sw2", "swp1@sw1", "underlay", "disabled")}
	if err := h.apply(cfg(dup, nil)); err == nil || !strings.Contains(err.Error(), "more than once") {
		t.Fatalf("expected a duplicate error, got %v", err)
	}
	reuse := []map[string]interface{}{lnk("swp1@sw1", "swp1@sw2"), lnk("swp1@sw1", "swp2@sw2")}
	if err := h.apply(cfg(reuse, nil)); err == nil || !strings.Contains(err.Error(), "is used by links") {
		t.Fatalf("expected a port reuse error, got %v", err)
	}
	if len(h.c.Batches) != 0 || h.c.Requests["GET /api/v2/link"] != 0 {
		t.Fatalf("nothing should be sent: %v", h.c.Requests)
	}
}

func TestPartialUpdateFailureKeepsAccurateState(t *testing.T) {
	h := newHarness(t, 2, 10)
	if err := h.apply(cfg(many(4), nil)); err != nil {
		t.Fatal(err)
	}
	h.c.Fail["swp2@sw1"] = "cannot edit"
	h.c.Fail["swp3@sw1"] = "cannot delete"
	next := many(4)
	next[1] = lnk("swp2@sw1", "swp2@sw2", "underlay", "disabled")
	next[0] = lnk("swp1@sw1", "swp1@sw2", "underlay", "disabled")
	next = append(next[:2], next[3], lnk("swp9@sw1", "swp9@sw2"), lnk("swp10@sw1", "swp10@sw2"))
	h.c.Fail["swp10@sw1"] = "cannot create"
	err := h.apply(cfg(next, nil))
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"cannot edit", "cannot delete", "cannot create"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("missing %q in %s", want, err)
		}
	}
	ids := h.ids()
	keys := make([]string, 0, len(ids))
	for k := range ids {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := "[swp1@sw1|swp1@sw2 swp2@sw1|swp2@sw2 swp3@sw1|swp3@sw2 swp4@sw1|swp4@sw2 swp9@sw1|swp9@sw2]"
	if fmt.Sprint(keys) != want {
		t.Fatalf("state ids %v, want %s", keys, want)
	}
	if h.c.Link("swp1@sw1", "swp1@sw2").Underlay != "disabled" || h.c.Link("swp2@sw1", "swp2@sw2").Underlay != "enabled" {
		t.Fatal("unexpected backend state")
	}
	delete(h.c.Fail, "swp2@sw1")
	delete(h.c.Fail, "swp3@sw1")
	delete(h.c.Fail, "swp10@sw1")
	h.refresh()
	h.c.Reset()
	if err := h.apply(cfg(next, nil)); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(h.c.Batches["PUT /api/v2/link/bulk"], h.c.Batches["DELETE /api/v2/link/bulk"], h.c.Batches["POST /api/v2/link/bulk"]) != "[1] [1] [1]" {
		t.Fatalf("only the failed items should be retried: %v", h.c.Batches)
	}
}

func TestPartialDestroyFailureKeepsRemainingLinks(t *testing.T) {
	h := newHarness(t, 2, 8)
	if err := h.apply(cfg(base(), nil)); err != nil {
		t.Fatal(err)
	}
	h.c.Fail["swp2@sw1"] = "in use"
	if err := h.destroy(); err == nil || !strings.Contains(err.Error(), "in use") {
		t.Fatalf("expected the item error, got %v", err)
	}
	if h.state == nil || len(h.ids()) != 1 || h.links() != 1 {
		t.Fatalf("the failed link must stay in the state: %v", h.state)
	}
	delete(h.c.Fail, "swp2@sw1")
	if err := h.destroy(); err != nil || h.state != nil || len(h.c.Links) != 0 {
		t.Fatalf("second destroy: %v %v %d", err, h.state, len(h.c.Links))
	}
}

func TestDestroyIgnoresLinksDeletedOutsideTerraform(t *testing.T) {
	h := newHarness(t, 2, 8)
	if err := h.apply(cfg(base(), nil)); err != nil {
		t.Fatal(err)
	}
	h.c.RemoveLink("swp1@sw1", "swp1@sw2")
	if err := h.destroy(); err != nil || h.state != nil {
		t.Fatalf("destroy: %v", err)
	}
}

func TestDestroyLeavesUnmanagedLinks(t *testing.T) {
	h := newHarness(t, 2, 8)
	h.c.AddLink("swp7@sw1", "swp7@sw2", "enabled")
	if err := h.apply(cfg(base(), nil)); err != nil {
		t.Fatal(err)
	}
	if err := h.destroy(); err != nil {
		t.Fatal(err)
	}
	if len(h.c.Links) != 1 || h.c.Link("swp7@sw1", "swp7@sw2") == nil {
		t.Fatal("the unmanaged link must survive")
	}
}

func TestTransientErrorsAreRetried(t *testing.T) {
	h := newHarness(t, 2, 8)
	h.c.Transient["POST /api/v2/link/bulk"] = 2
	if err := h.apply(cfg(base(), nil)); err != nil {
		t.Fatal(err)
	}
	if h.c.Requests["POST /api/v2/link/bulk"] != 3 || len(h.c.Links) != 3 {
		t.Fatalf("expected two retries: %v", h.c.Requests)
	}
	h.c.Transient["DELETE /api/v2/link/bulk"] = 1
	if err := h.destroy(); err != nil || len(h.c.Links) != 0 {
		t.Fatalf("destroy with a retry: %v", err)
	}
}

func TestAmbiguousCreateFailureIsReconciled(t *testing.T) {
	h := newHarness(t, 2, 8)
	h.c.Ambiguous["POST /api/v2/link/bulk"] = 1
	if err := h.apply(cfg(base(), nil)); err != nil {
		t.Fatal(err)
	}
	if h.c.Requests["POST /api/v2/link/bulk"] != 1 || len(h.c.Links) != 3 || len(h.ids()) != 3 {
		t.Fatalf("the committed batch must be adopted, not re-sent: %v ids %v", h.c.Requests, h.ids())
	}
	h.refresh()
	if diff := h.plan(cfg(base(), nil)); diff != nil && !diff.Empty() {
		t.Fatal("expected no changes")
	}
}

func TestImport(t *testing.T) {
	h := newHarness(t, 2, 8)
	a := h.c.AddLink("swp1@sw1", "swp1@sw2", "enabled")
	b := h.c.AddLink("swp2@sw2", "swp2@sw1", "disabled")
	d := h.r.Data(&terraform.InstanceState{ID: fmt.Sprintf("%d,%d", a, b)})
	out, err := h.r.Importer.State(d, h.meta)
	if err != nil {
		t.Fatal(err)
	}
	h.state = out[0].State()
	h.refresh()
	if len(h.ids()) != 2 || h.links() != 2 {
		t.Fatalf("imported state: %v", h.state.Attributes)
	}
	links := []map[string]interface{}{lnk("swp1@sw2", "swp1@sw1"), lnk("swp2@sw1", "swp2@sw2", "underlay", "disabled")}
	if diff := h.plan(cfg(links, nil)); diff != nil && !diff.Empty() {
		t.Fatalf("imported links should match the configuration: %v", diff)
	}

	d = h.r.Data(&terraform.InstanceState{ID: "999999"})
	out, err = h.r.Importer.State(d, h.meta)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.r.RefreshWithoutUpgrade(out[0].State(), h.meta); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected an import error for an unknown id, got %v", err)
	}
	if _, err := h.r.Importer.State(h.r.Data(&terraform.InstanceState{ID: "abc"}), h.meta); err == nil {
		t.Fatal("expected an error for a bad id")
	}
}

func TestOldControllerWithoutBulkAPI(t *testing.T) {
	h := newHarness(t, 2, 8)
	h.c.NoBulk = true
	err := h.apply(cfg(base(), nil))
	if err == nil || !strings.Contains(err.Error(), "support the bulk API") {
		t.Fatalf("expected a clear error, got %v", err)
	}
	if h.state != nil {
		t.Fatal("no state expected")
	}
}

func TestLinkIDRoundTrip(t *testing.T) {
	for _, p := range [][2]int{{0, 0}, {1, 2}, {2, 1}, {123456, 654321}, {3000000, 2999999}} {
		x, y := decodeLinkID(linkID(p[0], p[1]))
		if x != p[0] || y != p[1] {
			t.Fatalf("%v -> %d,%d", p, x, y)
		}
	}
}

func TestCreateAndRefreshDoNotListOtherLinks(t *testing.T) {
	h := newHarness(t, 2, 40)
	for i := 30; i < 40; i++ {
		h.c.AddLink(fmt.Sprintf("swp%d@sw1", i), fmt.Sprintf("swp%d@sw2", i), "enabled")
	}
	if err := h.apply(cfg(base(), nil)); err != nil {
		t.Fatal(err)
	}
	h.refresh()
	if h.c.Requests["GET /api/v2/link"] != 0 || h.c.Requests["POST /api/v2/link/lookup"] < 2 {
		t.Fatalf("create and refresh should use the lookup API only: %v", h.c.Requests)
	}
	if len(h.ids()) != len(base()) {
		t.Fatalf("state must hold only the configured links, got %d", len(h.ids()))
	}
}

func TestLookupFallsBackToFullList(t *testing.T) {
	h := newHarness(t, 2, 8)
	h.c.NoLookup = true
	if err := h.apply(cfg(base(), nil)); err != nil {
		t.Fatal(err)
	}
	h.refresh()
	if h.c.Requests["POST /api/v2/link/lookup"] != 1 || h.c.Requests["GET /api/v2/link"] < 2 {
		t.Fatalf("expected one failed lookup, then full lists: %v", h.c.Requests)
	}
	if len(h.ids()) != len(base()) {
		t.Fatalf("ids %d", len(h.ids()))
	}
	if diff := h.plan(cfg(base(), nil)); diff != nil && !diff.Empty() {
		t.Fatal("expected no changes")
	}
}

func TestCreateConflictFoundByLookup(t *testing.T) {
	h := newHarness(t, 2, 8)
	l := base()[0]
	h.c.AddLink(l["local"].(string), l["remote"].(string), "enabled")
	err := h.apply(cfg(base(), nil))
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected an 'already exists' error, got %v", err)
	}
	if h.c.Requests["GET /api/v2/link"] != 0 {
		t.Fatalf("conflict check should not list all links: %v", h.c.Requests)
	}
}

func TestLookupRetriesTransientReplies(t *testing.T) {
	h := newHarness(t, 2, 8)
	h.c.Transient["POST /api/v2/link/lookup"] = 2
	if err := h.apply(cfg(base(), nil)); err != nil {
		t.Fatal(err)
	}
	if got := h.c.Requests["POST /api/v2/link/lookup"]; got != 3 {
		t.Fatalf("expected 2 failed lookups and 1 good one, got %d", got)
	}
	if len(h.ids()) != len(base()) || h.c.Requests["GET /api/v2/link"] != 0 {
		t.Fatalf("ids %d, requests %v", len(h.ids()), h.c.Requests)
	}
}

func TestLinkIDsUnknownWhenLinkAddedOrRemoved(t *testing.T) {
	h := newHarness(t, 2, 8)
	if err := h.apply(cfg([]map[string]interface{}{lnk("swp1@sw1", "swp1@sw2"), lnk("swp2@sw1", "swp2@sw2")}, nil)); err != nil {
		t.Fatal(err)
	}
	for name, next := range map[string][]map[string]interface{}{
		"add":    {lnk("swp1@sw1", "swp1@sw2"), lnk("swp2@sw1", "swp2@sw2"), lnk("swp3@sw1", "swp3@sw2")},
		"remove": {lnk("swp1@sw1", "swp1@sw2")},
	} {
		diff := h.plan(cfg(next, nil))
		a := diff.Attributes["link_ids.%"]
		if a == nil || !a.NewComputed {
			t.Errorf("%s: link_ids must be known after apply, got %#v", name, a)
		}
	}
}

func TestLateCommitIsAdoptedAfterRetryConflicts(t *testing.T) {
	h := newHarness(t, 2, 8)
	h.c.Late["POST /api/v2/link/bulk"] = &fake.LateCommit{Count: 1}
	if err := h.apply(cfg(base(), nil)); err != nil {
		t.Fatal(err)
	}
	if h.c.Requests["POST /api/v2/link/bulk"] != 2 || len(h.c.Links) != 3 || len(h.ids()) != 3 {
		t.Fatalf("the late links must be adopted: %v ids %v", h.c.Requests, h.ids())
	}
	h.refresh()
	if diff := h.plan(cfg(base(), nil)); diff != nil && !diff.Empty() {
		t.Fatalf("expected no changes, got %v", diff.Attributes)
	}
}

func TestCreateRollbackDeletesLateLinks(t *testing.T) {
	h := newHarness(t, 2, 8)
	h.c.Late["POST /api/v2/link/bulk"] = &fake.LateCommit{Skip: 1, Count: bulk.MaxAttempts(), On: "DELETE /api/v2/link/bulk"}
	err := h.apply(cfg([]map[string]interface{}{lnk("swp1@sw1", "swp1@sw2"), lnk("swp2@sw1", "swp2@sw2")}, map[string]interface{}{"batch_size": 1}))
	if err == nil || !strings.Contains(err.Error(), "The 2 link(s) created before the failure were deleted again") {
		t.Fatalf("got %v", err)
	}
	if h.state != nil || len(h.c.Links) != 0 {
		t.Fatalf("links left behind: %d", len(h.c.Links))
	}
	if fmt.Sprint(h.c.Batches["DELETE /api/v2/link/bulk"]) != "[1 1]" {
		t.Fatalf("rollback must honour batch_size: %v", h.c.Batches)
	}
}

func TestLookupRetriesNetworkErrors(t *testing.T) {
	h := newHarness(t, 2, 8)
	h.c.Drop["POST /api/v2/link/lookup"] = 2
	if err := h.apply(cfg(base(), nil)); err != nil {
		t.Fatal(err)
	}
	if got := h.c.Requests["POST /api/v2/link/lookup"]; got != 3 || len(h.ids()) != len(base()) {
		t.Fatalf("expected 2 dropped lookups and 1 good one, got %d", got)
	}
}

func TestLinkIDsKnownOnReorderAndEdit(t *testing.T) {
	h := newHarness(t, 2, 8)
	if err := h.apply(cfg(base(), nil)); err != nil {
		t.Fatal(err)
	}
	b := base()
	b[0] = lnk("swp1@sw1", "swp1@sw2", "underlay", "disabled")
	diff := h.plan(cfg([]map[string]interface{}{b[2], b[0], b[1]}, nil))
	if a := diff.Attributes["link_ids.%"]; a != nil && a.NewComputed {
		t.Fatalf("link_ids must stay known when the set of links is unchanged: %#v", a)
	}
}

func TestMissingUnderlayReadsAsEnabled(t *testing.T) {
	h := newHarness(t, 2, 8)
	id := h.c.AddLink("swp1@sw1", "swp1@sw2", "")
	out, err := h.r.Importer.State(h.r.Data(&terraform.InstanceState{ID: fmt.Sprint(id)}), h.meta)
	if err != nil {
		t.Fatal(err)
	}
	h.state = out[0].State()
	h.refresh()
	if diff := h.plan(cfg([]map[string]interface{}{lnk("swp1@sw1", "swp1@sw2")}, nil)); diff != nil && !diff.Empty() {
		t.Fatalf("a link without underlay is enabled: %v", diff.Attributes)
	}
}

func TestPortFormatIsValidated(t *testing.T) {
	h := newHarness(t, 2, 8)
	for _, bad := range []string{"swp1", "swp1@", "@sw1", "swp1@sw1@x", "swp 1@sw1"} {
		if _, errs := h.r.Validate(cfg([]map[string]interface{}{lnk(bad, "swp1@sw2")}, nil)); len(errs) == 0 {
			t.Fatalf("%q should be rejected", bad)
		}
	}
	if _, errs := h.r.Validate(cfg([]map[string]interface{}{lnk("swp1@sw1", "swp1@sw2")}, nil)); len(errs) != 0 {
		t.Fatal(errs)
	}
}

func TestUnreadablePriorStateIsAnError(t *testing.T) {
	h := newHarness(t, 2, 8)
	if err := h.apply(cfg(base(), nil)); err != nil {
		t.Fatal(err)
	}
	broken := h.state.DeepCopy()
	broken.Attributes["link.0.remote"] = broken.Attributes["link.0.local"]
	if _, err := h.r.Apply(broken, &terraform.InstanceDiff{Destroy: true}, h.meta); err == nil || !strings.Contains(err.Error(), "can not be read") {
		t.Fatalf("got %v", err)
	}
	if len(h.c.Links) != 3 {
		t.Fatal("nothing should be deleted")
	}
	h.state = broken
	diff := &terraform.InstanceDiff{Attributes: map[string]*terraform.ResourceAttrDiff{
		"link.0.underlay": {Old: "enabled", New: "disabled"},
	}}
	st, err := h.r.Apply(broken, diff, h.meta)
	if err == nil || !strings.Contains(err.Error(), "can not be read") {
		t.Fatalf("got %v", err)
	}
	if st == nil || st.Attributes["link.#"] != "3" {
		t.Fatalf("the state must not be emptied: %v", st)
	}
}
