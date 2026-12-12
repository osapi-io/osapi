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
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// NetworkManagerDir is where NetworkManager reads its keyfiles, and where
// the provider of the other families writes osapi's own: one for each
// interface, named osapi-<interface>.nmconnection.
const NetworkManagerDir = "/etc/NetworkManager/system-connections"

// errNotLoaded is a keyfile that NetworkManager refused.
var errNotLoaded = errors.New("NetworkManager did not load it")

// networkManager loads a keyfile with nmcli connection load, and applies it
// with nmcli connection up. A load of a removed keyfile drops its profile, and
// NetworkManager connects the interface with its next profile.
func networkManager(
	e host.Exec,
) program {
	load := step{"nmcli connection load", func(ctx context.Context, path string) (string, error) {
		out, err := e.RunPrivilegedCmd(ctx, "nmcli", []string{"connection", "load", path})
		// nmcli exits 0 when NetworkManager refuses the keyfile, and says so.
		if err == nil && strings.Contains(out, "Could not load file") {
			err = errNotLoaded
		}

		return out, err
	}}
	up := step{"nmcli connection up", func(ctx context.Context, path string) (string, error) {
		return e.RunPrivilegedCmd(
			ctx,
			"nmcli",
			[]string{
				"connection",
				"up",
				"id",
				strings.TrimSuffix(filepath.Base(path), ".nmconnection"),
			},
		)
	}}

	// NetworkManager has no check of a keyfile on a copy: a pending change
	// loads the written keyfile, and a refusal rolls it back.
	return program{
		dir: NetworkManagerDir, ext: ".nmconnection", kind: "NetworkManager",
		load: load, apply: up, drop: load, pending: []step{load, up},
	}
}

// linux keeps the parts of an interface in one profile of NetworkManager,
// osapi-<name>: one profile is active on an interface at a time, and
// NetworkManager does not merge profiles.
type linux struct {
	files *files
	h     host.Host
	exec  host.Exec
}

// newLinux writes through the keyfiles of NetworkManager, which decline a
// host where managedfile has no provider.
func newLinux(
	h host.Host,
) (Provider, error) {
	f, err := filesOf(h, networkManager)
	if err != nil {
		return nil, err
	}

	return &linux{files: f, h: h, exec: h.Exec}, nil
}

// KeyfileOf is the keyfile of the profile of osapi of the interface name.
func KeyfileOf(
	name string,
) string {
	return NetworkManagerDir + "/osapi-" + name + ".nmconnection"
}

// dummyBase is the base of a dummy that osapi makes, which has no profile
// before osapi's.
var dummyBase = base{
	Type: "dummy",
	IPv4: ipConfig{Method: "disabled"},
	IPv6: ipConfig{Method: "ignore"},
}

// DummyKeyfile is the keyfile of osapi of a dummy that osapi made, with the
// parts given: for the examples of the behaviors that write through
// netconfig.
func DummyKeyfile(
	name string,
	c *Config,
	dns *DNS,
	routes []Route,
) string {
	// The examples give a profile that NetworkManager takes.
	content, _ := profile{Base: dummyBase, Config: c, DNS: dns, Routes: routes}.render(name)

	return content
}

// Get reads each part from the user data of the keyfile.
func (d *linux) Get(
	ctx context.Context,
	name string,
) (Entry, error) {
	p, _, err := d.read(ctx, name)
	if err != nil {
		return Entry{}, err
	}

	return Entry{Name: name, Config: p.Config, DNS: p.DNS, Routes: p.Routes}, nil
}

// Set writes the part into the profile of the interface, loads it and
// activates it. At the first write, the profile that is active on the
// interface is the base that each part goes over.
func (d *linux) Set(
	ctx context.Context,
	in UpdateInput,
) (bool, error) {
	part, err := partOf(in)
	if err != nil {
		return false, err
	}
	p, ok, err := d.read(ctx, in.Name)
	if err != nil {
		return false, err
	}
	if !ok {
		p.Base, err = d.base(ctx, in.Name)
		if err != nil && part != PartConfig {
			return false, err
		}
		// A config part sets the IP config itself: it is how an interface
		// with no base that osapi copies gets a config of osapi.
		if err != nil {
			p.Base = dummyBase
			p.Base.Type = typeOf(in.Config.Type)
		}
	}
	switch part {
	case PartConfig:
		p.Config = in.Config
	case PartDNS:
		p.DNS = in.DNS
	default:
		p.Routes = in.Routes
	}

	f, err := d.fileOf(in.Name, p)
	if err != nil {
		return false, err
	}

	return d.files.Apply(ctx, f)
}

