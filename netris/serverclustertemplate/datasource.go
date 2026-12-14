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

package serverclustertemplate

import (
	"encoding/json"
	"fmt"
	stdhttp "net/http"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
	"github.com/netrisai/netriswebapi/http"
	api "github.com/netrisai/netriswebapi/v2"
	v2address "github.com/netrisai/netriswebapi/http/addresses/v2"
	"github.com/netrisai/netriswebapi/v2/types/serverclustertemplate"
)

func DataResource() *schema.Resource {
	return &schema.Resource{
		Description: "Data Source: ServerClusterTemplate",
		Schema: map[string]*schema.Schema{
			"name": {
				Type:        schema.TypeString,
				Required:    true,
				Description: "User assigned name of ServerClusterTemplate.",
			},
			"vnets": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Server Cluster VNets Template.",
			},
		},
		Read: dataResourceRead,
	}
}

func listDataServerClusterTemplates(clientset *api.Clientset) ([]*serverclustertemplate.ServerClusterTemplate, error) {
	address := clientset.Client.URL.String() + v2address.ServerClusterTemplate
	reply, err := clientset.Client.GetRequest(address)
	if err != nil {
		return nil, err
	}
	if reply.StatusCode != stdhttp.StatusOK {
		if msg := strings.TrimSpace(string(reply.Data)); msg != "" {
			return nil, fmt.Errorf("failed to list server cluster templates: %s", msg)
		}
		return nil, fmt.Errorf("failed to list server cluster templates: HTTP %d", reply.StatusCode)
	}
	data, err := reply.Parse()
	if err != nil {
		return nil, err
	}
	if data == nil || !data.IsSuccess {
		return nil, fmt.Errorf("failed to list server cluster templates: %s", strings.TrimSpace(string(reply.Data)))
	}
	rawList, ok := data.Data.([]interface{})
	if !ok {
		return nil, fmt.Errorf("failed to list server cluster templates: unexpected response data")
	}
	for _, elem := range rawList {
		if elem == nil {
			return nil, fmt.Errorf("failed to list server cluster templates: response contains null entry")
		}
	}

	var items []*serverclustertemplate.ServerClusterTemplate
	if err := http.Decode(rawList, &items); err != nil {
		return nil, err
	}
	for _, item := range items {
		if item == nil || item.ID <= 0 {
			return nil, fmt.Errorf("failed to list server cluster templates: response contains invalid entry")
		}
	}
	return items, nil
}

func dataResourceRead(d *schema.ResourceData, m interface{}) error {
	clientset := m.(*api.Clientset)
	name := d.Get("name").(string)

	items, err := listDataServerClusterTemplates(clientset)
	if err != nil {
		return err
	}

	var found *serverclustertemplate.ServerClusterTemplate
	for _, item := range items {
		if item != nil && item.Name == name {
			found = item
			break
		}
	}

	if found == nil {
		return fmt.Errorf("server cluster template '%s' not found", name)
	}
	if found.ID <= 0 {
		return fmt.Errorf("server cluster template '%s' has invalid ID %d", name, found.ID)
	}

	netrisVNETs := make([]interface{}, 0, len(found.Vnets))
	for _, vnet := range found.Vnets {
		if vnetMap, ok := vnet.(map[string]interface{}); ok {
			copied := make(map[string]interface{}, len(vnetMap))
			for k, v := range vnetMap {
				if k == "id" {
					continue
				}
				copied[k] = v
			}
			netrisVNETs = append(netrisVNETs, copied)
		} else {
			netrisVNETs = append(netrisVNETs, vnet)
		}
	}

	jsonVNETs, err := json.Marshal(netrisVNETs)
	if err != nil {
		return err
	}

	d.SetId(strconv.Itoa(found.ID))
	if err := d.Set("name", found.Name); err != nil {
		return err
	}
	if err := d.Set("vnets", string(jsonVNETs)); err != nil {
		return err
	}

	return nil
}
