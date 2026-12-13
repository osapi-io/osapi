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
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// sysClassNet has a directory for each link of the host.
const sysClassNet = "/sys/class/net"

// debian keeps each part of an interface in a netplan file of its own, and
// applies it with netplan.
type debian struct {
	files *files
	h     host.Host
	fs    avfs.VFS
	exec  host.Exec
}

// newDebian writes through the files of netplan, which decline a host where
// managedfile has no provider.
func newDebian(
	h host.Host,
) (Provider, error) {
	f, err := newFiles(h)
	if err != nil {
		return nil, err
	}

	return &debian{files: f, h: h, fs: h.FS, exec: h.Exec}, nil
}

// pathOf is the netplan file of part of the interface name.
func pathOf(
	name string,
	part Part,
) string {
	switch part {
	case PartDNS:
		return NetplanDir + "/osapi-dns-" + name + ".yaml"
	case PartRoutes:
		return NetplanDir + "/osapi-" + name + "-routes.yaml"
	default:
		return NetplanDir + "/osapi-" + name + ".yaml"
	}
}

// Get reads each part from its file. A part with no file is not kept. A
// file that cannot be read is an error, not a missing part: a write would
// drop what the file has.
func (d *debian) Get(
	ctx context.Context,
	name string,
) (Entry, error) {
	e := Entry{Name: name}
	for _, part := range PartConfig.Values() {
		path := pathOf(name, part)
		data, _, err := ReadFile(ctx, d.h, path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return Entry{}, fmt.Errorf("read %s: %w", path, err)
		}
		section, def, err := parseFile(data)
		if err != nil {
			return Entry{}, fmt.Errorf("read %s: %w", path, err)
		}
		switch part {
		case PartConfig:
			e.Config = configOf(section, def)
		case PartDNS:
			e.DNS = dnsOf(def)
		default:
			e.Routes = routesOf(def)
		}
	}

	return e, nil
}

// Set writes the file of the part. The dns part goes under the netplan
// definition that matches the interface, such as cloud-init's all for en*,
// so each interface it matches gets the resolvers: netplan ignores a second
// definition of an interface. The config and routes parts go only under the
// interface's own definition: an interface that a match defines is refused,
// because the change would go on each interface it matches, now and later.
// A dummy goes under dummy-devices, where netplan makes it.
func (d *debian) Set(
	ctx context.Context,
	in UpdateInput,
) (bool, error) {
	part, err := partOf(in)
	if err != nil {
		return false, err
	}
	def := d.files.Interface(ctx, in.Name)
	if part != PartDNS && def.ID != in.Name {
		return false, fmt.Errorf(
			"interface %q is in netplan definition %q, a match that also takes %s: "+
				"give the interface a definition of its own first",
			in.Name, def.ID, def.others(in.Name),
		)
	}
	var content string
	switch part {
	case PartConfig:
		section := def.Section
		if in.Config.Type == types.InterfaceDummy {
			section = dummySection
		}
		content = renderConfig(def.ID, section, *in.Config)
	case PartDNS:
		content = renderDNS(def.ID, def.Section, *in.DNS)
	default:
		content = renderRoutes(def.ID, def.Section, in.Routes)
	}
	changed, err := d.files.Apply(ctx, file{
		Path: pathOf(in.Name, part), Content: content, Metadata: in.Metadata,
	})
	if err != nil && strings.Contains(err.Error(), "unknown key '"+dummySection+"'") {
		return false, fmt.Errorf(
			"the netplan of this host does not have %s, which netplan 0.107 added: %w",
			dummySection, err)
	}

	return changed, err
}

// Remove removes the file of the part, and applies what is left. netplan
// apply leaves the link of a dummy after its config part goes, so Remove
// deletes it.
func (d *debian) Remove(
	ctx context.Context,
	name string,
	part Part,
) (bool, error) {
	path := pathOf(name, part)
	dummy := false
	if part == PartConfig {
		// A file that is not there has nothing to remove.
		data, _, err := ReadFile(ctx, d.h, path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, fmt.Errorf("read %s: %w", path, err)
		}
		dummy = strings.Contains(string(data), "\n  "+dummySection+":\n")
	}
	changed, err := d.files.Remove(ctx, path)
	if err != nil || !changed || !dummy {
		return changed, err
	}
	if _, err := d.fs.Stat(sysClassNet + "/" + name); err != nil {
		return true, nil
	}
	if _, err := d.exec.RunPrivilegedCmd(ctx, "ip", []string{"link", "delete", name}); err != nil {
		return true, fmt.Errorf("delete the link of dummy interface %q: %w", name, err)
	}

	return true, nil
}
