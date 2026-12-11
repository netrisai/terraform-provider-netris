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

package create

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/netrisai/netriswebapi/http"
)

func fastPoll(t *testing.T) *[]time.Duration {
	t.Helper()
	ResetClaimedForTest()
	var mu sync.Mutex
	var slept []time.Duration
	restore := SetPollConfigForTest(
		[]time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second},
		func(d time.Duration) {
			mu.Lock()
			slept = append(slept, d)
			mu.Unlock()
		},
	)
	t.Cleanup(func() {
		restore()
		ResetClaimedForTest()
	})
	return &slept
}

func TestExecuteNormal200(t *testing.T) {
	slept := fastPoll(t)
	findCalls := 0
	id, err := Execute(Spec{
		ResourceType: "netris_vnet",
		Send: func() (http.HTTPReply, error) {
			return http.HTTPReply{
				StatusCode: 200,
				Data:       []byte(`{"isSuccess":true,"data":{"id":42}}`),
			}, nil
		},
		FindMatches: func() ([]int, error) {
			findCalls++
			return nil, nil
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != 42 {
		t.Fatalf("expected id 42, got %d", id)
	}
	if findCalls != 1 {
		t.Fatalf("expected 1 baseline FindMatches call, got %d", findCalls)
	}
	if len(*slept) != 0 {
		t.Fatalf("expected no poll sleeps, got %v", *slept)
	}
}

func TestExecuteStatusCodeCheckedBeforeParse(t *testing.T) {
	fastPoll(t)
	parseCalled := false
	_, err := Execute(Spec{
		ResourceType: "netris_vnet",
		Send: func() (http.HTTPReply, error) {
			return http.HTTPReply{
				StatusCode: 400,
				Data:       []byte(`not-json-at-all`),
			}, nil
		},
		ParseID: func(reply http.HTTPReply) (int, error) {
			parseCalled = true
			return ParseObjectID(reply)
		},
		FindMatches: func() ([]int, error) {
			return nil, nil
		},
	})
	if err == nil {
		t.Fatal("expected error for HTTP 400")
	}
	if parseCalled {
		t.Fatal("ParseID must not be called when AcceptStatus returns false")
	}
	if !strings.Contains(err.Error(), "not-json-at-all") {
		t.Fatalf("expected raw reply body in error, got: %v", err)
	}
}

func TestExecuteRejectsNonPositiveID(t *testing.T) {
	fastPoll(t)
	for _, body := range []string{
		`{"isSuccess":true,"data":{"id":0}}`,
		`{"isSuccess":true,"data":{"id":-5}}`,
	} {
		t.Run(body, func(t *testing.T) {
			id, err := Execute(Spec{
				ResourceType: "netris_vnet",
				Send: func() (http.HTTPReply, error) {
					return http.HTTPReply{StatusCode: 200, Data: []byte(body)}, nil
				},
				FindMatches: func() ([]int, error) {
					return nil, nil
				},
			})
			if err == nil {
				t.Fatalf("expected error for invalid ID response %s, got id=%d", body, id)
			}
			if id != 0 {
				t.Fatalf("expected id 0 on error, got %d", id)
			}
			if !strings.Contains(err.Error(), "invalid ID") {
				t.Fatalf("expected invalid ID error, got: %v", err)
			}
		})
	}
}

func TestExecute4xxNotAdoptedAndIncludesExistingID(t *testing.T) {
	cases := []struct {
		name           string
		statusCode     int
		body           string
		beforeIDs      []int
		wantSubstr     string
		wantNoExisting bool
	}{
		{
			name:       "400 duplicate includes single existing id",
			statusCode: 400,
			body:       `{"isSuccess":false,"message":"V-Net already exists"}`,
			beforeIDs:  []int{77},
			wantSubstr: "(existing netris_vnet id: 77)",
		},
		{
			name:       "409 conflict includes multiple sorted existing ids",
			statusCode: 409,
			body:       `{"isSuccess":false,"message":"already exists"}`,
			beforeIDs:  []int{88, 77, 88},
			wantSubstr: "(existing netris_vnet ids: [77 88])",
		},
		{
			name:           "400 without pre-existing match has no existing suffix",
			statusCode:     400,
			body:           `{"isSuccess":false,"message":"validation failed"}`,
			beforeIDs:      nil,
			wantNoExisting: true,
		},
		{
			name:           "401 unauthorized does not append existing id",
			statusCode:     401,
			body:           `{"message":"unauthorized"}`,
			beforeIDs:      []int{77},
			wantNoExisting: true,
		},
		{
			name:           "403 forbidden does not append existing id",
			statusCode:     403,
			body:           `{"message":"forbidden"}`,
			beforeIDs:      []int{77},
			wantNoExisting: true,
		},
		{
			name:       "422 unprocessable with existing id does not adopt",
			statusCode: 422,
			body:       `{"message":"duplicate"}`,
			beforeIDs:  []int{91},
			wantSubstr: "(existing netris_vnet id: 91)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			slept := fastPoll(t)
			findCalls := 0
			id, err := Execute(Spec{
				ResourceType: "netris_vnet",
				Send: func() (http.HTTPReply, error) {
					return http.HTTPReply{StatusCode: tc.statusCode, Data: []byte(tc.body)}, nil
				},
				FindMatches: func() ([]int, error) {
					findCalls++
					if findCalls == 1 {
						return tc.beforeIDs, nil
					}
					// Even if a new ID appeared, 4xx must NEVER poll or adopt!
					return append(append([]int(nil), tc.beforeIDs...), 999), nil
				},
			})
			if err == nil {
				t.Fatalf("expected error for HTTP %d, got id=%d", tc.statusCode, id)
			}
			if id != 0 {
				t.Fatalf("expected id 0, got %d", id)
			}
			if findCalls != 1 {
				t.Fatalf("4xx must not poll after POST; FindMatches called %d times", findCalls)
			}
			if len(*slept) != 0 {
				t.Fatalf("4xx must not sleep; slept %v", *slept)
			}
			if tc.wantSubstr != "" && !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Fatalf("expected error to contain %q, got: %v", tc.wantSubstr, err)
			}
			if tc.wantNoExisting && strings.Contains(err.Error(), "existing ") {
				t.Fatalf("unexpected existing id suffix in error: %v", err)
			}
		})
	}
}

func TestExecutePreExistingObjectAnd504NotAdopted(t *testing.T) {
	slept := fastPoll(t)
	findCalls := 0
	id, err := Execute(Spec{
		ResourceType: "netris_vnet",
		Send: func() (http.HTTPReply, error) {
			return http.HTTPReply{
				StatusCode: 504,
				Status:     "504 Gateway Timeout",
				Data:       []byte(`{"message":"Request timeout"}`),
			}, nil
		},
		FindMatches: func() ([]int, error) {
			findCalls++
			return []int{55}, nil
		},
	})
	if err == nil {
		t.Fatalf("expected error, got adopted id=%d", id)
	}
	if id != 0 {
		t.Fatalf("pre-existing object must never be adopted; got id=%d", id)
	}
	// 1 baseline + 3 poll attempts.
	if findCalls != 4 {
		t.Fatalf("expected 4 FindMatches calls, got %d", findCalls)
	}
	if len(*slept) != 3 {
		t.Fatalf("expected 3 poll sleeps, got %v", *slept)
	}
}

func TestExecuteReconcilesAmbiguousPostSendFailures(t *testing.T) {
	cases := []struct {
		name        string
		send        func() (http.HTTPReply, error)
		commitAtTry int // poll attempt (1-indexed) on which the new object becomes visible
		wantID      int
	}{
		{
			name: "lost EOF",
			send: func() (http.HTTPReply, error) {
				return http.HTTPReply{}, io.ErrUnexpectedEOF
			},
			commitAtTry: 1,
			wantID:      101,
		},
		{
			name: "netriswebapi formatted EOF",
			send: func() (http.HTTPReply, error) {
				return http.HTTPReply{}, fmt.Errorf("{CustomBodyRequest} [POST] [https://ctl/api/v2/vnet] Post \"https://ctl/api/v2/vnet\": EOF")
			},
			commitAtTry: 1,
			wantID:      102,
		},
		{
			name: "client timeout",
			send: func() (http.HTTPReply, error) {
				return http.HTTPReply{}, fmt.Errorf("{CustomBodyRequest} [POST] [https://ctl/api/v2/vnet] context deadline exceeded (Client.Timeout exceeded while awaiting headers)")
			},
			commitAtTry: 2,
			wantID:      103,
		},
		{
			name: "HTTP 500",
			send: func() (http.HTTPReply, error) {
				return http.HTTPReply{StatusCode: 500, Data: []byte(`{"message":"internal error"}`)}, nil
			},
			commitAtTry: 1,
			wantID:      104,
		},
		{
			name: "HTTP 502 HTML gateway error",
			send: func() (http.HTTPReply, error) {
				return http.HTTPReply{StatusCode: 502, Data: []byte(`<html>502 Bad Gateway</html>`)}, nil
			},
			commitAtTry: 2,
			wantID:      105,
		},
		{
			name: "HTTP 504 delayed commit on attempt 3",
			send: func() (http.HTTPReply, error) {
				return http.HTTPReply{StatusCode: 504, Data: []byte(`{"message":"Gateway Timeout"}`)}, nil
			},
			commitAtTry: 3,
			wantID:      106,
		},
		{
			name: "malformed HTTP 200 JSON",
			send: func() (http.HTTPReply, error) {
				return http.HTTPReply{StatusCode: 200, Data: []byte(`{"isSuccess":true,"data":{"id":`)}, nil
			},
			commitAtTry: 1,
			wantID:      107,
		},
		{
			name: "HTTP 200 with zero ID recovers new ID",
			send: func() (http.HTTPReply, error) {
				return http.HTTPReply{StatusCode: 200, Data: []byte(`{"isSuccess":true,"data":{"id":0}}`)}, nil
			},
			commitAtTry: 1,
			wantID:      108,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			slept := fastPoll(t)
			findCalls := 0
			id, err := Execute(Spec{
				ResourceType: "netris_vnet",
				Send:         tc.send,
				FindMatches: func() ([]int, error) {
					findCalls++
					// Call 1 is baseline; calls 2..4 are poll attempts 1..3.
					if findCalls >= 1+tc.commitAtTry {
						return []int{50, tc.wantID}, nil
					}
					return []int{50}, nil
				},
			})
			if err != nil {
				t.Fatalf("expected reconciliation to succeed, got error: %v", err)
			}
			if id != tc.wantID {
				t.Fatalf("expected reconciled id %d, got %d", tc.wantID, id)
			}
			if len(*slept) != tc.commitAtTry {
				t.Fatalf("expected %d poll sleeps, got %v", tc.commitAtTry, *slept)
			}
			expectedDelays := []time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second}
			for i, d := range *slept {
				if d != expectedDelays[i] {
					t.Fatalf("sleep[%d] = %v, want %v", i, d, expectedDelays[i])
				}
			}
		})
	}
}

