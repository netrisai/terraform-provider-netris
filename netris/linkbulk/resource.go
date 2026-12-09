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
	"log"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/helper/validation"
	"github.com/netrisai/netriswebapi/http"
	api "github.com/netrisai/netriswebapi/v2"
	"github.com/netrisai/netriswebapi/v2/types/link"
	"github.com/netrisai/terraform-provider-netris/netris/bulk"
)

var portAtSwitch = regexp.MustCompile(`^[^@\s]+@[^@\s]+$`)

func validatePort() schema.SchemaValidateFunc {
	return validation.StringMatch(portAtSwitch, "must be a port and a switch name joined with `@`, such as `swp1@leaf1`")
}

func Resource() *schema.Resource {
	return &schema.Resource{
		Description: "Creates and manages a collection of Links with the bulk link API",
		Schema: map[string]*schema.Schema{
			"batch_size": bulk.BatchSizeSchema(),
			"link": {
				Type:        schema.TypeList,
				Required:    true,
				MinItems:    1,
				Description: "A link between two ports. Links are identified by their pair of ports: swapping `local` and `remote` (with their addresses) changes nothing, and moving blocks around never re-creates a link.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"local": {
							Type:             schema.TypeString,
							Required:         true,
							DiffSuppressFunc: sameLink,
							ValidateFunc:     validatePort(),
							Description:      "One end of the link, such as `swp1@leaf1`.",
						},
						"remote": {
							Type:             schema.TypeString,
							Required:         true,
							DiffSuppressFunc: sameLink,
							ValidateFunc:     validatePort(),
							Description:      "The other end of the link, such as `swp1@spine1`.",
						},
						"local_ipv4": {
							Type:             schema.TypeString,
							Optional:         true,
							DiffSuppressFunc: sameLink,
							Description:      "IPv4 address with prefix length on the `local` port.",
						},
						"remote_ipv4": {
							Type:             schema.TypeString,
							Optional:         true,
							DiffSuppressFunc: sameLink,
							Description:      "IPv4 address with prefix length on the `remote` port.",
						},
						"local_ipv6": {
							Type:             schema.TypeString,
							Optional:         true,
							DiffSuppressFunc: sameLink,
							Description:      "IPv6 address with prefix length on the `local` port.",
						},
						"remote_ipv6": {
							Type:             schema.TypeString,
							Optional:         true,
							DiffSuppressFunc: sameLink,
							Description:      "IPv6 address with prefix length on the `remote` port.",
						},
						"underlay": {
							Type:         schema.TypeString,
							Optional:     true,
							Default:      "enabled",
							ValidateFunc: validation.StringInSlice([]string{"enabled", "disabled"}, false),
							Description:  "Use EVPN/BGP underlay for VXLAN transport on this link. `enabled` or `disabled`, default `enabled`.",
						},
					},
				},
			},
			"link_ids": {
				Type:        schema.TypeMap,
				Computed:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
				Description: "Link IDs, keyed by the two port names sorted and joined with `|`.",
			},
		},
		CustomizeDiff: customizeDiff,
		Create:        resourceCreate,
		Read:          resourceRead,
		Update:        resourceUpdate,
		Delete:        resourceDelete,
		Importer: &schema.ResourceImporter{
			State: resourceImport,
		},
	}
}

type spec struct {
	ports    [2]string
	sorted   [2]string
	key      string
	v4       map[string]string
	v6       map[string]string
	underlay string
}

var fields = []string{"local", "remote", "local_ipv4", "remote_ipv4", "local_ipv6", "remote_ipv6", "underlay"}

func pairKey(a, b string) (string, [2]string) {
	s := [2]string{a, b}
	if s[1] < s[0] {
		s[0], s[1] = s[1], s[0]
	}
	return s[0] + "|" + s[1], s
}

func str(m map[string]interface{}, k string) string {
	v, _ := m[k].(string)
	return v
}

