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

import (
	"fmt"
	"net"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// dummySection is the netplan section of a dummy interface, which netplan
// makes from the config part of the interface.
const dummySection = "dummy-devices"

// renderConfig is the netplan config of the config part of an interface,
// under id, its netplan definition. dhcp4 and dhcp6 are always written, so a
// config without them is static, whatever another file of the definition
// says. The gateways are default routes: netplan deprecates gateway4 and
// gateway6.
func renderConfig(
	id string,
	section string,
	in Config,
) string {
	var b strings.Builder
	b.WriteString("network:\n  version: 2\n")
	fmt.Fprintf(&b, "  %s:\n    %s:\n", section, id)
	fmt.Fprintf(&b, "      dhcp4: %t\n      dhcp6: %t\n", in.DHCP4, in.DHCP6)
	if len(in.Addresses) > 0 {
		b.WriteString("      addresses:\n")
		for _, a := range in.Addresses {
			fmt.Fprintf(&b, "        - %s\n", a)
		}
	}
	if in.Gateway4 != "" || in.Gateway6 != "" {
		b.WriteString("      routes:\n")
		for _, gw := range []string{in.Gateway4, in.Gateway6} {
			if gw != "" {
				fmt.Fprintf(&b, "        - to: default\n          via: %s\n", gw)
			}
		}
	}
	if in.MTU > 0 {
		fmt.Fprintf(&b, "      mtu: %d\n", in.MTU)
	}
	if in.MACAddress != "" {
		fmt.Fprintf(&b, "      macaddress: %s\n", in.MACAddress)
	}
	if in.WakeOnLAN {
		b.WriteString("      wakeonlan: true\n")
	}

	return b.String()
}

// renderDNS is the netplan config of the dns part of an interface, under id,
// the netplan definition that matches it: netplan merges it into that
// definition, so each interface the definition matches gets the resolvers.
// "." is the root domain that resolvectl shows for an interface with none,
// not a search domain, so it is left out. With OverrideDHCP, DHCPv4 and
// DHCPv6 give no servers; IPv6 router advertisements still can, because
// turning them off would drop the host's IPv6 route.
func renderDNS(
	id string,
	section string,
	in DNS,
) string {
	var b strings.Builder
	b.WriteString("network:\n  version: 2\n")
	fmt.Fprintf(&b, "  %s:\n    %s:\n      nameservers:\n", section, id)
	if len(in.Servers) > 0 {
		b.WriteString("        addresses:\n")
		for _, s := range in.Servers {
			fmt.Fprintf(&b, "          - %s\n", s)
		}
	}
	search := make([]string, 0, len(in.SearchDomains))
	for _, d := range in.SearchDomains {
		if d != "." {
			search = append(search, d)
		}
	}
	if len(search) > 0 {
		b.WriteString("        search:\n")
		for _, d := range search {
			fmt.Fprintf(&b, "          - %s\n", d)
		}
	}
	if in.OverrideDHCP {
		b.WriteString("      dhcp4-overrides:\n        use-dns: false\n")
		b.WriteString("      dhcp6-overrides:\n        use-dns: false\n")
	}

	return b.String()
}

// renderRoutes is the netplan config of the routes part of an interface,
// under id, its netplan definition.
func renderRoutes(
	id string,
	section string,
	routes []Route,
) string {
	var b strings.Builder
	b.WriteString("network:\n  version: 2\n")
	fmt.Fprintf(&b, "  %s:\n    %s:\n      routes:\n", section, id)
	for _, r := range routes {
		fmt.Fprintf(&b, "        - to: %s\n          via: %s\n", r.Destination, r.Via)
		if r.Metric > 0 {
			fmt.Fprintf(&b, "          metric: %d\n", r.Metric)
		}
	}

	return b.String()
}

// netplanDef is one definition of a netplan file of osapi, with the keys
// that the render functions write.
type netplanDef struct {
	DHCP4      bool           `yaml:"dhcp4"`
	DHCP6      bool           `yaml:"dhcp6"`
	Addresses  []string       `yaml:"addresses"`
	Routes     []netplanRoute `yaml:"routes"`
	MTU        int            `yaml:"mtu"`
	MACAddress string         `yaml:"macaddress"`
	WakeOnLAN  bool           `yaml:"wakeonlan"`
	// Nameservers holds the resolvers of the dns part.
	Nameservers struct {
		Addresses []string `yaml:"addresses"`
		Search    []string `yaml:"search"`
	} `yaml:"nameservers"`
	// DHCP4Overrides is false use-dns when the dns part drops what DHCP gives.
	DHCP4Overrides struct {
		UseDNS *bool `yaml:"use-dns"`
	} `yaml:"dhcp4-overrides"`
}

// netplanRoute is one route of a definition.
type netplanRoute struct {
	To     string `yaml:"to"`
	Via    string `yaml:"via"`
	Metric int    `yaml:"metric"`
}

// parseFile is the section and the one definition of a netplan file of osapi,
// which each render function writes.
func parseFile(
	data []byte,
) (string, netplanDef, error) {
	var doc struct {
		Network map[string]yaml.Node `yaml:"network"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return "", netplanDef{}, err
	}
	for section, node := range doc.Network {
		if section == "version" {
			continue
		}
		var byID map[string]netplanDef
		if err := node.Decode(&byID); err != nil {
			return "", netplanDef{}, err
		}
		for _, def := range byID {
			return section, def, nil
		}
	}

	return "", netplanDef{}, nil
}

// configOf is the config part in a definition that renderConfig wrote, in
// section. A default route is a gateway of its family.
func configOf(
	section string,
	def netplanDef,
) *Config {
	c := &Config{
		DHCP4:      def.DHCP4,
		DHCP6:      def.DHCP6,
		Addresses:  def.Addresses,
		MTU:        def.MTU,
		MACAddress: def.MACAddress,
		WakeOnLAN:  def.WakeOnLAN,
	}
	if section == dummySection {
		c.Type = types.InterfaceDummy
	}
	for _, r := range def.Routes {
		if r.To != "default" {
			continue
		}
		if net.ParseIP(r.Via).To4() != nil {
			c.Gateway4 = r.Via
		} else {
			c.Gateway6 = r.Via
		}
	}

	return c
}

// dnsOf is the dns part in a definition that renderDNS wrote.
func dnsOf(
	def netplanDef,
) *DNS {
	return &DNS{
		Servers:       def.Nameservers.Addresses,
		SearchDomains: def.Nameservers.Search,
		OverrideDHCP:  def.DHCP4Overrides.UseDNS != nil && !*def.DHCP4Overrides.UseDNS,
	}
}

// routesOf is the routes part in a definition that renderRoutes wrote.
func routesOf(
	def netplanDef,
) []Route {
	routes := make([]Route, 0, len(def.Routes))
	for _, r := range def.Routes {
		routes = append(routes, Route{Destination: r.To, Via: r.Via, Metric: r.Metric})
	}

	return routes
}
