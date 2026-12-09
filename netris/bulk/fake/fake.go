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

package fake

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	api "github.com/netrisai/netriswebapi/v2"
)

type Link struct {
	A, B     int
	V4A, V4B string
	V6A, V6B string
	Underlay string
}

type Port struct {
	ID          int
	Name        string
	SwitchID    int
	Switch      string
	Tenant      int
	Description string
	Breakout    string
	Mtu         int
	AutoNeg     string
	Speed       string
	Fec         string
}

type LateCommit struct {
	Skip  int
	Count int
	On    string
}

type Controller struct {
	mu        sync.Mutex
	Server    *httptest.Server
	Ports     map[int]*Port
	byName    map[string]int
	Links     map[[2]int]*Link
	Fail      map[string]string
	Transient map[string]int
	Ambiguous map[string]int
	Late      map[string]*LateCommit
	Drop      map[string]int
	Requests  map[string]int
	Batches   map[string][]int
	Writes    int
	NoBulk    bool
	NoLookup  bool
	OneSwitch bool
	Hold      map[string]chan struct{}
	deferred  map[string][]func()
}

func pair(a, b int) [2]int {
	if b < a {
		a, b = b, a
	}
	return [2]int{a, b}
}

func LinkID(x, y int) int {
	return (x+y)*(x+y+1)/2 + y
}

func decode(id int) (int, int) {
	t := 0
	for (t+1)*(t+2)/2 <= id {
		t++
	}
	y := id - t*(t+1)/2
	return t - y, y
}

func New(t *testing.T, switches, portsPerSwitch int) *Controller {
	c := &Controller{
		Ports:     map[int]*Port{},
		byName:    map[string]int{},
		Links:     map[[2]int]*Link{},
		Fail:      map[string]string{},
		Transient: map[string]int{},
		Ambiguous: map[string]int{},
		Late:      map[string]*LateCommit{},
		Drop:      map[string]int{},
		Requests:  map[string]int{},
		deferred:  map[string][]func(){},
		Batches:   map[string][]int{},
	}
	id := 100
	for s := 1; s <= switches; s++ {
		for p := 1; p <= portsPerSwitch; p++ {
			id++
			port := &Port{ID: id, Name: fmt.Sprintf("swp%d", p), SwitchID: s, Switch: fmt.Sprintf("sw%d", s), Tenant: 1,
				Description: fmt.Sprintf("swp%d", p), Breakout: "off", Mtu: 9216, AutoNeg: "none", Speed: "auto", Fec: "auto"}
			c.Ports[id] = port
			c.byName[port.Name+"@"+port.Switch] = id
		}
	}
	c.Server = httptest.NewServer(http.HandlerFunc(c.handle))
	t.Cleanup(c.Server.Close)
	return c
}

func (c *Controller) Client(t *testing.T) *api.Clientset {
	cs, err := api.Client(c.Server.URL, "netris", "pw", 10)
	if err != nil {
		t.Fatal(err)
	}
	if err := cs.Client.LoginUser(); err != nil {
		t.Fatal(err)
	}
	return cs
}

func (c *Controller) PortID(name string) int {
	return c.byName[name]
}

func (c *Controller) Name(id int) string {
	p := c.Ports[id]
	return p.Name + "@" + p.Switch
}

func (c *Controller) AddLink(a, b string, underlay string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	x, y := c.byName[a], c.byName[b]
	c.Links[pair(x, y)] = &Link{A: x, B: y, Underlay: underlay}
	return LinkID(x, y)
}

func (c *Controller) Link(a, b string) *Link {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Links[pair(c.byName[a], c.byName[b])]
}

func (c *Controller) RemoveLink(a, b string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.Links, pair(c.byName[a], c.byName[b]))
}

func (c *Controller) Count(route string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Requests[route]
}

func (c *Controller) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Requests = map[string]int{}
	c.Batches = map[string][]int{}
	c.Writes = 0
}

func reply(w http.ResponseWriter, code int, data interface{}, meta map[string]interface{}, message string) {
	if meta == nil {
		meta = map[string]interface{}{}
	}
	meta["statusCode"] = code
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"data": data, "meta": meta, "message": message, "isSuccess": code < 300})
}

type result map[string]interface{}

func failed(r result) bool {
	_, ok := r["errors"]
	return ok
}

func itemErr(index int, code int, msg string) result {
	return result{"index": index, "statusCode": code, "errors": map[string]string{"error": msg}}
}