func specFromMap(m map[string]interface{}) (*spec, error) {
	local, remote := str(m, "local"), str(m, "remote")
	if local == "" || remote == "" {
		return nil, fmt.Errorf("every link needs `local` and `remote` ports")
	}
	if local == remote {
		return nil, fmt.Errorf("link %s: both ends are the same port", local)
	}
	s := &spec{ports: [2]string{local, remote}, v4: map[string]string{}, v6: map[string]string{}}
	s.key, s.sorted = pairKey(local, remote)
	s.v4[local], s.v4[remote] = str(m, "local_ipv4"), str(m, "remote_ipv4")
	s.v6[local], s.v6[remote] = str(m, "local_ipv6"), str(m, "remote_ipv6")
	s.underlay = str(m, "underlay")
	if s.underlay == "" {
		s.underlay = "enabled"
	}
	return s, nil
}

func (s *spec) hashKey() string {
	parts := []string{s.key, s.underlay}
	for _, p := range s.sorted {
		parts = append(parts, s.v4[p], s.v6[p])
	}
	return strings.Join(parts, "\x00")
}

func sameLink(k, old, new string, d *schema.ResourceData) bool {
	parts := strings.SplitN(k, ".", 3)
	if len(parts) < 3 {
		return false
	}
	prefix := parts[0] + "." + parts[1] + "."
	before := map[string]interface{}{}
	after := map[string]interface{}{}
	for _, field := range fields {
		o, n := d.GetChange(prefix + field)
		before[field], after[field] = o, n
	}
	a, errA := specFromMap(before)
	b, errB := specFromMap(after)
	return errA == nil && errB == nil && a.hashKey() == b.hashKey()
}

func (s *spec) same(o *spec) bool {
	return s.hashKey() == o.hashKey()
}

func (s *spec) element() map[string]interface{} {
	l, r := s.ports[0], s.ports[1]
	return map[string]interface{}{
		"local":       l,
		"remote":      r,
		"local_ipv4":  s.v4[l],
		"remote_ipv4": s.v4[r],
		"local_ipv6":  s.v6[l],
		"remote_ipv6": s.v6[r],
		"underlay":    s.underlay,
	}
}

func (s *spec) side(name string) link.LinkIDName {
	return link.LinkIDName{Name: name, Ipv4: s.v4[name], Ipv6: s.v6[name]}
}

func (s *spec) addBody() *link.Linkw {
	return &link.Linkw{Local: s.side(s.ports[0]), Remote: s.side(s.ports[1]), Underlay: s.underlay}
}

func (s *spec) editBody(id int) *link.LinkBulkUpdate {
	return &link.LinkBulkUpdate{
		ID:       id,
		Local:    &link.LinkIDNameU{Ipv4: s.v4[s.sorted[0]], Ipv6: s.v6[s.sorted[0]]},
		Remote:   &link.LinkIDNameU{Ipv4: s.v4[s.sorted[1]], Ipv6: s.v6[s.sorted[1]]},
		Underlay: s.underlay,
	}
}

func items(v interface{}) []interface{} {
	switch t := v.(type) {
	case *schema.Set:
		return t.List()
	case []interface{}:
		return t
	}
	return nil
}

func specsFromSet(v interface{}) (map[string]*spec, []string, error) {
	out := map[string]*spec{}
	var order []string
	used := map[string]string{}
	for _, raw := range items(v) {
		m, _ := raw.(map[string]interface{})
		s, err := specFromMap(m)
		if err != nil {
			return nil, nil, err
		}
		if _, dup := out[s.key]; dup {
			return nil, nil, fmt.Errorf("link %s is declared more than once", s.key)
		}
		for _, p := range s.ports {
			if other, ok := used[p]; ok {
				return nil, nil, fmt.Errorf("port %s is used by links %s and %s", p, other, s.key)
			}
			used[p] = s.key
		}
		out[s.key] = s
		order = append(order, s.key)
	}
	return out, order, nil
}

