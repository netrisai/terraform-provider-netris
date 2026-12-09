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

package inventoryprofile

import (
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

func validateIPPrefix(val interface{}, key string) (warns []string, errs []error) {
	v := val.(string)
	re := regexp.MustCompile(`(^(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)(\/([0-9]|[12]\d|3[0-2]))?$)|(^((([0-9A-Fa-f]{1,4}:){7}([0-9A-Fa-f]{1,4}|:))|(([0-9A-Fa-f]{1,4}:){6}(:[0-9A-Fa-f]{1,4}|((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3})|:))|(([0-9A-Fa-f]{1,4}:){5}(((:[0-9A-Fa-f]{1,4}){1,2})|:((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3})|:))|(([0-9A-Fa-f]{1,4}:){4}(((:[0-9A-Fa-f]{1,4}){1,3})|((:[0-9A-Fa-f]{1,4})?:((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}))|:))|(([0-9A-Fa-f]{1,4}:){3}(((:[0-9A-Fa-f]{1,4}){1,4})|((:[0-9A-Fa-f]{1,4}){0,2}:((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}))|:))|(([0-9A-Fa-f]{1,4}:){2}(((:[0-9A-Fa-f]{1,4}){1,5})|((:[0-9A-Fa-f]{1,4}){0,3}:((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}))|:))|(([0-9A-Fa-f]{1,4}:){1}(((:[0-9A-Fa-f]{1,4}){1,6})|((:[0-9A-Fa-f]{1,4}){0,4}:((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}))|:))|(:(((:[0-9A-Fa-f]{1,4}){1,7})|((:[0-9A-Fa-f]{1,4}){0,5}:((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}))|:)))(%.+)?(\/([0-9]{1,2}|1[01][0-9]|12[0-8]))?$)`)
	if !re.Match([]byte(v)) {
		errs = append(errs, fmt.Errorf("invalid %s: %s", key, v))
	}
	return warns, errs
}

func validateIP(val interface{}, key string) (warns []string, errs []error) {
	v := val.(string)
	if !validateIPAddr(v) {
		errs = append(errs, fmt.Errorf("invalid %s: %s", key, v))
	}
	return warns, errs
}

func validateIPAddr(s string) bool {
	re := regexp.MustCompile(`(^(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)(\/([0-9]|[12]\d|3[0-2]))?$)|(^((([0-9A-Fa-f]{1,4}:){7}([0-9A-Fa-f]{1,4}|:))|(([0-9A-Fa-f]{1,4}:){6}(:[0-9A-Fa-f]{1,4}|((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3})|:))|(([0-9A-Fa-f]{1,4}:){5}(((:[0-9A-Fa-f]{1,4}){1,2})|:((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3})|:))|(([0-9A-Fa-f]{1,4}:){4}(((:[0-9A-Fa-f]{1,4}){1,3})|((:[0-9A-Fa-f]{1,4})?:((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}))|:))|(([0-9A-Fa-f]{1,4}:){3}(((:[0-9A-Fa-f]{1,4}){1,4})|((:[0-9A-Fa-f]{1,4}){0,2}:((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}))|:))|(([0-9A-Fa-f]{1,4}:){2}(((:[0-9A-Fa-f]{1,4}){1,5})|((:[0-9A-Fa-f]{1,4}){0,3}:((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}))|:))|(([0-9A-Fa-f]{1,4}:){1}(((:[0-9A-Fa-f]{1,4}){1,6})|((:[0-9A-Fa-f]{1,4}){0,4}:((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}))|:))|(:(((:[0-9A-Fa-f]{1,4}){1,7})|((:[0-9A-Fa-f]{1,4}){0,5}:((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}))|:)))(%.+)?(\/([0-9]|[1-5][0-9]|6[0-4]))?$)`)
	return re.Match([]byte(s))
}

func validateFQDN(s string) bool {
	re := regexp.MustCompile(`^(.{1,22}$)?(([a-z0-9-]{1,63}\.)?(xn--+)?[a-z0-9]+(-[a-z0-9]+)*\.)+[a-z]{2,63}$`)
	return re.Match([]byte(s))
}

func validateNTP(val interface{}, key string) (warns []string, errs []error) {
	v := val.(string)
	if !validateIPAddr(v) && !validateFQDN(v) {
		errs = append(errs, fmt.Errorf("invalid %s: %s", key, v))
	}
	return warns, errs
}

func validateTimeZone(val interface{}, key string) (warns []string, errs []error) {
	if val == nil {
		return warns, errs
	}
	v, ok := val.(string)
	if !ok {
		errs = append(errs, fmt.Errorf("invalid %s: expected string, got %T", key, val))
		return warns, errs
	}
	v = normalizeTimezoneString(v)
	if v == "" {
		return warns, errs
	}
	if !isValidTimeZone(v) {
		errs = append(errs, fmt.Errorf("invalid %s: %q", key, v))
	}
	return warns, errs
}

func isValidTimeZone(v string) bool {
	if v == "" || strings.EqualFold(v, "local") || strings.EqualFold(v, "factory") {
		return false
	}
	// Require every segment to start with an uppercase ASCII letter so relative
	// path segments (e.g. "./UTC") and lowercase initials accepted by
	// case-insensitive filesystems (e.g. macOS APFS) are rejected.
	for _, seg := range strings.Split(v, "/") {
		if seg == "" || seg[0] < 'A' || seg[0] > 'Z' {
			return false
		}
	}
	_, err := time.LoadLocation(v)
	return err == nil
}

func validatePort(val interface{}, key string) (warns []string, errs []error) {
	if _, err := valPort(val.(string)); err != nil && val.(string) != "" {
		errs = append(errs, fmt.Errorf(`Invalid value "%s". %s`, val.(string), err))
	}
	return warns, errs
}

func validatePortNumber(val interface{}, key string) (warns []string, errs []error) {
	v, ok := val.(int)
	if !ok {
		errs = append(errs, fmt.Errorf("%s should be a number", key))
		return warns, errs
	}
	if v != 0 && !(v >= 1 && v <= 65535) {
		errs = append(errs, fmt.Errorf("%s should be in range 1-65535", key))
	}
	return warns, errs
}

func valPort(port string) (int, error) {
	log.Println("[DEBUG] port", port)
	v, err := strconv.Atoi(port)
	if err != nil {
		return 0, fmt.Errorf(`Port should be a number`)
	} else if !(v >= 1 && v <= 65535) {
		return 0, fmt.Errorf("Port should be in range 1-65535")
	}
	return v, nil
}

func validateProtocol(val interface{}, key string) (warns []string, errs []error) {
	v := val.(string)
	if !(v == "any" || v == "tcp" || v == "udp") {
		errs = append(errs, fmt.Errorf("invalid protocol. Available values are (any, tcp, udp)"))
	}
	return warns, errs
}

// validateSyslogProtocol checks a syslog destination's protocol against the API enum.
func validateSyslogProtocol(val interface{}, key string) (warns []string, errs []error) {
	v := val.(string)
	if v != "TCP" && v != "UDP" {
		errs = append(errs, fmt.Errorf("invalid %s: %q. Available values are (TCP, UDP)", key, v))
	}
	return warns, errs
}

// validateSyslogSeverity checks a syslog destination's severity against the API enum.
func validateSyslogSeverity(val interface{}, key string) (warns []string, errs []error) {
	v := val.(string)
	if _, ok := validSyslogSeverities[v]; !ok {
		errs = append(errs, fmt.Errorf("invalid %s: %q. Available values are (Emergency, Alert, Critical, Error, Warning, Notice, Informational, Debug)", key, v))
	}
	return warns, errs
}

// validSyslogSeverities matches the Netris API / swagger enum for syslogDestinationItem.severity.
var validSyslogSeverities = map[string]struct{}{
	"Emergency":     {},
	"Alert":         {},
	"Critical":      {},
	"Error":         {},
	"Warning":       {},
	"Notice":        {},
	"Informational": {},
	"Debug":         {},
}

// validateAuthOrderMethod checks an aaa.authorder entry against the supported
// authentication backends.
func validateAuthOrderMethod(val interface{}, key string) (warns []string, errs []error) {
	v := val.(string)
	if v != "local" && v != "radius" {
		errs = append(errs, fmt.Errorf("invalid %s: %q. Authentication order may only contain: local, radius", key, v))
	}
	return warns, errs
}

// validateRadiusAuthType checks a RADIUS server's authtype against the API enum.
func validateRadiusAuthType(val interface{}, key string) (warns []string, errs []error) {
	v := val.(string)
	if _, ok := validRadiusAuthTypes[v]; !ok {
		errs = append(errs, fmt.Errorf("invalid %s: %q. Available values are (Default, CHAP, PAP, MSCHAPv2)", key, v))
	}
	return warns, errs
}

var validRadiusAuthTypes = map[string]struct{}{
	"Default":  {},
	"CHAP":     {},
	"PAP":      {},
	"MSCHAPv2": {},
}

// validateRadiusPriority checks a RADIUS server's priority against the widest
// range confirmed valid across supported platforms (Dell SONiC 1-64).
// Profiles attached exclusively to Cumulus switches must additionally stay
// within 1-8; that narrower, fleet-dependent bound cannot be enforced here
// and is left to the controller (R12).
func validateRadiusPriority(val interface{}, key string) (warns []string, errs []error) {
	v, ok := val.(int)
	if !ok {
		errs = append(errs, fmt.Errorf("%s should be a number", key))
		return warns, errs
	}
	if v < 1 || v > 64 {
		errs = append(errs, fmt.Errorf("%s should be in range 1-64", key))
	}
	return warns, errs
}

// validateRadiusSecret enforces the minimal length called out in the AAA/RADIUS
// HLD's validation table (R11: secret is required and non-empty).
func validateRadiusSecret(val interface{}, key string) (warns []string, errs []error) {
	v := val.(string)
	if len(v) < 8 {
		errs = append(errs, fmt.Errorf("%s must be at least 8 characters long", key))
	}
	return warns, errs
}

// validateLanzHighThreshold checks a LANZ high-threshold field (lanz.high_threshold
// / lanz.cpu_high_threshold) against the API's 8-16382 range. 0 means "omitted,
// use the platform default" and is always allowed.
func validateLanzHighThreshold(val interface{}, key string) (warns []string, errs []error) {
	v, ok := val.(int)
	if !ok {
		errs = append(errs, fmt.Errorf("%s should be a number", key))
		return warns, errs
	}
	if v != 0 && (v < 8 || v > 16382) {
		errs = append(errs, fmt.Errorf("%s should be 0 (platform default) or in range 8-16382", key))
	}
	return warns, errs
}

// validateLanzLowThreshold checks a LANZ low-threshold field (lanz.low_threshold
// / lanz.cpu_low_threshold) against the API's 1-16382 range. 0 means "omitted,
// use the platform default" and is always allowed.
func validateLanzLowThreshold(val interface{}, key string) (warns []string, errs []error) {
	v, ok := val.(int)
	if !ok {
		errs = append(errs, fmt.Errorf("%s should be a number", key))
		return warns, errs
	}
	if v != 0 && (v < 1 || v > 16382) {
		errs = append(errs, fmt.Errorf("%s should be 0 (platform default) or in range 1-16382", key))
	}
	return warns, errs
}

// validateLanzUpdateInterval checks lanz.update_interval against the API's
// 80-10000000 microsecond range. 0 means "omitted, use the platform default".
func validateLanzUpdateInterval(val interface{}, key string) (warns []string, errs []error) {
	v, ok := val.(int)
	if !ok {
		errs = append(errs, fmt.Errorf("%s should be a number", key))
		return warns, errs
	}
	if v != 0 && (v < 80 || v > 10000000) {
		errs = append(errs, fmt.Errorf("%s should be 0 (platform default) or in range 80-10000000", key))
	}
	return warns, errs
}

// validateLanzStreamingMaxClients checks lanz.streaming_max_clients against the
// API's 1-100 range. 0 means "omitted, use the platform default".
func validateLanzStreamingMaxClients(val interface{}, key string) (warns []string, errs []error) {
	v, ok := val.(int)
	if !ok {
		errs = append(errs, fmt.Errorf("%s should be a number", key))
		return warns, errs
	}
	if v != 0 && (v < 1 || v > 100) {
		errs = append(errs, fmt.Errorf("%s should be 0 (platform default) or in range 1-100", key))
	}
	return warns, errs
}

// validateLanzStreamingClientCIDR checks a lanz.streaming_allowed_clients entry.
// Unlike validateIPPrefix (used by snmpv2's ipv4_list, which allows a bare
// address), a bare IPv4 address with no /prefix is rejected here, matching
// this field's HLD spec and the profile's existing "Allow SSH from IPv4" style.
func validateLanzStreamingClientCIDR(val interface{}, key string) (warns []string, errs []error) {
	v := val.(string)
	re := regexp.MustCompile(`^(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\/([0-9]|[12][0-9]|3[0-2])$`)
	if !re.MatchString(v) {
		errs = append(errs, fmt.Errorf("invalid %s: %q must be a valid IPv4 CIDR subnet with an explicit prefix, e.g. 10.0.0.0/24", key, v))
	}
	return warns, errs
}

// validateRefArch checks gpuClusterProps.refArch against the API enum. An empty
// string is allowed (API may interpret it as unset; use "none" explicitly if
// you want the documented default).
func validateRefArch(val interface{}, key string) (warns []string, errs []error) {
	if val == nil {
		return warns, errs
	}
	v, ok := val.(string)
	if !ok {
		errs = append(errs, fmt.Errorf("invalid %s: expected string", key))
		return warns, errs
	}
	v = strings.TrimSpace(v)
	if v == "" {
		return warns, errs
	}
	if _, ok := validRefArchValues[v]; !ok {
		errs = append(errs, fmt.Errorf("invalid %s: %q is not a valid GPU reference architecture", key, v))
		str := []string{}
		for v := range validRefArchValues {
			str = append(str, v)
		}
		errs = append(errs, fmt.Errorf("allowed values: %v", strings.Join(str, ", ")))

	}
	return warns, errs
}

// validRefArchValues matches the Netris API / swagger enum for gpuClusterProps.refArch.
var validRefArchValues = map[string]struct{}{
	"none":                          {},
	"h100_h200_b200_spx_2_tier":     {},
	"h100_h200_b200_spx_3_tier":     {},
	"gb200_spx_2_tier":              {},
	"gb200_spx_3_tier":              {},
	"b300_spx_2_tier_single_plane":  {},
	"b300_spx_3_tier_single_plane":  {},
	"b300_spx_2_tier_dual_plane":    {},
	"b300_spx_3_tier_dual_plane":    {},
	"b300_spx_2_tier_quad_plane":    {},
	"b300_spx_3_tier_quad_plane":    {},
	"gb300_spx_2_tier_single_plane": {},
	"gb300_spx_3_tier_single_plane": {},
	"gb300_spx_2_tier_dual_plane":   {},
	"gb300_spx_3_tier_dual_plane":   {},
	"gb300_spx_2_tier_quad_plane":   {},
	"gb300_spx_3_tier_quad_plane":   {},
	"rtx_pro_6000":                  {},
}
