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

package allocation

import (
	"encoding/json"
	"fmt"
	"log"
	stdhttp "net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/netrisai/netriswebapi/http"
	"github.com/netrisai/netriswebapi/v2/types/ipam"
	v2vpc "github.com/netrisai/netriswebapi/v2/types/vpc"

	api "github.com/netrisai/netriswebapi/v2"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
)

func Resource() *schema.Resource {
	return &schema.Resource{
		Description: "Creates and manages Allocations",
		Schema: map[string]*schema.Schema{
			"name": {
				Type:        schema.TypeString,
				Required:    true,
				Description: "Unique name for current allocation.",
			},
			"prefix": {
				Required:    true,
				Type:        schema.TypeString,
				Description: "Unique prefix for allocation, must not overlap with other allocations.",
			},
			"tenantid": {
				Optional:    true,
				Type:        schema.TypeInt,
				Deprecated:  "Tenant is no longer used for allocations and this field has no effect. It will be removed in a future release.",
				Description: "Deprecated: no longer used. Kept for backward compatibility with existing configurations.",
			},
			"vpcid": {
				ForceNew:    true,
				Optional:    true,
				Computed:    true,
				Type:        schema.TypeInt,
				Description: "ID of VPC. If not specified, the allocation will be created in the VPC marked as a default.",
				DiffSuppressFunc: func(k, old, new string, d *schema.ResourceData) bool {
					return d.Id() != "" && new == "0"
				},
			},
		},
		Create: resourceCreate,
		Read:   resourceRead,
		Update: resourceUpdate,
		Delete: resourceDelete,
		Exists: resourceExists,
		Importer: &schema.ResourceImporter{
			State: resourceImport,
		},
	}
}

func DiffSuppress(k, old, new string, d *schema.ResourceData) bool {
	return true
}

func resourceCreate(d *schema.ResourceData, m interface{}) error {
	log.Println("[DEBUG] allocation resourceCreate")
	clientset := m.(*api.Clientset)

	name := d.Get("name").(string)
	prefix := d.Get("prefix").(string)
	vpcid := d.Get("vpcid").(int)

	allAdd := &ipam.Allocation{
		Name:   name,
		Prefix: prefix,
	}

	if vpcid > 0 {
		allAdd.Vpc = &ipam.IDName{ID: vpcid}
	}

	js, _ := json.Marshal(allAdd)
	log.Println("[DEBUG]", string(js))

	reply, err := clientset.IPAM().AddAllocation(allAdd)
	if err != nil {
		log.Println("[DEBUG]", err)
		return err
	}

	js, _ = json.Marshal(reply)
	log.Println("[DEBUG]", string(js))

	log.Println("[DEBUG]", string(reply.Data))

	idStruct := struct {
		ID int `json:"id"`
	}{}

	data, err := reply.Parse()
	if err != nil {
		log.Println("[DEBUG]", err)
		return err
	}

	err = http.Decode(data.Data, &idStruct)
	if err != nil {
		log.Println("[DEBUG]", err)
		return err
	}

	log.Println("[DEBUG] ID:", idStruct.ID)

	if reply.StatusCode != 200 {
		return fmt.Errorf(string(reply.Data))
	}

	d.SetId(strconv.Itoa(idStruct.ID))

	return nil
}

func resourceRead(d *schema.ResourceData, m interface{}) error {
	log.Println("[DEBUG] allocation resourceRead")
	clientset := m.(*api.Clientset)
	currentVpcId := d.Get("vpcid").(int)
	var ipams []*ipam.IPAM
	var err error
	if currentVpcId > 0 {
		ipams, err = clientset.IPAM().GetByVPC(currentVpcId)
	} else {
		ipams, err = clientset.IPAM().Get()
	}
	if err != nil {
		return err
	}
	id, _ := strconv.Atoi(d.Id())
	ipam := getByID(ipams, id)
	if ipam == nil {
		return nil
	}

	d.SetId(strconv.Itoa(ipam.ID))
	err = d.Set("name", ipam.Name)
	if err != nil {
		return err
	}
	err = d.Set("prefix", ipam.Prefix)
	if err != nil {
		return err
	}
	if currentVpcId > 0 && ipam.Vpc.ID > 0 {
		err = d.Set("vpcid", ipam.Vpc.ID)
		if err != nil {
			return err
		}
	}
	return nil
}

