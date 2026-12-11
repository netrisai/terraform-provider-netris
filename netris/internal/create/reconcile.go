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
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/netrisai/netriswebapi/http"
)

// Spec defines how a single POST create request is sent, parsed, and safely
// reconciled if the API answer is lost or ambiguous after the request was sent.
type Spec struct {
	ResourceType string
	Send         func() (http.HTTPReply, error)
	AcceptStatus func(code int) bool
	ParseID      func(reply http.HTTPReply) (int, error)
	FindMatches  func() ([]int, error)
}

type idDecodeError struct {
	err error
}

func (e idDecodeError) Error() string { return e.err.Error() }
func (e idDecodeError) Unwrap() error { return e.err }

var (
	claimedMu      sync.Mutex
	claimedIDs     = map[string]map[int]struct{}{}
	inFlight       = map[string]int{}
	ambiguousCount = map[string]int{}
	ambiguousSeq   = map[string]uint64{}
	inFlightCond   = sync.NewCond(&claimedMu)

	configMu   sync.RWMutex
	pollDelays = []time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second}
	sleepFunc  = time.Sleep
)

// Execute sends a create POST request with a 4-layer safety protocol so a lost
// or ambiguous post-send answer can adopt the newly created controller object
// without ever adopting pre-existing or sibling resources.
func Execute(spec Spec) (int, error) {
	if spec.Send == nil {
		return 0, fmt.Errorf("%s create: nil Send function", resourceLabel(spec.ResourceType))
	}

	acceptStatus := spec.AcceptStatus
	if acceptStatus == nil {
		acceptStatus = func(code int) bool { return code == 200 }
	}
	parseID := spec.ParseID
	if parseID == nil {
		parseID = ParseObjectID
	}

	// Layer 1: Pre-create baseline snapshot.
	enterSeq, overlappedOnEnter := snapshotAmbiguous(spec.ResourceType)
	var (
		beforeSet   map[int]struct{}
		beforeIDs   []int
		hasBaseline bool
	)
	if spec.FindMatches != nil {
		ids, err := spec.FindMatches()
		if err != nil {
			log.Printf("[WARN] %s create: pre-create baseline lookup failed (%v); reconciliation disabled for this create", resourceLabel(spec.ResourceType), err)
		} else {
			hasBaseline = true
			beforeSet = make(map[int]struct{}, len(ids))
			for _, id := range ids {
				if id <= 0 {
					continue
				}
				if _, seen := beforeSet[id]; !seen {
					beforeSet[id] = struct{}{}
					beforeIDs = append(beforeIDs, id)
				}
			}
			sort.Ints(beforeIDs)
		}
	}

	// Layer 2: Send POST, check status code BEFORE parsing, and validate id > 0.
	// Track in-flight Send calls per resource type so a sibling goroutine
	// reconciling a fast failure waits for any concurrent Send to finish and
	// claim its HTTP 200 ID before diffing afterIDs.
	if enterInFlight(spec.ResourceType) {
		overlappedOnEnter = true
	}
	inFlightDone := false
	leaveInFlight := func(claim int) {
		if inFlightDone {
			return
		}
		inFlightDone = true
		exitInFlight(spec.ResourceType, claim)
	}
	leaveInFlightAmbiguous := func() (uint64, bool) {
		inFlightDone = true
		return exitInFlightAmbiguous(spec.ResourceType, enterSeq, overlappedOnEnter)
	}
	defer func() { leaveInFlight(0) }()

	reply, sendErr := spec.Send()

	var (
		origErr         error
		shouldReconcile bool
	)

	if sendErr != nil {
		log.Println("[DEBUG]", sendErr)
		origErr = sendErr
		shouldReconcile = !isPreSendError(sendErr)
	} else {
		log.Println("[DEBUG]", string(reply.Data))
		if acceptStatus(reply.StatusCode) {
			var envelope struct {
				IsSuccess *bool `json:"isSuccess"`
			}
			if unmarshalErr := json.Unmarshal(reply.Data, &envelope); unmarshalErr == nil && envelope.IsSuccess != nil && !*envelope.IsSuccess {
				leaveInFlight(0)
				rejectErr := statusError(reply)
				if spec.ParseID != nil {
					if _, parseErr := parseID(reply); parseErr != nil {
						var decodeErr idDecodeError
						if !errors.As(parseErr, &decodeErr) {
							rejectErr = parseErr
						}
					}
				}
				if hasBaseline && len(beforeIDs) > 0 {
					return 0, withExistingIDs(rejectErr, spec.ResourceType, beforeIDs)
				}
				return 0, rejectErr
			}

			id, parseErr := parseID(reply)
			if parseErr == nil && id > 0 {
				log.Println("[DEBUG] ID:", id)
				leaveInFlight(id)
				return id, nil
			}
			if parseErr != nil {
				log.Println("[DEBUG]", parseErr)
				origErr = parseErr
			} else {
				origErr = fmt.Errorf("%s create returned invalid ID %d (HTTP %d): %s", resourceLabel(spec.ResourceType), id, reply.StatusCode, string(reply.Data))
			}
			shouldReconcile = true
		} else {
			origErr = statusError(reply)
			if reply.StatusCode >= 500 {
				shouldReconcile = true
			} else {
				leaveInFlight(0)
				// Never reconcile on HTTP 4xx (or other non-5xx rejections).
				// When the baseline already found matching existing object(s),
				// surface their ID(s) so operators can import them directly.
				if reply.StatusCode >= 400 && reply.StatusCode < 500 &&
					reply.StatusCode != 401 && reply.StatusCode != 403 &&
					hasBaseline && len(beforeIDs) > 0 {
					return 0, withExistingIDs(origErr, spec.ResourceType, beforeIDs)
				}
				return 0, origErr
			}
		}
	}

	// Layer 3: Strict trigger gating.
	if !shouldReconcile {
		leaveInFlight(0)
		return 0, origErr
	}

	// Record the ambiguous window atomically before clearing inFlight so
	// concurrent ambiguous creates of the same resource type cannot deadlock
	// or steal/swap each other's IDs.
	startSeq, overlapped := leaveInFlightAmbiguous()
	defer exitAmbiguous(spec.ResourceType)

	if !hasBaseline {
		return 0, origErr
	}
	if overlapped {
		log.Printf("[WARN] %s create: concurrent ambiguous create in progress; skipping reconciliation", resourceLabel(spec.ResourceType))
		return 0, origErr
	}

	// Layer 4: Bounded post-failure poll.
	delays, sleep := getPollConfig()
	for attempt, delay := range delays {
		sleep(delay)

		if !waitForInFlight(spec.ResourceType, startSeq) {
			log.Printf("[WARN] %s create: concurrent ambiguous create detected; skipping reconciliation", resourceLabel(spec.ResourceType))
			return 0, origErr
		}

		afterIDs, findErr := spec.FindMatches()
		if findErr != nil {
			log.Printf("[WARN] %s create: reconciliation lookup attempt %d/%d failed: %v", resourceLabel(spec.ResourceType), attempt+1, len(delays), findErr)
			continue
		}

		adopted, candidates, overlapped := tryAdopt(spec.ResourceType, beforeSet, afterIDs, startSeq)
		if overlapped {
			log.Printf("[WARN] %s create: concurrent ambiguous create detected; skipping reconciliation", resourceLabel(spec.ResourceType))
			return 0, origErr
		}
		if adopted > 0 {
			log.Printf("[WARN] %s create: API response failed (%v), reconciled newly created ID %d on attempt %d/%d", resourceLabel(spec.ResourceType), origErr, adopted, attempt+1, len(delays))
			return adopted, nil
		}
		if len(candidates) > 1 {
			return 0, fmt.Errorf("%w (reconciliation found multiple candidate %s IDs %v; refusing to adopt)", origErr, resourceLabel(spec.ResourceType), candidates)
		}
	}

	return 0, origErr
}