func sortedKeys(m map[string]*spec) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func customizeDiff(d *schema.ResourceDiff, m interface{}) error {
	if !d.NewValueKnown("link") {
		if d.Id() != "" {
			return d.SetNewComputed("link_ids")
		}
		return nil
	}
	all := items(d.Get("link"))
	var known []interface{}
	for _, raw := range all {
		m, _ := raw.(map[string]interface{})
		if str(m, "local") != "" && str(m, "remote") != "" {
			known = append(known, raw)
		}
	}
	specs, _, err := specsFromSet(known)
	if err != nil {
		return err
	}
	if d.Id() != "" && (len(known) != len(all) || !sameKeys(d, specs)) {
		return d.SetNewComputed("link_ids")
	}
	return nil
}

func sameKeys(d *schema.ResourceDiff, specs map[string]*spec) bool {
	o, _ := d.GetChange("link_ids")
	ids, _ := o.(map[string]interface{})
	if len(ids) != len(specs) {
		return false
	}
	for k := range ids {
		if _, ok := specs[k]; !ok {
			return false
		}
	}
	return true
}

func idsFromState(d *schema.ResourceData) map[string]int {
	out := map[string]int{}
	o, _ := d.GetChange("link_ids")
	raw, _ := o.(map[string]interface{})
	for k, v := range raw {
		s, _ := v.(string)
		if id, err := strconv.Atoi(s); err == nil && id > 0 {
			out[k] = id
		}
	}
	return out
}

func ordered(specs map[string]*spec, order []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(specs))
	for _, k := range order {
		if _, ok := specs[k]; ok && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for _, k := range sortedKeys(specs) {
		if !seen[k] {
			out = append(out, k)
		}
	}
	return out
}

func save(d *schema.ResourceData, specs map[string]*spec, ids map[string]int, order []string) error {
	elements := make([]interface{}, 0, len(specs))
	idMap := map[string]interface{}{}
	for _, k := range ordered(specs, order) {
		elements = append(elements, specs[k].element())
		if id, ok := ids[k]; ok {
			idMap[k] = strconv.Itoa(id)
		}
	}
	if err := d.Set("link", elements); err != nil {
		return err
	}
	return d.Set("link_ids", idMap)
}

func linkID(x, y int) int {
	return (x+y)*(x+y+1)/2 + y
}

func (s *spec) canonical(id int) int {
	if s.ports[0] == s.sorted[0] {
		return id
	}
	x, y := decodeLinkID(id)
	return linkID(y, x)
}

func decodeLinkID(id int) (int, int) {
	t := int((math.Sqrt(8*float64(id)+1) - 1) / 2)
	for t > 0 && t*(t+1)/2 > id {
		t--
	}
	for (t+1)*(t+2)/2 <= id {
		t++
	}
	y := id - t*(t+1)/2
	return t - y, y
}

type remote struct {
	ids   map[string]int
	links map[[2]int]*link.Link
	byKey map[string]*link.Link
}

func pairOf(a, b int) [2]int {
	if b < a {
		a, b = b, a
	}
	return [2]int{a, b}
}

func fetchLinks(c *api.Clientset) (*remote, error) {
	list, err := c.Link().Get()
	if err != nil {
		return nil, err
	}
	return newRemote(list), nil
}

func newRemote(list []*link.Link) *remote {
	r := &remote{ids: map[string]int{}, links: map[[2]int]*link.Link{}, byKey: map[string]*link.Link{}}
	for _, l := range list {
		if l == nil {
			continue
		}
		r.ids[l.Local.Name] = l.Local.ID
		r.ids[l.Remote.Name] = l.Remote.ID
		r.links[pairOf(l.Local.ID, l.Remote.ID)] = l
		key, _ := pairKey(l.Local.Name, l.Remote.Name)
		r.byKey[key] = l
	}
	return r
}