func TestExecutePreSendErrorsNotReconciled(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{
			name: "typed ECONNREFUSED",
			err:  &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED},
		},
		{
			name: "formatted ECONNREFUSED from netriswebapi",
			err:  fmt.Errorf("{CustomBodyRequest} [POST] [http://127.0.0.1:1/api/v2/vnet] dial tcp 127.0.0.1:1: connect: connection refused"),
		},
		{
			name: "typed DNSError",
			err:  &net.DNSError{Err: "no such host", Name: "bad.netris.local"},
		},
		{
			name: "formatted DNSError from netriswebapi",
			err:  fmt.Errorf("{CustomBodyRequest} [POST] [https://bad.local/api/v2/vnet] dial tcp: lookup bad.local: no such host"),
		},
		{
			name: "typed x509 UnknownAuthorityError",
			err:  x509.UnknownAuthorityError{},
		},
		{
			name: "formatted x509 error from netriswebapi",
			err:  fmt.Errorf("{CustomBodyRequest} [POST] [https://ctl/api/v2/vnet] x509: certificate signed by unknown authority"),
		},
		{
			name: "typed tls RecordHeaderError",
			err:  tls.RecordHeaderError{Msg: "first record does not look like a TLS handshake"},
		},
		{
			name: "formatted tls RecordHeaderError from netriswebapi",
			err:  fmt.Errorf("{CustomBodyRequest} [POST] [https://ctl/api/v2/vnet] tls: first record does not look like a TLS handshake"),
		},
		{
			name: "typed ENETUNREACH",
			err:  &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ENETUNREACH},
		},
		{
			name: "formatted ENETUNREACH from netriswebapi",
			err:  fmt.Errorf("{CustomBodyRequest} [POST] [https://ctl/api/v2/vnet] dial tcp 10.0.0.1:443: connect: network is unreachable"),
		},
		{
			name: "typed EHOSTUNREACH",
			err:  &net.OpError{Op: "dial", Net: "tcp", Err: syscall.EHOSTUNREACH},
		},
		{
			name: "formatted EHOSTUNREACH from netriswebapi",
			err:  fmt.Errorf("{CustomBodyRequest} [POST] [https://ctl/api/v2/vnet] dial tcp 10.0.0.1:443: connect: no route to host"),
		},
		{
			name: "formatted dial tcp timeout from netriswebapi",
			err:  fmt.Errorf("{CustomBodyRequest} [POST] [https://ctl/api/v2/vnet] dial tcp 10.0.0.1:443: i/o timeout"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			slept := fastPoll(t)
			findCalls := 0
			id, err := Execute(Spec{
				ResourceType: "netris_vnet",
				Send: func() (http.HTTPReply, error) {
					return http.HTTPReply{}, tc.err
				},
				FindMatches: func() ([]int, error) {
					findCalls++
					if findCalls == 1 {
						return nil, nil
					}
					return []int{999}, nil
				},
			})
			if err == nil {
				t.Fatalf("expected error, got id=%d", id)
			}
			if findCalls != 1 {
				t.Fatalf("pre-send error must not trigger reconciliation poll; FindMatches called %d times", findCalls)
			}
			if len(*slept) != 0 {
				t.Fatalf("pre-send error must not sleep; slept %v", *slept)
			}
		})
	}
}

