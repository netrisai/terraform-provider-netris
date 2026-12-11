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

package bgp

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	stdhttp "net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
	"github.com/netrisai/netriswebapi/http"
	"github.com/netrisai/netriswebapi/v2/types/bgp"
	v2vpc "github.com/netrisai/netriswebapi/v2/types/vpc"
	"github.com/netrisai/terraform-provider-netris/netris/internal/create"

	api "github.com/netrisai/netriswebapi/v2"
)

func Resource() *schema.Resource {
	return &schema.Resource{
		Description: "Creates and manages BGPs",
		Schema: map[string]*schema.Schema{
			"name": {
				Type:        schema.TypeString,
				Required:    true,
				Description: "User assigned name of BGP session.",
			},
			"bfd": {
				Optional:     true,
				Default:      "disabled",
				ValidateFunc: validateState,
				Type:         schema.TypeString,
				Description:  "Valid value is `enabled` or `disabled`. Default value is `disabled`.",
			},
			"siteid": {
				Required:    true,
				Type:        schema.TypeInt,
				Description: "Site (data center) ID where this BGP session should be terminated on.",
			},
			"hardware": {
				Optional:    true,
				Type:        schema.TypeString,
				Description: "Defines hardware for Layer-3 and BGP session termination. Valid value is hardware name or `auto` when BGP is terminated on VNet. Default value is `auto`.",
			},
			"neighboras": {
				Optional:    true,
				Type:        schema.TypeInt,
				Description: "BGP neighbor AS number.",
			},
			"portid": {
				Optional:    true,
				Type:        schema.TypeInt,
				Description: "Port ID where BGP neighbor cable is connected. Can't be used together `vnetid`.",
			},
			"vnetid": {
				Optional:    true,
				Type:        schema.TypeInt,
				Description: "Existing VNet service ID to terminate E-BGP on. Can't be used together `portid`.",
			},
			"vlanid": {
				Optional: true,
				Computed: true,
				DiffSuppressFunc: func(k, old, new string, d *schema.ResourceData) bool {
					if new != "0" {
						return false
					}
					if d.Get("portid").(int) == 0 && d.Get("vnetid").(int) > 0 {
						return old != "" && old != "0"
					}
					return d.Get("untagged").(bool) && old == "1"
				},
				Type:        schema.TypeInt,
				Description: "VLAN ID for tagging BGP neighbor facing ethernet frames. Valid values should be in range 2-4094.",
			},
			"localip": {
				ValidateFunc: validateIPPrefix,
				Required:     true,
				Type:         schema.TypeString,
				Description:  "BGP session local IP. Example `10.0.1.1/24`.",
			},
			"remoteip": {
				ValidateFunc: validateIPPrefix,
				Required:     true,
				Type:         schema.TypeString,
				Description:  "BGP session remote IP. Example `10.0.1.2/24`.",
			},
			"removeprivateas": {
				Optional:     true,
				Default:      "enabled",
				ValidateFunc: validateState,
				Type:         schema.TypeString,
				Description:  "When Enabled, Netris will remove all private ASNs from the AS path when advertising routes to a BGP neighbor. Valid value is `enabled` or `disabled`. Default value is `enabled`.",
			},
			"description": {
				Optional:    true,
				Type:        schema.TypeString,
				Description: "BGP session description",
			},
			"localasn": {
				Optional:    true,
				Type:        schema.TypeString,
				Description: "Local Autonomous System Number for the BGP speaker",
				Default:     "public-as",
				DiffSuppressFunc: func(k, old, new string, d *schema.ResourceData) bool {
					return old == "public-as" && new == ""
				},
			},
			"state": {
				Optional:     true,
				Default:      "enabled",
				ValidateFunc: validateState,
				Type:         schema.TypeString,
				Description:  "Valid value is `enabled` or `disabled`; enabled - initiating and waiting for BGP connections, disabled - disable Layer-2 tunnel and Layer-3 address. Default value is `enabled`.",
			},
			"multihop": {
				Optional:    true,
				Type:        schema.TypeMap,
				Description: "Multihop BGP session configurations.",
				Elem: &schema.Schema{
					Type:         schema.TypeString,
					Optional:     true,
					ValidateFunc: validateMultihop,
				},
			},
			"hellotimer": {
				Type:        schema.TypeInt,
				Optional:    true,
				Description: "Hello timer is the frequency (seconds) of sending `Hello` messages. Default value is `3`.",
				Default:     3,
			},
			"holdtimer": {
				Type:        schema.TypeInt,
				Optional:    true,
				Description: "Hold timer is the amount of time in seconds to keep BGP session up after the last received `Hello` message. This value must be at least 3 times bigger than `Hello` timer. Default value is `10`.",
				Default:     10,
			},
			"connecttimer": {
				Type:        schema.TypeInt,
				Optional:    true,
				Description: "Connect timer is the amount of time in seconds which BGP waits between connection attempts to a neighbor. Default value is `10`.",
				Default:     10,
			},
			"bgppassword": {
				Optional:    true,
				Type:        schema.TypeString,
				Description: "BGP session password",
			},
			"allowasin": {
				Optional:    true,
				Type:        schema.TypeInt,
				Description: "Optionally allow number of occurrences of the own AS number in received prefix AS-path. Default value is `0`.",
			},
			"defaultoriginate": {
				Computed:    true,
				Optional:    true,
				Type:        schema.TypeBool,
				Description: "Originate default route to current neighbor. Default value is `false`.",
			},
			"prefixinboundmax": {
				Computed:    true,
				Optional:    true,
				Type:        schema.TypeString,
				Description: "BGP session will be interrupted if neighbor advertises more prefixes than defined. Equal to `1000` if BGP session is terminated on hardware type of switch.",
			},
			"inboundroutemap": {
				Optional:    true,
				Type:        schema.TypeInt,
				Description: "Reference to route-map resource. Valid value is route-map name.",
			},
			"outboundroutemap": {
				Optional:    true,
				Type:        schema.TypeInt,
				Description: "Reference to route-map resource. Valid value is route-map name.",
			},
			"localpreference": {
				Computed:    true,
				Optional:    true,
				Type:        schema.TypeInt,
				Description: "BGP session local preference. Default value is `100`.",
			},
			"weight": {
				Computed:    true,
				Optional:    true,
				Type:        schema.TypeInt,
				Description: "BGP session weight. Default value is `0`.",
			},
			"prependinbound": {
				Computed:    true,
				Optional:    true,
				Type:        schema.TypeInt,
				Description: "Number of times to prepend self AS to as-path of received prefix advertisements. Default value is `0`.",
			},
			"prependoutbound": {
				Computed:    true,
				Optional:    true,
				Type:        schema.TypeInt,
				Description: "Number of times to prepend self AS to as-path being advertised to neighbors. Default value is `0`.",
			},
			"prefixlistinbound": {
				Computed:    true,
				Optional:    true,
				Type:        schema.TypeList,
				Description: "List of inbound prefix list. Example `[\"deny 127.0.0.0/8 le 32\", \"permit 0.0.0.0/0 le 24\"]`.",
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			"prefixlistoutbound": {
				Computed:    true,
				Optional:    true,
				Type:        schema.TypeList,
				Description: "List of outbound prefix list, if not defined autogenerated prefix list will apply which will permit defined allocations and assignments, and will deny all private addresses. Example `[\"permit 192.0.2.0/24 le 26\"]`.",
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			"sendbgpcommunity": {
				Computed:    true,
				Optional:    true,
				Type:        schema.TypeList,
				Description: "Send BGP Community Unconditionally advertise defined list of BGP communities towards BGP neighbor. Format: AA:NN Community number in AA:NN format (where AA and NN are (0-65535)) or local-AS. Example `[\"65501:777\"]`.",
				Elem: &schema.Schema{
					Type: schema.TypeString,
				},
			},
			"vpcid": {
				ForceNew: true,
				Optional: true,
				Computed: true,
				DiffSuppressFunc: func(k, old, new string, d *schema.ResourceData) bool {
					return old != "" && old != "0" && new == "0"
				},
				Type:        schema.TypeInt,
				Description: "ID of VPC. If not specified, the BGP will be created in the VPC marked as a default.",
			},
			"untagged": {
				Optional:    true,
				Type:        schema.TypeBool,
				Description: "Untag ethernet frames on BGP neighbor facing ethernet.",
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

	var (
		state     = "enabled"
		ipVersion = "ipv6"
		hwID      = 0
		portID    = 0
		vnetID    = 0
	)

	untagged := d.Get("untagged").(bool)

	originate := "disabled"
	localPreference := 100

	siteID := d.Get("siteid").(int)
	vpcid := d.Get("vpcid").(int)
	vlanID := d.Get("vlanid").(int)

	if d.Get("defaultoriginate").(bool) {
		originate = "enabled"
	}

	hardware := d.Get("hardware").(string)

	inventory, err := clientset.Inventory().Get()
	if err != nil {
		return err
	}

	for _, hw := range inventory {
		if hw.Name == hardware && hardware != "auto" {
			hwID = hw.ID
		}
	}

	localPreferenceTmp := d.Get("localpreference").(int)
	if localPreferenceTmp > 0 {
		localPreference = localPreferenceTmp
	}

	if d.Get("state").(string) != "" {
		state = d.Get("state").(string)
	}

	if v := d.Get("portid").(int); v > 0 {
		portID = v
	} else if v := d.Get("vnetid").(int); v > 0 {
		vnetID = v
		vlanID = 0
	}

	localIPString := d.Get("localip").(string)

	localIP, cidr, err := net.ParseCIDR(localIPString)
	if err != nil {
		return err
	}
	remoteIP, _, err := net.ParseCIDR(d.Get("remoteip").(string))
	if err != nil {
		return err
	}
	prefixLength, _ := cidr.Mask.Size()
	if localIP.To4() != nil {
		ipVersion = "ipv4"
	}

	multihopNeighborAddress := ""
	multihopUpdateSource := ""
	multihopHop := 0

	multihopMap := d.Get("multihop").(map[string]interface{})
	if v, ok := multihopMap["neighboraddress"]; ok {
		multihopNeighborAddress = v.(string)
	}
	if v, ok := multihopMap["updatesource"]; ok {
		multihopUpdateSource = v.(string)
	}
	if v, ok := multihopMap["hops"]; ok {
		multihopHop, _ = strconv.Atoi(v.(string))
	}

	prefixListInboundArr := []string{}
	for _, pr := range d.Get("prefixlistinbound").([]interface{}) {
		prefixListInboundArr = append(prefixListInboundArr, pr.(string))
	}

	prefixListOutbound := []string{}
	for _, pr := range d.Get("prefixlistoutbound").([]interface{}) {
		prefixListOutbound = append(prefixListOutbound, pr.(string))
	}

	communityArr := []string{}
	for _, pr := range d.Get("sendbgpcommunity").([]interface{}) {
		communityArr = append(communityArr, pr.(string))
	}

	var vnetIDNone interface{} = vnetID
	if vnetID == 0 {
		vnetIDNone = "none"
	}

	var hwIDNone interface{} = hwID
	if hwID == 0 {
		hwIDNone = "auto"
	}

	bgpTimers := bgp.Timers{
		Hello:   d.Get("hellotimer").(int),
		Hold:    d.Get("holdtimer").(int),
		Connect: d.Get("connecttimer").(int),
	}

	localAsn := d.Get("localasn").(string)
	if localAsn == "" {
		localAsn = "public-as"
	}

	bgpAdd := &bgp.EBGPAdd{
		Name:               d.Get("name").(string),
		Site:               bgp.IDName{ID: siteID},
		Vlan:               vlanID,
		AllowAsIn:          d.Get("allowasin").(int),
		BgpPassword:        d.Get("bgppassword").(string),
		Bfd:                d.Get("bfd").(string),
		BgpCommunity:       strings.Join(communityArr, "\n"),
		Description:        d.Get("description").(string),
		LocalAsn:           localAsn,
		IPFamily:           ipVersion,
		LocalIP:            localIP.String(),
		RemoteIP:           remoteIP.String(),
		RemovePrivateAs:    d.Get("removeprivateas").(string),
		LocalPreference:    localPreference,
		Multihop:           multihopHop,
		NeighborAddress:    multihopNeighborAddress,
		UpdateSource:       multihopUpdateSource,
		NeighborAS:         d.Get("neighboras").(int),
		PrefixLength:       prefixLength,
		DefaultOriginate:   originate,
		PrefixInboundMax:   d.Get("prefixinboundmax").(string),
		PrefixListInbound:  strings.Join(prefixListInboundArr, "\n"),
		PrefixListOutbound: strings.Join(prefixListOutbound, "\n"),
		PrependInbound:     d.Get("prependinbound").(int),
		PrependOutbound:    d.Get("prependoutbound").(int),
		Hardware:           bgp.IDNone{ID: hwIDNone},
		Vnet:               bgp.IDNone{ID: vnetIDNone},
		Port:               bgp.IDName{ID: portID},
		State:              state,
		Weight:             d.Get("weight").(int),
		Tags:               []string{},
		Untagged:           untagged,
		Timers:             bgpTimers,
	}

	if vpcid > 0 {
		bgpAdd.Vpc = &bgp.IDName{ID: vpcid}
	}

	iRouteMap := d.Get("inboundroutemap").(int)
	oRouteMap := d.Get("outboundroutemap").(int)
	if iRouteMap > 0 {
		bgpAdd.InboundRouteMap = &iRouteMap
	}

	if oRouteMap > 0 {
		bgpAdd.OutboundRouteMap = &oRouteMap
	}

	js, _ := json.Marshal(bgpAdd)
	log.Println("[DEBUG] bgpAdd", string(js))

	id, err := create.Execute(create.Spec{
		ResourceType: "netris_bgp",
		Send: func() (http.HTTPReply, error) {
			return clientset.BGP().Add(bgpAdd)
		},
		ParseID: create.ParseObjectID,
		FindMatches: func() ([]int, error) {
			var (
				bgps []*bgp.EBGP
				err  error
			)
			if vpcid > 0 {
				bgps, err = clientset.BGP().GetByVpc(vpcid)
			} else {
				bgps, err = clientset.BGP().Get()
			}
			if err != nil {
				return nil, err
			}
			var ids []int
			for _, b := range bgps {
				if b.Name == bgpAdd.Name && b.SiteID == siteID &&
					create.SameIP(b.LocalIP, bgpAdd.LocalIP) &&
					create.SameIP(b.RemoteIP, bgpAdd.RemoteIP) {
					ids = append(ids, b.ID)
				}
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
	currentVpcId := d.Get("vpcid").(int)
	var bgps []*bgp.EBGP
	var bgp *bgp.EBGP
	var err error
	if currentVpcId > 0 {
		bgps, err = clientset.BGP().GetByVpc(currentVpcId)
	} else {
		bgps, err = clientset.BGP().Get()
	}
	if err != nil {
		return err
	}
	id, _ := strconv.Atoi(d.Id())
	for _, b := range bgps {
		if b.ID == id {
			bgp = b
			break
		}
	}

	if bgp == nil {
		d.SetId("")
		return nil
	}

	d.SetId(strconv.Itoa(bgp.ID))
	err = d.Set("name", bgp.Name)
	if err != nil {
		return err
	}
	err = d.Set("siteid", bgp.SiteID)
	if err != nil {
		return err
	}
	err = d.Set("hardware", bgp.TermSwName)
	if err != nil {
		return err
	}
	err = d.Set("neighboras", bgp.NeighborAs)
	if err != nil {
		return err
	}

	if a, ok := bgp.Vnet.ID.(float64); ok {
		err := d.Set("vnetid", int(a))
		if err != nil {
			return err
		}
		err = d.Set("vlanid", 0)
		if err != nil {
			return err
		}
	} else {
		err := d.Set("portid", bgp.Port.ID)
		if err != nil {
			return err
		}
		err = d.Set("vlanid", bgp.Vlan)
		if err != nil {
			return err
		}
	}

	err = d.Set("untagged", bgp.Untagged)
	if err != nil {
		return err
	}

	err = d.Set("bfd", bgp.Bfd)
	if err != nil {
		return err
	}

	err = d.Set("localip", fmt.Sprintf("%s/%d", bgp.LocalIP, bgp.PrefixLength))
	if err != nil {
		return err
	}
	err = d.Set("remoteip", fmt.Sprintf("%s/%d", bgp.RemoteIP, bgp.PrefixLength))
	if err != nil {
		return err
	}

	err = d.Set("removeprivateas", bgp.RemovePrivateAs)
	if err != nil {
		return err
	}

	err = d.Set("description", bgp.Description)
	if err != nil {
		return err
	}
	localAsn := bgp.LocalAsn
	if localAsn == "" {
		localAsn = "public-as"
	}
	err = d.Set("localasn", localAsn)
	if err != nil {
		return err
	}
	err = d.Set("state", bgp.Status)
	if err != nil {
		return err
	}

	multihop := make(map[string]interface{})
	if bgp.Multihop > 0 {
		multihop["neighboraddress"] = bgp.NeighborAddress
		multihop["updatesource"] = bgp.UpdateSource
		multihop["hops"] = strconv.Itoa(bgp.Multihop)
		err = d.Set("multihop", multihop)
		if err != nil {
			return err
		}
	}

	err = d.Set("hellotimer", bgp.Timers.Hello)
	if err != nil {
		return err
	}

	err = d.Set("holdtimer", bgp.Timers.Hold)
	if err != nil {
		return err
	}

	err = d.Set("connecttimer", bgp.Timers.Connect)
	if err != nil {
		return err
	}

	err = d.Set("bgppassword", bgp.BgpPassword)
	if err != nil {
		return err
	}

	err = d.Set("allowasin", bgp.AllowasIn)
	if err != nil {
		return err
	}

	var defaultOriginate bool
	if bgp.DefaultOriginate == "enabled" {
		defaultOriginate = true
	}
	err = d.Set("defaultoriginate", defaultOriginate)
	if err != nil {
		return err
	}
	err = d.Set("prefixinboundmax", strconv.Itoa(bgp.PrefixLimit))
	if err != nil {
		return err
	}
	err = d.Set("inboundroutemap", bgp.InboundRouteMap)
	if err != nil {
		return err
	}

	err = d.Set("outboundroutemap", bgp.OutboundRouteMap)
	if err != nil {
		return err
	}

	err = d.Set("localpreference", bgp.LocalPreference)
	if err != nil {
		return err
	}
	err = d.Set("weight", bgp.Weight)
	if err != nil {
		return err
	}
	err = d.Set("prependinbound", bgp.PrependInbound)
	if err != nil {
		return err
	}
	err = d.Set("prependoutbound", bgp.PrependOutbound)
	if err != nil {
		return err
	}

	err = d.Set("prefixlistinbound", strings.Split(bgp.PrefixListInbound, "\n"))
	if err != nil {
		return err
	}
	err = d.Set("prefixlistoutbound", strings.Split(bgp.PrefixListOutbound, "\n"))
	if err != nil {
		return err
	}
	err = d.Set("sendbgpcommunity", strings.Split(bgp.Community, ","))
	if err != nil {
		return err
	}

	if bgp.Vpc.ID > 0 {
		err = d.Set("vpcid", bgp.Vpc.ID)
		if err != nil {
			return err
		}
	}

	return nil
}

func resourceUpdate(d *schema.ResourceData, m interface{}) error {
	clientset := m.(*api.Clientset)

	var (
		state     = "enabled"
		ipVersion = "ipv6"
		hwID      = 0
		portID    = 0
		vnetID    = 0
	)

	untagged := d.Get("untagged").(bool)

	originate := "disabled"
	localPreference := 100

	siteID := d.Get("siteid").(int)

	if d.Get("defaultoriginate").(bool) {
		originate = "enabled"
	}

	hardware := d.Get("hardware").(string)

	inventory, err := clientset.Inventory().Get()
	if err != nil {
		return err
	}

	for _, hw := range inventory {
		if hw.Name == hardware && hardware != "auto" {
			hwID = hw.ID
		}
	}

	vlanID := d.Get("vlanid").(int)

	localPreferenceTmp := d.Get("localpreference").(int)
	if localPreferenceTmp > 0 {
		localPreference = localPreferenceTmp
	}

	if d.Get("state").(string) != "" {
		state = d.Get("state").(string)
	}

	if v := d.Get("portid").(int); v > 0 {
		portID = v
	} else if v := d.Get("vnetid").(int); v > 0 {
		vnetID = v
		vlanID = 0
	}

	localIPString := d.Get("localip").(string)

	localIP, cidr, err := net.ParseCIDR(localIPString)
	if err != nil {
		return err
	}
	remoteIP, _, err := net.ParseCIDR(d.Get("remoteip").(string))
	if err != nil {
		return err
	}
	prefixLength, _ := cidr.Mask.Size()
	if localIP.To4() != nil {
		ipVersion = "ipv4"
	}

	multihopNeighborAddress := ""
	multihopUpdateSource := ""
	multihopHop := 0

	multihopMap := d.Get("multihop").(map[string]interface{})
	if v, ok := multihopMap["neighboraddress"]; ok {
		multihopNeighborAddress = v.(string)
	}
	if v, ok := multihopMap["updatesource"]; ok {
		multihopUpdateSource = v.(string)
	}
	if v, ok := multihopMap["hops"]; ok {
		multihopHop, _ = strconv.Atoi(v.(string))
	}

	prefixListInboundArr := []string{}
	for _, pr := range d.Get("prefixlistinbound").([]interface{}) {
		prefixListInboundArr = append(prefixListInboundArr, pr.(string))
	}

	prefixListOutbound := []string{}
	for _, pr := range d.Get("prefixlistoutbound").([]interface{}) {
		prefixListOutbound = append(prefixListOutbound, pr.(string))
	}

	communityArr := []string{}
	for _, pr := range d.Get("sendbgpcommunity").([]interface{}) {
		communityArr = append(communityArr, pr.(string))
	}

	var vnetIDNone interface{} = vnetID
	if vnetID == 0 {
		vnetIDNone = "none"
	}

	var hwIDNone interface{} = hwID
	if hwID == 0 {
		hwIDNone = "auto"
	}

	bgpID, _ := strconv.Atoi(d.Id())

	bgpTimers := bgp.Timers{
		Hello:   d.Get("hellotimer").(int),
		Hold:    d.Get("holdtimer").(int),
		Connect: d.Get("connecttimer").(int),
	}

	localAsn := d.Get("localasn").(string)
	if localAsn == "" {
		localAsn = "public-as"
	}

	bgpUpdate := &bgp.EBGPUpdate{
		Name:               d.Get("name").(string),
		Site:               bgp.IDName{ID: siteID},
		Vlan:               vlanID,
		AllowAsIn:          d.Get("allowasin").(int),
		Bfd:                d.Get("bfd").(string),
		BgpPassword:        d.Get("bgppassword").(string),
		BgpCommunity:       strings.Join(communityArr, "\n"),
		Description:        d.Get("description").(string),
		LocalAsn:           localAsn,
		IPFamily:           ipVersion,
		LocalIP:            localIP.String(),
		RemoteIP:           remoteIP.String(),
		RemovePrivateAs:    d.Get("removeprivateas").(string),
		LocalPreference:    localPreference,
		Multihop:           multihopHop,
		NeighborAddress:    multihopNeighborAddress,
		UpdateSource:       multihopUpdateSource,
		NeighborAS:         d.Get("neighboras").(int),
		PrefixLength:       prefixLength,
		DefaultOriginate:   originate,
		PrefixInboundMax:   d.Get("prefixinboundmax").(string),
		PrefixListInbound:  strings.Join(prefixListInboundArr, "\n"),
		PrefixListOutbound: strings.Join(prefixListOutbound, "\n"),
		PrependInbound:     d.Get("prependinbound").(int),
		PrependOutbound:    d.Get("prependoutbound").(int),
		Hardware:           bgp.IDNone{ID: hwIDNone},
		Vnet:               bgp.IDNone{ID: vnetIDNone},
		Port:               bgp.IDName{ID: portID},
		State:              state,
		Weight:             d.Get("weight").(int),
		Tags:               []string{},
		Untagged:           untagged,
		Timers:             bgpTimers,
	}

	iRouteMap := d.Get("inboundroutemap").(int)
	oRouteMap := d.Get("outboundroutemap").(int)
	if iRouteMap > 0 {
		bgpUpdate.InboundRouteMap = &iRouteMap
	}

	if oRouteMap > 0 {
		bgpUpdate.OutboundRouteMap = &oRouteMap
	}

	js, _ := json.Marshal(bgpUpdate)
	log.Println("[DEBUG] bgpUpdate", string(js))

	reply, err := clientset.BGP().Update(bgpID, bgpUpdate)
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
		return fmt.Errorf("%s", reply.Data)
	}

	if vnetID > 0 {
		if err := d.Set("vlanid", 0); err != nil {
			return err
		}
	}

	return nil
}

func resourceExists(d *schema.ResourceData, m interface{}) (bool, error) {
	clientset := m.(*api.Clientset)
	bgpID, _ := strconv.Atoi(d.Id())
	currentVpcId := d.Get("vpcid").(int)
	var bgps []*bgp.EBGP
	var err error
	if currentVpcId > 0 {
		bgps, err = clientset.BGP().GetByVpc(currentVpcId)
	} else {
		bgps, err = clientset.BGP().Get()
	}
	if err != nil {
		return false, err
	}

	for _, bgp := range bgps {
		if bgpID == bgp.ID {
			return true, nil
		}
	}

	return false, nil
}

func listVPCsForImport(clientset *api.Clientset) ([]*v2vpc.VPC, error) {
	reply, err := clientset.Client.GetRequest(clientset.Client.URL.String() + "/api/v2/vpc")
	if err != nil {
		return nil, err
	}
	// Tenant-scoped accounts may not have permission to list VPCs (403/404);
	// fall back to the default VPC lookup instead of failing import.
	if reply.StatusCode == stdhttp.StatusForbidden || reply.StatusCode == stdhttp.StatusNotFound {
		return nil, nil
	}
	if reply.StatusCode != stdhttp.StatusOK {
		return nil, fmt.Errorf("{GetVPC} HTTP status %d: %s", reply.StatusCode, string(reply.Data))
	}
	apiRes, err := reply.Parse()
	if err != nil {
		return nil, err
	}
	var vpcs []*v2vpc.VPC
	if err := http.Decode(apiRes.Data, &vpcs); err != nil {
		return nil, err
	}
	return vpcs, nil
}

func resourceImport(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	clientset := m.(*api.Clientset)

	rawID := d.Id()
	var found *bgp.EBGP

	if vpcPart, namePart, ok := strings.Cut(rawID, ","); ok {
		vpcID, err := strconv.Atoi(strings.TrimSpace(vpcPart))
		name := strings.TrimSpace(namePart)
		if err != nil || vpcID <= 0 || name == "" {
			return []*schema.ResourceData{d}, fmt.Errorf("invalid bgp import ID %q: expected \"<name>\" or \"<vpcid>,<name>\"", rawID)
		}
		vpcBGPs, err := clientset.BGP().GetByVpc(vpcID)
		if err != nil {
			return []*schema.ResourceData{d}, err
		}
		for _, b := range vpcBGPs {
			if b.Name == name {
				found = b
				break
			}
		}
		if found == nil {
			return []*schema.ResourceData{d}, fmt.Errorf("bgp '%s' not found in VPC %d", name, vpcID)
		}
	} else {
		name := rawID
		defaultBGPs, err := clientset.BGP().Get()
		if err != nil {
			return []*schema.ResourceData{d}, err
		}
		seenIDs := make(map[int]bool)
		var matches []*bgp.EBGP
		addMatches := func(list []*bgp.EBGP) {
			for _, b := range list {
				if b.Name == name && !seenIDs[b.ID] {
					seenIDs[b.ID] = true
					matches = append(matches, b)
				}
			}
		}
		addMatches(defaultBGPs)

		vpcs, err := listVPCsForImport(clientset)
		if err != nil {
			return []*schema.ResourceData{d}, err
		}
		for _, v := range vpcs {
			if v.IsDefault {
				continue
			}
			vpcBGPs, err := clientset.BGP().GetByVpc(v.ID)
			if err != nil {
				return []*schema.ResourceData{d}, err
			}
			addMatches(vpcBGPs)
		}

		if len(matches) == 0 {
			return []*schema.ResourceData{d}, fmt.Errorf("bgp '%s' not found", name)
		}
		if len(matches) > 1 {
			vpcIDs := make([]int, 0, len(matches))
			for _, b := range matches {
				vpcIDs = append(vpcIDs, b.Vpc.ID)
			}
			sort.Ints(vpcIDs)
			return []*schema.ResourceData{d}, fmt.Errorf("multiple bgp sessions found for name %q in VPCs %v; import using \"<vpcid>,%s\"", name, vpcIDs, name)
		}
		found = matches[0]
	}

	d.SetId(strconv.Itoa(found.ID))
	if found.Vpc.ID > 0 {
		if err := d.Set("vpcid", found.Vpc.ID); err != nil {
			return []*schema.ResourceData{d}, err
		}
	}

	return []*schema.ResourceData{d}, nil
}

func resourceDelete(d *schema.ResourceData, m interface{}) error {
	clientset := m.(*api.Clientset)
	id, _ := strconv.Atoi(d.Id())
	reply, err := clientset.BGP().Delete(id)
	if err != nil {
		return err
	}

	if reply.StatusCode != 200 {
		return fmt.Errorf("%s", reply.Data)
	}

	d.SetId("")
	return nil
}