func (c *Controller) handle(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	route := r.Method + " " + r.URL.Path
	c.Requests[route]++
	hold := c.Hold[route]
	c.mu.Unlock()
	if hold != nil {
		<-hold
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	if n := c.Drop[route]; n > 0 {
		c.Drop[route] = n - 1
		if hj, ok := w.(http.Hijacker); ok {
			if conn, _, err := hj.Hijack(); err == nil {
				_ = conn.Close()
				return
			}
		}
	}
	for _, fn := range c.deferred[route] {
		fn()
		c.Writes++
	}
	delete(c.deferred, route)

	if r.URL.Path == "/api/auth" {
		http.SetCookie(w, &http.Cookie{Name: "connect.sid", Value: "s"})
		reply(w, 200, nil, nil, "")
		return
	}
	if c.NoBulk && strings.HasSuffix(r.URL.Path, "/bulk") {
		reply(w, 404, nil, nil, "Not Found.")
		return
	}
	if n := c.Transient[route]; n > 0 {
		c.Transient[route] = n - 1
		reply(w, 503, nil, nil, "Unable to verify session")
		return
	}

	switch route {
	case "GET /api/v2/link":
		c.listLinks(w, nil)
	case "POST /api/v2/link/lookup":
		if c.NoLookup {
			reply(w, 404, nil, nil, "Not Found.")
			return
		}
		c.lookupLinks(w, r)
	case "GET /api/v2/ports":
		c.listPorts(w, r)
	case "POST /api/v2/link/bulk", "PUT /api/v2/link/bulk", "DELETE /api/v2/link/bulk",
		"POST /api/v2/ports/bulk", "PUT /api/v2/ports/bulk", "DELETE /api/v2/ports/bulk":
		c.bulk(w, r, route)
	default:
		reply(w, 404, nil, nil, "Not Found.")
	}
}

func (c *Controller) lookupLinks(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Ports []string `json:"ports"`
		IDs   []int    `json:"ids"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if len(body.Ports)+len(body.IDs) == 0 || len(body.Ports)+len(body.IDs) > 5000 {
		reply(w, 400, nil, nil, "ports or ids must be a non-empty array.")
		return
	}
	ports := map[int]bool{}
	for _, name := range body.Ports {
		if id, ok := c.byName[name]; ok {
			ports[id] = true
		}
	}
	for _, id := range body.IDs {
		x, y := decode(id)
		ports[x], ports[y] = true, true
	}
	c.listLinks(w, ports)
}

func (c *Controller) listLinks(w http.ResponseWriter, ports map[int]bool) {
	keys := make([][2]int, 0, len(c.Links))
	for k := range c.Links {
		if ports != nil && !ports[k[0]] && !ports[k[1]] {
			continue
		}
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i][0] < keys[j][0] })
	out := []map[string]interface{}{}
	for _, k := range keys {
		l := c.Links[k]
		local, remote := l.A, l.B
		v4l, v4r, v6l, v6r := l.V4A, l.V4B, l.V6A, l.V6B
		if local < remote {
			local, remote = remote, local
			v4l, v4r, v6l, v6r = v4r, v4l, v6r, v6l
		}
		out = append(out, map[string]interface{}{
			"id":       LinkID(local, remote),
			"local":    map[string]interface{}{"id": local, "name": c.Name(local), "ipv4": v4l, "ipv6": v6l},
			"remote":   map[string]interface{}{"id": remote, "name": c.Name(remote), "ipv4": v4r, "ipv6": v6r},
			"underlay": l.Underlay,
		})
	}
	reply(w, 200, out, map[string]interface{}{"totalDocs": len(out)}, "")
}

func (c *Controller) listPorts(w http.ResponseWriter, r *http.Request) {
	out := []map[string]interface{}{}
	var ids []int
	for _, raw := range r.URL.Query()["filterId"] {
		id, _ := strconv.Atoi(raw)
		ids = append(ids, id)
	}
	if raws := r.URL.Query()["switchID"]; len(raws) > 0 {
		if len(raws) > 1 && c.OneSwitch {
			reply(w, 400, nil, nil, `"switchID" must be a number`)
			return
		}
		want := map[int]bool{}
		for _, raw := range raws {
			sw, _ := strconv.Atoi(raw)
			want[sw] = true
		}
		for id, p := range c.Ports {
			if want[p.SwitchID] {
				ids = append(ids, id)
			}
		}
		sort.Ints(ids)
	}
	for _, id := range ids {
		p, ok := c.Ports[id]
		if !ok {
			continue
		}
		out = append(out, map[string]interface{}{
			"id": p.ID, "port": p.Name, "description": p.Description, "breakout": p.Breakout, "mtu": p.Mtu,
			"autoNeg": p.AutoNeg, "desiredSpeed": p.Speed, "fec": p.Fec,
			"switch": map[string]interface{}{"id": p.SwitchID, "name": p.Switch}, "tenant": map[string]interface{}{"id": p.Tenant},
		})
	}
	reply(w, 200, out, nil, "")
}

func (c *Controller) bulk(w http.ResponseWriter, r *http.Request, route string) {
	var body map[string]json.RawMessage
	_ = json.NewDecoder(r.Body).Decode(&body)
	atomic := true
	if raw, ok := body["atomic"]; ok {
		_ = json.Unmarshal(raw, &atomic)
	}

	var items []json.RawMessage
	key := "links"
	if strings.Contains(route, "ports") {
		key = "ports"
	}
	if strings.HasPrefix(route, "DELETE") {
		var ids []int
		_ = json.Unmarshal(body["ids"], &ids)
		for _, id := range ids {
			raw, _ := json.Marshal(map[string]int{"id": id})
			items = append(items, raw)
		}
	} else {
		_ = json.Unmarshal(body[key], &items)
	}
	if len(items) == 0 || len(items) > 500 {
		reply(w, 400, nil, nil, key+" must be a non-empty array of at most 500 items.")
		return
	}
	c.Batches[route] = append(c.Batches[route], len(items))

	var results []result
	var apply []func()
	switch route {
	case "POST /api/v2/link/bulk":
		results, apply = c.linkCreate(items)
	case "PUT /api/v2/link/bulk":
		results, apply = c.linkEdit(items)
	case "DELETE /api/v2/link/bulk":
		results, apply = c.linkDelete(items)
	default:
		results, apply = c.portApply(items, strings.HasPrefix(route, "DELETE"))
	}

	nfailed := 0
	for _, res := range results {
		if failed(res) {
			nfailed++
		}
	}
	rolledBack := atomic && nfailed > 0
	late := false
	if l := c.Late[route]; l != nil {
		switch {
		case l.Skip > 0:
			l.Skip--
		case l.Count > 0:
			l.Count--
			late = true
		}
	}
	if late {
		on := c.Late[route].On
		if on == "" {
			on = route
		}
		for i, fn := range apply {
			if fn != nil && !failed(results[i]) && !rolledBack {
				c.deferred[on] = append(c.deferred[on], fn)
			}
		}
		reply(w, 502, nil, nil, "Bad Gateway")
		return
	}
	if !rolledBack {
		for i, fn := range apply {
			if fn != nil && !failed(results[i]) {
				fn()
				c.Writes++
			}
		}
	}
	if n := c.Ambiguous[route]; n > 0 {
		c.Ambiguous[route] = n - 1
		reply(w, 502, nil, nil, "Bad Gateway")
		return
	}
	code := 200
	if rolledBack {
		code = 400
	}
	succeeded := len(results) - nfailed
	if rolledBack {
		succeeded = 0
	}
	reply(w, code, results, map[string]interface{}{"atomic": atomic, "rolledBack": rolledBack, "failed": nfailed, "succeeded": succeeded}, "")
}

type side struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Ipv4 string `json:"ipv4"`
	Ipv6 string `json:"ipv6"`
}

func (c *Controller) resolve(s side) int {
	if s.ID > 0 {
		if _, ok := c.Ports[s.ID]; ok {
			return s.ID
		}
		return 0
	}
	return c.byName[s.Name]
}

func (c *Controller) failFor(names ...string) string {
	for _, n := range names {
		if msg, ok := c.Fail[n]; ok {
			return msg
		}
	}
	return ""
}

func (c *Controller) linkCreate(items []json.RawMessage) ([]result, []func()) {
	results := make([]result, len(items))
	apply := make([]func(), len(items))
	used := map[int]bool{}
	for _, l := range c.Links {
		used[l.A], used[l.B] = true, true
	}
	for i, raw := range items {
		var item struct {
			Local    side   `json:"local"`
			Remote   side   `json:"remote"`
			Underlay string `json:"underlay"`
		}
		_ = json.Unmarshal(raw, &item)
		x, y := c.resolve(item.Local), c.resolve(item.Remote)
		switch {
		case x == 0:
			results[i] = itemErr(i, 400, "Please choose a valid local port.")
		case y == 0:
			results[i] = itemErr(i, 400, "Please choose a valid remote port.")
		case c.failFor(item.Local.Name, item.Remote.Name) != "":
			results[i] = itemErr(i, 409, c.failFor(item.Local.Name, item.Remote.Name))
		case used[x] || used[y]:
			results[i] = itemErr(i, 400, "The port is already being used as untagged in another service.")
		default:
			used[x], used[y] = true, true
			l := &Link{A: x, B: y, V4A: item.Local.Ipv4, V4B: item.Remote.Ipv4, V6A: item.Local.Ipv6, V6B: item.Remote.Ipv6, Underlay: item.Underlay}
			results[i] = result{"index": i, "id": LinkID(x, y)}
			apply[i] = func() { c.Links[pair(x, y)] = l }
		}
	}
	return results, apply
}

func (c *Controller) linkEdit(items []json.RawMessage) ([]result, []func()) {
	results := make([]result, len(items))
	apply := make([]func(), len(items))
	for i, raw := range items {
		var item struct {
			ID       int    `json:"id"`
			Local    *side  `json:"local"`
			Remote   *side  `json:"remote"`
			Underlay string `json:"underlay"`
		}
		_ = json.Unmarshal(raw, &item)
		x, y := decode(item.ID)
		l, ok := c.Links[pair(x, y)]
		if !ok {
			results[i] = itemErr(i, 404, "Link not found.")
			continue
		}
		if msg := c.failFor(c.Name(x), c.Name(y)); msg != "" {
			results[i] = itemErr(i, 409, msg)
			continue
		}
		results[i] = result{"index": i, "id": item.ID}
		apply[i] = func() {
			set := func(port int, s *side) {
				if s == nil {
					return
				}
				if port == l.A {
					l.V4A, l.V6A = s.Ipv4, s.Ipv6
				} else {
					l.V4B, l.V6B = s.Ipv4, s.Ipv6
				}
			}
			set(x, item.Local)
			set(y, item.Remote)
			if item.Underlay != "" {
				l.Underlay = item.Underlay
			}
		}
	}
	return results, apply
}

func (c *Controller) linkDelete(items []json.RawMessage) ([]result, []func()) {
	results := make([]result, len(items))
	apply := make([]func(), len(items))
	for i, raw := range items {
		var item struct {
			ID int `json:"id"`
		}
		_ = json.Unmarshal(raw, &item)
		x, y := decode(item.ID)
		if msg := c.failFor(c.portName(x), c.portName(y)); msg != "" {
			results[i] = itemErr(i, 409, msg)
			continue
		}
		if _, ok := c.Links[pair(x, y)]; !ok {
			results[i] = itemErr(i, 404, "Link not found.")
			continue
		}
		results[i] = result{"index": i, "id": item.ID}
		apply[i] = func() { delete(c.Links, pair(x, y)) }
	}
	return results, apply
}

func (c *Controller) portName(id int) string {
	if _, ok := c.Ports[id]; !ok {
		return ""
	}
	return c.Name(id)
}

func (c *Controller) portApply(items []json.RawMessage, reset bool) ([]result, []func()) {
	results := make([]result, len(items))
	apply := make([]func(), len(items))
	for i, raw := range items {
		var item struct {
			ID          int    `json:"id"`
			SwitchID    int    `json:"switchId"`
			Port        string `json:"port"`
			Description string `json:"description"`
			Breakout    string `json:"breakout"`
			Mtu         int    `json:"mtu"`
			AutoNeg     string `json:"autoNeg"`
			Speed       string `json:"speed"`
			Fec         string `json:"fec"`
			Tenant      struct {
				ID int `json:"id"`
			} `json:"tenant"`
		}
		_ = json.Unmarshal(raw, &item)
		id := item.ID
		if id == 0 {
			for pid, p := range c.Ports {
				if p.SwitchID == item.SwitchID && p.Name == item.Port {
					id = pid
				}
			}
		}
		p, ok := c.Ports[id]
		if !ok {
			results[i] = itemErr(i, 404, "Port not found.")
			continue
		}
		if msg := c.failFor(c.Name(id)); msg != "" {
			results[i] = itemErr(i, 400, msg)
			continue
		}
		results[i] = result{"index": i, "id": id}
		apply[i] = func() {
			if reset {
				p.Description, p.Breakout, p.Mtu, p.AutoNeg, p.Speed, p.Fec = p.Name, "off", 9000, "none", "auto", "auto"
				return
			}
			p.Description, p.Breakout, p.Tenant = item.Description, item.Breakout, item.Tenant.ID
			if item.Breakout == "off" || item.Breakout == "manual" {
				p.Mtu, p.AutoNeg, p.Speed, p.Fec = item.Mtu, item.AutoNeg, item.Speed, item.Fec
			}
		}
	}
	return results, apply
}
