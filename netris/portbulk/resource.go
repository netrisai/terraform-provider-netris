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
	"errors"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/helper/validation"
	"github.com/netrisai/netriswebapi/http"
	api "github.com/netrisai/netriswebapi/v2"
	"github.com/netrisai/netriswebapi/v2/types/port"
	"github.com/netrisai/terraform-provider-netris/netris/bulk"
	"github.com/netrisai/terraform-provider-netris/netris/networkinterface"
	netrisport "github.com/netrisai/terraform-provider-netris/netris/port"
)

const readChunk = 200

func Resource() *schema.Resource {
	return &schema.Resource{
		Description: "Manages the settings of a collection of switch ports with the bulk port API",
		Schema: map[string]*schema.Schema{
			"batch_size": bulk.BatchSizeSchema(),
			"port": {
				Type:        schema.TypeList,
				Required:    true,
				MinItems:    1,
				Description: "Settings of one switch port. Ports are identified by `switchid` and `name`, so moving blocks around never re-applies or resets a port.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"name": {
							Type:        schema.TypeString,
							Required:    true,
							Description: "Port's exact name, such as `swp1`",
						},
						"switchid": {
							Type:        schema.TypeInt,
							Required:    true,
							Description: "The switch ID to whom this port belongs",
						},
						"tenantid": {
							Type:        schema.TypeInt,
							Required:    true,
							Description: "ID of tenant. Users of this tenant will be permitted to manage port",
						},
						"description": {
							Type:         schema.TypeString,
							Optional:     true,
							ValidateFunc: validation.StringLenBetween(0, 255),
							Description:  "Port desired description, at most 255 characters",
						},
						"breakout": {
							Type:         schema.TypeString,
							Optional:     true,
							Default:      "off",
							ValidateFunc: networkinterface.ValidateBreakout,
							Description:  "Toggle breakout. Same values as `netris_network_interface`, such as `off`, `disabled`, `4x100`, `2x400`, `4x200`, `8x100`, `2x800`, `4x400`, `8x200`. Default value is `off`",
						},
						"mtu": {
							Type:        schema.TypeInt,
							Optional:    true,
							Default:     9000,
							Description: "MTU must be integer between 68 and 9216. Default value is `9000`",
						},
						"autoneg": {
							Type:         schema.TypeString,
							Optional:     true,
							Default:      "default",
							ValidateFunc: netrisport.ValidateAutoneg,
							Description:  "Toggle auto negotiation. Possible values: `default`, `on`, `off`. Default value is `default`",
						},
						"speed": {
							Type:         schema.TypeString,
							Optional:     true,
							Default:      "auto",
							ValidateFunc: netrisport.ValidateSpeed,
							Description:  "Toggle interface speed. Possible values: `auto`, `1g`, `10g`, `25g`, `40g`, `50g`, `100g`, `200g`, `400g`. Default value is `auto`",
						},
						"fec": {
							Type:         schema.TypeString,
							Optional:     true,
							Default:      "auto",
							ValidateFunc: netrisport.ValidateFec,
							Description:  "Forward Error Correction (FEC) mode. Possible values: `auto`, `base-r`, `rs`, `off`. Default value is `auto`",
						},
					},
				},
			},
			"port_ids": {
				Type:        schema.TypeMap,
				Computed:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
				Description: "Port IDs, keyed by `<switchid>/<name>`.",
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
	key         string
	name        string
	switchID    int
	tenantID    int
	description string
	breakout    string
	mtu         int
	autoneg     string
	speed       string
	fec         string
}

func keyOf(switchID int, name string) string {
	return strconv.Itoa(switchID) + "/" + name
}

func plain(breakout string) bool {
	return breakout == "off" || breakout == "manual"
}

func specFromMap(m map[string]interface{}) (*spec, error) {
	s := &spec{}
	s.name, _ = m["name"].(string)
	s.switchID, _ = m["switchid"].(int)
	s.tenantID, _ = m["tenantid"].(int)
	s.description, _ = m["description"].(string)
	s.breakout, _ = m["breakout"].(string)
	s.mtu, _ = m["mtu"].(int)
	s.autoneg, _ = m["autoneg"].(string)
	s.speed, _ = m["speed"].(string)
	s.fec, _ = m["fec"].(string)
	if s.name == "" || s.switchID <= 0 {
		return nil, fmt.Errorf("every port needs a name and a switchid")
	}
	s.key = keyOf(s.switchID, s.name)
	return s, nil
}