func (r *remote) canonicalID(l *link.Link) (string, int) {
	key, sorted := pairKey(l.Local.Name, l.Remote.Name)
	ids := map[string]int{l.Local.Name: l.Local.ID, l.Remote.Name: l.Remote.ID}
	return key, linkID(ids[sorted[0]], ids[sorted[1]])
}

func (r *remote) byID(id int) *link.Link {
	x, y := decodeLinkID(id)
	return r.links[pairOf(x, y)]
}

func specFromRemote(l *link.Link, prev *spec) *spec {
	names := map[int]string{l.Local.ID: l.Local.Name, l.Remote.ID: l.Remote.Name}
	addr := map[int][2]string{l.Local.ID: {l.Local.Ipv4, l.Local.Ipv6}, l.Remote.ID: {l.Remote.Ipv4, l.Remote.Ipv6}}
	order := [2]int{l.Local.ID, l.Remote.ID}
	if prev != nil {
		_, sorted := pairKey(l.Local.Name, l.Remote.Name)
		first := l.Local.ID
		if sorted[0] != l.Local.Name {
			first = l.Remote.ID
		}
		second := l.Local.ID + l.Remote.ID - first
		if prev.ports[0] == prev.sorted[0] {
			order = [2]int{first, second}
		} else {
			order = [2]int{second, first}
		}
	}
	s := &spec{ports: [2]string{names[order[0]], names[order[1]]}, v4: map[string]string{}, v6: map[string]string{}}
	s.key, s.sorted = pairKey(s.ports[0], s.ports[1])
	for _, id := range order {
		s.v4[names[id]] = addr[id][0]
		s.v6[names[id]] = addr[id][1]
	}
	s.underlay = l.Underlay
	if s.underlay == "" {
		s.underlay = "enabled"
	}
	return s
}

type op struct {
	key string
	s   *spec
	id  int
}

func batches(ops []op, size int) [][]op {
	var out [][]op
	for _, c := range bulk.Chunks(len(ops), size) {
		out = append(out, ops[c[0]:c[1]])
	}
	return out
}

func create(c *api.Clientset, ops []op, size int, atomic bool, existing *remote, created map[string]int, errs *bulk.Errors) ([]op, error) {
	for _, batch := range batches(ops, size) {
		if err := createBatch(c, batch, atomic, existing, created, errs); err != nil {
			return batch, err
		}
	}
	return nil, nil
}

func createBatch(c *api.Clientset, batch []op, atomic bool, existing *remote, created map[string]int, errs *bulk.Errors) error {
	pending := batch
	ambiguous := false
	for attempt := 1; len(pending) > 0; attempt++ {
		body := make([]*link.Linkw, len(pending))
		for i, o := range pending {
			body[i] = o.s.addBody()
		}
		reply, err := c.Link().AddBulk(body, atomic)
		linksChanged(c)
		if bulk.Transient(reply, err) {
			if !bulk.Unprocessed(reply, err) {
				ambiguous = true
			}
			if attempt >= bulk.MaxAttempts() {
				if ambiguous {
					if pending = adopt(c, pending, existing, created, bulk.MaxAttempts()); len(pending) == 0 {
						return nil
					}
				}
				return fmt.Errorf("bulk link create failed after %d attempts: %s", attempt, bulk.Describe(reply, err))
			}
			log.Printf("[WARN] bulk link create: %s, retrying", bulk.Describe(reply, err))
			bulk.Sleep(attempt)
			if !bulk.Unprocessed(reply, err) {
				pending = adopt(c, pending, existing, created, 1)
			}
			continue
		}
		results, rerr := bulk.Results(reply, err, len(pending), "link create")
		if rerr != nil {
			if ambiguous {
				if pending = adopt(c, pending, existing, created, bulk.MaxAttempts()); len(pending) == 0 {
					return nil
				}
			}
			return rerr
		}
		unsure := false
		var rest []op
		var lost []http.BulkResult
		for i, res := range results {
			switch {
			case res.Failed() || res.Skipped:
				unsure = unsure || bulk.Unconfirmed(res)
				rest = append(rest, pending[i])
				lost = append(lost, res)
			case !reply.Meta.RolledBack:
				created[pending[i].key] = pending[i].s.canonical(res.ID)
			default:
				rest = append(rest, pending[i])
				lost = append(lost, res)
			}
		}
		if len(rest) == 0 {
			return nil
		}
		if ambiguous || unsure {
			left := adopt(c, rest, existing, created, bulk.MaxAttempts())
			if len(left) == 0 {
				return nil
			}
			if len(left) < len(rest) && attempt < bulk.MaxAttempts() {
				pending = left
				continue
			}
		}
		failed := false
		for i, res := range lost {
			if _, ok := created[rest[i].key]; ok {
				continue
			}
			switch {
			case res.Failed():
				failed = true
				errs.Add("link %s: %s", rest[i].key, res.Error())
			case res.Skipped:
				errs.Add("link %s: not created because another link in the same request failed", rest[i].key)
			}
		}
		if atomic && failed {
			return errs.Err()
		}
		return nil
	}
	return nil
}