// ParseObjectID extracts {"data": {"id": N}} from a Netris API reply.
func ParseObjectID(reply http.HTTPReply) (int, error) {
	data, err := reply.Parse()
	if err != nil {
		return 0, idDecodeError{err: err}
	}
	if data == nil {
		return 0, idDecodeError{err: fmt.Errorf("empty API response")}
	}
	idStruct := struct {
		ID int `json:"id"`
	}{}
	if err := http.Decode(data.Data, &idStruct); err != nil {
		return 0, idDecodeError{err: err}
	}
	return idStruct.ID, nil
}

// ParseIntID extracts {"data": N} from a Netris API reply.
func ParseIntID(reply http.HTTPReply) (int, error) {
	data, err := reply.Parse()
	if err != nil {
		return 0, idDecodeError{err: err}
	}
	if data == nil {
		return 0, idDecodeError{err: fmt.Errorf("empty API response")}
	}
	var id int
	if err := http.Decode(data.Data, &id); err != nil {
		return 0, idDecodeError{err: err}
	}
	return id, nil
}

// ParseNamedID returns a parser that extracts {"data": {<field>: N}}.
func ParseNamedID(field string) func(reply http.HTTPReply) (int, error) {
	return func(reply http.HTTPReply) (int, error) {
		data, err := reply.Parse()
		if err != nil {
			return 0, idDecodeError{err: err}
		}
		if data == nil {
			return 0, idDecodeError{err: fmt.Errorf("empty API response")}
		}
		var m map[string]interface{}
		if err := http.Decode(data.Data, &m); err != nil {
			return 0, idDecodeError{err: err}
		}
		raw, ok := m[field]
		if !ok {
			return 0, idDecodeError{err: fmt.Errorf("response missing field %q", field)}
		}
		var id int
		if err := http.Decode(raw, &id); err != nil {
			return 0, idDecodeError{err: err}
		}
		return id, nil
	}
}

