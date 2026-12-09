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
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/helper/schema"
	"github.com/netrisai/netriswebapi/http"
	"github.com/netrisai/netriswebapi/v1/types/inventoryprofile"

	api "github.com/netrisai/netriswebapi/v2"
)

func Resource() *schema.Resource {
	r := &schema.Resource{
		Description:   "Creates and manages inventory profiles",
		SchemaVersion: 1,
		Schema: map[string]*schema.Schema{
			"name": {
				Type:        schema.TypeString,
				Required:    true,
				Description: "The name of inventory profile",
			},
			"description": {
				Computed:    true,
				Optional:    true,
				Type:        schema.TypeString,
				Description: "Inventory profile description",
			},
			"ipv4ssh": {
				Required:    true,
				Type:        schema.TypeList,
				Description: "List of IPv4 subnets allowed to ssh. Example `[\"10.0.10.0/24\", \"172.16.16.16\"]`",
				Elem: &schema.Schema{
					ValidateFunc: validateIP,
					Type:         schema.TypeString,
				},
			},
			"ipv6ssh": {
				Optional:    true,
				Type:        schema.TypeList,
				Description: "List of IPv6 subnets allowed to ssh. Example `[\"2001:DB8::/32\"]`",
				Elem: &schema.Schema{
					ValidateFunc: validateIP,
					Type:         schema.TypeString,
				},
			},
			"timezone": {
				ValidateFunc: validateTimeZone,
				Optional:     true,
				Type:         schema.TypeString,
				Description:  "Devices using this inventory profile will adjust their system time to the selected timezone. Valid value is a name from the TZ [database](https://en.wikipedia.org/wiki/List_of_tz_database_time_zones).",
			},
			"ntpservers": {
				Optional:    true,
				Type:        schema.TypeList,
				Description: "List of domain names or IP addresses of NTP servers. Example `[\"0.pool.ntp.org\", \"132.163.96.5\"]`",
				Elem: &schema.Schema{
					ValidateFunc: validateNTP,
					Type:         schema.TypeString,
				},
			},
			"dnsservers": {
				Optional:    true,
				Type:        schema.TypeList,
				Description: "List of IP addresses of DNS servers. Example `[\"1.1.1.1\", \"8.8.8.8\"]`",
				Elem: &schema.Schema{
					ValidateFunc: validateIP,
					Type:         schema.TypeString,
				},
			},
			"customrule": {
				Optional:    true,
				Type:        schema.TypeList,
				Description: "Custom Rules configuration block. User defined rules to allow certain traffic.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"sourcesubnet": {
							ValidateFunc: validateIPPrefix,
							Type:         schema.TypeString,
							Required:     true,
							Description:  "Source Subnet. Example `10.0.0.0/8`",
						},
						"srcport": {
							ValidateFunc: validatePort,
							Type:         schema.TypeString,
							Required:     true,
							Description:  "Source port. 1-65535, or empty for any.",
						},
						"description": {
							Type:        schema.TypeString,
							Optional:    true,
							Description: "Custom rule's description.",
						},
						"dstport": {
							ValidateFunc: validatePort,
							Type:         schema.TypeString,
							Required:     true,
							Description:  "Destination port. 1-65535, or empty for any.",
						},
						"protocol": {
							ValidateFunc: validateProtocol,
							Type:         schema.TypeString,
							Required:     true,
							Description:  "Protocol. Valid value is `udp`, `tcp` or `any`.",
						},
					},
				},
			},
			"fabricsettings": {
				Optional:    true,
				Type:        schema.TypeList,
				MaxItems:    1,
				Description: "Fabric Settings",
				Computed:    true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"fabrictype": {
							Type:        schema.TypeString,
							Optional:    true,
							Default:     "generic",
							Description: "Determine how devices using profile are placed and treated within the overall fabric topology.",
						},
						"optimisebgpoverlay": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							Description: "Optimize BGP Overlay for leaf-spine topology. When checked, overlay BGP updates will be optimized for large scale. Each leaf switch (based on name) will form its overlay BGP sessions only with two spine switches (with the lowest IDs). Otherwise, Overlay BGP sessions will be configured on p2p links alongside underlay.",
						},
						"optimisebgpoverlayhypervisor": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							Description: "Required for BGP/EVPN VXLAN integration with compute hypervisor networking. This optimization makes sure that a large number of hypervisor virtual networking EVPN prefixes do not overflow switch TCAM.",
						},
						"numberedbgpunderlay": {
							Type:          schema.TypeBool,
							Optional:      true,
							Computed:      true,
							ConflictsWith: []string{"fabricsettings.0.unnumberedbgpunderlay"},
							Description:   "When checked, BGP underlay sessions will be configured using p2p IPv4 addresses configured on link objects in the Netris controller. Otherwise, BGP unnumbered method is used and p2p ipv6 link-local addresses are used for BGP sessions. Default value is `false`.",
						},
						"unnumberedbgpunderlay": {
							Type:          schema.TypeBool,
							Optional:      true,
							Computed:      true,
							ConflictsWith: []string{"fabricsettings.0.numberedbgpunderlay"},
							Deprecated:    "Use numberedbgpunderlay instead. This field will be removed in a future release.",
							Description:   "Deprecated: use `numberedbgpunderlay` instead. When checked, BGP underlay sessions will be configured using p2p IPv4 addresses configured on link objects in the Netris controller. Otherwise, BGP unnumbered method is used and p2p ipv6 link-local addresses are used for BGP sessions. Default value is `false`.",
						},
						"automaticlinkaggregation": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							Description: "Automatically configure non-backbone switch ports under a single legged link aggregation (agg) interface. This allows for active/standby multihoming if LACP is enabled on the server side. Active/Active multihoming with EVPN-MH will be automatically configured on Nvidia Spectrum-2 and higher switch models.",
						},
						"mclag": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							Description: "Enabling MC-LAG functionality will disable any EVPN-MH functionality. Two multihoming methods are not supported simultaneously on the same switches.",
						},
						"serverbasedesi": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							Description: "Enable server based ESI generation.",
						},
					},
				},
			},
			"gpuclustersettings": {
				Optional:    true,
				Type:        schema.TypeList,
				MaxItems:    1,
				Description: "GPU Cluster Specific Settings. Switch Fabric optimizations for GPU clusters.",
				Computed:    true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"qosandroce": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							Description: "Optimize for RDMA over Converged Ethernet.",
						},
						"roceadaptiverouting": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							Description: "Enable Adaptive Routing for RoCE.",
						},
						"congestioncontrol": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							Description: "Enable Zero Touch RoCE Congestion Control.",
						},
						"asicmonitoring": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							Description: "Enable ASIC monitoring: Histograms and Telemetry Snapshots.",
						},
						"hwmp": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							Description: "Enable HWMP (Hardware Multi Plane).",
						},
						"aggregatel3vpnprefix": {
							Type:             schema.TypeBool,
							Optional:         true,
							Computed:         true,
							DiffSuppressFunc: DiffSuppress,
							Description:      "Minimize prefix updates over BGP Overlay for L3VPN p2p links in rail-optimized topology and IP addressing schemes.",
							Deprecated:       "This field is no longer user-configurable. It is now derived automatically from `refarch`: `true` when refarch is `h100_h200_b200_spx_2_tier` or `h100_h200_b200_spx_3_tier`, `false` otherwise.",
						},
						"refarch": {
							Type:         schema.TypeString,
							Optional:     true,
							Default:      "none",
							ValidateFunc: validateRefArch,
							Description:  "GPU cluster reference architecture (API enum gpuClusterProps.refArch). Use `none` when no architecture applies; leave unset or empty to omit.",
						},
					},
				},
			},
			"snmpv2": {
				Optional:    true,
				Type:        schema.TypeSet,
				Description: "SNMPv2 Settings",
				Computed:    true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"enabled": {
							Type:        schema.TypeBool,
							Optional:    true,
							Description: "Enable SNMPv2 on inventory devices.",
						},
						"community": {
							Type:        schema.TypeString,
							Optional:    true,
							Description: "SNMPv2 read-only community string.",
						},
						"ipv4_list": {
							Optional:    true,
							Type:        schema.TypeList,
							Description: "List of IPv4 addresses/prefixes allowed to poll SNMPv2.",
							Elem: &schema.Schema{
								ValidateFunc: validateIPPrefix,
								Type:         schema.TypeString,
							},
						},
						"contact": {
							Type:        schema.TypeString,
							Optional:    true,
							Description: "SNMPv2 contact field.",
						},
						"location": {
							Type:        schema.TypeString,
							Optional:    true,
							Description: "SNMPv2 location field.",
						},
					},
				},
			},
			"ztpsettings": {
				Optional:    true,
				Type:        schema.TypeSet,
				Description: "ZTP settings for inventory profile.",
				Computed:    true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"nos_image": {
							Type:        schema.TypeString,
							Optional:    true,
							Description: "NOS image file name.",
						},
						"password": {
							Type:        schema.TypeString,
							Optional:    true,
							Sensitive:   true,
							Description: "NOS admin password for ZTP.",
						},
					},
				},
			},
			"netqsettings": {
				Optional:    true,
				Type:        schema.TypeSet,
				Description: "NetQ settings for inventory profile.",
				Computed:    true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"enabled": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     true,
							Description: "Whether NetQ is enabled. Defaults to `true` when a netqsettings block is present. Set to `false` to keep the configuration but disable NetQ. If the controller reports NetQ as disabled while a netqsettings block is configured, Terraform will re-enable it.",
						},
						"server_addrs": {
							Optional:    true,
							Type:        schema.TypeList,
							Description: "List of NetQ server addresses (IP addresses or domain names).",
							Elem: &schema.Schema{
								ValidateFunc: validateNTP,
								Type:         schema.TypeString,
							},
						},
						"server_port": {
							Type:         schema.TypeInt,
							Optional:     true,
							ValidateFunc: validatePortNumber,
							Description:  "NetQ server port. 1-65535.",
						},
					},
				},
			},
			"syslog_destinations": {
				Optional:    true,
				Type:        schema.TypeList,
				MaxItems:    1,
				Description: "Syslog Destinations settings for inventory profile. Devices using this profile forward logs to the configured destinations (up to 4).",
				Computed:    true,
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"enabled": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							Description: "Enable or disable syslog forwarding for devices using this inventory profile.",
						},
						"use_rfc5424": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							Description: "Format forwarded messages per RFC 5424 instead of the platform default.",
						},
						"servers": {
							Optional:    true,
							Type:        schema.TypeList,
							MaxItems:    4,
							Description: "Syslog destination. Up to 4 may be configured.",
							Elem: &schema.Resource{
								Schema: map[string]*schema.Schema{
									"host": {
										Type:         schema.TypeString,
										Required:     true,
										ValidateFunc: validateNTP,
										Description:  "IPv4, IPv6, or Fully Qualified Domain Name of the syslog destination.",
									},
									"port": {
										Type:         schema.TypeInt,
										Optional:     true,
										Default:      514,
										ValidateFunc: validatePortNumber,
										Description:  "Syslog destination port. 1-65535. Defaults to `514`.",
									},
									"protocol": {
										Type:         schema.TypeString,
										Optional:     true,
										Default:      "UDP",
										ValidateFunc: validateSyslogProtocol,
										Description:  "Transport protocol. Valid value is `TCP` or `UDP`. Defaults to `UDP`.",
									},
									"severity": {
										Type:         schema.TypeString,
										Optional:     true,
										Default:      "Informational",
										ValidateFunc: validateSyslogSeverity,
										Description:  "Minimum severity level to forward. Valid values are `Emergency`, `Alert`, `Critical`, `Error`, `Warning`, `Notice`, `Informational`, `Debug`. Defaults to `Informational`.",
									},
								},
							},
						},
					},
				},
			},
			"lanz": {
				Optional:    true,
				Type:        schema.TypeList,
				MaxItems:    1,
				Description: "Arista LANZ (Latency Analyzer) hardware queue-depth monitoring for devices using this inventory profile. Omitting this block leaves LANZ disabled; removing it disables LANZ and resets its settings to platform defaults.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"enabled": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							Description: "Master switch for the feature. While false, no other LANZ setting has any effect.",
						},
						"high_threshold": {
							Type:         schema.TypeInt,
							Optional:     true,
							ValidateFunc: validateLanzHighThreshold,
							Description:  "Queue depth that triggers an over-threshold congestion event on interfaces using the default thresholds. 8-16382. Omit (or 0) to use the platform default.",
						},
						"low_threshold": {
							Type:         schema.TypeInt,
							Optional:     true,
							ValidateFunc: validateLanzLowThreshold,
							Description:  "Queue depth below which the queue is considered recovered. 1-16382, must be lower than high_threshold. Omit (or 0) to use the platform default.",
						},
						"update_interval": {
							Type:         schema.TypeInt,
							Optional:     true,
							ValidateFunc: validateLanzUpdateInterval,
							Description:  "Minimum time in microseconds between two successive congestion messages for the same queue, applying to both syslog and streaming. 80-10000000. Omit (or 0) to use the platform default.",
						},
						"log_to_syslog": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							Description: "Send over-threshold and recovery events to the switch's syslog, in addition to CPU queue monitoring which is always tracked internally.",
						},
						"cpu_high_threshold": {
							Type:         schema.TypeInt,
							Optional:     true,
							ValidateFunc: validateLanzHighThreshold,
							Description:  "High-water mark for CPU (control-plane) queue congestion events. 8-16382. CPU queue monitoring itself is always active once lanz.enabled is true; this only overrides its threshold. Omit (or 0) to use the platform default.",
						},
						"cpu_low_threshold": {
							Type:         schema.TypeInt,
							Optional:     true,
							ValidateFunc: validateLanzLowThreshold,
							Description:  "Low-water mark for CPU queue recovery events. 1-16382, must be lower than cpu_high_threshold. Omit (or 0) to use the platform default.",
						},
						"streaming_enabled": {
							Type:        schema.TypeBool,
							Optional:    true,
							Default:     false,
							Description: "Enable the real-time LANZ streaming feed that external client applications connect to and pull queue telemetry from.",
						},
						"streaming_allowed_clients": {
							Optional:    true,
							Type:        schema.TypeList,
							Description: "IPv4 CIDR subnets permitted to connect to the streaming feed. A bare address with no prefix is rejected. Empty/omitted allows any client. Only enforced while streaming_enabled is true.",
							Elem: &schema.Schema{
								ValidateFunc: validateLanzStreamingClientCIDR,
								Type:         schema.TypeString,
							},
						},
						"streaming_max_clients": {
							Type:         schema.TypeInt,
							Optional:     true,
							ValidateFunc: validateLanzStreamingMaxClients,
							Description:  "Maximum number of concurrent client applications that may connect to the streaming feed. 1-100. Only enforced while streaming_enabled is true. Omit (or 0) to use the platform default.",
						},
					},
				},
			},
			"aaa": {
				Optional:    true,
				Type:        schema.TypeList,
				MaxItems:    1,
				Computed:    true,
				Description: "AAA (RADIUS) login authentication configuration for devices that use this inventory profile. Omitting this block preserves the default: local admin-account authentication only.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						"authorder": {
							Type:        schema.TypeList,
							Optional:    true,
							Description: "Order in which authentication backends are attempted, e.g. `[\"radius\", \"local\"]`. Valid entries are `local` and `radius`, each may appear at most once, and at least one is required. A backend must be enabled below (`radius.0.enabled` / `local.0.enabled`) to appear here, and vice versa.",
							Elem: &schema.Schema{
								Type:         schema.TypeString,
								ValidateFunc: validateAuthOrderMethod,
							},
						},
						"radius": {
							Type:        schema.TypeList,
							Optional:    true,
							MaxItems:    1,
							Computed:    true,
							Description: "RADIUS authentication settings.",
							Elem: &schema.Resource{
								Schema: map[string]*schema.Schema{
									"enabled": {
										Type:        schema.TypeBool,
										Optional:    true,
										Default:     false,
										Description: "Enable RADIUS authentication for devices that use this inventory profile. Must be `true` when `radius` is included in `authorder`, and `false` otherwise. Default value is `false`.",
									},
									"server": {
										Type:        schema.TypeList,
										Optional:    true,
										MaxItems:    8,
										Description: "RADIUS server. Up to 8 may be configured; each must have a unique `host`:`port` pair and a unique `priority`. Servers are tried in ascending priority order.",
										Elem: &schema.Resource{
											Schema: map[string]*schema.Schema{
												"host": {
													Type:         schema.TypeString,
													Required:     true,
													ValidateFunc: validateNTP,
													Description:  "IPv4 address or Fully Qualified Domain Name of the RADIUS server.",
												},
												"port": {
													Type:         schema.TypeInt,
													Optional:     true,
													Default:      1812,
													ValidateFunc: validatePortNumber,
													Description:  "RADIUS server port. 1-65535. Defaults to `1812`.",
												},
												"priority": {
													Type:         schema.TypeInt,
													Required:     true,
													ValidateFunc: validateRadiusPriority,
													Description:  "Priority of this RADIUS server relative to others on the profile; lower values are tried first. Must be unique per profile. Valid range is 1-64 (Dell SONiC); profiles attached to Cumulus Linux switches must additionally keep priorities within 1-8.",
												},
												"authtype": {
													Type:         schema.TypeString,
													Optional:     true,
													Default:      "Default",
													ValidateFunc: validateRadiusAuthType,
													Description:  "RADIUS authentication protocol. Valid value is `Default`, `CHAP`, `PAP`, or `MSCHAPv2`. Defaults to `Default`.",
												},
												"secret": {
													Type:         schema.TypeString,
													Required:     true,
													Sensitive:    true,
													ValidateFunc: validateRadiusSecret,
													Description:  "Shared secret used to authenticate with this RADIUS server. At least 8 characters. Write-only: never returned in cleartext by the API; the value already in state/config is preserved on read.",
												},
											},
										},
									},
								},
							},
						},
						"local": {
							Type:        schema.TypeList,
							Optional:    true,
							MaxItems:    1,
							Computed:    true,
							Description: "Local admin-account authentication settings.",
							Elem: &schema.Resource{
								Schema: map[string]*schema.Schema{
									"enabled": {
										Type:        schema.TypeBool,
										Optional:    true,
										Default:     true,
										Description: "Enable local admin-account authentication. Must be `true` when `local` is included in `authorder`, and `false` otherwise. Default value is `true`.",
									},
								},
							},
						},
					},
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
		CustomizeDiff: func(diff *schema.ResourceDiff, m interface{}) error {
			if err := syncFabricSettingsUnderlayDiff(diff); err != nil {
				return err
			}
			if _, err := parseAAA(diff); err != nil {
				return err
			}
			_, err := parseLanz(diff)
			return err
		},
	}
	r.StateUpgraders = []schema.StateUpgrader{
		{
			Type:    resourceV0(r.Schema).CoreConfigSchema().ImpliedType(),
			Upgrade: upgradeStateV0,
			Version: 0,
		},
	}
	return r
}