func adopt(c *api.Clientset, ops []op, existing *remote, created map[string]int, tries int) []op {
	left := ops
	for attempt := 1; len(left) > 0; attempt++ {
		now, err := linksOfPorts(c, pendingPorts(left))
		if err != nil {
			log.Printf("[WARN] link lookup after an unclear create reply: %s", err)
		} else {
			var rest []op
			for _, o := range left {
				l, ok := now.byKey[o.key]
				if ok && (existing == nil || existing.byKey[o.key] == nil) && specFromRemote(l, o.s).same(o.s) {
					_, id := now.canonicalID(l)
					created[o.key] = id
					continue
				}
				rest = append(rest, o)
			}
			left = rest
		}
		if len(left) == 0 || attempt >= tries {
			break
		}
		bulk.Sleep(attempt)
	}
	return left
}

func resourceCreate(d *schema.ResourceData, m interface{}) error {
	c := m.(*api.Clientset)
	desired, keys, err := specsFromSet(d.Get("link"))
	if err != nil {
		return err
	}

	existing, err := linksOfPorts(c, specPorts(desired, keys))
	if err != nil {
		return err
	}
	var conflicts bulk.Errors
	for _, k := range keys {
		if l, ok := existing.byKey[k]; ok {
			_, id := existing.canonicalID(l)
			conflicts.Add("link %s already exists (id %d); import it or remove it from the configuration", k, id)
		}
	}
	if err := conflicts.Err(); err != nil {
		return err
	}

	ops := make([]op, 0, len(keys))
	for _, k := range keys {
		ops = append(ops, op{key: k, s: desired[k]})
	}

	created := map[string]int{}
	var errs bulk.Errors
	size := bulk.BatchSize(d)
	if failed, err := create(c, ops, size, true, existing, created, &errs); err != nil {
		return rollbackCreate(d, c, desired, keys, created, failed, existing, size, err)
	}

	d.SetId(bulk.NewID("linkbulk"))
	return save(d, desired, created, keys)
}

func rollbackCreate(d *schema.ResourceData, c *api.Clientset, desired map[string]*spec, keys []string, created map[string]int, failed []op, existing *remote, size int, cause error) error {
	left := map[string]int{}
	for k, id := range created {
		left[k] = id
	}
	var errs bulk.Errors
	remove(c, left, size, &errs)
	var probe []op
	for _, o := range failed {
		if _, ok := created[o.key]; !ok {
			probe = append(probe, o)
		}
	}
	stray := map[string]int{}
	if len(probe) > 0 {
		adopt(c, probe, existing, stray, 1)
	}
	total := len(created) + len(stray)
	if total == 0 {
		return cause
	}
	remove(c, stray, size, &errs)
	for k, id := range stray {
		left[k] = id
	}
	if len(left) == 0 {
		return fmt.Errorf("%s\n\nThe %d link(s) created before the failure were deleted again.", cause, total)
	}
	kept := map[string]*spec{}
	for k := range left {
		kept[k] = desired[k]
	}
	d.SetId(bulk.NewID("linkbulk"))
	if err := save(d, kept, left, keys); err != nil {
		return err
	}
	return fmt.Errorf("%s\n\n%d link(s) created before the failure could not be deleted again and are kept in the state:\n%s", cause, len(left), errs.Err())
}