// Remove drops the part from the profile. When no part is left, the keyfile
// goes, and NetworkManager connects the interface with its next profile.
func (d *linux) Remove(
	ctx context.Context,
	name string,
	part Part,
) (bool, error) {
	p, ok, err := d.read(ctx, name)
	if err != nil || !ok {
		return false, err
	}
	switch {
	case part == PartConfig && p.Config != nil:
		p.Config = nil
	case part == PartDNS && p.DNS != nil:
		p.DNS = nil
	case part == PartRoutes && p.Routes != nil:
		p.Routes = nil
	default:
		return false, nil
	}
	if p.Config == nil && p.DNS == nil && p.Routes == nil {
		return d.files.Remove(ctx, KeyfileOf(name))
	}

	f, err := d.fileOf(name, p)
	if err != nil {
		return false, err
	}

	return d.files.Apply(ctx, f)
}

// fileOf is the keyfile of p for the interface name. Its record has the
// interface: the keyfile holds each part.
func (d *linux) fileOf(
	name string,
	p profile,
) (file, error) {
	content, err := p.render(name)

	return file{
		Path:     KeyfileOf(name),
		Content:  content,
		Metadata: map[string]string{"domain": "netconfig", "interface": name},
	}, err
}

// read is the profile that the keyfile of the interface keeps, and whether
// the interface has one.
func (d *linux) read(
	ctx context.Context,
	name string,
) (profile, bool, error) {
	path := KeyfileOf(name)
	data, _, err := ReadFile(ctx, d.h, path)
	if errors.Is(err, fs.ErrNotExist) {
		return profile{}, false, nil
	}
	if err != nil {
		return profile{}, false, fmt.Errorf("read %s: %w", path, err)
	}
	p, err := parseKeyfile(data)
	if err != nil {
		return profile{}, false, fmt.Errorf("read %s: %w", path, err)
	}

	return p, true, nil
}

// baseFields are the fields of the base profile that the provider copies, in
// the order that nmcli prints them, one on each line.
var baseFields = []string{
	"connection.type", "connection.master", "802-1x.eap",
	"ipv4.method", "ipv4.addresses", "ipv4.gateway", "ipv4.dns", "ipv4.dns-search",
	"ipv4.ignore-auto-dns", "ipv4.routes",
	"ipv6.method", "ipv6.addresses", "ipv6.gateway", "ipv6.dns", "ipv6.dns-search",
	"ipv6.ignore-auto-dns", "ipv6.routes",
	"802-3-ethernet.mtu", "802-3-ethernet.cloned-mac-address",
}