func resourceUpdate(d *schema.ResourceData, m interface{}) error {
	log.Println("[DEBUG] allocation resourceUpdate")
	clientset := m.(*api.Clientset)

	name := d.Get("name").(string)
	prefix := d.Get("prefix").(string)

	allUpdate := &ipam.Allocation{
		Name:   name,
		Prefix: prefix,
	}

	js, _ := json.Marshal(allUpdate)
	log.Println("[DEBUG]", string(js))
	id, _ := strconv.Atoi(d.Id())
	reply, err := clientset.IPAM().UpdateAllocation(id, allUpdate)
	if err != nil {
		log.Println("[DEBUG]", err)
		return err
	}

	js, _ = json.Marshal(reply)
	log.Println("[DEBUG]", string(js))

	log.Println("[DEBUG]", string(reply.Data))

	if reply.StatusCode != 200 {
		return fmt.Errorf(string(reply.Data))
	}

	return nil
}

func resourceDelete(d *schema.ResourceData, m interface{}) error {
	log.Println("[DEBUG] allocation resourceDelete")
	clientset := m.(*api.Clientset)
	id, _ := strconv.Atoi(d.Id())
	reply, err := clientset.IPAM().Delete("allocation", id)
	if err != nil {
		return err
	}

	if reply.StatusCode != 200 {
		return fmt.Errorf(string(reply.Data))
	}

	d.SetId("")
	return nil
}

func resourceExists(d *schema.ResourceData, m interface{}) (bool, error) {
	log.Println("[DEBUG] allocation resourceExists")
	clientset := m.(*api.Clientset)
	currentVpcId := d.Get("vpcid").(int)
	var ipams []*ipam.IPAM
	var err error
	if currentVpcId > 0 {
		ipams, err = clientset.IPAM().GetByVPC(currentVpcId)
	} else {
		ipams, err = clientset.IPAM().Get()
	}
	if err != nil {
		return false, err
	}
	id, _ := strconv.Atoi(d.Id())
	if ipam := getByID(ipams, id); ipam == nil {
		return false, nil
	}

	return true, nil
}