func remove(c *api.Clientset, ids map[string]int, size int, errs *bulk.Errors) {
	keys := make([]string, 0, len(ids))
	for k := range ids {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, c0 := range bulk.Chunks(len(keys), size) {
		chunk := keys[c0[0]:c0[1]]
		body := make([]int, len(chunk))
		for i, k := range chunk {
			body[i] = ids[k]
		}
		reply, err := bulk.Call(func() (*http.BulkReply, error) { return c.Link().DeleteBulk(body, false) })
		linksChanged(c)
		results, rerr := bulk.Results(reply, err, len(chunk), "link delete")
		if rerr != nil {
			errs.Add("%s", rerr)
			continue
		}
		for i, res := range results {
			if res.Failed() && res.StatusCode != 404 {
				errs.Add("link %s: %s", chunk[i], res.Error())
				continue
			}
			delete(ids, chunk[i])
		}
	}
}

func edit(c *api.Clientset, ops []op, size int, applied map[string]bool, errs *bulk.Errors) {
	for _, batch := range batches(ops, size) {
		body := make([]*link.LinkBulkUpdate, len(batch))
		for i, o := range batch {
			body[i] = o.s.editBody(o.id)
		}
		reply, err := bulk.Call(func() (*http.BulkReply, error) { return c.Link().UpdateBulk(body, false) })
		linksChanged(c)
		results, rerr := bulk.Results(reply, err, len(batch), "link update")
		if rerr != nil {
			errs.Add("%s", rerr)
			continue
		}
		for i, res := range results {
			if res.Failed() {
				errs.Add("link %s: %s", batch[i].key, res.Error())
				continue
			}
			applied[batch[i].key] = true
		}
	}
}

func resourceRead(d *schema.ResourceData, m interface{}) error {
	c := m.(*api.Clientset)
	ids := idsFromState(d)
	prev, prevOrder, err := specsFromSet(d.Get("link"))
	if err != nil {
		prev = map[string]*spec{}
	}

	idList := make([]int, 0, len(ids))
	for _, id := range ids {
		idList = append(idList, id)
	}
	r, err := linksOfIDs(c, idList)
	if err != nil {
		return err
	}

	next := map[string]*spec{}
	nextIDs := map[string]int{}
	renamed := map[string]string{}
	for key, id := range ids {
		l := r.byID(id)
		if l == nil {
			if strings.HasPrefix(key, "import:") {
				return fmt.Errorf("link with id %d not found", id)
			}
			log.Printf("[WARN] link %s (id %d) no longer exists, removing it from the state", key, id)
			continue
		}
		k, cid := r.canonicalID(l)
		next[k] = specFromRemote(l, prev[key])
		nextIDs[k] = cid
		renamed[key] = k
	}
	order := make([]string, 0, len(prevOrder))
	for _, k := range prevOrder {
		order = append(order, renamed[k])
	}

	if len(next) == 0 {
		log.Printf("[WARN] none of the links of %s exist any more", d.Id())
		d.SetId("")
		return nil
	}
	return save(d, next, nextIDs, order)
}

func resourceUpdate(d *schema.ResourceData, m interface{}) error {
	c := m.(*api.Clientset)
	if !d.HasChange("link") {
		return nil
	}
	o, n := d.GetChange("link")
	oldSpecs, oldOrder, err := specsFromSet(o)
	if err != nil {
		return fmt.Errorf("the links in the prior state can not be read: %s", err)
	}
	newSpecs, newKeys, err := specsFromSet(n)
	if err != nil {
		return err
	}
	ids := idsFromState(d)
	size := bulk.BatchSize(d)
	var errs bulk.Errors

	state := map[string]*spec{}
	stateIDs := map[string]int{}
	for k, s := range oldSpecs {
		if id, ok := ids[k]; ok {
			state[k] = s
			stateIDs[k] = id
		}
	}

	gone := map[string]int{}
	for k := range state {
		if _, keep := newSpecs[k]; !keep {
			gone[k] = stateIDs[k]
		}
	}
	if len(gone) > 0 {
		failed := map[string]int{}
		for k, id := range gone {
			failed[k] = id
		}
		remove(c, failed, size, &errs)
		for k := range gone {
			if _, still := failed[k]; !still {
				delete(state, k)
				delete(stateIDs, k)
			}
		}
	}

	var changed []op
	var added []op
	for _, k := range newKeys {
		s := newSpecs[k]
		cur, ok := state[k]
		switch {
		case !ok:
			added = append(added, op{key: k, s: s})
		case !cur.same(s):
			changed = append(changed, op{key: k, s: s, id: stateIDs[k]})
		default:
			state[k] = s
		}
	}

	if len(changed) > 0 {
		applied := map[string]bool{}
		edit(c, changed, size, applied, &errs)
		for _, o := range changed {
			if applied[o.key] {
				state[o.key] = o.s
			}
		}
	}

	if len(added) > 0 {
		addedKeys := make([]string, 0, len(added))
		for _, o := range added {
			addedKeys = append(addedKeys, o.key)
		}
		existing, err := linksOfPorts(c, specPorts(newSpecs, addedKeys))
		if err != nil {
			errs.Add("%s", err)
		} else {
			var fresh []op
			for _, o := range added {
				if l, ok := existing.byKey[o.key]; ok {
					_, id := existing.canonicalID(l)
					errs.Add("link %s already exists (id %d); import it or remove it from the configuration", o.key, id)
					continue
				}
				fresh = append(fresh, o)
			}
			created := map[string]int{}
			if _, err := create(c, fresh, size, false, existing, created, &errs); err != nil {
				errs.Add("%s", err)
			}
			for _, o := range fresh {
				if id, ok := created[o.key]; ok {
					state[o.key] = o.s
					stateIDs[o.key] = id
				}
			}
		}
	}

	if err := save(d, state, stateIDs, append(newKeys, oldOrder...)); err != nil {
		return err
	}
	return errs.Err()
}

func resourceDelete(d *schema.ResourceData, m interface{}) error {
	c := m.(*api.Clientset)
	ids := idsFromState(d)
	specs, order, err := specsFromSet(d.Get("link"))
	if err != nil {
		return fmt.Errorf("the links in the state can not be read: %s", err)
	}

	var errs bulk.Errors
	remove(c, ids, bulk.BatchSize(d), &errs)
	if len(ids) == 0 {
		d.SetId("")
		return nil
	}

	kept := map[string]*spec{}
	for k := range ids {
		if s, ok := specs[k]; ok {
			kept[k] = s
		}
	}
	if err := save(d, kept, ids, order); err != nil {
		return err
	}
	return errs.Err()
}

func resourceImport(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	idMap := map[string]interface{}{}
	for _, part := range strings.Split(d.Id(), ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.Atoi(part)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("invalid link id %q: import expects a comma-separated list of link ids", part)
		}
		idMap["import:"+part] = part
	}
	if len(idMap) == 0 {
		return nil, fmt.Errorf("import expects a comma-separated list of link ids")
	}
	if err := d.Set("link_ids", idMap); err != nil {
		return nil, err
	}
	if err := d.Set("batch_size", bulk.DefaultBatchSize); err != nil {
		return nil, err
	}
	d.SetId(bulk.NewID("linkbulk"))
	return []*schema.ResourceData{d}, nil
}
