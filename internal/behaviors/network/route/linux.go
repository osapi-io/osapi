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

package route

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/osapi-io/gohai/pkg/gohai/collectors/network"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/network/netconfig"
)

// linux reads through gohai, and writes osapi's routes of an interface as
// the routes part of the interface, through the netconfig behavior. Each
// write reads the part, changes one route, and writes the part again; the
// last route that goes removes the part.
type linux struct {
	*reader
	netconfig netconfig.Provider
	container bool
}

// newLinux builds the provider. With no netconfig provider, as on a family
// that netconfig does not write or a host with no store for managed files,
// each write is skipped.
func newLinux(
	h host.Host,
) (Provider, error) {
	return &linux{
		reader:    &reader{src: h.Sources()},
		netconfig: host.Require[netconfig.Provider](h, netconfig.Behavior),
		container: h.Container,
	}, nil
}

// Set writes the route in of its interface.
func (d *linux) Set(
	ctx context.Context,
	in Route,
	create bool,
) (bool, error) {
	if d.container || d.netconfig == nil {
		return false, behavior.ErrUnsupported
	}
	name := in.Name
	r := netconfig.Route{Destination: canon(in.Destination), Via: in.Via, Metric: in.Metric}
	if err := check(r); err != nil {
		return false, err
	}
	kept, err := d.kept(ctx, name)
	if err != nil {
		return false, err
	}
	have := kept.Routes
	i := slices.IndexFunc(
		have,
		func(h netconfig.Route) bool { return h.Destination == r.Destination },
	)
	switch {
	case i >= 0 && have[i] == r:
		return false, nil
	case i >= 0 && create:
		return false, fmt.Errorf("osapi has a route to %s of %s via %s: update changes it",
			r.Destination, name, have[i].Via)
	case i < 0 && !create:
		return false, fmt.Errorf(
			"osapi has no route to %s of %s: %w",
			r.Destination,
			name,
			behavior.ErrNotFound,
		)
	case i >= 0:
		have[i] = r
	default:
		have = append(have, r)
	}
	if err := d.reaches(ctx, name, r.Via, kept.Config); err != nil {
		return false, err
	}

	return d.write(ctx, name, have)
}

// Remove drops osapi's route to destination of the interface, and the
// routes part with its last route.
func (d *linux) Remove(
	ctx context.Context,
	name string,
	destination string,
) (bool, error) {
	if d.container || d.netconfig == nil {
		return false, behavior.ErrUnsupported
	}
	kept, err := d.kept(ctx, name)
	if err != nil {
		return false, err
	}
	have := kept.Routes
	i := slices.IndexFunc(have, func(h netconfig.Route) bool {
		return h.Destination == canon(destination)
	})
	if i < 0 {
		return false, nil
	}
	have = slices.Delete(have, i, i+1)
	if len(have) > 0 {
		return d.write(ctx, name, have)
	}
	result, err := behavior.Call(ctx, netconfig.Behavior, netconfig.Delete, d.netconfig,
		netconfig.DeleteInput{Name: name, Part: netconfig.PartRoutes})

	return result.Changed, err
}

// kept is what osapi keeps of the interface, with the routes of its routes
// part: none when osapi keeps no such part. A part from before canon has a
// destination in the spelling it was given, so each one is compared in the
// one spelling.
func (d *linux) kept(
	ctx context.Context,
	name string,
) (netconfig.Entry, error) {
	e, err := behavior.Call(ctx, netconfig.Behavior, netconfig.Get, d.netconfig,
		netconfig.GetInput{Name: name})
	if err != nil {
		return netconfig.Entry{}, err
	}
	e.Routes = slices.Clone(e.Routes)
	for i := range e.Routes {
		e.Routes[i].Destination = canon(e.Routes[i].Destination)
	}

	return e, nil
}

