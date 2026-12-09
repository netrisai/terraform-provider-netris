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

package route

import (
	"encoding/json"
	"fmt"
	"log"
	"strconv"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
	"github.com/netrisai/netriswebapi/http"
	"github.com/netrisai/netriswebapi/v1/types/route"
	api "github.com/netrisai/netriswebapi/v2"
	"github.com/netrisai/terraform-provider-netris/netris/internal/create"
)

func Resource() *schema.Resource {
	return &schema.Resource{
		Description: "Creates and manages static routes",
		Schema: map[string]*schema.Schema{
			"description": {
				Type:        schema.TypeString,
				Optional:    true,
				Description: "Description of route",
			},
			"prefix": {
				Required:    true,
				Type:        schema.TypeString,
				Description: "Route destination to match",
			},
			"nexthop": {
				Required:    true,
				Type:        schema.TypeString,
				ForceNew:    true,
				Description: "Traffic destined to the Prefix will be routed towards the Next-Hop. Note that static routes will be injected only on units that have the Next-Hop as a connected network",
			},
			"siteid": {
				Required:    true,
				Type:        schema.TypeInt,
				Description: "The site ID where the current route belongs",
			},
			"vpcid": {
				ForceNew:    true,
				Optional:    true,
				Type:        schema.TypeInt,
				Description: "ID of VPC. If not specified, the route will be created in the VPC marked as a default.",
			},
			"state": {
				Default:     "enabled",
				Optional:    true,
				Type:        schema.TypeString,
				Description: "Administrative state of the route. Possible values: `enabled` or `disabled`. Default value is `enabled`",
			},
			"hwids": {
				Optional:    true,
				Type:        schema.TypeList,
				Description: "Hardware ID where to apply this route. It is typically used for Null routes. If not set, Netris will automatically decide where to apply",
				Elem: &schema.Schema{
					Type: schema.TypeInt,
				},
			},
		},
		Create: resourceCreate,
		Read:   resourceRead,
		Update: resourceUpdate,
		Delete: resourceDelete,
		Exists: resourceExists,
	}
}

func DiffSuppress(k, old, new string, d *schema.ResourceData) bool {
	return true
}

func resourceCreate(d *schema.ResourceData, m interface{}) error {
	clientset := m.(*api.Clientset)

	hwIds := []int{}
	hws := d.Get("hwids").([]interface{})
	vpcid := d.Get("vpcid").(int)

	for _, v := range hws {
		hwIds = append(hwIds, v.(int))
	}

	routeAdd := &route.RouteAdd{
		Description: d.Get("description").(string),
		Prefix:      d.Get("prefix").(string),
		NextHop:     d.Get("nexthop").(string),
		SiteID:      d.Get("siteid").(int),
		StateStatus: d.Get("state").(string),
		Switches:    hwIds,
	}

	if vpcid > 0 {
		routeAdd.Vpc = &route.IDName{ID: vpcid}
	}

	js, _ := json.Marshal(routeAdd)
	log.Println("[DEBUG]", string(js))

	id, err := create.Execute(create.Spec{
		ResourceType: "netris_route",
		Send: func() (http.HTTPReply, error) {
			return clientset.Route().Add(routeAdd)
		},
		ParseID: create.ParseNamedID("staticRouteID"),
		FindMatches: func() ([]int, error) {
			var (
				routes []*route.Route
				err    error
			)
			if vpcid > 0 {
				routes, err = clientset.Route().GetByVPC(vpcid)
			} else {
				routes, err = clientset.Route().Get()
			}
			if err != nil {
				return nil, err
			}
			var ids []int
			for _, r := range routes {
				if r.SiteID != routeAdd.SiteID ||
					!create.SameCIDR(fmt.Sprintf("%s/%d", r.Prefix, r.PrefixLength), routeAdd.Prefix) ||
					!create.SameIP(r.NextHop, routeAdd.NextHop) {
					continue
				}
				swIDs := make([]int, 0, len(r.FilteredSwitches))
				for _, s := range r.FilteredSwitches {
					swIDs = append(swIDs, s.ID)
				}
				if !create.SameIntSet(swIDs, hwIds) {
					continue
				}
				ids = append(ids, r.ID)
			}
			return ids, nil
		},
	})
	if err != nil {
		return err
	}

	d.SetId(strconv.Itoa(id))

	return nil
}

func resourceRead(d *schema.ResourceData, m interface{}) error {
	clientset := m.(*api.Clientset)

	id, _ := strconv.Atoi(d.Id())
	var routes []*route.Route
	var route *route.Route
	currentVpcId := d.Get("vpcid").(int)
	var err error
	if currentVpcId > 0 {
		routes, err = clientset.Route().GetByVPC(currentVpcId)
	} else {
		routes, err = clientset.Route().Get()
	}
	if err != nil {
		return err
	}
	for _, r := range routes {
		if r.ID == id {
			route = r
			break
		}
	}

	if route == nil {
		return fmt.Errorf("coudn't find route by id %d", id)
	}

	d.SetId(strconv.Itoa(route.ID))
	err = d.Set("description", route.Description)
	if err != nil {
		return err
	}
	err = d.Set("prefix", fmt.Sprintf("%s/%d", route.Prefix, route.PrefixLength))
	if err != nil {
		return err
	}
	err = d.Set("nexthop", route.NextHop)
	if err != nil {
		return err
	}
	err = d.Set("siteid", route.SiteID)
	if err != nil {
		return err
	}
	err = d.Set("state", route.State)
	if err != nil {
		return err
	}

	if currentVpcId > 0 {
		err = d.Set("vpcid", route.Vpc.ID)
		if err != nil {
			return err
		}
	}

	hwids := []int{}
	for _, s := range route.FilteredSwitches {
		hwids = append(hwids, s.ID)
	}
	err = d.Set("hwids", hwids)
	if err != nil {
		return err
	}

	return nil
}

func resourceUpdate(d *schema.ResourceData, m interface{}) error {
	clientset := m.(*api.Clientset)

	hwIds := []int{}
	hws := d.Get("hwids").([]interface{})
	for _, v := range hws {
		hwIds = append(hwIds, v.(int))
	}

	id, _ := strconv.Atoi(d.Id())
	routeAdd := &route.RouteAdd{
		RouteID:     id,
		Description: d.Get("description").(string),
		Prefix:      d.Get("prefix").(string),
		NextHop:     d.Get("nexthop").(string),
		SiteID:      d.Get("siteid").(int),
		StateStatus: d.Get("state").(string),
		Switches:    hwIds,
	}

	js, _ := json.Marshal(routeAdd)
	log.Println("[DEBUG]", string(js))

	reply, err := clientset.Route().Update(routeAdd)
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

	return nil
}

func resourceDelete(d *schema.ResourceData, m interface{}) error {
	clientset := m.(*api.Clientset)

	id, _ := strconv.Atoi(d.Id())
	reply, err := clientset.Route().Delete(id)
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
	id, _ := strconv.Atoi(d.Id())
	currentVpcId := d.Get("vpcid").(int)
	var routes []*route.Route
	var err error
	if currentVpcId > 0 {
		routes, err = clientset.Route().GetByVPC(currentVpcId)
	} else {
		routes, err = clientset.Route().Get()
	}
	if err != nil {
		return false, err
	}
	for _, r := range routes {
		if r.ID == id {
			return true, nil
		}
	}

	return false, nil
}