func resourceImport(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	log.Println("[DEBUG] allocation resourceImport")
	clientset := m.(*api.Clientset)

	rawID := d.Id()
	var found *ipam.IPAM

	// Support explicit "<vpcid>,<prefix>" import ID (IPv6-safe delimiter) to disambiguate
	// overlapping prefixes across VPCs without needing VPC list permission.
	if vpcPart, prefixPart, ok := strings.Cut(rawID, ","); ok {
		vpcID, err := strconv.Atoi(strings.TrimSpace(vpcPart))
		prefix := strings.TrimSpace(prefixPart)
		if err != nil || vpcID <= 0 || prefix == "" {
			return nil, fmt.Errorf("invalid allocation import ID %q: expected \"<prefix>\" or \"<vpcid>,<prefix>\"", rawID)
		}
		vpcIPAMs, err := listIPAMForImport(clientset, vpcID)
		if err != nil {
			return nil, err
		}
		seenIDs := make(map[int]bool)
		var matches []*ipam.IPAM
		for _, a := range getAllByPrefix(vpcIPAMs, prefix) {
			if a.Vpc.ID != vpcID {
				continue
			}
			if a.ID <= 0 {
				return nil, fmt.Errorf("invalid allocation ID %d returned for prefix %q in VPC %d", a.ID, prefix, vpcID)
			}
			if !seenIDs[a.ID] {
				seenIDs[a.ID] = true
				matches = append(matches, a)
			}
		}
		if len(matches) == 0 {
			return nil, fmt.Errorf("allocation '%s' not found in VPC %d", prefix, vpcID)
		}
		if len(matches) > 1 {
			ids := make([]int, 0, len(matches))
			for _, a := range matches {
				ids = append(ids, a.ID)
			}
			sort.Ints(ids)
			return nil, fmt.Errorf("multiple allocations found for prefix %q in VPC %d (IDs %v)", prefix, vpcID, ids)
		}
		found = matches[0]
	} else {
		prefix := rawID
		defaultIPAMs, err := listIPAMForImport(clientset, 0)
		if err != nil {
			return nil, err
		}
		seenVPCByID := make(map[int]int)
		var matches []*ipam.IPAM
		addMatches := func(list []*ipam.IPAM, expectedVPCID int) error {
			for _, a := range getAllByPrefix(list, prefix) {
				if a.ID <= 0 {
					return fmt.Errorf("invalid allocation ID %d returned for prefix %q", a.ID, prefix)
				}
				if a.Vpc.ID <= 0 {
					return fmt.Errorf("allocation ID %d for prefix %q is missing VPC ID", a.ID, prefix)
				}
				if expectedVPCID > 0 && a.Vpc.ID != expectedVPCID {
					continue
				}
				if prevVPCID, exists := seenVPCByID[a.ID]; exists {
					if prevVPCID != a.Vpc.ID {
						return fmt.Errorf("inconsistent VPC IDs (%d and %d) returned for allocation ID %d (%q)", prevVPCID, a.Vpc.ID, a.ID, prefix)
					}
					continue
				}
				seenVPCByID[a.ID] = a.Vpc.ID
				matches = append(matches, a)
			}
			return nil
		}
		if err := addMatches(defaultIPAMs, 0); err != nil {
			return nil, err
		}

		vpcs, err := listVPCsForImport(clientset, prefix)
		if err != nil {
			return nil, err
		}
		for _, v := range vpcs {
			if v.IsDefault {
				continue
			}
			vpcIPAMs, err := listIPAMForImport(clientset, v.ID)
			if err != nil {
				return nil, err
			}
			if err := addMatches(vpcIPAMs, v.ID); err != nil {
				return nil, err
			}
		}

		if len(matches) == 0 {
			return nil, fmt.Errorf("allocation '%s' not found", prefix)
		}
		if len(matches) > 1 {
			vpcIDs := make([]int, 0, len(matches))
			for _, a := range matches {
				vpcIDs = append(vpcIDs, a.Vpc.ID)
			}
			sort.Ints(vpcIDs)
			return nil, fmt.Errorf("multiple allocations found for prefix %q in VPCs %v; import using \"<vpcid>,%s\"", prefix, vpcIDs, prefix)
		}
		found = matches[0]
	}

	if found.ID <= 0 {
		return nil, fmt.Errorf("invalid allocation ID %d returned for import %q", found.ID, rawID)
	}

	d.SetId(strconv.Itoa(found.ID))
	if found.Vpc.ID > 0 {
		if err := d.Set("vpcid", found.Vpc.ID); err != nil {
			return nil, err
		}
	}

	return []*schema.ResourceData{d}, nil
}