func resourceV0(v1 map[string]*schema.Schema) *schema.Resource {
	s := make(map[string]*schema.Schema, len(v1))
	for k, v := range v1 {
		s[k] = v
	}
	fsCopy := *v1["fabricsettings"]
	elemCopy := *fsCopy.Elem.(*schema.Resource)
	elemSchema := make(map[string]*schema.Schema, len(elemCopy.Schema))
	for k, v := range elemCopy.Schema {
		if k == "numberedbgpunderlay" {
			continue
		}
		elemSchema[k] = v
	}
	elemCopy.Schema = elemSchema
	fsCopy.Elem = &elemCopy
	s["fabricsettings"] = &fsCopy
	return &schema.Resource{Schema: s}
}

// upgradeStateV0 backfills numberedbgpunderlay from unnumberedbgpunderlay on raw
// v0 state before SDK v1 proto5 shimming coerces the missing bool attribute to false.
func upgradeStateV0(rawState map[string]interface{}, _ interface{}) (map[string]interface{}, error) {
	list, ok := rawState["fabricsettings"].([]interface{})
	if !ok || len(list) == 0 {
		return rawState, nil
	}
	block, ok := list[0].(map[string]interface{})
	if !ok {
		return rawState, nil
	}
	if num, hasNum := block["numberedbgpunderlay"]; !hasNum || num == nil {
		if unnum, hasUnnum := block["unnumberedbgpunderlay"]; hasUnnum && unnum != nil {
			block["numberedbgpunderlay"] = unnum
		}
	}
	return rawState, nil
}

