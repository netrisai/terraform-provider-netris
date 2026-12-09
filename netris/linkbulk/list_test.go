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
	"sync"
	"testing"
	"time"
)

const listRoute = "GET /api/v2/link"

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func inflight(h *harness) *listCall {
	l := listerFor(h.meta)
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.inflight
}

func TestConcurrentListsShareOneRequest(t *testing.T) {
	h := newHarness(t, 2, 40)
	if err := h.apply(cfg(many(30), nil)); err != nil {
		t.Fatal(err)
	}
	h.c.Reset()
	gate := make(chan struct{})
	h.c.Hold = map[string]chan struct{}{listRoute: gate}

	const callers = 8
	got := make([]*remote, callers)
	errs := make([]error, callers)
	var wg sync.WaitGroup
	start := func(i int) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i], errs[i] = listLinks(h.meta)
		}()
	}
	start(0)
	waitFor(t, "the first list request", func() bool { return h.c.Count(listRoute) == 1 })
	first := inflight(h)
	for i := 1; i < callers; i++ {
		start(i)
	}
	time.Sleep(50 * time.Millisecond)
	close(gate)
	wg.Wait()

	if n := h.c.Count(listRoute); n != 1 {
		t.Fatalf("expected one list request for %d concurrent callers, got %d", callers, n)
	}
	for i := range got {
		if errs[i] != nil {
			t.Fatalf("caller %d: %s", i, errs[i])
		}
		if got[i] != first.r || len(got[i].byKey) != 30 {
			t.Fatalf("caller %d got a different list (%d links)", i, len(got[i].byKey))
		}
	}
	if inflight(h) != nil {
		t.Fatal("the finished request should not be reused")
	}

	if _, err := listLinks(h.meta); err != nil {
		t.Fatal(err)
	}
	if n := h.c.Count(listRoute); n != 2 {
		t.Fatalf("a later call should list again, got %d requests", n)
	}
}

func TestListAfterWriteDoesNotJoinOlderRequest(t *testing.T) {
	h := newHarness(t, 2, 20)
	if err := h.apply(cfg(many(4), nil)); err != nil {
		t.Fatal(err)
	}
	h.c.Reset()
	gate := make(chan struct{})
	h.c.Hold = map[string]chan struct{}{listRoute: gate}

	var wg sync.WaitGroup
	var before, after *remote
	wg.Add(1)
	go func() {
		defer wg.Done()
		before, _ = listLinks(h.meta)
	}()
	waitFor(t, "the first list request", func() bool { return h.c.Count(listRoute) == 1 })

	linksChanged(h.meta)
	wg.Add(1)
	go func() {
		defer wg.Done()
		after, _ = listLinks(h.meta)
	}()
	waitFor(t, "a second list request after the write", func() bool { return h.c.Count(listRoute) == 2 })
	close(gate)
	wg.Wait()

	if before == nil || after == nil || before == after {
		t.Fatal("the call after the write must not reuse the earlier request")
	}
}

func TestRefreshOfManyResourcesListsOnce(t *testing.T) {
	c := newHarness(t, 2, 40)
	harnesses := []*harness{c}
	for i := 1; i < 6; i++ {
		harnesses = append(harnesses, &harness{t: t, r: Resource(), c: c.c, meta: c.meta})
	}
	for i, h := range harnesses {
		links := many(30)[i*5 : i*5+5]
		if err := h.apply(cfg(links, nil)); err != nil {
			t.Fatal(err)
		}
	}
	c.c.Reset()
	c.c.NoLookup = true
	gate := make(chan struct{})
	c.c.Hold = map[string]chan struct{}{listRoute: gate}

	var wg sync.WaitGroup
	errs := make([]error, len(harnesses))
	refresh := func(i int) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h := harnesses[i]
			h.state, errs[i] = h.r.RefreshWithoutUpgrade(h.state, h.meta)
		}()
	}
	refresh(0)
	waitFor(t, "the first refresh to list links", func() bool { return c.c.Count(listRoute) == 1 })
	for i := 1; i < len(harnesses); i++ {
		refresh(i)
	}
	time.Sleep(50 * time.Millisecond)
	close(gate)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("refresh %d: %s", i, err)
		}
	}
	if n := c.c.Count(listRoute); n != 1 {
		t.Fatalf("expected one list request for %d concurrent refreshes, got %d", len(harnesses), n)
	}
	for i, h := range harnesses {
		if n := len(h.ids()); n != 5 {
			t.Fatalf("resource %d kept %d links after refresh", i, n)
		}
	}
}