func (s *spec) same(o *spec) bool {
	if s.tenantID != o.tenantID || s.description != o.description || s.breakout != o.breakout {
		return false
	}
	if !plain(s.breakout) {
		return true
	}
	return s.mtu == o.mtu && s.autoneg == o.autoneg && s.speed == o.speed && s.fec == o.fec
}

func (s *spec) element() map[string]interface{} {
	return map[string]interface{}{
		"name":        s.name,
		"switchid":    s.switchID,
		"tenantid":    s.tenantID,
		"description": s.description,
		"breakout":    s.breakout,
		"mtu":         s.mtu,
		"autoneg":     s.autoneg,
		"speed":       s.speed,
		"fec":         s.fec,
	}
}

func (s *spec) body() *port.PortBulkItem {
	u := netrisport.Default()
	u.Description = s.description
	u.Tenant = port.IDName{ID: s.tenantID}
	u.Breakout = s.breakout
	if plain(s.breakout) {
		autoneg := s.autoneg
		if autoneg == "default" {
			autoneg = "none"
		}
		u.Mtu = s.mtu
		u.AutoNeg = autoneg
		u.Speed = netrisport.SpeedValue(s.speed)
		u.Fec = s.fec
	}
	return &port.PortBulkItem{PortUpdate: *u}
}

func (s *spec) createBody() *port.PortBulkItem {
	item := s.body()
	item.SwitchID = s.switchID
	item.Port = s.name
	return item
}