const (
	fabricSettingsNumberedKey   = "fabricsettings.0.numberedbgpunderlay"
	fabricSettingsUnnumberedKey = "fabricsettings.0.unnumberedbgpunderlay"
)

var fabricSettingsOtherFields = []string{
	"fabrictype",
	"optimisebgpoverlay",
	"optimisebgpoverlayhypervisor",
	"automaticlinkaggregation",
	"mclag",
	"serverbasedesi",
}

// syncFabricSettingsUnderlayDiff keeps numberedbgpunderlay and the deprecated
// unnumberedbgpunderlay alias synchronized in the planned diff without creating
// spurious diffs for pre-upgrade state on -refresh=false plans.
func syncFabricSettingsUnderlayDiff(diff *schema.ResourceDiff) error {
	if !diff.NewValueKnown("fabricsettings") {
		return nil
	}

	fabricSettingsList, ok := diff.Get("fabricsettings").([]interface{})
	if !ok || len(fabricSettingsList) == 0 {
		return nil
	}
	rawBlock, ok := fabricSettingsList[0].(map[string]interface{})
	if !ok {
		return nil
	}

	oldList, _ := diff.GetChange("fabricsettings")
	oldSlice, _ := oldList.([]interface{})
	isNewBlock := diff.Id() == "" || len(oldSlice) == 0

	var (
		targetVal bool
		shouldSet bool
	)

	if isNewBlock {
		if diff.Id() != "" && (!diff.NewValueKnown(fabricSettingsNumberedKey) || !diff.NewValueKnown(fabricSettingsUnnumberedKey)) {
			return diff.SetNewComputed("fabricsettings")
		}
		if v, ok := diff.GetOkExists(fabricSettingsNumberedKey); ok {
			targetVal = v.(bool)
			shouldSet = true
		} else if v, ok := diff.GetOkExists(fabricSettingsUnnumberedKey); ok {
			targetVal = v.(bool)
			shouldSet = true
		} else if diff.Id() != "" {
			targetVal = false
			shouldSet = true
		}
	} else {
		if !diff.NewValueKnown(fabricSettingsNumberedKey) || !diff.NewValueKnown(fabricSettingsUnnumberedKey) {
			return diff.SetNewComputed("fabricsettings")
		}
		numberedChanged := diff.HasChange(fabricSettingsNumberedKey) || len(diff.GetChangedKeysPrefix(fabricSettingsNumberedKey)) > 0
		unnumberedChanged := diff.HasChange(fabricSettingsUnnumberedKey) || len(diff.GetChangedKeysPrefix(fabricSettingsUnnumberedKey)) > 0
		switch {
		case numberedChanged:
			targetVal = diff.Get(fabricSettingsNumberedKey).(bool)
			shouldSet = true
		case unnumberedChanged:
			targetVal = diff.Get(fabricSettingsUnnumberedKey).(bool)
			shouldSet = true
		case len(diff.GetChangedKeysPrefix("")) > 0:
			// SDK v1 proto5 fills a missing Optional+Computed bool in a planned block with false
			// during any non-empty update; carry forward the pre-upgrade alias instead.
			_, hasNum := diff.GetOkExists(fabricSettingsNumberedKey)
			if unnum, hasUnnum := diff.GetOkExists(fabricSettingsUnnumberedKey); !hasNum && hasUnnum {
				targetVal = unnum.(bool)
				shouldSet = true
			}
		}
	}

	if !shouldSet {
		return nil
	}

	for _, field := range fabricSettingsOtherFields {
		if !diff.NewValueKnown("fabricsettings.0." + field) {
			return diff.SetNewComputed("fabricsettings")
		}
	}

	updated := make(map[string]interface{}, len(rawBlock)+2)
	for k, v := range rawBlock {
		updated[k] = v
	}
	updated["numberedbgpunderlay"] = targetVal
	updated["unnumberedbgpunderlay"] = targetVal
	return diff.SetNew("fabricsettings", []interface{}{updated})
}