// SameIP compares two IP strings by canonical net.IP equality.
func SameIP(a, b string) bool {
	if a == b {
		return true
	}
	ipA := net.ParseIP(strings.TrimSpace(a))
	ipB := net.ParseIP(strings.TrimSpace(b))
	if ipA == nil || ipB == nil {
		return false
	}
	return ipA.Equal(ipB)
}

// SameCIDR compares two CIDR strings by canonical network representation.
func SameCIDR(a, b string) bool {
	if a == b {
		return true
	}
	_, netA, errA := net.ParseCIDR(strings.TrimSpace(a))
	_, netB, errB := net.ParseCIDR(strings.TrimSpace(b))
	if errA != nil || errB != nil {
		return false
	}
	return netA.String() == netB.String()
}

// SameNATAddress compares NAT addresses where the controller may strip /32 or /128.
func SameNATAddress(a, b string) bool {
	if a == b || SameCIDR(a, b) {
		return true
	}
	stripHostMask := func(s string) string {
		s = strings.TrimSpace(s)
		if strings.HasSuffix(s, "/32") {
			return strings.TrimSuffix(s, "/32")
		}
		if strings.HasSuffix(s, "/128") {
			return strings.TrimSuffix(s, "/128")
		}
		return s
	}
	return SameIP(stripHostMask(a), stripHostMask(b))
}

// SameIntSet reports whether two int slices contain the exact same set of unique ints.
func SameIntSet(a, b []int) bool {
	setA := make(map[int]struct{}, len(a))
	for _, v := range a {
		setA[v] = struct{}{}
	}
	setB := make(map[int]struct{}, len(b))
	for _, v := range b {
		setB[v] = struct{}{}
	}
	if len(setA) != len(setB) {
		return false
	}
	for v := range setA {
		if _, ok := setB[v]; !ok {
			return false
		}
	}
	return true
}