func TestExecute2xxIsSuccessFalseNotAdoptedOrReconciled(t *testing.T) {
	cases := []struct {
		name       string
		body       string
		beforeIDs  []int
		parseID    func(http.HTTPReply) (int, error)
		wantSubstr string
	}{
		{
			name:       "200 isSuccess false with null data",
			body:       `{"isSuccess":false,"data":null,"message":"rejected"}`,
			wantSubstr: `"rejected"`,
		},
		{
			name:       "200 isSuccess false with numeric id still rejected",
			body:       `{"isSuccess":false,"data":{"id":999}}`,
			wantSubstr: `"isSuccess":false`,
		},
		{
			name:       "200 isSuccess false with ParseNamedID preserves controller body",
			body:       `{"isSuccess":false,"message":"Route already exists"}`,
			beforeIDs:  []int{42},
			parseID:    ParseNamedID("staticRouteID"),
			wantSubstr: `Route already exists`,
		},
		{
			name:       "200 isSuccess false with ParseObjectID wrong data type preserves controller body",
			body:       `{"isSuccess":false,"data":[],"message":"invalid payload"}`,
			parseID:    ParseObjectID,
			wantSubstr: `invalid payload`,
		},
		{
			name:       "200 isSuccess false with ParseIntID wrong data type preserves controller body",
			body:       `{"isSuccess":false,"data":{},"message":"bad int request"}`,
			parseID:    ParseIntID,
			wantSubstr: `bad int request`,
		},
		{
			name:      "200 isSuccess false preserves custom parser error and appends existing id",
			body:      `{"isSuccess":false,"message":"already exists"}`,
			beforeIDs: []int{77},
			parseID: func(reply http.HTTPReply) (int, error) {
				return 0, fmt.Errorf("custom rejection: already exists")
			},
			wantSubstr: "custom rejection: already exists (existing netris_vpc id: 77)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			slept := fastPoll(t)
			findCalls := 0
			id, err := Execute(Spec{
				ResourceType: "netris_vpc",
				Send: func() (http.HTTPReply, error) {
					return http.HTTPReply{StatusCode: 200, Data: []byte(tc.body)}, nil
				},
				ParseID: tc.parseID,
				FindMatches: func() ([]int, error) {
					findCalls++
					if findCalls == 1 {
						return tc.beforeIDs, nil
					}
					return append(append([]int(nil), tc.beforeIDs...), 999), nil
				},
			})
			if err == nil {
				t.Fatalf("expected error for isSuccess:false, got id=%d", id)
			}
			if id != 0 {
				t.Fatalf("must not adopt ID on isSuccess:false, got %d", id)
			}
			if findCalls != 1 {
				t.Fatalf("isSuccess:false must not poll; FindMatches called %d times", findCalls)
			}
			if len(*slept) != 0 {
				t.Fatalf("isSuccess:false must not sleep; slept %v", *slept)
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Fatalf("expected error to contain %q, got: %v", tc.wantSubstr, err)
			}
		})
	}
}