func resolveNumberedBgpUnderlay(d *schema.ResourceData) bool {
	if d.HasChange(fabricSettingsNumberedKey) {
		return d.Get(fabricSettingsNumberedKey).(bool)
	}
	if d.HasChange(fabricSettingsUnnumberedKey) {
		return d.Get(fabricSettingsUnnumberedKey).(bool)
	}
	if v, ok := d.GetOkExists(fabricSettingsNumberedKey); ok {
		return v.(bool)
	}
	if v, ok := d.GetOkExists(fabricSettingsUnnumberedKey); ok {
		return v.(bool)
	}
	return false
}

func syncFabricSettingsState(d *schema.ResourceData, raw map[string]interface{}, numberedBgpUnderlay bool) error {
	updated := make(map[string]interface{}, len(raw)+2)
	for k, v := range raw {
		updated[k] = v
	}
	updated["numberedbgpunderlay"] = numberedBgpUnderlay
	updated["unnumberedbgpunderlay"] = numberedBgpUnderlay
	return d.Set("fabricsettings", []map[string]interface{}{updated})
}

func DiffSuppress(k, old, new string, d *schema.ResourceData) bool {
	return true
}

// aggregateL3VpnPrefixForRefArch derives the deprecated aggregatel3vpnprefix
// flag from gpuClusterProps.refArch: it is true only for the rail-optimized
// H100/H200/B200 SPX reference architectures, false otherwise.
func aggregateL3VpnPrefixForRefArch(refArch string) bool {
	return refArch == "h100_h200_b200_spx_2_tier" || refArch == "h100_h200_b200_spx_3_tier"
}

