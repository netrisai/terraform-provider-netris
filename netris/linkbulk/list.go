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
	"errors"
	"log"
	"sort"
	"sync"

	api "github.com/netrisai/netriswebapi/v2"
	"github.com/netrisai/netriswebapi/v2/types/link"
	"github.com/netrisai/terraform-provider-netris/netris/bulk"
)

type listCall struct {
	done chan struct{}
	r    *remote
	err  error
}

type lister struct {
	mu       sync.Mutex
	inflight *listCall
}

var listers sync.Map

func listerFor(c *api.Clientset) *lister {
	l, _ := listers.LoadOrStore(c, &lister{})
	return l.(*lister)
}

func listLinks(c *api.Clientset) (*remote, error) {
	l := listerFor(c)
	l.mu.Lock()
	if call := l.inflight; call != nil {
		l.mu.Unlock()
		<-call.done
		return call.r, call.err
	}
	call := &listCall{done: make(chan struct{})}
	l.inflight = call
	l.mu.Unlock()

	call.r, call.err = fetchLinks(c)

	l.mu.Lock()
	if l.inflight == call {
		l.inflight = nil
	}
	l.mu.Unlock()
	close(call.done)
	return call.r, call.err
}

func linksChanged(c *api.Clientset) {
	l := listerFor(c)
	l.mu.Lock()
	l.inflight = nil
	l.mu.Unlock()
}

const lookupChunk = 2500

var noLookup sync.Map

func linksOfPorts(c *api.Clientset, ports []string) (*remote, error) {
	return lookup(c, len(ports), func(lo, hi int) ([]*link.Link, error) { return c.Link().Lookup(ports[lo:hi], nil) })
}

func linksOfIDs(c *api.Clientset, ids []int) (*remote, error) {
	sorted := append([]int(nil), ids...)
	sort.Ints(sorted)
	return lookup(c, len(sorted), func(lo, hi int) ([]*link.Link, error) { return c.Link().Lookup(nil, sorted[lo:hi]) })
}

func lookup(c *api.Clientset, n int, fetch func(lo, hi int) ([]*link.Link, error)) (*remote, error) {
	if n == 0 {
		return newRemote(nil), nil
	}
	if _, off := noLookup.Load(c); off {
		return listLinks(c)
	}
	var all []*link.Link
	for lo := 0; lo < n; lo += lookupChunk {
		hi := lo + lookupChunk
		if hi > n {
			hi = n
		}
		list, err := fetchWithRetry(func() ([]*link.Link, error) { return fetch(lo, hi) })
		if errors.Is(err, link.ErrLookupUnsupported) {
			log.Printf("[INFO] %s, reading the full link list instead", err)
			noLookup.Store(c, true)
			return listLinks(c)
		}
		if err != nil {
			return nil, err
		}
		all = append(all, list...)
	}
	return newRemote(all), nil
}

func specPorts(specs map[string]*spec, keys []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, k := range keys {
		s, ok := specs[k]
		if !ok {
			continue
		}
		for _, p := range s.sorted {
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out
}

func pendingPorts(ops []op) []string {
	specs := map[string]*spec{}
	keys := make([]string, 0, len(ops))
	for _, o := range ops {
		specs[o.key] = o.s
		keys = append(keys, o.key)
	}
	return specPorts(specs, keys)
}

func fetchWithRetry(fetch func() ([]*link.Link, error)) ([]*link.Link, error) {
	for attempt := 1; ; attempt++ {
		list, err := fetch()
		if err == nil || errors.Is(err, link.ErrLookupUnsupported) || attempt >= bulk.MaxAttempts() {
			return list, err
		}
		var le *link.LookupError
		if errors.As(err, &le) {
			switch le.StatusCode {
			case 429, 502, 503, 504:
			default:
				return list, err
			}
		}
		log.Printf("[WARN] link lookup: %s, retrying", err)
		bulk.Sleep(attempt)
	}
}
