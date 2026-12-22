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

package pgroup

import (
	"fmt"
	"regexp"
	"strings"
)

var groupPattern = regexp.MustCompile(`^([a-z0-9]+)(?:\.([a-z0-9]+))?:([a-z0-9-]+)$`)

func validateGroup(val interface{}, key string) (warns []string, errs []error) {
	for _, group := range strings.Split(val.(string), ",") {
		if err := checkGroup(strings.TrimSpace(group)); err != nil {
			errs = append(errs, fmt.Errorf("invalid %s: %w", key, err))
		}
	}
	return warns, errs
}

func checkGroup(group string) error {
	match := groupPattern.FindStringSubmatch(group)
	if match == nil {
		return fmt.Errorf("%q must have the format \"<key>:<action>\"", group)
	}

	key, subkey, action := match[1], match[2], match[3]
	if subkey == "" {
		subkey = "main"
	}

	section, ok := mappings.getMap()[key][subkey]
	if !ok {
		return fmt.Errorf("unknown key in %q", group)
	}

	if action == "view" || action == "edit" || (action == "external-acl" && section == "ACL") {
		return nil
	}
	return fmt.Errorf("unsupported action in %q", group)
}
