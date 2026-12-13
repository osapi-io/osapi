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

package dns

import (
	"context"
	"errors"
	"fmt"

	"github.com/osapi-io/gohai/pkg/gohai/collectors/network"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/network/netconfig"
)

// linux reads through gohai, and sets the resolvers as the dns part of the
// interface, through the netconfig behavior.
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

// Set writes the dns part of the interface. An empty list writes nothing for
// that list, so the interface keeps the servers or domains that DHCP gives
// it, as they change. With overrideDHCP, DHCP gives none, so an empty list
// keeps the interface's current servers or domains, written in the part. In
// a container the runtime owns resolv.conf, so it reports skipped.
func (d *linux) Set(
	ctx context.Context,
	in UpdateInput,
) (bool, error) {
	if d.container || d.netconfig == nil {
		return false, behavior.ErrUnsupported
	}
	if len(in.Servers) == 0 && len(in.SearchDomains) == 0 {
		return false, fmt.Errorf("give servers or search domains: nothing to set")
	}
	if err := d.has(ctx, in.InterfaceName); err != nil {
		return false, err
	}
	servers, domains := in.Servers, in.SearchDomains
	if in.OverrideDHCP && (len(servers) == 0 || len(domains) == 0) {
		// An interface with no resolvers yet, such as one with a static
		// address, is not found, and starts from none. Another error stops
		// the update: with no current list, the list that the input leaves
		// out would be wiped.
		current, err := d.Resolvers(ctx, in.InterfaceName)
		if err != nil && !errors.Is(err, behavior.ErrNotFound) {
			return false, err
		}
		if len(servers) == 0 {
			servers = current.Servers
		}
		if len(domains) == 0 {
			domains = current.SearchDomains
		}
	}
	result, err := behavior.Call(
		ctx,
		netconfig.Behavior,
		netconfig.Update,
		d.netconfig,
		netconfig.UpdateInput{
			Name: in.InterfaceName,
			DNS: &netconfig.DNS{
				Servers: servers, SearchDomains: domains, OverrideDHCP: in.OverrideDHCP,
			},
			Metadata: map[string]string{"domain": "dns", "interface": in.InterfaceName},
		},
	)

	return result.Changed, err
}

// has is nil when the host has the interface, read through gohai: netplan
// lists only the interfaces it manages.
func (d *linux) has(
	ctx context.Context,
	name string,
) error {
	// A read in part has each interface: a read that fails after the
	// interfaces keeps them.
	out, err := network.NewWith(d.src).Collect(ctx, nil)
	info, ok := out.(*network.Info)
	if !ok || info == nil {
		return fmt.Errorf("read the interfaces: %w", err)
	}
	for _, i := range info.Interfaces {
		if i.Name == name {
			return nil
		}
	}

	return fmt.Errorf("interface %q: %w", name, behavior.ErrNotFound)
}

// Remove drops the dns part of the interface.
func (d *linux) Remove(
	ctx context.Context,
	name string,
) (bool, error) {
	if d.container || d.netconfig == nil {
		return false, behavior.ErrUnsupported
	}
	result, err := behavior.Call(ctx, netconfig.Behavior, netconfig.Delete, d.netconfig,
		netconfig.DeleteInput{Name: name, Part: netconfig.PartDNS})

	return result.Changed, err
}
