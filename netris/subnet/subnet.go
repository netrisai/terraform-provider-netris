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

package subnet

import (
	"encoding/json"
	"fmt"
	"log"
	stdhttp "net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/netrisai/netriswebapi/http"
	v2address "github.com/netrisai/netriswebapi/http/addresses/v2"
	"github.com/netrisai/netriswebapi/v2/types/ipam"

	api "github.com/netrisai/netriswebapi/v2"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
)

func Resource() *schema.Resource {
	return &schema.Resource{
		Description: "Creates and manages Subnet",
		Schema: map[string]*schema.Schema{
			"name": {
				Type:        schema.TypeString,
				Required:    true,
				Description: "Unique name for current subnet.",
			},
			"prefix": {
				ForceNew:    true,
				Required:    true,
				Type:        schema.TypeString,
				Description: "Unique prefix for subnet, must not overlap with other subnets.",
			},
			"tenantid": {
				Required:    true,
				Type:        schema.TypeInt,
				Description: "ID of tenant. Users of this tenant will be permitted to manage the subnet.",
			},
			"vpcid": {
				ForceNew:    true,
				Optional:    true,
				Computed:    true,
				Type:        schema.TypeInt,
				Description: "ID of VPC. If not specified, the subnet will be created in the VPC marked as a default.",
				DiffSuppressFunc: func(k, old, new string, d *schema.ResourceData) bool {
					return d.Id() != "" && new == "0"
				},
			},
			"purpose": {
				Required:    true,
				Type:        schema.TypeString,
				Description: "Describes which kind of service will be able to use this subnet. Possible values: `common`, `loopback`, `management`, `load-balancer`, `nat`, `inactive`",
			},
			"defaultgateway": {
				Optional:    true,
				Type:        schema.TypeString,
				Description: "Use when purpose is set to `management`.",
			},
			"siteids": {
				Optional:    true,
				Type:        schema.TypeList,
				Description: "List of sites IDs where this subnet is available.",
				Elem: &schema.Schema{
					Type: schema.TypeInt,
				},
			},
			"globalrouting": {
				Optional:    true,
				Type:        schema.TypeBool,
				Description: "Subnets with `Global Routing` enabled will be advertised from guest VPCs to the System VPC, and if the System VPC has upstream (Internet) connection such subnets will be advertised further upstream.",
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
	clientset := m.(*api.Clientset)

	name := d.Get("name").(string)
	prefix := d.Get("prefix").(string)
	purpose := d.Get("purpose").(string)
	defaultgw := ""
	sitesList := d.Get("siteids").([]interface{})
	vpcid := d.Get("vpcid").(int)
	sites := []ipam.IDName{}
	for _, s := range sitesList {
		sites = append(sites, ipam.IDName{ID: s.(int)})
	}
	globalRouting := d.Get("globalrouting").(bool)

	if purpose == "management" {
		defaultgw = d.Get("defaultgateway").(string)
	}

	subnetAdd := &ipam.Subnet{
		Name:           name,
		Prefix:         prefix,
		Tenant:         ipam.IDName{ID: d.Get("tenantid").(int)},
		Purpose:        purpose,
		Sites:          sites,
		DefaultGateway: defaultgw,
		Tags:           []string{},
		GlobalRouting:  &globalRouting,
	}

	if vpcid > 0 {
		subnetAdd.Vpc = &ipam.IDName{ID: vpcid}
	}

	js, _ := json.Marshal(subnetAdd)
	log.Println("[DEBUG]", string(js))

	reply, err := clientset.IPAM().AddSubnet(subnetAdd)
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

type subnetVPCMeta struct {
	ID  int `json:"id"`
	Vpc struct {
		IsSystem *bool `json:"isSystem"`
	} `json:"vpc"`
	Children []*subnetVPCMeta `json:"children"`
}

func getSubnetsWithVPCMeta(clientset *api.Clientset, vpcID int) ([]*ipam.IPAM, []*subnetVPCMeta, error) {
	address := clientset.Client.URL.String() + v2address.IPAMSubnets
	if vpcID > 0 {
		address += fmt.Sprintf("?filterByVpc=%d", vpcID)
	}
	res, err := clientset.Client.Get(address)
	if err != nil {
		return nil, nil, fmt.Errorf("{GetSubnets} %s", err)
	}
	var items []*ipam.IPAM
	if err := http.Decode(res.Data, &items); err != nil {
		return nil, nil, fmt.Errorf("{GetSubnets} %s", err)
	}
	var meta []*subnetVPCMeta
	_ = http.Decode(res.Data, &meta)
	return items, meta, nil
}

func findSubnetVPCIsSystem(list []*subnetVPCMeta, id int) *bool {
	for _, s := range list {
		if s.ID == id {
			return s.Vpc.IsSystem
		}
		if len(s.Children) > 0 {
			if found := findSubnetVPCIsSystem(s.Children, id); found != nil {
				return found
			}
		}
	}
	return nil
}

func resourceRead(d *schema.ResourceData, m interface{}) error {
	clientset := m.(*api.Clientset)

	currentVpcId := d.Get("vpcid").(int)
	ipams, meta, err := getSubnetsWithVPCMeta(clientset, currentVpcId)
	if err != nil {
		return err
	}
	id, _ := strconv.Atoi(d.Id())
	ipam := GetByID(ipams, id)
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
	err = d.Set("tenantid", ipam.Tenant.ID)
	if err != nil {
		return err
	}
	err = d.Set("purpose", ipam.Purpose)
	if err != nil {
		return err
	}
	err = d.Set("defaultgateway", ipam.DefaultGateway)
	if err != nil {
		return err
	}
	sites := []int{}
	for _, s := range ipam.Sites {
		sites = append(sites, s.ID)
	}
	err = d.Set("siteids", sites)
	if err != nil {
		return err
	}
	if currentVpcId > 0 && ipam.Vpc.ID > 0 {
		err = d.Set("vpcid", ipam.Vpc.ID)
		if err != nil {
			return err
		}
	}

	if ipam.GlobalRouting && !d.Get("globalrouting").(bool) {
		// System VPC subnets always have globalRouting forced true by the controller;
		// skip setting it when unconfigured so default-VPC subnets do not plan drift.
		var isSystem bool
		if ptr := findSubnetVPCIsSystem(meta, ipam.ID); ptr != nil {
			isSystem = *ptr
		} else {
			isSystem, err = isSystemVPCFallback(clientset, ipam.Vpc.ID, currentVpcId == 0)
			if err != nil {
				return err
			}
		}
		if !isSystem {
			err = d.Set("globalrouting", ipam.GlobalRouting)
			if err != nil {
				return err
			}
		}
	} else {
		err = d.Set("globalrouting", ipam.GlobalRouting)
		if err != nil {
			return err
		}
	}
	return nil
}

func isSystemVPCFallback(clientset *api.Clientset, vpcID int, defaultWhenDenied bool) (bool, error) {
	if vpcID <= 0 {
		return false, nil
	}
	reply, err := clientset.Client.GetRequest(fmt.Sprintf("%s/api/v2/vpc/%d", clientset.Client.URL.String(), vpcID))
	if err != nil {
		return false, err
	}
	// Tenant-scoped accounts may not have permission to read the VPC (403/404);
	// fall back cleanly instead of breaking subnet refresh.
	if reply.StatusCode == stdhttp.StatusNotFound || reply.StatusCode == stdhttp.StatusForbidden {
		return defaultWhenDenied, nil
	}
	if reply.StatusCode != stdhttp.StatusOK {
		return false, fmt.Errorf("failed to get VPC %d: %s", vpcID, string(reply.Data))
	}
	res, err := http.ParseAPIResponse(reply.Data)
	if err != nil {
		return false, err
	}
	if !res.IsSuccess {
		return false, fmt.Errorf("failed to get VPC %d: %s", vpcID, res.Message)
	}
	var v struct {
		IsSystem bool `json:"isSystem"`
	}
	if err := http.Decode(res.Data, &v); err != nil {
		return false, err
	}
	return v.IsSystem, nil
}

func resourceUpdate(d *schema.ResourceData, m interface{}) error {
	clientset := m.(*api.Clientset)

	name := d.Get("name").(string)
	prefix := d.Get("prefix").(string)
	purpose := d.Get("purpose").(string)
	defaultgw := ""
	sitesList := d.Get("siteids").([]interface{})
	sites := []ipam.IDName{}
	for _, s := range sitesList {
		sites = append(sites, ipam.IDName{ID: s.(int)})
	}

	globalRouting := d.Get("globalrouting").(bool)

	if purpose == "management" {
		defaultgw = d.Get("defaultgateway").(string)
	}

	subnetUpdate := &ipam.Subnet{
		Name:           name,
		Prefix:         prefix,
		Tenant:         ipam.IDName{ID: d.Get("tenantid").(int)},
		Purpose:        purpose,
		Sites:          sites,
		DefaultGateway: defaultgw,
		Tags:           []string{},
		GlobalRouting:  &globalRouting,
	}

	js, _ := json.Marshal(subnetUpdate)
	log.Println("[DEBUG]", string(js))

	id, _ := strconv.Atoi(d.Id())
	reply, err := clientset.IPAM().UpdateSubnet(id, subnetUpdate)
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
	clientset := m.(*api.Clientset)

	id, _ := strconv.Atoi(d.Id())
	reply, err := clientset.IPAM().Delete("subnet", id)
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
	clientset := m.(*api.Clientset)
	currentVpcId := d.Get("vpcid").(int)
	var ipams []*ipam.IPAM
	var err error
	if currentVpcId > 0 {
		ipams, err = clientset.IPAM().GetSubnetsByVPC(currentVpcId)
	} else {
		ipams, err = clientset.IPAM().GetSubnets()
	}

	if err != nil {
		return false, err
	}
	id, _ := strconv.Atoi(d.Id())
	if ipam := GetByID(ipams, id); ipam == nil {
		return false, nil
	}

	return true, nil
}

func resourceImport(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	clientset := m.(*api.Clientset)

	rawID := d.Id()
	var found *ipam.IPAM

	if vpcPart, prefixPart, ok := strings.Cut(rawID, ","); ok {
		vpcID, err := strconv.Atoi(strings.TrimSpace(vpcPart))
		prefix := strings.TrimSpace(prefixPart)
		if err != nil || vpcID <= 0 || prefix == "" {
			return nil, fmt.Errorf("invalid subnet import ID %q: expected \"<prefix>\" or \"<vpcid>,<prefix>\"", rawID)
		}
		ipams, err := listSubnetsForImport(clientset, vpcID)
		if err != nil {
			return nil, err
		}
		seenIDs := make(map[int]bool)
		var matches []*ipam.IPAM
		for _, s := range getAllByPrefix(ipams, prefix) {
			if s.Vpc.ID != vpcID {
				continue
			}
			if s.ID <= 0 {
				return nil, fmt.Errorf("invalid subnet ID %d returned for prefix %q in VPC %d", s.ID, prefix, vpcID)
			}
			if !seenIDs[s.ID] {
				seenIDs[s.ID] = true
				matches = append(matches, s)
			}
		}
		if len(matches) == 0 {
			return nil, fmt.Errorf("subnet '%s' not found in VPC %d", prefix, vpcID)
		}
		if len(matches) > 1 {
			ids := make([]int, 0, len(matches))
			for _, s := range matches {
				ids = append(ids, s.ID)
			}
			sort.Ints(ids)
			return nil, fmt.Errorf("multiple subnets found for prefix %q in VPC %d (IDs %v)", prefix, vpcID, ids)
		}
		found = matches[0]
	} else {
		prefix := rawID
		ipams, err := listSubnetsForImport(clientset, 0)
		if err != nil {
			return nil, err
		}
		seenVPCByID := make(map[int]int)
		var matches []*ipam.IPAM
		for _, s := range getAllByPrefix(ipams, prefix) {
			if s.ID <= 0 {
				return nil, fmt.Errorf("invalid subnet ID %d returned for prefix %q", s.ID, prefix)
			}
			if s.Vpc.ID <= 0 {
				return nil, fmt.Errorf("subnet ID %d for prefix %q is missing VPC ID", s.ID, prefix)
			}
			if prevVPCID, exists := seenVPCByID[s.ID]; exists {
				if prevVPCID != s.Vpc.ID {
					return nil, fmt.Errorf("inconsistent VPC IDs (%d and %d) returned for subnet ID %d (%q)", prevVPCID, s.Vpc.ID, s.ID, prefix)
				}
				continue
			}
			seenVPCByID[s.ID] = s.Vpc.ID
			matches = append(matches, s)
		}
		if len(matches) == 0 {
			return nil, fmt.Errorf("subnet '%s' not found", prefix)
		}
		if len(matches) > 1 {
			vpcIDs := make([]int, 0, len(matches))
			for _, s := range matches {
				vpcIDs = append(vpcIDs, s.Vpc.ID)
			}
			sort.Ints(vpcIDs)
			return nil, fmt.Errorf("multiple subnets found for prefix %q in VPCs %v; import using \"<vpcid>,%s\"", prefix, vpcIDs, prefix)
		}
		found = matches[0]
	}

	if found.ID <= 0 {
		return nil, fmt.Errorf("invalid subnet ID %d returned for import %q", found.ID, rawID)
	}

	d.SetId(strconv.Itoa(found.ID))
	if found.Vpc.ID > 0 {
		if err := d.Set("vpcid", found.Vpc.ID); err != nil {
			return nil, err
		}
	}

	return []*schema.ResourceData{d}, nil
}

func listSubnetsForImport(clientset *api.Clientset, vpcID int) ([]*ipam.IPAM, error) {
	address := clientset.Client.URL.String() + v2address.IPAMSubnets
	if vpcID > 0 {
		address = fmt.Sprintf("%s?filterByVpc=%d", address, vpcID)
	}
	reply, err := clientset.Client.GetRequest(address)
	if err != nil {
		return nil, err
	}
	if reply.StatusCode != stdhttp.StatusOK {
		if msg := strings.TrimSpace(string(reply.Data)); msg != "" {
			return nil, fmt.Errorf("failed to list IPAM subnets: %s", msg)
		}
		return nil, fmt.Errorf("failed to list IPAM subnets: HTTP %d", reply.StatusCode)
	}
	res, err := reply.Parse()
	if err != nil {
		return nil, err
	}
	if res == nil || !res.IsSuccess {
		return nil, fmt.Errorf("failed to list IPAM subnets: %s", strings.TrimSpace(string(reply.Data)))
	}
	if _, ok := res.Data.([]interface{}); !ok {
		return nil, fmt.Errorf("failed to list IPAM subnets: unexpected response data")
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
			return fmt.Errorf("failed to list IPAM subnets: response contains null entry")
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
		if s.Prefix == prefix && s.Type == "subnet" {
			out = append(out, s)
		}
		if len(s.Children) > 0 {
			out = append(out, getAllByPrefix(s.Children, prefix)...)
		}
	}
	return out
}

func GetByPrefix(list []*ipam.IPAM, prefix string) *ipam.IPAM {
	for _, s := range list {
		if s == nil {
			continue
		}
		if s.Prefix == prefix && s.Type == "subnet" {
			return s
		} else if len(s.Children) > 0 {
			if p := GetByPrefix(s.Children, prefix); p != nil {
				return p
			}
		}
	}
	return nil
}

func GetByID(list []*ipam.IPAM, id int) *ipam.IPAM {
	for _, s := range list {
		if s == nil {
			continue
		}
		if s.ID == id && s.Type == "subnet" {
			return s
		} else if len(s.Children) > 0 {
			if p := GetByID(s.Children, id); p != nil {
				return p
			}
		}
	}
	return nil
}