// SameStringSet reports whether two string slices contain the exact same set of unique strings.
func SameStringSet(a, b []string) bool {
	setA := make(map[string]struct{}, len(a))
	for _, v := range a {
		setA[v] = struct{}{}
	}
	setB := make(map[string]struct{}, len(b))
	for _, v := range b {
		setB[v] = struct{}{}
	}
	if len(setA) != len(setB) {
		return false
	}
	for v := range setA {
		if _, ok := setB[v]; !ok {
			return false
		}
	}
	return true
}

// SetPollConfigForTest overrides the poll schedule and sleep function for tests
// and returns a restore callback.
func SetPollConfigForTest(delays []time.Duration, sleep func(time.Duration)) func() {
	configMu.Lock()
	prevDelays := pollDelays
	prevSleep := sleepFunc
	if delays != nil {
		pollDelays = append([]time.Duration(nil), delays...)
	}
	if sleep != nil {
		sleepFunc = sleep
	}
	configMu.Unlock()

	return func() {
		configMu.Lock()
		pollDelays = prevDelays
		sleepFunc = prevSleep
		configMu.Unlock()
	}
}

// ResetClaimedForTest clears process-wide claimed IDs for test isolation.
func ResetClaimedForTest() {
	claimedMu.Lock()
	claimedIDs = map[string]map[int]struct{}{}
	ambiguousCount = map[string]int{}
	ambiguousSeq = map[string]uint64{}
	claimedMu.Unlock()
}

func getPollConfig() ([]time.Duration, func(time.Duration)) {
	configMu.RLock()
	delays := append([]time.Duration(nil), pollDelays...)
	sleep := sleepFunc
	configMu.RUnlock()
	return delays, sleep
}

func snapshotAmbiguous(resourceType string) (uint64, bool) {
	claimedMu.Lock()
	seq := ambiguousSeq[resourceType]
	overlapped := ambiguousCount[resourceType] > 0
	claimedMu.Unlock()
	return seq, overlapped
}

func enterInFlight(resourceType string) bool {
	claimedMu.Lock()
	inFlight[resourceType]++
	overlapped := ambiguousCount[resourceType] > 0
	claimedMu.Unlock()
	return overlapped
}

func exitInFlight(resourceType string, claim int) {
	claimedMu.Lock()
	if claim > 0 {
		if claimedIDs[resourceType] == nil {
			claimedIDs[resourceType] = make(map[int]struct{})
		}
		claimedIDs[resourceType][claim] = struct{}{}
	}
	if inFlight[resourceType] > 0 {
		inFlight[resourceType]--
	}
	inFlightCond.Broadcast()
	claimedMu.Unlock()
}

func exitInFlightAmbiguous(resourceType string, enterSeq uint64, overlappedOnEnter bool) (uint64, bool) {
	claimedMu.Lock()
	ambiguousCount[resourceType]++
	ambiguousSeq[resourceType]++
	seq := ambiguousSeq[resourceType]
	overlapped := overlappedOnEnter || ambiguousCount[resourceType] > 1 || seq != enterSeq+1
	if inFlight[resourceType] > 0 {
		inFlight[resourceType]--
	}
	inFlightCond.Broadcast()
	claimedMu.Unlock()
	return seq, overlapped
}

func exitAmbiguous(resourceType string) {
	claimedMu.Lock()
	if ambiguousCount[resourceType] > 0 {
		ambiguousCount[resourceType]--
	}
	claimedMu.Unlock()
}

func hasAmbiguousOverlapLocked(resourceType string, startSeq uint64) bool {
	return ambiguousCount[resourceType] > 1 || ambiguousSeq[resourceType] != startSeq
}

func waitForInFlight(resourceType string, startSeq uint64) bool {
	claimedMu.Lock()
	defer claimedMu.Unlock()

	for inFlight[resourceType] > 0 {
		if hasAmbiguousOverlapLocked(resourceType, startSeq) {
			return false
		}
		inFlightCond.Wait()
	}
	return !hasAmbiguousOverlapLocked(resourceType, startSeq)
}