func resourceCreate(d *schema.ResourceData, m interface{}) error {
	clientset := m.(*api.Clientset)

	name := d.Get("name").(string)
	description := d.Get("description").(string)
	ipv4List := []string{}
	ipv4tmp := d.Get("ipv4ssh").([]interface{})
	for _, s := range ipv4tmp {
		ipv4List = append(ipv4List, s.(string))
	}

	ipv6List := []string{}
	ipv6tmp := d.Get("ipv6ssh").([]interface{})
	for _, s := range ipv6tmp {
		ipv6List = append(ipv6List, s.(string))
	}

	timezone := d.Get("timezone").(string)

	ntpList := []string{}
	ntptmp := d.Get("ntpservers").([]interface{})
	for _, s := range ntptmp {
		ntpList = append(ntpList, s.(string))
	}

	dnsList := []string{}
	dnstmp := d.Get("dnsservers").([]interface{})
	for _, s := range dnstmp {
		dnsList = append(dnsList, s.(string))
	}

	customRulesTmp := d.Get("customrule").([]interface{})
	var customRulesList []map[string]interface{}
	for _, customRule := range customRulesTmp {
		customRulesList = append(customRulesList, customRule.(map[string]interface{}))
	}

	customRules := []inventoryprofile.CustomRule{}

	for _, customRule := range customRulesList {
		customRules = append(customRules, inventoryprofile.CustomRule{
			SrcSubnet:   customRule["sourcesubnet"].(string),
			SrcPort:     customRule["srcport"].(string),
			Description: customRule["description"].(string),
			DstPort:     customRule["dstport"].(string),
			Protocol:    customRule["protocol"].(string),
		})
	}

	getBool := func(key string, inter map[string]interface{}, defaultVal bool) bool {
		if val, ok := inter[key]; ok {
			if boolVal, ok := val.(bool); ok {
				return boolVal
			}
		}
		return defaultVal
	}

	fabricsettingsList := d.Get("fabricsettings").([]interface{})
	var fabricsettingstmp map[string]interface{}
	if len(fabricsettingsList) > 0 {
		fabricsettingstmp = fabricsettingsList[0].(map[string]interface{})
	}

	numberedBgpUnderlay := resolveNumberedBgpUnderlay(d)
	fabricsettings := inventoryprofile.FabricProps{
		OptimiseBgpOverlay:           getBool("optimisebgpoverlay", fabricsettingstmp, false),
		OptimiseBgpOverlayHypervisor: getBool("optimisebgpoverlayhypervisor", fabricsettingstmp, false),
		UnnumberedBgpUnderlay:        numberedBgpUnderlay,
		AutomaticLinkAggregation:     getBool("automaticlinkaggregation", fabricsettingstmp, false),
		MCLag:                        getBool("mclag", fabricsettingstmp, false),
		ServerBasedESI:               getBool("serverbasedesi", fabricsettingstmp, false),
		FabricType:                   getStringFromMap("fabrictype", fabricsettingstmp),
	}

	gpuclustersettingsList := d.Get("gpuclustersettings").([]interface{})
	var gpuclustersettingstmp map[string]interface{}
	if len(gpuclustersettingsList) > 0 {
		gpuclustersettingstmp = gpuclustersettingsList[0].(map[string]interface{})
	}

	gpuClusterRefArch := getStringFromMap("refarch", gpuclustersettingstmp)
	gpuclustersettings := inventoryprofile.GpuClusterProps{
		Roce:                 getBool("qosandroce", gpuclustersettingstmp, false),
		RoceAdaptiveRouting:  getBool("roceadaptiverouting", gpuclustersettingstmp, false),
		CongestionControl:    getBool("congestioncontrol", gpuclustersettingstmp, false),
		AsicMonitoring:       getBool("asicmonitoring", gpuclustersettingstmp, false),
		Hwmp:                 getBool("hwmp", gpuclustersettingstmp, false),
		AggregateL3VpnPrefix: aggregateL3VpnPrefixForRefArch(gpuClusterRefArch),
		RefArch:              gpuClusterRefArch,
	}

	getString := func(key string, inter map[string]interface{}, defaultVal string) string {
		if val, ok := inter[key]; ok {
			if strVal, ok := val.(string); ok {
				return strVal
			}
		}
		return defaultVal
	}

	snmpv2List := d.Get("snmpv2").(*schema.Set).List()
	var snmpv2tmp map[string]interface{}
	if len(snmpv2List) > 0 {
		if len(snmpv2List) > 1 {
			return fmt.Errorf("please specify only one snmpv2")
		}
		snmpv2tmp = snmpv2List[0].(map[string]interface{})
	}
	snmpv2AllowIPv4 := []string{}
	if rawAllowIPv4, ok := snmpv2tmp["ipv4_list"].([]interface{}); ok {
		for _, s := range rawAllowIPv4 {
			snmpv2AllowIPv4 = append(snmpv2AllowIPv4, s.(string))
		}
	}
	snmpv2 := inventoryprofile.SNMPv2Props{
		Enabled:   getBool("enabled", snmpv2tmp, false),
		Community: getString("community", snmpv2tmp, ""),
		Contact:   getString("contact", snmpv2tmp, ""),
		Location:  getString("location", snmpv2tmp, ""),
		Ipv4List:  snmpv2AllowIPv4,
	}

	ztpsettingsList := d.Get("ztpsettings").(*schema.Set).List()
	var ztpsettingstmp map[string]interface{}
	if len(ztpsettingsList) > 0 {
		if len(ztpsettingsList) > 1 {
			return fmt.Errorf("please specify only one ztpsettings")
		}
		ztpsettingstmp = ztpsettingsList[0].(map[string]interface{})
	}
	nosAdminPassword := getString("password", ztpsettingstmp, "")
	ztpsettings := inventoryprofile.ZTPProps{
		NOSImage: getString("nos_image", ztpsettingstmp, ""),
		Password: nosAdminPassword,
	}

	netq, err := parseNetQSettings(d)
	if err != nil {
		return err
	}

	syslogDestinations, err := parseSyslogDestinations(d)
	if err != nil {
		return err
	}

	aaa, err := parseAAA(d)
	if err != nil {
		return err
	}

	lanz, err := parseLanz(d)
	if err != nil {
		return err
	}

	profileAdd := &inventoryprofile.ProfileW{
		Name:               name,
		Description:        description,
		Ipv4List:           strings.Join(ipv4List, ","),
		Ipv6List:           strings.Join(ipv6List, ","),
		Timezone:           inventoryprofile.Timezone{Label: timezone, TzCode: timezone},
		NTPServers:         strings.Join(ntpList, ","),
		DNSServers:         strings.Join(dnsList, ","),
		CustomRules:        customRules,
		FabricProps:        fabricsettings,
		GpuClusterProps:    gpuclustersettings,
		SNMPv2Props:        snmpv2,
		ZTPProps:           ztpsettings,
		NetQProps:          netq,
		SyslogDestinations: syslogDestinations,
		AAAProps:           aaa,
		LanzProps:          lanz,
	}

	js, _ := json.Marshal(profileAdd)
	log.Println("[DEBUG] inventoryProfileAdd", string(js))

	reply, err := clientset.InventoryProfile().Add(profileAdd)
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
	if len(fabricsettingsList) > 0 {
		if err := syncFabricSettingsState(d, fabricsettingstmp, numberedBgpUnderlay); err != nil {
			return err
		}
	}
	return nil
}

