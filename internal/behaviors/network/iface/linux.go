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

package iface

import (
	"context"
	"fmt"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/network/netconfig"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// linux reads through gohai, and writes an interface's config as the config
// part of the interface, through the netconfig behavior.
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

// Create writes the interface's config. When osapi already has a config of
// the interface, it changes nothing: update replaces it.
func (d *linux) Create(
	ctx context.Context,
	in Config,
) (bool, error) {
	if d.container || d.netconfig == nil {
		return false, behavior.ErrUnsupported
	}
	has, err := d.has(ctx, in.Name)
	if err != nil || has {
		return false, err
	}

	return d.write(ctx, in)
}

// Update writes the interface's config over the one osapi has.
func (d *linux) Update(
	ctx context.Context,
	in Config,
) (bool, error) {
	if d.container || d.netconfig == nil {
		return false, behavior.ErrUnsupported
	}
	has, err := d.has(ctx, in.Name)
	if err != nil {
		return false, err
	}
	if !has {
		return false, fmt.Errorf(
			"osapi has no config of interface %q: %w",
			in.Name,
			behavior.ErrNotFound,
		)
	}

	return d.write(ctx, in)
}

// Remove drops osapi's config of the interface. netconfig deletes the link
// of a dummy that its config made.
func (d *linux) Remove(
	ctx context.Context,
	name string,
) (bool, error) {
	if d.container || d.netconfig == nil {
		return false, behavior.ErrUnsupported
	}
	result, err := behavior.Call(ctx, netconfig.Behavior, netconfig.Delete, d.netconfig,
		netconfig.DeleteInput{Name: name, Part: netconfig.PartConfig})

	return result.Changed, err
}

// has reports whether osapi has a config part of the interface.
func (d *linux) has(
	ctx context.Context,
	name string,
) (bool, error) {
	e, err := behavior.Call(ctx, netconfig.Behavior, netconfig.Get, d.netconfig,
		netconfig.GetInput{Name: name})

	return e.Config != nil, err
}

// write writes the interface's config part. An interface the host does not
// have is not found, but for a dummy, which the provider makes: netplan lists
// only the interfaces it manages, so gohai answers that.
func (d *linux) write(
	ctx context.Context,
	in Config,
) (bool, error) {
	if in.Type != types.InterfaceDummy {
		if _, err := d.Interface(ctx, in.Name); err != nil {
			return false, err
		}
	}
	result, err := behavior.Call(
		ctx,
		netconfig.Behavior,
		netconfig.Update,
		d.netconfig,
		netconfig.UpdateInput{
			Name: in.Name,
			Config: &netconfig.Config{
				Type: in.Type, DHCP4: in.DHCP4, DHCP6: in.DHCP6, Addresses: in.Addresses,
				Gateway4: in.Gateway4, Gateway6: in.Gateway6, MTU: in.MTU,
				MACAddress: in.MACAddress, WakeOnLAN: in.WakeOnLAN,
			},
			Metadata: map[string]string{"domain": "interface", "interface": in.Name},
		},
	)

	return result.Changed, err
}