// unescape undoes the escapes of nmcli --get-values in one value.
var unescape = strings.NewReplacer(`\\`, `\`, `\:`, `:`)

// base reads the profile that is active on the interface name, as the agent:
// NetworkManager gives no secret to that read. It refuses a profile with a
// setting that osapi does not copy.
func (d *linux) base(
	ctx context.Context,
	name string,
) (base, error) {
	first := fmt.Sprintf("interface %q", name)
	fix := ": give the interface a config of osapi first, with interface create"
	out, err := d.exec.RunCmd(
		ctx,
		"nmcli",
		[]string{"-g", "GENERAL.CON-UUID", "device", "show", name},
	)
	id := strings.TrimSpace(out)
	if err != nil || id == "" {
		return base{}, errors.New(first + " has no active profile of NetworkManager" + fix)
	}
	out, err = d.exec.RunCmd(ctx, "nmcli",
		[]string{"-g", strings.Join(baseFields, ","), "connection", "show", "uuid", id})
	if err != nil {
		return base{}, fmt.Errorf("read the profile of %s: %w", first, err)
	}
	v := strings.Split(out, "\n")
	for len(v) < len(baseFields) {
		v = append(v, "")
	}
	for i := range v {
		v[i] = unescape.Replace(strings.TrimSpace(v[i]))
	}
	t := map[string]string{"802-3-ethernet": "ethernet", "dummy": "dummy"}[v[0]]
	switch {
	case t == "":
		return base{}, fmt.Errorf(
			"%s has a profile of type %s, which osapi does not copy%s",
			first,
			v[0],
			fix,
		)
	case v[1] != "":
		return base{}, fmt.Errorf("%s has a profile that is a port of %s%s", first, v[1], fix)
	case v[2] != "":
		return base{}, fmt.Errorf(
			"%s has a profile with 802.1X, which osapi does not copy%s",
			first,
			fix,
		)
	}
	b := base{Type: t, MACAddress: v[18]}
	b.MTU, _ = strconv.Atoi(v[17])
	for i, c := range []*ipConfig{&b.IPv4, &b.IPv6} {
		f := v[3+7*i : 10+7*i]
		routes, err := routesOfNM(f[6])
		if err != nil {
			return base{}, fmt.Errorf("%s has %w, which osapi does not copy%s", first, err, fix)
		}
		*c = ipConfig{
			Method: f[0], Addresses: list(f[1], ", "), Gateway: f[2],
			DNS: list(f[3], ","), DNSSearch: list(f[4], ","), IgnoreAutoDNS: f[5] == "yes",
			Routes: routes,
		}
	}

	return b, nil
}

// list is the items of the value v of nmcli, which sep separates.
func list(
	v string,
	sep string,
) []string {
	if v == "" {
		return nil
	}

	return strings.Split(v, sep)
}

// routesOfNM is the routes of the value v of nmcli, such as
// "203.0.113.0/24 192.0.2.1 100, 198.51.100.0/24 192.0.2.1". A route with an
// attribute, such as a table, is an error.
func routesOfNM(
	v string,
) ([]Route, error) {
	var out []Route
	for _, r := range list(v, ", ") {
		f := strings.Fields(r)
		if len(f) > 3 || strings.Contains(r, "=") {
			return nil, fmt.Errorf("the route %s", r)
		}
		route := Route{Destination: f[0]}
		if len(f) > 1 {
			route.Via = f[1]
		}
		if len(f) > 2 {
			route.Metric, _ = strconv.Atoi(f[2])
		}
		out = append(out, route)
	}

	return out, nil
}

// profile is the profile of osapi of an interface: the base, and each part
// over it. The keyfile keeps it in its user data, which NetworkManager keeps
// and does not use.
type profile struct {
	Base   base
	Config *Config
	DNS    *DNS
	Routes []Route
}

// base is the profile that was active on the interface before the first
// write of osapi: its type and IP config.
type base struct {
	Type       string   `json:"type"`
	IPv4       ipConfig `json:"ipv4"`
	IPv6       ipConfig `json:"ipv6"`
	MTU        int      `json:"mtu,omitempty"`
	MACAddress string   `json:"mac_address,omitempty"`
}

// ipConfig is the IP config of one family of a profile.
type ipConfig struct {
	Method        string   `json:"method,omitempty"`
	Addresses     []string `json:"addresses,omitempty"`
	Gateway       string   `json:"gateway,omitempty"`
	DNS           []string `json:"dns,omitempty"`
	DNSSearch     []string `json:"dns_search,omitempty"`
	IgnoreAutoDNS bool     `json:"ignore_auto_dns,omitempty"`
	Routes        []Route  `json:"routes,omitempty"`
}

// typeOf is the type of profile of an interface of type t.
func typeOf(
	t types.InterfaceType,
) string {
	if t == types.InterfaceDummy {
		return "dummy"
	}

	return "ethernet"
}

// userKeys are the keys of the user data of osapi, in the order of the
// keyfile.
var userKeys = []string{"osapi.base", "osapi.config", "osapi.dns", "osapi.routes"}

// parseKeyfile reads the profile from the user data of a keyfile of osapi.
func parseKeyfile(
	data []byte,
) (profile, error) {
	var p profile
	targets := map[string]any{
		"osapi.base":   &p.Base,
		"osapi.config": &p.Config,
		"osapi.dns":    &p.DNS,
		"osapi.routes": &p.Routes,
	}
	user := false
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.HasPrefix(line, "[") {
			user = line == "[user]"

			continue
		}
		k, v, _ := strings.Cut(line, "=")
		target, ok := targets[k]
		if !user || !ok {
			continue
		}
		if err := json.Unmarshal([]byte(v), target); err != nil {
			return profile{}, fmt.Errorf("%s: %w", k, err)
		}
	}

	return p, nil
}

// noDNS are the methods of a family that NetworkManager does not configure:
// it refuses a profile with a DNS server or a search domain of that family.
var noDNS = map[string]bool{"disabled": true, "ignore": true}

// render is the keyfile of the profile of the interface name: the base, then
// each part over it. Its UUID comes from its name, so the same parts give the
// same keyfile. It refuses DNS of a family that the profile does not
// configure, as NetworkManager does when it loads the keyfile.
func (p profile) render(
	name string,
) (string, error) {
	t, v4, v6 := p.Base.Type, p.Base.IPv4, p.Base.IPv6
	mtu, mac, wol := p.Base.MTU, p.Base.MACAddress, false
	if c := p.Config; c != nil {
		if c.Type != "" {
			t = typeOf(c.Type)
		}
		a4, a6 := byFamily(c.Addresses)
		v4.Method, v4.Addresses, v4.Gateway = methodOf(c.DHCP4, a4, "disabled"), a4, c.Gateway4
		v6.Method, v6.Addresses, v6.Gateway = methodOf(c.DHCP6, a6, "ignore"), a6, c.Gateway6
		mtu, mac, wol = cmp.Or(c.MTU, mtu), cmp.Or(c.MACAddress, mac), c.WakeOnLAN
	}
	if dns := p.DNS; dns != nil {
		if len(dns.Servers) > 0 {
			v4.DNS, v6.DNS = byFamily(dns.Servers)
		}
		// The search domains go on a family that NetworkManager configures.
		switch {
		case len(dns.SearchDomains) == 0:
		case noDNS[v4.Method] && !noDNS[v6.Method]:
			v6.DNSSearch = dns.SearchDomains
		default:
			v4.DNSSearch = dns.SearchDomains
		}
		v4.IgnoreAutoDNS, v6.IgnoreAutoDNS = dns.OverrideDHCP, dns.OverrideDHCP
	}
	for _, r := range p.Routes {
		if strings.Contains(r.Destination, ":") {
			v6.Routes = append(slices.Clone(v6.Routes), r)
		} else {
			v4.Routes = append(slices.Clone(v4.Routes), r)
		}
	}

	for _, f := range []struct {
		family, key string
		c           ipConfig
	}{{"IPv4", "ipv4", v4}, {"IPv6", "ipv6", v6}} {
		if noDNS[f.c.Method] && (len(f.c.DNS) > 0 || len(f.c.DNSSearch) > 0) {
			return "", fmt.Errorf(
				"interface %q has DNS of %s, and its profile has %s.method %s, which takes none: "+
					"give the interface an %s address or DHCP first, with interface update",
				name, f.family, f.key, f.c.Method, f.family)
		}
	}

	profileName := "osapi-" + name
	var b strings.Builder
	fmt.Fprintf(
		&b,
		"[connection]\nid=%s\nuuid=%s\ntype=%s\ninterface-name=%s\nautoconnect-priority=999\n",
		profileName,
		uuid.NewSHA1(uuid.Nil, []byte(profileName)),
		cmp.Or(t, "ethernet"),
		name,
	)
	if mtu != 0 || mac != "" || wol {
		b.WriteString("\n[ethernet]\n")
		if mac != "" {
			fmt.Fprintf(&b, "cloned-mac-address=%s\n", mac)
		}
		if mtu != 0 {
			fmt.Fprintf(&b, "mtu=%d\n", mtu)
		}
		if wol {
			// The flag of magic packets.
			b.WriteString("wake-on-lan=64\n")
		}
	}
	v4.write(&b, "ipv4")
	v6.write(&b, "ipv6")
	b.WriteString("\n[user]\norg.freedesktop.NetworkManager.origin=osapi\n")
	for i, v := range []any{p.Base, p.Config, p.DNS, p.Routes} {
		if s := jsonOf(v); s != "null" {
			fmt.Fprintf(&b, "%s=%s\n", userKeys[i], s)
		}
	}

	return b.String(), nil
}

// write writes the group of the IP config c of a keyfile.
func (c ipConfig) write(
	b *strings.Builder,
	group string,
) {
	fmt.Fprintf(b, "\n[%s]\n", group)
	if c.Method != "" {
		fmt.Fprintf(b, "method=%s\n", c.Method)
	}
	for i, a := range c.Addresses {
		fmt.Fprintf(b, "address%d=%s\n", i+1, a)
	}
	if c.Gateway != "" {
		fmt.Fprintf(b, "gateway=%s\n", c.Gateway)
	}
	if len(c.DNS) > 0 {
		fmt.Fprintf(b, "dns=%s;\n", strings.Join(c.DNS, ";"))
	}
	if len(c.DNSSearch) > 0 {
		fmt.Fprintf(b, "dns-search=%s;\n", strings.Join(c.DNSSearch, ";"))
	}
	if c.IgnoreAutoDNS {
		b.WriteString("ignore-auto-dns=true\n")
	}
	for i, r := range c.Routes {
		via := cmp.Or(
			r.Via,
			map[bool]string{false: "0.0.0.0", true: "::"}[strings.Contains(r.Destination, ":")],
		)
		fmt.Fprintf(b, "route%d=%s,%s", i+1, r.Destination, via)
		if r.Metric != 0 {
			fmt.Fprintf(b, ",%d", r.Metric)
		}
		b.WriteString("\n")
	}
}

// byFamily splits addresses into IPv4 and IPv6.
func byFamily(
	addresses []string,
) (v4 []string, v6 []string) {
	for _, a := range addresses {
		if strings.Contains(a, ":") {
			v6 = append(v6, a)
		} else {
			v4 = append(v4, a)
		}
	}

	return v4, v6
}

// methodOf is the method of a family: auto with DHCP, manual with a static
// address, else none.
func methodOf(
	dhcp bool,
	addresses []string,
	none string,
) string {
	switch {
	case dhcp:
		return "auto"
	case len(addresses) > 0:
		return "manual"
	default:
		return none
	}
}

// jsonOf is v in JSON, as a value of the keyfile: one line, with no escape of
// HTML, as GKeyFile reads it back.
func jsonOf(
	v any,
) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)

	return strings.TrimSuffix(b.String(), "\n")
}