func TestExecuteBaselineFailure(t *testing.T) {
	t.Run("normal 200 still succeeds when baseline lookup fails", func(t *testing.T) {
		fastPoll(t)
		findCalls := 0
		id, err := Execute(Spec{
			ResourceType: "netris_vnet",
			Send: func() (http.HTTPReply, error) {
				return http.HTTPReply{
					StatusCode: 200,
					Data:       []byte(`{"isSuccess":true,"data":{"id":33}}`),
				}, nil
			},
			FindMatches: func() ([]int, error) {
				findCalls++
				return nil, errors.New("temporary GET failure")
			},
		})
		if err != nil {
			t.Fatalf("expected success on 200 despite baseline failure, got: %v", err)
		}
		if id != 33 {
			t.Fatalf("expected id 33, got %d", id)
		}
		if findCalls != 1 {
			t.Fatalf("expected 1 FindMatches call, got %d", findCalls)
		}
	})

	t.Run("ambiguous 504 refuses to reconcile when baseline lookup failed", func(t *testing.T) {
		slept := fastPoll(t)
		findCalls := 0
		id, err := Execute(Spec{
			ResourceType: "netris_vnet",
			Send: func() (http.HTTPReply, error) {
				return http.HTTPReply{StatusCode: 504, Data: []byte(`{"message":"timeout"}`)}, nil
			},
			FindMatches: func() ([]int, error) {
				findCalls++
				if findCalls == 1 {
					return nil, errors.New("baseline GET failed")
				}
				return []int{99}, nil
			},
		})
		if err == nil {
			t.Fatalf("expected error when baseline failed, got id=%d", id)
		}
		if findCalls != 1 {
			t.Fatalf("must not poll without baseline; FindMatches called %d times", findCalls)
		}
		if len(*slept) != 0 {
			t.Fatalf("must not sleep without baseline; slept %v", *slept)
		}
	})
}