// reaches refuses a gateway that the interface cannot reach: the host adds no
// route through it, and nothing reports that. It reaches a gateway in a
// network that it has now, or in one of config, the addresses that osapi gave
// it: an interface with no link does not have them yet. An IPv6 link-local
// gateway is on the link of each interface.
func (d *linux) reaches(
	ctx context.Context,
	name string,
	via string,
	config *netconfig.Config,
) error {
	gateway := net.ParseIP(via)
	if gateway.To4() == nil && gateway.IsLinkLocalUnicast() {
		return nil
	}
	info, readErr, err := d.read(ctx)
	if err != nil {
		return err
	}
	i, err := find(info, name)
	if err != nil {
		return err
	}
	all := networks(i, config)
	for _, n := range all {
		if _, n, err := net.ParseCIDR(n); err == nil && n.Contains(gateway) {
			return nil
		}
	}
	if len(all) == 0 {
		all = []string{"none"}
	}
	// Only the host has the networks of the interface: no rule can see them.
	err = fmt.Errorf("%w: %s cannot reach the gateway %s, which is in no network of it: %s",
		behavior.ErrInvalid, name, via, strings.Join(all, ", "))
	if readErr != nil {
		return fmt.Errorf("%w (a part of the read failed: %w)", err, readErr)
	}

	return err
}

// networks is the networks on the link of i, sorted: those of its addresses,
// of the addresses of config, and of its routes with no gateway, such as the
// one to the gateway of a /32 address. A default route is not one.
func networks(
	i network.Interface,
	config *netconfig.Config,
) []string {
	var out []string
	for _, a := range i.Addresses {
		out = append(out, canon(a.Addr+"/"+strconv.Itoa(a.Prefixlen)))
	}
	if config != nil {
		for _, a := range config.Addresses {
			out = append(out, canon(a))
		}
	}
	for _, r := range i.Routes {
		// ip prints a route to one address with no prefix.
		to := r.Destination
		if ip := net.ParseIP(to); ip.To4() != nil {
			to += "/32"
		} else if ip != nil {
			to += "/128"
		}
		if r.Gateway == "" && r.Destination != "default" {
			out = append(out, canon(to))
		}
	}
	slices.Sort(out)

	return slices.Compact(out)
}

// write writes the interface's routes part. An interface the host does not
// have is not found, as gohai reads it.
func (d *linux) write(
	ctx context.Context,
	name string,
	routes []netconfig.Route,
) (bool, error) {
	if _, err := d.Routes(ctx, name); err != nil {
		return false, err
	}
	result, err := behavior.Call(
		ctx,
		netconfig.Behavior,
		netconfig.Update,
		d.netconfig,
		netconfig.UpdateInput{
			Name:     name,
			Routes:   routes,
			Metadata: map[string]string{"domain": "route", "interface": name},
		},
	)

	return result.Changed, err
}

// canon is the network of a destination, in one spelling: 192.0.2.5/24 is
// 192.0.2.0/24, and an IPv6 network is in lower case and compressed. Thus two
// spellings of one route are the same route. A destination that does not
// parse stays as it is, for check and the validate tag to refuse.
func canon(
	destination string,
) string {
	_, n, err := net.ParseCIDR(destination)
	if err != nil {
		return destination
	}

	return n.String()
}

// notDefault reports whether destination is not a default route: a network
// with a prefix. A destination that does not parse is not one, for the cidr
// rule to refuse.
func notDefault(
	destination string,
) bool {
	_, dest, err := net.ParseCIDR(destination)
	if err != nil {
		return true
	}
	ones, _ := dest.Mask.Size()

	return ones > 0
}

// check refuses a default route, which osapi does not write: a wrong one cuts
// the host off, and the interface behavior sets the gateway. It refuses a
// gateway of the other family, which the validate tags of the two fields
// cannot see. The tags have checked each one alone, but a destination that
// does not parse is refused here too, for a call that skipped them.
func check(
	r netconfig.Route,
) error {
	_, dest, err := net.ParseCIDR(r.Destination)
	if err != nil {
		return fmt.Errorf("%s is not a network in CIDR notation: %w", r.Destination, err)
	}
	if !notDefault(r.Destination) {
		return fmt.Errorf("%s is a default route, which osapi does not write: "+
			"give the interface a gateway with osapi client node interface", r.Destination)
	}
	if (net.ParseIP(r.Via).To4() == nil) != (dest.IP.To4() == nil) {
		return fmt.Errorf(
			"the gateway %s is not an address of the family of %s",
			r.Via,
			r.Destination,
		)
	}

	return nil
}