func tryAdopt(resourceType string, beforeSet map[int]struct{}, afterIDs []int, startSeq uint64) (int, []int, bool) {
	claimedMu.Lock()
	defer claimedMu.Unlock()

	for inFlight[resourceType] > 0 {
		if hasAmbiguousOverlapLocked(resourceType, startSeq) {
			return 0, nil, true
		}
		inFlightCond.Wait()
	}
	if hasAmbiguousOverlapLocked(resourceType, startSeq) {
		return 0, nil, true
	}

	claimed := claimedIDs[resourceType]
	var newIDs []int
	seen := make(map[int]struct{})
	for _, id := range afterIDs {
		if id <= 0 {
			continue
		}
		if _, existed := beforeSet[id]; existed {
			continue
		}
		if _, alreadyClaimed := claimed[id]; alreadyClaimed {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		newIDs = append(newIDs, id)
	}
	sort.Ints(newIDs)

	if len(newIDs) == 1 {
		adopted := newIDs[0]
		if claimed == nil {
			claimed = make(map[int]struct{})
			claimedIDs[resourceType] = claimed
		}
		claimed[adopted] = struct{}{}
		return adopted, newIDs, false
	}

	return 0, newIDs, false
}

func statusError(reply http.HTTPReply) error {
	if msg := strings.TrimSpace(string(reply.Data)); msg != "" {
		return fmt.Errorf("%s", msg)
	}
	if reply.Status != "" {
		return fmt.Errorf("HTTP %d %s", reply.StatusCode, reply.Status)
	}
	return fmt.Errorf("HTTP %d", reply.StatusCode)
}

func withExistingIDs(err error, resourceType string, ids []int) error {
	label := resourceLabel(resourceType)
	if len(ids) == 1 {
		return fmt.Errorf("%w (existing %s id: %d)", err, label, ids[0])
	}
	return fmt.Errorf("%w (existing %s ids: %v)", err, label, ids)
}

func resourceLabel(resourceType string) string {
	if resourceType == "" {
		return "resource"
	}
	return resourceType
}

// isPreSendError returns true when err proves the HTTP request never reached
// the controller handler (TCP connect refused, DNS resolution failure, or TLS
// handshake/certificate failure). Both typed errors and string fallbacks are
// checked because netriswebapi formats transport errors with fmt.Errorf("%s").
func isPreSendError(err error) bool {
	if err == nil {
		return false
	}

	if errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.ENETUNREACH) ||
		errors.Is(err, syscall.EHOSTUNREACH) {
		return true
	}

	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" && opErr.Timeout() {
		return true
	}

	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return true
	}

	var (
		certInvalidErr x509.CertificateInvalidError
		hostErr        x509.HostnameError
		unkAuthErr     x509.UnknownAuthorityError
		sysRootsErr    x509.SystemRootsError
		constraintErr  x509.ConstraintViolationError
		insecureAlgErr x509.InsecureAlgorithmError
		unhandledExt   x509.UnhandledCriticalExtension
		tlsRecErr      tls.RecordHeaderError
	)
	if errors.As(err, &certInvalidErr) ||
		errors.As(err, &hostErr) ||
		errors.As(err, &unkAuthErr) ||
		errors.As(err, &sysRootsErr) ||
		errors.As(err, &constraintErr) ||
		errors.As(err, &insecureAlgErr) ||
		errors.As(err, &unhandledExt) ||
		errors.As(err, &tlsRecErr) {
		return true
	}

	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "dial tcp") &&
		(strings.Contains(msg, "timeout") || strings.Contains(msg, "timed out") || strings.Contains(msg, "deadline exceeded")) {
		return true
	}
	for _, needle := range []string{
		"connection refused",
		"network is unreachable",
		"no route to host",
		"no such host",
		"x509:",
		"tls: first record does not look like a tls handshake",
		"tls: failed to verify certificate",
		"tls: bad certificate",
		"tls: handshake failure",
		"tls: unrecognized name",
		"tls: protocol version not supported",
		"tls: oversized record",
		"server misbehaving",
		"temporary failure in name resolution",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}

	return false
}