func resourceRead(d *schema.ResourceData, m interface{}) error {
	clientset := m.(*api.Clientset)
	var profile *inventoryprofile.Profile
	var ok bool
	id, _ := strconv.Atoi(d.Id())
	profile, ok = findByID(id, clientset)
	if !ok {
		return fmt.Errorf("Coudn't find inventory profile '%s'", d.Get("name").(string))
	}

	d.SetId(strconv.Itoa(profile.ID))
	err := d.Set("name", profile.Name)
	if err != nil {
		return err
	}
	err = d.Set("description", profile.Description)
	if err != nil {
		return err
	}
	if (d.Get("ipv4ssh") != nil && len(d.Get("ipv4ssh").([]interface{})) > 0) || profile.Ipv4SSH != "" {
		err = d.Set("ipv4ssh", strings.Split(profile.Ipv4SSH, ","))
		if err != nil {
			return err
		}
	}
	if (d.Get("ipv6ssh") != nil && len(d.Get("ipv6ssh").([]interface{})) > 0) || profile.Ipv6SSH != "" {
		err = d.Set("ipv6ssh", strings.Split(profile.Ipv6SSH, ","))
		if err != nil {
			return err
		}
	}

	err = d.Set("timezone", effectiveTimezoneForState(profile.Timezone))
	if err != nil {
		return err
	}
	err = d.Set("ntpservers", strings.Split(profile.NTPServers, ","))
	if err != nil {
		return err
	}
	err = d.Set("dnsservers", strings.Split(profile.DNSServers, ","))
	if err != nil {
		return err
	}

	var customRules []map[string]interface{}
	for _, rule := range profile.CustomRules {
		customRule := make(map[string]interface{})
		customRule["sourcesubnet"] = rule.SrcSubnet
		customRule["srcport"] = rule.SrcPort
		customRule["description"] = rule.Description
		customRule["dstport"] = rule.DstPort
		customRule["protocol"] = rule.Protocol
		customRules = append(customRules, customRule)
	}
	var fabricsettingsList []map[string]interface{}
	fabricsettings := make(map[string]interface{})
	fabricsettings["fabrictype"] = profile.FabricProps.FabricType
	fabricsettings["optimisebgpoverlay"] = profile.FabricProps.OptimiseBgpOverlay
	fabricsettings["optimisebgpoverlayhypervisor"] = profile.FabricProps.OptimiseBgpOverlayHypervisor
	fabricsettings["numberedbgpunderlay"] = profile.FabricProps.UnnumberedBgpUnderlay
	fabricsettings["unnumberedbgpunderlay"] = profile.FabricProps.UnnumberedBgpUnderlay
	fabricsettings["automaticlinkaggregation"] = profile.FabricProps.AutomaticLinkAggregation
	fabricsettings["mclag"] = profile.FabricProps.MCLag
	fabricsettings["serverbasedesi"] = profile.FabricProps.ServerBasedESI
	fabricsettingsList = append(fabricsettingsList, fabricsettings)

	var gpuclustersettingsList []map[string]interface{}
	gpuclustersettings := make(map[string]interface{})
	gpuclustersettings["qosandroce"] = profile.GpuClusterProps.Roce
	gpuclustersettings["roceadaptiverouting"] = profile.GpuClusterProps.RoceAdaptiveRouting
	gpuclustersettings["congestioncontrol"] = profile.GpuClusterProps.CongestionControl
	gpuclustersettings["asicmonitoring"] = profile.GpuClusterProps.AsicMonitoring
	gpuclustersettings["hwmp"] = profile.GpuClusterProps.Hwmp
	gpuclustersettings["aggregatel3vpnprefix"] = aggregateL3VpnPrefixForRefArch(profile.GpuClusterProps.RefArch)
	gpuclustersettings["refarch"] = profile.GpuClusterProps.RefArch
	gpuclustersettingsList = append(gpuclustersettingsList, gpuclustersettings)

	var snmpv2List []map[string]interface{}
	snmpv2 := make(map[string]interface{})
	snmpv2["enabled"] = profile.SNMPv2Props.Enabled
	snmpv2["community"] = profile.SNMPv2Props.Community
	snmpv2["contact"] = profile.SNMPv2Props.Contact
	snmpv2["location"] = profile.SNMPv2Props.Location
	snmpv2["ipv4_list"] = profile.SNMPv2Props.Ipv4List
	snmpv2List = append(snmpv2List, snmpv2)

	var ztpsettingsList []map[string]interface{}
	ztpsettings := make(map[string]interface{})
	ztpsettings["nos_image"] = profile.ZTPProps.NOSImage
	ztpsettings["password"] = profile.ZTPProps.Password
	// The controller does not return the ZTP password on read (it's a
	// sensitive credential, returned empty or masked). Since ztpsettings is
	// a TypeSet, a password read back from the API that differs from config
	// would rehash the set element and produce a perpetual diff. Preserve
	// the value already in state/config, which is the source of truth.
	if oldZTP := d.Get("ztpsettings").(*schema.Set).List(); len(oldZTP) > 0 {
		if old, ok := oldZTP[0].(map[string]interface{}); ok {
			if pw, ok := old["password"].(string); ok && pw != "" {
				ztpsettings["password"] = pw
			}
		}
	}
	ztpsettingsList = append(ztpsettingsList, ztpsettings)

	var netqsettingsList []map[string]interface{}
	if profile.NetQProps.Enabled || len(profile.NetQProps.ServerAddrs) > 0 {
		netqsettings := make(map[string]interface{})
		netqsettings["enabled"] = profile.NetQProps.Enabled
		netqsettings["server_addrs"] = profile.NetQProps.ServerAddrs
		netqsettings["server_port"] = int(profile.NetQProps.ServerPort)
		netqsettingsList = append(netqsettingsList, netqsettings)
	}

	var syslogDestinationsList []map[string]interface{}
	if profile.SyslogDestinations.Enabled || len(profile.SyslogDestinations.Servers) > 0 {
		syslogDestinationsList = append(syslogDestinationsList, syslogDestinationsToMap(profile.SyslogDestinations))
	}

	aaaList := []map[string]interface{}{aaaToMap(profile.AAAProps, existingRadiusServersByHostPort(d))}
	var lanzList []map[string]interface{}
	if existing, _ := d.Get("lanz").([]interface{}); len(existing) > 0 || !lanzIsDefault(profile.LanzProps) {
		lanzList = append(lanzList, lanzToMap(profile.LanzProps))
	}

	err = d.Set("customrule", customRules)
	if err != nil {
		return err
	}

	js, _ := json.Marshal(fabricsettingsList)
	log.Println("[DEBUG] fabricsettingsListUpdate", string(js))

	err = d.Set("fabricsettings", fabricsettingsList)
	if err != nil {
		return err
	}

	err = d.Set("gpuclustersettings", gpuclustersettingsList)
	if err != nil {
		return err
	}
	err = d.Set("snmpv2", snmpv2List)
	if err != nil {
		return err
	}
	err = d.Set("ztpsettings", ztpsettingsList)
	if err != nil {
		return err
	}
	err = d.Set("netqsettings", netqsettingsList)
	if err != nil {
		return err
	}
	err = d.Set("syslog_destinations", syslogDestinationsList)
	if err != nil {
		return err
	}
	err = d.Set("aaa", aaaList)
	if err != nil {
		return err
	}
	err = d.Set("lanz", lanzList)
	if err != nil {
		return err
	}

	return nil
}