func TestExecuteMultipleNewCandidatesRefusesToAdopt(t *testing.T) {
	fastPoll(t)
	findCalls := 0
	id, err := Execute(Spec{
		ResourceType: "netris_acl",
		Send: func() (http.HTTPReply, error) {
			return http.HTTPReply{StatusCode: 504, Data: []byte(`{"message":"timeout"}`)}, nil
		},
		FindMatches: func() ([]int, error) {
			findCalls++
			if findCalls == 1 {
				return []int{10}, nil
			}
			return []int{10, 11, 12}, nil
		},
	})
	if err == nil {
		t.Fatalf("expected error on multiple candidates, got id=%d", id)
	}
	if id != 0 {
		t.Fatalf("expected id 0, got %d", id)
	}
	if !strings.Contains(err.Error(), "multiple candidate") || !strings.Contains(err.Error(), "[11 12]") {
		t.Fatalf("expected multiple candidates details in error, got: %v", err)
	}
}

func TestExecuteParallelClaimedIDsPreventsDoubleAdoption(t *testing.T) {
	t.Run("concurrent overlapping 504 reconciliations refuse to adopt without deadlock", func(t *testing.T) {
		fastPoll(t)
		const workers = 16
		var inSend sync.WaitGroup
		inSend.Add(workers)

		var adoptedCount int32
		var errCount int32
		var wg sync.WaitGroup

		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				var calls int32
				_, err := Execute(Spec{
					ResourceType: "netris_acl",
					FindMatches: func() ([]int, error) {
						if atomic.AddInt32(&calls, 1) == 1 {
							return nil, nil
						}
						return []int{500}, nil
					},
					Send: func() (http.HTTPReply, error) {
						inSend.Done()
						inSend.Wait()
						return http.HTTPReply{StatusCode: 504, Data: []byte(`timeout`)}, nil
					},
				})
				if err != nil {
					atomic.AddInt32(&errCount, 1)
				} else {
					atomic.AddInt32(&adoptedCount, 1)
				}
			}()
		}

		wg.Wait()

		if adoptedCount != 0 {
			t.Fatalf("expected 0 workers to adopt during overlapping 504s, got %d", adoptedCount)
		}
		if errCount != workers {
			t.Fatalf("expected %d workers to fail, got %d", workers, errCount)
		}
	})

	t.Run("straggler 504 refuses to adopt after overlapping ambiguous siblings already exited", func(t *testing.T) {
		fastPoll(t)
		var allInSend sync.WaitGroup
		allInSend.Add(3)
		var firstTwoDone sync.WaitGroup
		firstTwoDone.Add(2)
		releaseStraggler := make(chan struct{})

		var stragglerID int
		var stragglerErr error
		var wg sync.WaitGroup

		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer firstTwoDone.Done()
				var calls int32
				_, _ = Execute(Spec{
					ResourceType: "netris_acl",
					FindMatches: func() ([]int, error) {
						if atomic.AddInt32(&calls, 1) == 1 {
							return nil, nil
						}
						return []int{501}, nil
					},
					Send: func() (http.HTTPReply, error) {
						allInSend.Done()
						allInSend.Wait()
						return http.HTTPReply{StatusCode: 504, Data: []byte(`timeout`)}, nil
					},
				})
			}()
		}

		wg.Add(1)
		go func() {
			defer wg.Done()
			var calls int32
			stragglerID, stragglerErr = Execute(Spec{
				ResourceType: "netris_acl",
				FindMatches: func() ([]int, error) {
					if atomic.AddInt32(&calls, 1) == 1 {
						return nil, nil
					}
					return []int{501}, nil
				},
				Send: func() (http.HTTPReply, error) {
					allInSend.Done()
					allInSend.Wait()
					<-releaseStraggler
					return http.HTTPReply{StatusCode: 504, Data: []byte(`timeout`)}, nil
				},
			})
		}()

		firstTwoDone.Wait()
		close(releaseStraggler)
		wg.Wait()

		if stragglerID != 0 || stragglerErr == nil {
			t.Fatalf("expected straggler to refuse adoption after overlapping 504s exited, got (%d, %v)", stragglerID, stragglerErr)
		}
	})

	t.Run("overlapping 500 and 502 siblings return their own errors with no adoption", func(t *testing.T) {
		fastPoll(t)
		var bothInSend sync.WaitGroup
		bothInSend.Add(2)
		g1ExitedSend := make(chan struct{})

		var (
			mu        sync.Mutex
			committed []int
			g1ID      int
			g2ID      int
			g1Err     error
			g2Err     error
		)

		done := make(chan struct{})
		go func() {
			var wg sync.WaitGroup
			wg.Add(2)

			go func() {
				defer wg.Done()
				var calls int32
				g1ID, g1Err = Execute(Spec{
					ResourceType: "netris_subnet",
					FindMatches: func() ([]int, error) {
						if atomic.AddInt32(&calls, 1) == 1 {
							return nil, nil
						}
						mu.Lock()
						defer mu.Unlock()
						return append([]int(nil), committed...), nil
					},
					Send: func() (http.HTTPReply, error) {
						bothInSend.Done()
						bothInSend.Wait()
						close(g1ExitedSend)
						return http.HTTPReply{StatusCode: 500, Data: []byte(`internal db failure`)}, nil
					},
				})
			}()

			go func() {
				defer wg.Done()
				var calls int32
				g2ID, g2Err = Execute(Spec{
					ResourceType: "netris_subnet",
					FindMatches: func() ([]int, error) {
						if atomic.AddInt32(&calls, 1) == 1 {
							return nil, nil
						}
						mu.Lock()
						defer mu.Unlock()
						return append([]int(nil), committed...), nil
					},
					Send: func() (http.HTTPReply, error) {
						bothInSend.Done()
						bothInSend.Wait()
						<-g1ExitedSend
						time.Sleep(15 * time.Millisecond)
						mu.Lock()
						committed = append(committed, 777)
						mu.Unlock()
						return http.HTTPReply{StatusCode: 502, Data: []byte(`bad gateway`)}, nil
					},
				})
			}()

			wg.Wait()
			close(done)
		}()

		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("overlapping ambiguous creates deadlocked")
		}

		if g1ID != 0 || g1Err == nil || !strings.Contains(g1Err.Error(), "internal db failure") {
			t.Fatalf("worker 1 expected (0, internal db failure), got (%d, %v)", g1ID, g1Err)
		}
		if g2ID != 0 || g2Err == nil || !strings.Contains(g2Err.Error(), "bad gateway") {
			t.Fatalf("worker 2 expected (0, bad gateway), got (%d, %v)", g2ID, g2Err)
		}

		// A subsequent non-overlapping ambiguous create still reconciles normally.
		calls := 0
		id, err := Execute(Spec{
			ResourceType: "netris_subnet",
			FindMatches: func() ([]int, error) {
				calls++
				if calls == 1 {
					return []int{777}, nil
				}
				return []int{777, 778}, nil
			},
			Send: func() (http.HTTPReply, error) {
				return http.HTTPReply{StatusCode: 502, Data: []byte(`bad gateway`)}, nil
			},
		})
		if err != nil || id != 778 {
			t.Fatalf("expected follow-up single ambiguous create to adopt 778, got (%d, %v)", id, err)
		}
	})

	t.Run("poll waits for in-flight sibling Send before fetching afterIDs", func(t *testing.T) {
		ResetClaimedForTest()
		restore := SetPollConfigForTest([]time.Duration{0}, func(time.Duration) {})
		t.Cleanup(func() {
			restore()
			ResetClaimedForTest()
		})

		g1InSend := make(chan struct{})
		var (
			mu        sync.Mutex
			g1Left    bool
			committed []int
			pollSaw   bool
			g1ID      int
			g2ID      int
			g1Err     error
			g2Err     error
		)

		var wg sync.WaitGroup
		wg.Add(2)

		go func() {
			defer wg.Done()
			g1ID, g1Err = Execute(Spec{
				ResourceType: "netris_link",
				FindMatches:  func() ([]int, error) { return nil, nil },
				Send: func() (http.HTTPReply, error) {
					close(g1InSend)
					time.Sleep(30 * time.Millisecond)
					mu.Lock()
					committed = []int{801, 802}
					g1Left = true
					mu.Unlock()
					return http.HTTPReply{StatusCode: 200, Data: []byte(`{"isSuccess":true,"data":{"id":801}}`)}, nil
				},
			})
		}()

		go func() {
			defer wg.Done()
			calls := 0
			g2ID, g2Err = Execute(Spec{
				ResourceType: "netris_link",
				FindMatches: func() ([]int, error) {
					calls++
					if calls == 1 {
						return nil, nil
					}
					mu.Lock()
					defer mu.Unlock()
					pollSaw = g1Left
					return append([]int(nil), committed...), nil
				},
				Send: func() (http.HTTPReply, error) {
					<-g1InSend
					return http.HTTPReply{StatusCode: 504, Data: []byte(`timeout`)}, nil
				},
			})
		}()

		wg.Wait()

		if g1Err != nil || g1ID != 801 {
			t.Fatalf("worker 1 expected (801, nil), got (%d, %v)", g1ID, g1Err)
		}
		if !pollSaw {
			t.Fatal("expected worker 2 to wait for worker 1 Send completion before calling FindMatches")
		}
		if g2Err != nil || g2ID != 802 {
			t.Fatalf("worker 2 expected (802, nil) on single fresh poll, got (%d, %v)", g2ID, g2Err)
		}
	})

	t.Run("clean 200 claim prevents sibling 504 from adopting sibling ID", func(t *testing.T) {
		fastPoll(t)
		baselineDone := make(chan struct{}, 2)
		g1Done := make(chan struct{})

		var wg sync.WaitGroup
		wg.Add(2)

		var g1ID, g2ID int
		var g1Err, g2Err error

		// Worker 1 succeeds cleanly with ID 601.
		go func() {
			defer wg.Done()
			g1ID, g1Err = Execute(Spec{
				ResourceType: "netris_route",
				FindMatches: func() ([]int, error) {
					baselineDone <- struct{}{}
					return nil, nil
				},
				Send: func() (http.HTTPReply, error) {
					return http.HTTPReply{StatusCode: 200, Data: []byte(`{"data":{"id":601}}`)}, nil
				},
			})
			close(g1Done)
		}()

		// Worker 2 also starts with empty baseline, fails with 504, sees 601 (already claimed by G1)
		// on attempt 1, then sees 601 + 602 on attempt 2 and adopts only 602!
		go func() {
			defer wg.Done()
			calls := 0
			g2ID, g2Err = Execute(Spec{
				ResourceType: "netris_route",
				FindMatches: func() ([]int, error) {
					calls++
					if calls == 1 {
						baselineDone <- struct{}{}
						return nil, nil
					}
					<-g1Done
					if calls == 2 {
						return []int{601}, nil
					}
					return []int{601, 602}, nil
				},
				Send: func() (http.HTTPReply, error) {
					return http.HTTPReply{StatusCode: 504, Data: []byte(`timeout`)}, nil
				},
			})
		}()

		wg.Wait()

		if g1Err != nil || g1ID != 601 {
			t.Fatalf("worker 1 expected (601, nil), got (%d, %v)", g1ID, g1Err)
		}
		if g2Err != nil || g2ID != 602 {
			t.Fatalf("worker 2 expected (602, nil), got (%d, %v)", g2ID, g2Err)
		}
	})

	t.Run("slow in-flight Send returning 200 prevents fast-failing 504 sibling from adopting its ID", func(t *testing.T) {
		fastPoll(t)
		bothBaselinesDone := sync.WaitGroup{}
		bothBaselinesDone.Add(2)
		g1Committed := make(chan struct{})

		var (
			mu        sync.Mutex
			committed []int
			g1ID      int
			g2ID      int
			g1Err     error
			g2Err     error
		)

		var wg sync.WaitGroup
		wg.Add(2)

		// G1 commits ID 100 immediately during Send(), then returns HTTP 200 slowly (50ms).
		go func() {
			defer wg.Done()
			g1ID, g1Err = Execute(Spec{
				ResourceType: "netris_acl",
				FindMatches: func() ([]int, error) {
					bothBaselinesDone.Done()
					bothBaselinesDone.Wait()
					return nil, nil
				},
				Send: func() (http.HTTPReply, error) {
					mu.Lock()
					committed = append(committed, 100)
					mu.Unlock()
					close(g1Committed)
					time.Sleep(50 * time.Millisecond)
					return http.HTTPReply{
						StatusCode: 200,
						Data:       []byte(`{"isSuccess":true,"data":{"id":100}}`),
					}, nil
				},
			})
		}()

		// G2 enters Send() after G1 has already committed ID 100, fails fast with 504,
		// polls seeing [100], and MUST wait for G1 to finish & claim 100 instead of adopting it.
		go func() {
			defer wg.Done()
			calls := 0
			g2ID, g2Err = Execute(Spec{
				ResourceType: "netris_acl",
				FindMatches: func() ([]int, error) {
					calls++
					if calls == 1 {
						bothBaselinesDone.Done()
						bothBaselinesDone.Wait()
						return nil, nil
					}
					mu.Lock()
					snap := append([]int(nil), committed...)
					mu.Unlock()
					return snap, nil
				},
				Send: func() (http.HTTPReply, error) {
					<-g1Committed
					return http.HTTPReply{StatusCode: 504, Data: []byte(`timeout`)}, nil
				},
			})
		}()

		wg.Wait()

		if g1Err != nil || g1ID != 100 {
			t.Fatalf("worker 1 expected (100, nil), got (%d, %v)", g1ID, g1Err)
		}
		if g2Err == nil || g2ID != 0 {
			t.Fatalf("worker 2 must NOT adopt G1's ID 100; got (%d, %v)", g2ID, g2Err)
		}
	})
}