func (s *spec) updateBody(id int) *port.PortBulkItem {
	item := s.body()
	item.ID = id
	return item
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
	for _, raw := range items(v) {
		m, _ := raw.(map[string]interface{})
		s, err := specFromMap(m)
		if err != nil {
			return nil, nil, err
		}
		if _, dup := out[s.key]; dup {
			return nil, nil, fmt.Errorf("port %s is declared more than once", s.key)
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
	if !d.NewValueKnown("port") {
		if d.Id() != "" {
			return d.SetNewComputed("port_ids")
		}
		return nil
	}
	all := items(d.Get("port"))
	var known []interface{}
	for _, raw := range all {
		m, _ := raw.(map[string]interface{})
		if name, _ := m["name"].(string); name != "" {
			if sw, _ := m["switchid"].(int); sw > 0 {
				known = append(known, raw)
			}
		}
	}
	specs, _, err := specsFromSet(known)
	if err != nil {
		return err
	}
	if d.Id() != "" && (len(known) != len(all) || !sameKeys(d, specs)) {
		return d.SetNewComputed("port_ids")
	}
	return nil
}

func sameKeys(d *schema.ResourceDiff, specs map[string]*spec) bool {
	o, _ := d.GetChange("port_ids")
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
	o, _ := d.GetChange("port_ids")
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
	if err := d.Set("port", elements); err != nil {
		return err
	}
	return d.Set("port_ids", idMap)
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

func apply(c *api.Clientset, ops []op, size int, create, atomic bool, applied map[string]int, unsure map[string]bool, errs *bulk.Errors) error {
	what := "port update"
	if create {
		what = "port create"
	}
	for _, batch := range batches(ops, size) {
		body := make([]*port.PortBulkItem, len(batch))
		for i, o := range batch {
			if create {
				body[i] = o.s.createBody()
			} else {
				body[i] = o.s.updateBody(o.id)
			}
		}
		reply, err := bulk.Call(func() (*http.BulkReply, error) {
			if create {
				return c.Port().CreateBulk(body, atomic)
			}
			return c.Port().UpdateBulk(body, atomic)
		})
		results, rerr := bulk.Results(reply, err, len(batch), what)
		if rerr != nil {
			if unsure != nil {
				for _, o := range batch {
					unsure[o.key] = true
				}
			}
			if atomic {
				return rerr
			}
			errs.Add("%s", rerr)
			continue
		}
		failed := false
		for i, res := range results {
			switch {
			case res.Failed():
				failed = true
				if unsure != nil && bulk.Unconfirmed(res) && !reply.Meta.RolledBack {
					unsure[batch[i].key] = true
				}
				errs.Add("port %s: %s", batch[i].key, res.Error())
			case res.Skipped:
				errs.Add("port %s: not applied because another port in the same request failed", batch[i].key)
			case !reply.Meta.RolledBack:
				applied[batch[i].key] = res.ID
			}
		}
		if atomic && failed {
			return errs.Err()
		}
	}
	return nil
}

func reset(c *api.Clientset, ids map[string]int, size int, errs *bulk.Errors) {
	keys := make([]string, 0, len(ids))
	for k := range ids {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, ch := range bulk.Chunks(len(keys), size) {
		chunk := keys[ch[0]:ch[1]]
		body := make([]int, len(chunk))
		for i, k := range chunk {
			body[i] = ids[k]
		}
		reply, err := bulk.Call(func() (*http.BulkReply, error) { return c.Port().DeleteBulk(body, false) })
		results, rerr := bulk.Results(reply, err, len(chunk), "port reset")
		if rerr != nil {
			errs.Add("%s", rerr)
			continue
		}
		for i, res := range results {
			if res.Failed() && res.StatusCode != 404 {
				errs.Add("port %s: %s", chunk[i], res.Error())
				continue
			}
			delete(ids, chunk[i])
		}
	}
}

func snapshot(c *api.Clientset, batch []op, snap map[string]*port.Port, read map[int]bool) error {
	var want []int
	for _, o := range batch {
		sw := o.s.switchID
		if read[sw] {
			continue
		}
		read[sw] = true
		want = append(want, sw)
	}
	if len(want) == 0 {
		return nil
	}
	sort.Ints(want)
	lists, err := readSwitches(c, want)
	for i, sw := range want {
		if err != nil {
			delete(read, sw)
			continue
		}
		for _, p := range lists[i] {
			if p != nil {
				snap[keyOf(sw, p.Port)] = p
			}
		}
	}
	return err
}

const (
	switchReadChunk   = 100
	switchReadWorkers = 8
)

var oneSwitchPerRead sync.Map

func readSwitches(c *api.Clientset, ids []int) ([][]*port.Port, error) {
	out := make([][]*port.Port, len(ids))
	if _, single := oneSwitchPerRead.Load(c); !single && len(ids) > 1 {
		at := make(map[int]int, len(ids))
		for i, sw := range ids {
			at[sw] = i
		}
		var err error
		for _, ch := range bulk.Chunks(len(ids), switchReadChunk) {
			var list []*port.Port
			list, err = c.Port().GetBySwIds(ids[ch[0]:ch[1]])
			if err != nil {
				break
			}
			for _, p := range list {
				if p == nil {
					continue
				}
				if i, ok := at[p.Switch.ID]; ok {
					out[i] = append(out[i], p)
				}
			}
		}
		if err == nil {
			return out, nil
		}
		if !errors.Is(err, port.ErrSwitchListUnsupported) {
			return nil, fmt.Errorf("could not read the current settings of the ports of switches %v: %s", ids, err)
		}
		log.Printf("[INFO] %s, reading one switch per request", err)
		oneSwitchPerRead.Store(c, true)
		out = make([][]*port.Port, len(ids))
	}

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
	)
	next := make(chan int)
	workers := switchReadWorkers
	if workers > len(ids) {
		workers = len(ids)
	}
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				list, err := c.Port().GetBySwId(ids[i])
				mu.Lock()
				if err != nil && firstErr == nil {
					firstErr = fmt.Errorf("could not read the current settings of the ports of switch %d: %s", ids[i], err)
				}
				out[i] = list
				mu.Unlock()
			}
		}()
	}
	for i := range ids {
		mu.Lock()
		stop := firstErr != nil
		mu.Unlock()
		if stop {
			break
		}
		next <- i
	}
	close(next)
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

func restoreBody(p *port.Port) *port.PortBulkItem {
	u := netrisport.Default()
	u.ID = p.ID
	u.Description = p.Description
	u.Tenant = port.IDName{ID: p.Tenant.ID}
	u.Breakout = p.Breakout
	if p.AdminDown != "" {
		u.AdminDown = p.AdminDown
	}
	if p.Duplex != "" {
		u.Duplex = p.Duplex
	}
	if plain(p.Breakout) {
		if p.Mtu > 0 {
			u.Mtu = p.Mtu
		}
		if p.AutoNeg != "" {
			u.AutoNeg = p.AutoNeg
		}
		if p.DesiredSpeed != "" {
			u.Speed = p.DesiredSpeed
		}
		if p.Fec != "" {
			u.Fec = p.Fec
		}
	}
	return &port.PortBulkItem{PortUpdate: *u}
}

func restore(c *api.Clientset, keys []string, applied map[string]int, snap map[string]*port.Port, size int, errs *bulk.Errors) map[string]int {
	left := map[string]int{}
	fallback := map[string]int{}
	var known []string
	for _, k := range keys {
		switch {
		case snap[k] != nil:
			known = append(known, k)
		case applied[k] > 0:
			fallback[k] = applied[k]
		default:
			errs.Add("port %s: its previous settings are unknown", k)
		}
	}
	for _, ch := range bulk.Chunks(len(known), size) {
		chunk := known[ch[0]:ch[1]]
		body := make([]*port.PortBulkItem, len(chunk))
		for i, k := range chunk {
			body[i] = restoreBody(snap[k])
		}
		reply, err := bulk.Call(func() (*http.BulkReply, error) { return c.Port().UpdateBulk(body, false) })
		results, rerr := bulk.Results(reply, err, len(chunk), "port restore")
		if rerr != nil {
			errs.Add("%s", rerr)
			for _, k := range chunk {
				left[k] = snap[k].ID
			}
			continue
		}
		for i, res := range results {
			if res.Failed() {
				errs.Add("port %s: %s", chunk[i], res.Error())
				left[chunk[i]] = snap[chunk[i]].ID
			}
		}
	}
	reset(c, fallback, size, errs)
	for k, id := range fallback {
		left[k] = id
	}
	return left
}

func resourceCreate(d *schema.ResourceData, m interface{}) error {
	c := m.(*api.Clientset)
	desired, keys, err := specsFromSet(d.Get("port"))
	if err != nil {
		return err
	}
	ops := make([]op, 0, len(keys))
	for _, k := range keys {
		ops = append(ops, op{key: k, s: desired[k]})
	}

	size := bulk.BatchSize(d)
	applied := map[string]int{}
	unsure := map[string]bool{}
	snap := map[string]*port.Port{}
	read := map[int]bool{}
	var errs bulk.Errors
	var cause error
	for _, batch := range batches(ops, size) {
		if cause = snapshot(c, batch, snap, read); cause != nil {
			break
		}
		if cause = apply(c, batch, size, true, true, applied, unsure, &errs); cause != nil {
			break
		}
	}
	if cause == nil {
		d.SetId(bulk.NewID("portbulk"))
		return save(d, desired, applied, keys)
	}

	var touched []string
	for _, k := range keys {
		if _, ok := applied[k]; ok || unsure[k] {
			touched = append(touched, k)
		}
	}
	if len(touched) == 0 {
		return cause
	}
	var rerrs bulk.Errors
	left := restore(c, touched, applied, snap, size, &rerrs)
	if len(left) == 0 {
		if rerr := rerrs.Err(); rerr != nil {
			return fmt.Errorf("%s\n\nSome ports configured before the failure could not be restored:\n%s", cause, rerr)
		}
		return fmt.Errorf("%s\n\nThe %d port(s) configured before the failure were restored to their previous settings.", cause, len(touched))
	}
	kept := map[string]*spec{}
	for k := range left {
		kept[k] = desired[k]
	}
	d.SetId(bulk.NewID("portbulk"))
	if serr := save(d, kept, left, keys); serr != nil {
		return serr
	}
	return fmt.Errorf("%s\n\n%d port(s) configured before the failure could not be restored and are kept in the state:\n%s", cause, len(left), rerrs.Err())
}

func fetch(c *api.Clientset, ids []int) (map[int]*port.Port, error) {
	out := map[int]*port.Port{}
	for _, ch := range bulk.Chunks(len(ids), readChunk) {
		list, err := c.Port().GetByIDs(ids[ch[0]:ch[1]])
		if err != nil {
			return nil, err
		}
		for _, p := range list {
			if p != nil {
				out[p.ID] = p
			}
		}
	}
	return out, nil
}

func specFromRemote(p *port.Port, prev *spec) *spec {
	s := &spec{name: p.Port, switchID: p.Switch.ID, tenantID: p.Tenant.ID, description: p.Description, breakout: p.Breakout}
	if prev != nil {
		s.mtu, s.autoneg, s.speed, s.fec = prev.mtu, prev.autoneg, prev.speed, prev.fec
	} else {
		s.mtu, s.autoneg, s.speed, s.fec = 9000, "default", "auto", "auto"
	}
	if plain(p.Breakout) {
		s.mtu = p.Mtu
		s.autoneg = p.AutoNeg
		if s.autoneg == "none" {
			s.autoneg = "default"
		}
		s.speed = netrisport.SpeedName(p.DesiredSpeed)
		s.fec = p.Fec
	}
	s.key = keyOf(s.switchID, s.name)
	return s
}

func resourceRead(d *schema.ResourceData, m interface{}) error {
	c := m.(*api.Clientset)
	ids := idsFromState(d)
	prev, prevOrder, err := specsFromSet(d.Get("port"))
	if err != nil {
		prev = map[string]*spec{}
	}

	list := make([]int, 0, len(ids))
	for _, id := range ids {
		list = append(list, id)
	}
	sort.Ints(list)
	ports, err := fetch(c, list)
	if err != nil {
		return err
	}

	next := map[string]*spec{}
	nextIDs := map[string]int{}
	renamed := map[string]string{}
	for key, id := range ids {
		p, ok := ports[id]
		if !ok {
			if strings.HasPrefix(key, "import:") {
				return fmt.Errorf("port with id %d not found", id)
			}
			log.Printf("[WARN] port %s (id %d) no longer exists, removing it from the state", key, id)
			continue
		}
		s := specFromRemote(p, prev[key])
		next[s.key] = s
		nextIDs[s.key] = id
		renamed[key] = s.key
	}
	order := make([]string, 0, len(prevOrder))
	for _, k := range prevOrder {
		order = append(order, renamed[k])
	}

	if len(next) == 0 {
		log.Printf("[WARN] none of the ports of %s exist any more", d.Id())
		d.SetId("")
		return nil
	}
	return save(d, next, nextIDs, order)
}

func resourceUpdate(d *schema.ResourceData, m interface{}) error {
	c := m.(*api.Clientset)
	if !d.HasChange("port") {
		return nil
	}
	o, n := d.GetChange("port")
	oldSpecs, oldOrder, err := specsFromSet(o)
	if err != nil {
		return fmt.Errorf("the ports in the prior state can not be read: %s", err)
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
		reset(c, failed, size, &errs)
		for k := range gone {
			if _, still := failed[k]; !still {
				delete(state, k)
				delete(stateIDs, k)
			}
		}
	}

	var changed, added []op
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

	applied := map[string]int{}
	if len(changed) > 0 {
		_ = apply(c, changed, size, false, false, applied, nil, &errs)
	}
	if len(added) > 0 {
		_ = apply(c, added, size, true, false, applied, nil, &errs)
	}
	for _, o := range append(changed, added...) {
		if id, ok := applied[o.key]; ok {
			state[o.key] = o.s
			stateIDs[o.key] = id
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
	specs, order, err := specsFromSet(d.Get("port"))
	if err != nil {
		return fmt.Errorf("the ports in the state can not be read: %s", err)
	}

	var errs bulk.Errors
	reset(c, ids, bulk.BatchSize(d), &errs)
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
			return nil, fmt.Errorf("invalid port id %q: import expects a comma-separated list of port ids", part)
		}
		idMap["import:"+part] = part
	}
	if len(idMap) == 0 {
		return nil, fmt.Errorf("import expects a comma-separated list of port ids")
	}
	if err := d.Set("port_ids", idMap); err != nil {
		return nil, err
	}
	if err := d.Set("batch_size", bulk.DefaultBatchSize); err != nil {
		return nil, err
	}
	d.SetId(bulk.NewID("portbulk"))
	return []*schema.ResourceData{d}, nil
}
