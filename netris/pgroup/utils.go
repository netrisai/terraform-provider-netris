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

package pgroup

import (
	"fmt"
	"regexp"
	"strings"
)

var groupEntryRegex = regexp.MustCompile(`^(?P<key>[a-z0-9]+)(?:\.(?P<subkey>[a-z0-9]+))?:(?P<val>[a-z0-9-]+)$`)

func validateGroup(val interface{}, key string) (warns []string, errs []error) {
	raw := val.(string)
	parts := strings.Split(raw, ",")
	for _, part := range parts {
		entry := strings.TrimSpace(part)
		match := groupEntryRegex.FindStringSubmatch(entry)
		if match == nil {
			errs = append(errs, fmt.Errorf("%s: invalid permission group entry %q", key, entry))
			continue
		}

		groupKey := match[1]
		subkey := match[2]
		explicitMain := subkey == "main"
		if subkey == "" {
			subkey = "main"
		}
		action := match[3]

		// Keep backward compatibility with legacy docs example key "net.inventoryprofiles".
		if groupKey == "net" && subkey == "inventoryprofiles" {
			switch action {
			case "view", "edit":
				warns = append(warns, fmt.Sprintf("%s: %q is deprecated and has no separate controller section; use \"net.inventory:%s\" instead", key, entry, action))
			default:
				errs = append(errs, fmt.Errorf("%s: invalid permission action %q in %q", key, action, entry))
			}
			continue
		}

		subMap, ok := mappings.getMap()[groupKey]
		if !ok {
			errs = append(errs, fmt.Errorf("%s: unknown permission group %q", key, entry))
			continue
		}
		if _, ok := subMap[subkey]; !ok {
			errs = append(errs, fmt.Errorf("%s: unknown permission group %q", key, entry))
			continue
		}

		switch action {
		case "view", "edit":
			if explicitMain {
				warns = append(warns, fmt.Sprintf("%s: %q is deprecated; use \"%s:%s\" instead", key, entry, groupKey, action))
			}
		case "external-acl":
			if groupKey != "services" || subkey != "acl" {
				errs = append(errs, fmt.Errorf("%s: action %q is only valid for services.acl, got %q", key, action, entry))
			}
		default:
			errs = append(errs, fmt.Errorf("%s: invalid permission action %q in %q", key, action, entry))
		}
	}

	return warns, errs
}

func parseGroups(s string) map[string]map[string][]string {
	rg := regexp.MustCompile(`(?P<key>[a-z0-9]+)\.?(?P<subkey>[a-z0-9]*):(?P<val>[a-z0-9-]+)`)
	sub := rg.SubexpNames()
	valueMatch := rg.FindAllStringSubmatch(s, -1)

	m := make(map[string]map[string][]string)

	for _, v := range valueMatch {
		a := regParser(v, sub)
		key := a["key"]
		subkey := a["subkey"]
		if subkey == "" {
			subkey = "main"
		}
		val := a["val"]

		if _, ok := m[key]; ok {
			m[key][subkey] = append(m[key][subkey], val)
		} else {
			m[key] = make(map[string][]string)
			m[key][subkey] = append(m[key][subkey], val)
		}
	}
	return m
}

func makeExceptionList(groupParameters map[string]map[string][]string, mappings map[string]map[string]string) (exceptHidden, exceptReadOnly map[string]int) {
	exceptHidden = make(map[string]int)
	exceptReadOnly = make(map[string]int)
	for key, keys := range groupParameters {
		subMap, ok := mappings[key]
		if !ok {
			continue
		}
		for subkey, subkeys := range keys {
			for _, val := range subkeys {
				if subkey == "main" {
					if val == "view" {
						for s := range subMap {
							exceptHidden[subMap[s]] = 1
						}
					} else if val == "edit" {
						for s := range subMap {
							exceptHidden[subMap[s]] = 1
							exceptReadOnly[subMap[s]] = 1
						}
					}
				} else {
					sec, ok := subMap[subkey]
					if !ok {
						continue
					}
					if val == "view" {
						exceptHidden[sec] = 1
						exceptHidden[subMap["main"]] = 1
					} else if val == "edit" {
						exceptHidden[sec] = 1
						exceptHidden[subMap["main"]] = 1
						exceptReadOnly[sec] = 1
						exceptReadOnly[subMap["main"]] = 1
					}
				}
			}
		}
	}
	return exceptHidden, exceptReadOnly
}

func makePermLists(exceptHidden, exceptReadOnly map[string]int, sections []string) (hiddenList, readOnlyList []string) {
	hiddenList = []string{}
	readOnlyList = []string{}
	for _, name := range sections {
		if _, ok := exceptHidden[name]; !ok {
			hiddenList = append(hiddenList, name)
		}
		if _, ok := exceptReadOnly[name]; !ok {
			readOnlyList = append(readOnlyList, name)
		}
	}

	return hiddenList, readOnlyList
}

func regParser(valueMatch []string, subexpNames []string) map[string]string {
	result := make(map[string]string)
	if len(subexpNames) == len(valueMatch) {
		for i, name := range subexpNames {
			if name != "" {
				result[name] = valueMatch[i]
			}
		}
	}
	return result
}