func TestParsers(t *testing.T) {
	id, err := ParseObjectID(http.HTTPReply{Data: []byte(`{"data":{"id":123}}`)})
	if err != nil || id != 123 {
		t.Fatalf("ParseObjectID got (%d, %v), want (123, nil)", id, err)
	}

	id, err = ParseIntID(http.HTTPReply{Data: []byte(`{"data":456}`)})
	if err != nil || id != 456 {
		t.Fatalf("ParseIntID got (%d, %v), want (456, nil)", id, err)
	}

	id, err = ParseNamedID("portGroupId")(http.HTTPReply{Data: []byte(`{"data":{"portGroupId":789}}`)})
	if err != nil || id != 789 {
		t.Fatalf("ParseNamedID(portGroupId) got (%d, %v), want (789, nil)", id, err)
	}

	id, err = ParseNamedID("staticRouteID")(http.HTTPReply{Data: []byte(`{"data":{"staticRouteID":321}}`)})
	if err != nil || id != 321 {
		t.Fatalf("ParseNamedID(staticRouteID) got (%d, %v), want (321, nil)", id, err)
	}

	if _, err := ParseNamedID("missing")(http.HTTPReply{Data: []byte(`{"data":{"id":1}}`)}); err == nil {
		t.Fatal("expected error for missing field")
	}

	if _, err := ParseObjectID(http.HTTPReply{Data: []byte(`null`)}); err == nil {
		t.Fatal("expected error for null JSON body")
	}
}

func TestMatchHelpers(t *testing.T) {
	if !SameIP("2001:0db8::1", "2001:db8::1") {
		t.Fatal("expected canonical IPv6 equality")
	}
	if SameIP("10.0.0.1", "10.0.0.2") {
		t.Fatal("expected different IPv4 inequality")
	}
	if !SameCIDR("10.0.0.1/24", "10.0.0.0/24") {
		t.Fatal("expected canonical CIDR equality")
	}
	if !SameNATAddress("10.0.0.5/32", "10.0.0.5") {
		t.Fatal("expected NAT /32 address equality")
	}
	if SameNATAddress("10.0.0.0/24", "10.0.0.0") {
		t.Fatal("expected /24 not to match bare IP")
	}
	if !SameIntSet([]int{3, 1, 2}, []int{1, 2, 3, 2}) {
		t.Fatal("expected int set equality")
	}
	if SameIntSet([]int{1, 2}, []int{1, 3}) {
		t.Fatal("expected int set inequality")
	}
	if !SameStringSet([]string{"swp2@sw1", "swp1@sw1"}, []string{"swp1@sw1", "swp2@sw1"}) {
		t.Fatal("expected string set equality")
	}
}