func resourceUpdate(d *schema.ResourceData, m interface{}) error {
	clientset := m.(*api.Clientset)

	name := d.Get("name").(string)
	description := d.Get("description").(string)
	ipv4List := []string{}
	ipv4tmp := d.Get("ipv4ssh").([]interface{})
	for _, s := range ipv4tmp {
		ipv4List = append(ipv4List, s.(string))
	}

	ipv6List := []string{}
	ipv6tmp := d.Get("ipv6ssh").([]interface{})
	for _, s := range ipv6tmp {
		ipv6List = append(ipv6List, s.(string))
	}

	timezone := d.Get("timezone").(string)

	ntpList := []string{}
	ntptmp := d.Get("ntpservers").([]interface{})
	for _, s := range ntptmp {
		ntpList = append(ntpList, s.(string))
	}

	dnsList := []string{}
	dnstmp := d.Get("dnsservers").([]interface{})
	for _, s := range dnstmp {
		dnsList = append(dnsList, s.(string))
	}

	customRulesTmp := d.Get("customrule").([]interface{})
	var customRulesList []map[string]interface{}
	for _, customRule := range customRulesTmp {
		customRulesList = append(customRulesList, customRule.(map[string]interface{}))
	}

	customRules := []inventoryprofile.CustomRule{}

	for _, customRule := range customRulesList {
		customRules = append(customRules, inventoryprofile.CustomRule{
			SrcSubnet:   customRule["sourcesubnet"].(string),
			SrcPort:     customRule["srcport"].(string),
			Description: customRule["description"].(string),
			DstPort:     customRule["dstport"].(string),
			Protocol:    customRule["protocol"].(string),
		})
	}

	fabricsettingsList := d.Get("fabricsettings").([]interface{})
	var fabricsettingstmp map[string]interface{}
	if len(fabricsettingsList) > 0 {
		fabricsettingstmp = fabricsettingsList[0].(map[string]interface{})
	}

	getBool := func(key string, inter map[string]interface{}, defaultVal bool) bool {
		if val, ok := inter[key]; ok {
			if boolVal, ok := val.(bool); ok {
				return boolVal
			}
		}
		return defaultVal
	}

	numberedBgpUnderlay := resolveNumberedBgpUnderlay(d)
	fabricsettings := inventoryprofile.FabricProps{
		OptimiseBgpOverlay:           getBool("optimisebgpoverlay", fabricsettingstmp, false),
		OptimiseBgpOverlayHypervisor: getBool("optimisebgpoverlayhypervisor", fabricsettingstmp, false),
		UnnumberedBgpUnderlay:        numberedBgpUnderlay,
		AutomaticLinkAggregation:     getBool("automaticlinkaggregation", fabricsettingstmp, false),
		MCLag:                        getBool("mclag", fabricsettingstmp, false),
		ServerBasedESI:               getBool("serverbasedesi", fabricsettingstmp, false),
		FabricType:                   getStringFromMap("fabrictype", fabricsettingstmp),
	}

	gpuclustersettingsList := d.Get("gpuclustersettings").([]interface{})
	var gpuclustersettingstmp map[string]interface{}
	if len(gpuclustersettingsList) > 0 {
		gpuclustersettingstmp = gpuclustersettingsList[0].(map[string]interface{})
	}

	gpuClusterRefArch := getStringFromMap("refarch", gpuclustersettingstmp)
	gpuclustersettings := inventoryprofile.GpuClusterProps{
		Roce:                 getBool("qosandroce", gpuclustersettingstmp, false),
		RoceAdaptiveRouting:  getBool("roceadaptiverouting", gpuclustersettingstmp, false),
		CongestionControl:    getBool("congestioncontrol", gpuclustersettingstmp, false),
		AsicMonitoring:       getBool("asicmonitoring", gpuclustersettingstmp, false),
		Hwmp:                 getBool("hwmp", gpuclustersettingstmp, false),
		AggregateL3VpnPrefix: aggregateL3VpnPrefixForRefArch(gpuClusterRefArch),
		RefArch:              gpuClusterRefArch,
	}

	getString := func(key string, inter map[string]interface{}, defaultVal string) string {
		if val, ok := inter[key]; ok {
			if strVal, ok := val.(string); ok {
				return strVal
			}
		}
		return defaultVal
	}

	snmpv2List := d.Get("snmpv2").(*schema.Set).List()
	var snmpv2tmp map[string]interface{}
	if len(snmpv2List) > 0 {
		if len(snmpv2List) > 1 {
			return fmt.Errorf("please specify only one snmpv2")
		}
		snmpv2tmp = snmpv2List[0].(map[string]interface{})
	}
	snmpv2AllowIPv4 := []string{}
	if rawAllowIPv4, ok := snmpv2tmp["ipv4_list"].([]interface{}); ok {
		for _, s := range rawAllowIPv4 {
			snmpv2AllowIPv4 = append(snmpv2AllowIPv4, s.(string))
		}
	}
	snmpv2 := inventoryprofile.SNMPv2Props{
		Enabled:   getBool("enabled", snmpv2tmp, false),
		Community: getString("community", snmpv2tmp, ""),
		Contact:   getString("contact", snmpv2tmp, ""),
		Location:  getString("location", snmpv2tmp, ""),
		Ipv4List:  snmpv2AllowIPv4,
	}

	ztpsettingsList := d.Get("ztpsettings").(*schema.Set).List()
	var ztpsettingstmp map[string]interface{}
	if len(ztpsettingsList) > 0 {
		if len(ztpsettingsList) > 1 {
			return fmt.Errorf("please specify only one ztpsettings")
		}
		ztpsettingstmp = ztpsettingsList[0].(map[string]interface{})
	}
	nosAdminPassword := getString("password", ztpsettingstmp, "")
	ztpsettings := inventoryprofile.ZTPProps{
		NOSImage: getString("nos_image", ztpsettingstmp, ""),
		Password: nosAdminPassword,
	}

	netq, err := parseNetQSettings(d)
	if err != nil {
		return err
	}

	syslogDestinations, err := parseSyslogDestinations(d)
	if err != nil {
		return err
	}

	aaa, err := parseAAA(d)
	if err != nil {
		return err
	}

	lanz, err := parseLanz(d)
	if err != nil {
		return err
	}

	id, _ := strconv.Atoi(d.Id())
	profileUpdate := &inventoryprofile.ProfileW{
		ID:                 id,
		Name:               name,
		Description:        description,
		Ipv4List:           strings.Join(ipv4List, ","),
		Ipv6List:           strings.Join(ipv6List, ","),
		Timezone:           inventoryprofile.Timezone{Label: timezone, TzCode: timezone},
		NTPServers:         strings.Join(ntpList, ","),
		DNSServers:         strings.Join(dnsList, ","),
		CustomRules:        customRules,
		FabricProps:        fabricsettings,
		GpuClusterProps:    gpuclustersettings,
		SNMPv2Props:        snmpv2,
		ZTPProps:           ztpsettings,
		NetQProps:          netq,
		SyslogDestinations: syslogDestinations,
		AAAProps:           aaa,
		LanzProps:          lanz,
	}

	js, _ := json.Marshal(profileUpdate)
	log.Println("[DEBUG] inventoryProfileUpdate", string(js))

	reply, err := clientset.InventoryProfile().Update(profileUpdate)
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

	if len(fabricsettingsList) > 0 {
		if err := syncFabricSettingsState(d, fabricsettingstmp, numberedBgpUnderlay); err != nil {
			return err
		}
	}

	return nil
}

func resourceExists(d *schema.ResourceData, m interface{}) (bool, error) {
	clientset := m.(*api.Clientset)
	id, _ := strconv.Atoi(d.Id())
	_, ok := findByID(id, clientset)
	return ok, nil
}

func resourceImport(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	clientset := m.(*api.Clientset)
	name := d.Id()
	var profile *inventoryprofile.Profile
	var ok bool
	profile, ok = findByName(name, clientset)
	if !ok {
		return []*schema.ResourceData{d}, fmt.Errorf("coudn't find inventory profile '%s'", d.Get("name").(string))
	}
	d.SetId(strconv.Itoa(profile.ID))

	return []*schema.ResourceData{d}, nil
}

func resourceDelete(d *schema.ResourceData, m interface{}) error {
	clientset := m.(*api.Clientset)

	id, _ := strconv.Atoi(d.Id())
	reply, err := clientset.InventoryProfile().Delete(id)
	if err != nil {
		return err
	}

	if reply.StatusCode != 200 {
		return fmt.Errorf(string(reply.Data))
	}

	d.SetId("")
	return nil
}