func listVPCsForImport(clientset *api.Clientset, prefix string) ([]*v2vpc.VPC, error) {
	reply, err := clientset.Client.GetRequest(clientset.Client.URL.String() + "/api/v2/vpc")
	if err != nil {
		return nil, err
	}
	if reply.StatusCode == stdhttp.StatusUnauthorized || reply.StatusCode == stdhttp.StatusForbidden {
		return nil, fmt.Errorf("cannot list VPCs to check for allocation %q across non-default VPCs (HTTP %d); import using \"<vpcid>,%s\"", prefix, reply.StatusCode, prefix)
	}
	if reply.StatusCode != stdhttp.StatusOK {
		if msg := strings.TrimSpace(string(reply.Data)); msg != "" {
			return nil, fmt.Errorf("failed to list VPCs: %s", msg)
		}
		return nil, fmt.Errorf("failed to list VPCs: HTTP %d", reply.StatusCode)
	}
	res, err := reply.Parse()
	if err != nil {
		return nil, err
	}
	if res == nil || !res.IsSuccess {
		return nil, fmt.Errorf("failed to list VPCs: %s", strings.TrimSpace(string(reply.Data)))
	}
	if _, ok := res.Data.([]interface{}); !ok {
		return nil, fmt.Errorf("failed to list VPCs: unexpected response data")
	}
	var vpcs []*v2vpc.VPC
	if err := http.Decode(res.Data, &vpcs); err != nil {
		return nil, err
	}
	for _, v := range vpcs {
		if v == nil || v.ID <= 0 {
			return nil, fmt.Errorf("failed to list VPCs: response contains invalid VPC entry")
		}
	}
	return vpcs, nil
}

func listIPAMForImport(clientset *api.Clientset, vpcID int) ([]*ipam.IPAM, error) {
	address := clientset.Client.URL.String() + "/api/v2/ipam"
	if vpcID > 0 {
		address = fmt.Sprintf("%s?filterByVpc=%d", address, vpcID)
	}
	reply, err := clientset.Client.GetRequest(address)
	if err != nil {
		return nil, err
	}
	if reply.StatusCode != stdhttp.StatusOK {
		if msg := strings.TrimSpace(string(reply.Data)); msg != "" {
			return nil, fmt.Errorf("failed to list IPAM allocations: %s", msg)
		}
		return nil, fmt.Errorf("failed to list IPAM allocations: HTTP %d", reply.StatusCode)
	}
	res, err := reply.Parse()
	if err != nil {
		return nil, err
	}
	if res == nil || !res.IsSuccess {
		return nil, fmt.Errorf("failed to list IPAM allocations: %s", strings.TrimSpace(string(reply.Data)))
	}
	if _, ok := res.Data.([]interface{}); !ok {
		return nil, fmt.Errorf("failed to list IPAM allocations: unexpected response data")
	}
	var ipams []*ipam.IPAM
	if err := http.Decode(res.Data, &ipams); err != nil {
		return nil, err
	}
	if err := validateIPAMTree(ipams); err != nil {
		return nil, err
	}
	return ipams, nil
}

func validateIPAMTree(list []*ipam.IPAM) error {
	for _, s := range list {
		if s == nil {
			return fmt.Errorf("failed to list IPAM allocations: response contains null entry")
		}
		if len(s.Children) > 0 {
			if err := validateIPAMTree(s.Children); err != nil {
				return err
			}
		}
	}
	return nil
}

func getAllByPrefix(list []*ipam.IPAM, prefix string) []*ipam.IPAM {
	var out []*ipam.IPAM
	for _, s := range list {
		if s == nil {
			continue
		}
		if s.Prefix == prefix && s.Type == "allocation" {
			out = append(out, s)
		}
		if len(s.Children) > 0 {
			out = append(out, getAllByPrefix(s.Children, prefix)...)
		}
	}
	return out
}

func getByPrefix(list []*ipam.IPAM, prefix string) *ipam.IPAM {
	for _, s := range list {
		if s == nil {
			continue
		}
		if s.Prefix == prefix && s.Type == "allocation" {
			return s
		} else if len(s.Children) > 0 {
			if p := getByPrefix(s.Children, prefix); p != nil {
				return p
			}
		}
	}
	return nil
}

func getByID(list []*ipam.IPAM, id int) *ipam.IPAM {
	for _, s := range list {
		if s == nil {
			continue
		}
		if s.ID == id && s.Type == "allocation" {
			return s
		} else if len(s.Children) > 0 {
			if p := getByID(s.Children, id); p != nil {
				return p
			}
		}
	}
	return nil
}
