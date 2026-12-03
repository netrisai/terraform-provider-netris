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
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/helper/validation"
	"github.com/netrisai/netriswebapi/http"
)

const (
	MaxBatchSize     = 500
	DefaultBatchSize = 500
	maxAttempts      = 4
)

var Backoff = func(attempt int) time.Duration {
	return time.Duration(1<<uint(attempt-1)) * time.Second
}

func NewID(prefix string) string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%s-%x", prefix, time.Now().UnixNano())
	}
	return prefix + "-" + hex.EncodeToString(b)
}

func BatchSizeSchema() *schema.Schema {
	return &schema.Schema{
		Type:         schema.TypeInt,
		Optional:     true,
		Default:      DefaultBatchSize,
		ValidateFunc: validation.IntBetween(1, MaxBatchSize),
		Description:  fmt.Sprintf("Number of items sent in one bulk API request. Between 1 and %d, default %d. Larger collections are split into several requests.", MaxBatchSize, DefaultBatchSize),
	}
}

func BatchSize(d interface{ Get(string) interface{} }) int {
	size, _ := d.Get("batch_size").(int)
	if size < 1 || size > MaxBatchSize {
		return DefaultBatchSize
	}
	return size
}

func Chunks(n, size int) [][2]int {
	var out [][2]int
	for start := 0; start < n; start += size {
		end := start + size
		if end > n {
			end = n
		}
		out = append(out, [2]int{start, end})
	}
	return out
}

func Transient(reply *http.BulkReply, err error) bool {
	if err != nil {
		return true
	}
	switch reply.StatusCode {
	case 429, 502, 503, 504:
		return true
	}
	return false
}

func Unprocessed(reply *http.BulkReply, err error) bool {
	return err == nil && (reply.StatusCode == 429 || reply.StatusCode == 503)
}

func Call(fn func() (*http.BulkReply, error)) (*http.BulkReply, error) {
	var reply *http.BulkReply
	var err error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		reply, err = fn()
		if !Transient(reply, err) || attempt == maxAttempts {
			break
		}
		time.Sleep(Backoff(attempt))
	}
	return reply, err
}

func Describe(reply *http.BulkReply, err error) string {
	if err != nil {
		return err.Error()
	}
	msg := strings.TrimSpace(reply.Message)
	if msg == "" {
		msg = strings.TrimSpace(string(reply.Raw))
	}
	return fmt.Sprintf("HTTP %d %s", reply.StatusCode, msg)
}

func Sleep(attempt int) {
	time.Sleep(Backoff(attempt))
}

func MaxAttempts() int {
	return maxAttempts
}

func Results(reply *http.BulkReply, err error, n int, what string) ([]http.BulkResult, error) {
	if err != nil {
		return nil, fmt.Errorf("bulk %s request failed: %s", what, err)
	}
	if len(reply.Results) != n {
		msg := strings.TrimSpace(reply.Message)
		if msg == "" {
			msg = strings.TrimSpace(string(reply.Raw))
		}
		if reply.StatusCode == 404 || reply.StatusCode == 405 {
			msg += " (does the Netris Controller support the bulk API?)"
		}
		return nil, fmt.Errorf("bulk %s request failed (HTTP %d): %s", what, reply.StatusCode, msg)
	}
	out := make([]http.BulkResult, n)
	seen := make([]bool, n)
	for _, r := range reply.Results {
		if r.Index < 0 || r.Index >= n || seen[r.Index] {
			continue
		}
		seen[r.Index] = true
		out[r.Index] = r
	}
	for i := range out {
		switch {
		case !seen[i]:
			out[i] = unconfirmedResult(i, "the controller returned no result for this item")
		case !out[i].Failed() && !out[i].Skipped && out[i].ID <= 0 && !reply.Meta.RolledBack:
			out[i] = unconfirmedResult(i, "the controller returned no id for this item")
		}
	}
	return out, nil
}

const unconfirmed = -1

func unconfirmedResult(index int, msg string) http.BulkResult {
	return http.BulkResult{Index: index, StatusCode: unconfirmed, Errors: map[string]interface{}{"error": msg}}
}

func Unconfirmed(r http.BulkResult) bool {
	return r.StatusCode == unconfirmed
}

type Errors []string

func (e *Errors) Add(format string, args ...interface{}) {
	*e = append(*e, fmt.Sprintf(format, args...))
}

func (e Errors) Err() error {
	if len(e) == 0 {
		return nil
	}
	const limit = 20
	lines := e
	extra := ""
	if len(lines) > limit {
		extra = fmt.Sprintf("\n  ... and %d more", len(lines)-limit)
		lines = lines[:limit]
	}
	return fmt.Errorf("%d item(s) failed:\n  %s%s", len(e), strings.Join(lines, "\n  "), extra)
}
