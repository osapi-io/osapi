// Copyright (c) 2026 John Dewey

// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to
// deal in the Software without restriction, including without limitation the
// rights to use, copy, modify, merge, publish, distribute, sublicense, and/or
// sell copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:

// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.

// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER
// DEALINGS IN THE SOFTWARE.

package netconfig

import "github.com/osapi-io/osapi/pkg/sdk/types"

// The kinds of an interface that gohai, netplan and nmcli each name the
// same.
const (
	kindBridge = "bridge"
	kindBond   = "bond"
	kindVLAN   = "vlan"
	kindVXLAN  = "vxlan"
	kindWifi   = "wifi"
	kindDummy  = "dummy"
)

// The words of nmcli that the profiles of osapi use more than one time.
const (
	nmcliConnection = "connection"
	nmcliShow       = "show"
	nmcliYes        = "yes"
	// methodIgnore is the method of a profile that keeps no addresses of
	// its family.
	methodIgnore = "ignore"
)

// NetplanDir is where netplan reads its config, and where the provider of
// the Debian family writes osapi's own files, each named osapi-<something>.yaml.
const NetplanDir = "/etc/netplan"

// Part is one part of the config of an interface. The interface behavior
// owns the config part, the dns behavior the dns part, and the route
// behavior the routes part.
type Part string

// The values of Part.
const (
	PartConfig Part = "config"
	PartDNS    Part = "dns"
	PartRoutes Part = "routes"
)

// Config is the config part: the interface's type and addresses. dhcp4 and
// dhcp6 are always written, so a config without them is static.
type Config struct {
	Type       types.InterfaceType `json:"type,omitempty"        validate:"omitempty,enum"             doc:"The type: ethernet, the default, for an interface the host has, or dummy for a dummy interface that the provider makes"`
	DHCP4      bool                `json:"dhcp4,omitempty"       validate:"omitempty"                  doc:"Take an IPv4 address from DHCP"`
	DHCP6      bool                `json:"dhcp6,omitempty"       validate:"omitempty"                  doc:"Take an IPv6 address from DHCP"`
	Addresses  []string            `json:"addresses,omitempty"   validate:"omitempty,max=16,dive,cidr" doc:"The static addresses, in CIDR notation, such as 192.0.2.5/24"`
	Gateway4   string              `json:"gateway4,omitempty"    validate:"omitempty,ipv4"             doc:"The IPv4 default gateway"`
	Gateway6   string              `json:"gateway6,omitempty"    validate:"omitempty,ipv6"             doc:"The IPv6 default gateway"`
	MTU        int                 `json:"mtu,omitempty"         validate:"omitempty,min=68,max=9000"  doc:"The MTU, from 68 to 9000"`
	MACAddress string              `json:"mac_address,omitempty" validate:"omitempty"                  doc:"The MAC address to set"`
	WakeOnLAN  bool                `json:"wakeonlan,omitempty"   validate:"omitempty"                  doc:"Turn on wake-on-LAN"`
}

// DNS is the dns part: the resolvers of the interface.
type DNS struct {
	Servers       []string `json:"servers,omitempty"        validate:"omitempty,max=16,dive,ip"       doc:"The DNS servers, IPv4 or IPv6"`
	SearchDomains []string `json:"search_domains,omitempty" validate:"omitempty,max=16,dive,hostname" doc:"The search domains"`
	OverrideDHCP  bool     `json:"override_dhcp,omitempty"  validate:"omitempty"                      doc:"Use only these servers: drop the ones DHCP gives"`
}

// Route is one route of the routes part.
type Route struct {
	Destination string `json:"destination"      validate:"required,cidr"                  doc:"Where the route goes, in CIDR notation, such as 203.0.113.0/24"`
	Via         string `json:"via"              validate:"required,ip"                    doc:"The gateway, an address of the destination's family, such as 192.0.2.1"`
	Metric      int    `json:"metric,omitempty" validate:"omitempty,min=0,max=4294967295" doc:"The metric; none when it is 0"`
}

// GetInput names the interface whose parts to read.
type GetInput struct {
	Name string `json:"name" validate:"required,interface_name" doc:"The interface, such as eth0"`
}

// UpdateInput sets one part of the config of an interface: exactly one of
// Config, DNS and Routes. A routes part has at least one route, so a given
// Routes is a part.
type UpdateInput struct {
	Name     string            `json:"name"               validate:"required,interface_name"                                            doc:"The interface, such as eth0"                                                            telemetry:"attr"`
	Config   *Config           `json:"config,omitempty"   validate:"required_without_all=DNS Routes,excluded_with=DNS Routes,omitempty" doc:"The config part, from the interface behavior"`
	DNS      *DNS              `json:"dns,omitempty"      validate:"excluded_with=Routes,omitempty"                                     doc:"The dns part, from the dns behavior"`
	Routes   []Route           `json:"routes,omitempty"   validate:"omitnil,min=1,dive"                                                 doc:"The routes part, from the route behavior: each route that osapi keeps of the interface"`
	Metadata map[string]string `json:"metadata,omitempty" validate:"omitempty"                                                          doc:"What the caller keeps in the record of the part's file"`
}

// DeleteInput removes one part of the config of an interface.
type DeleteInput struct {
	Name string `json:"name" validate:"required,interface_name" doc:"The interface, such as eth0"     telemetry:"attr"`
	Part Part   `json:"part" validate:"required,enum"           doc:"The part: config, dns or routes" telemetry:"attr"`
}

// Entry is each part that osapi keeps of an interface; a part that osapi
// does not keep is empty.
type Entry struct {
	Name   string  `json:"name"             doc:"The interface"`
	Config *Config `json:"config,omitempty" doc:"The config part"`
	DNS    *DNS    `json:"dns,omitempty"    doc:"The dns part"`
	Routes []Route `json:"routes,omitempty" doc:"The routes part"`
}

// Result is the interface after a write or a removal of a part.
type Result struct {
	Name    string `json:"name"    doc:"The interface"`
	Part    Part   `json:"part"    doc:"The part"`
	Changed bool   `json:"changed" doc:"Whether the host changed"`
}

// file is one netplan file of osapi to write and apply: the file of one
// part of one interface.
type file struct {
	Path     string
	Content  string
	Metadata map[string]string
}

// definition is an interface as netplan status reports it: the netplan
// definition that a write of its parts goes under.
type definition struct {
	Name string
	// Type is its type, such as ethernet, bond or wifi; empty when netplan
	// does not report it.
	Type string
	// Section is the netplan section that configures it, such as ethernets
	// or bonds.
	Section string
	// ID is the netplan ID of the definition that matches it, such as all
	// for a match on en*; the interface's name when netplan does not define
	// it.
	ID string
	// Matches is each interface that the definition matches, this one too,
	// in name order.
	Matches []string
}
