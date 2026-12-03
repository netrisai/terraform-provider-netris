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

package bulk

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/netrisai/netriswebapi/http"
)

func TestChunks(t *testing.T) {
	for _, c := range []struct {
		n, size int
		want    string
	}{{0, 500, "[]"}, {1, 500, "[[0 1]]"}, {500, 500, "[[0 500]]"}, {1200, 500, "[[0 500] [500 1000] [1000 1200]]"}, {7, 3, "[[0 3] [3 6] [6 7]]"}} {
		if got := fmt.Sprint(Chunks(c.n, c.size)); got != c.want {
			t.Fatalf("Chunks(%d,%d)=%s want %s", c.n, c.size, got, c.want)
		}
	}
}

func TestCallRetriesOnlyTransientAnswers(t *testing.T) {
	Backoff = func(int) time.Duration { return 0 }
	calls := 0
	reply, err := Call(func() (*http.BulkReply, error) {
		calls++
		if calls < 3 {
			return &http.BulkReply{StatusCode: 503}, nil
		}
		return &http.BulkReply{StatusCode: 200}, nil
	})
	if err != nil || reply.StatusCode != 200 || calls != 3 {
		t.Fatalf("calls %d reply %v err %v", calls, reply, err)
	}
	calls = 0
	reply, _ = Call(func() (*http.BulkReply, error) { calls++; return &http.BulkReply{StatusCode: 400}, nil })
	if calls != 1 || reply.StatusCode != 400 {
		t.Fatal("a 400 must not be retried")
	}
	calls = 0
	_, err = Call(func() (*http.BulkReply, error) { calls++; return nil, errors.New("timeout") })
	if calls != MaxAttempts() || err == nil {
		t.Fatalf("expected %d attempts, got %d", MaxAttempts(), calls)
	}
}

func TestResults(t *testing.T) {
	ok := &http.BulkReply{StatusCode: 200, Results: []http.BulkResult{{Index: 0, ID: 1}}}
	if res, err := Results(ok, nil, 1, "x"); err != nil || len(res) != 1 {
		t.Fatal(err)
	}
	if _, err := Results(&http.BulkReply{StatusCode: 404, Message: "Not Found."}, nil, 1, "x"); err == nil || !strings.Contains(err.Error(), "bulk API") {
		t.Fatalf("got %v", err)
	}
	if _, err := Results(nil, errors.New("dial"), 1, "x"); err == nil {
		t.Fatal("expected an error")
	}
}

func TestResultsWithoutIDOrEntryAreFailures(t *testing.T) {
	reply := &http.BulkReply{StatusCode: 200, Results: []http.BulkResult{{Index: 0, ID: 7}, {Index: 1}, {Index: 0, ID: 9}, {Index: 3, Skipped: true}}}
	res, err := Results(reply, nil, 4, "x")
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Failed() || res[0].ID != 7 {
		t.Fatalf("a good result must stay: %+v", res[0])
	}
	if !res[1].Failed() || !Unconfirmed(res[1]) || !strings.Contains(res[1].Error(), "no id") {
		t.Fatalf("a result without an id must fail: %+v", res[1])
	}
	if !res[2].Failed() || !Unconfirmed(res[2]) || !strings.Contains(res[2].Error(), "no result") {
		t.Fatalf("a missing result must fail: %+v", res[2])
	}
	if res[3].Failed() || !res[3].Skipped {
		t.Fatalf("a skipped result needs no id: %+v", res[3])
	}
	rolledBack := &http.BulkReply{StatusCode: 400, Meta: http.BulkMeta{RolledBack: true}, Results: []http.BulkResult{{Index: 0}}}
	if res, err := Results(rolledBack, nil, 1, "x"); err != nil || res[0].Failed() {
		t.Fatalf("a rolled back item needs no id: %+v %v", res, err)
	}
	failed := &http.BulkReply{StatusCode: 200, Results: []http.BulkResult{{Index: 0, StatusCode: 400, Errors: map[string]interface{}{"error": "bad"}}}}
	if res, _ := Results(failed, nil, 1, "x"); Unconfirmed(res[0]) || res[0].Error() != "bad" {
		t.Fatalf("an item error must be kept: %+v", res[0])
	}
}

func TestErrorsAreCapped(t *testing.T) {
	var e Errors
	if e.Err() != nil {
		t.Fatal("empty")
	}
	for i := 0; i < 25; i++ {
		e.Add("item %d", i)
	}
	msg := e.Err().Error()
	if !strings.HasPrefix(msg, "25 item(s) failed") || !strings.Contains(msg, "and 5 more") {
		t.Fatal(msg)
	}
}
