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

package cluster

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/avfs/avfs"
	"gopkg.in/yaml.v3"

	"github.com/osapi-io/osapi/internal/cli/commands/controllercmd"
	"github.com/osapi-io/osapi/internal/validation"
)

// defaultFile is the name of the cluster file when --file names none, in the
// directory of the config file of osapi.
const defaultFile = "osapi-cluster.yaml"

// Load reads the cluster file at path, and checks it before the command
// connects to a host: one host has the controller, and NATS with it until
// osapi-io/osapi#1991 is built, no other host has NATS, each host has an
// agent, no address is in the file two times, the host of the controller has
// no remove, only a host with remove has a machine ID, and the config obeys
// the rules of the Cluster spec. A file with no url gets the one of defaultURL.
func Load(
	ctx context.Context,
	fs avfs.VFS,
	path string,
) (File, error) {
	data, err := fs.ReadFile(path)
	if err != nil {
		return File{}, fmt.Errorf("read the cluster file: %w", err)
	}
	var f File
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return File{}, fmt.Errorf("parse %s: %w", path, err)
	}
	f.URL = cmp.Or(f.URL, f.defaultURL())
	if msg, ok := validation.Struct(ctx, f); !ok {
		return File{}, fmt.Errorf("%s: %s", path, msg)
	}
	if problems := f.configProblems(); len(problems) > 0 {
		return File{}, fmt.Errorf("%s: %s", path, strings.Join(problems, "; "))
	}
	controllers := 0
	seen := map[string]bool{}
	for _, h := range f.Hosts {
		if seen[h.Address] {
			return File{}, fmt.Errorf("%s: the host %s is in the file two times", path, h.Address)
		}
		seen[h.Address] = true
		for k, v := range h.Labels {
			// The labels go to osapi install as key=value,key=value.
			if strings.ContainsAny(k+v, ",=") {
				return File{}, fmt.Errorf("%s: the host %s has the label %q=%q: "+
					"a label has no , and no =", path, h.Address, k, v)
			}
		}
		controller := slices.Contains(h.Roles, RoleController)
		nats := slices.Contains(h.Roles, RoleNATS)
		switch {
		case controller && !nats, nats && !controller:
			return File{}, fmt.Errorf("%s: the host %s: %w", path, h.Address, errSplit)
		case h.Remove && controller:
			return File{}, fmt.Errorf("%s: the host %s has remove and the controller: the "+
				"controller and NATS do the removal, so their host cannot leave", path, h.Address)
		case h.MachineID != "" && !h.Remove:
			return File{}, fmt.Errorf("%s: the host %s has machine_id and no remove: apply reads "+
				"the machine ID of a host that stays from its agent", path, h.Address)
		case !slices.Contains(h.Roles, RoleAgent):
			return File{}, fmt.Errorf("%s: the host %s has no agent: each host that the "+
				"command installs runs one", path, h.Address)
		}
		if controller {
			controllers++
		}
	}
	for p := range f.Binaries {
		if !slices.Contains(platforms, p) {
			return File{}, fmt.Errorf(
				"%s: binaries has %s: give linux/amd64 or linux/arm64",
				path,
				p,
			)
		}
	}
	if controllers != 1 {
		return File{}, fmt.Errorf("%s: %d hosts have the controller: give it to one", path,
			controllers)
	}

	return f, nil
}

// configProblems are the rules that the config of f breaks: those of the
// Cluster spec, and no key of the tracing when f has tracing, so each value
// has one source.
func (f File) configProblems() []string {
	problems := f.Config.Problems()
	if f.Tracing == nil {
		return problems
	}
	for _, keys := range []map[string]string{f.Config.NATS, f.Config.Controller, f.Config.Agent} {
		for _, k := range slices.Sorted(maps.Keys(keys)) {
			if strings.HasPrefix(k, tracingSection) {
				problems = append(problems,
					"config has "+k+", and the file has tracing: give it in one of them")
			}
		}
	}

	return problems
}

// defaultURL is the API of a new controller on its host in f, or "" when no
// host has the controller. It is https, as an http URL turns the TLS of the
// API off.
func (f File) defaultURL() string {
	i := slices.IndexFunc(f.Hosts, func(h Host) bool {
		return slices.Contains(h.Roles, RoleController)
	})
	if i < 0 {
		return ""
	}

	return "https://" + net.JoinHostPort(hostOf(f.Hosts[i].Address),
		strconv.Itoa(controllercmd.Defaults.API.Port))
}

// hostOf is address, a host or host:port of the file, with no port of SSH
// and no brackets of an IPv6 address.
func hostOf(
	address string,
) string {
	if h, _, err := net.SplitHostPort(address); err == nil {
		return h
	}

	return strings.TrimSuffix(strings.TrimPrefix(address, "["), "]")
}

// platforms are the platforms of a host, which a release has a binary of.
var platforms = []string{"linux/amd64", "linux/arm64"}

// errSplit is NATS and the controller on different hosts, which the
// install cannot do until osapi-io/osapi#1991 is built: the install of the
// controller reads files that NATS makes on the same host.
var errSplit = errors.New("give nats and controller to the same host: " +
	"the install of the controller reads files that NATS makes on its host")

// ordered are the hosts of f, the host of the controller first: each other
// host joins it.
func (f File) ordered() []Host {
	var first, rest []Host
	for _, h := range f.Hosts {
		if slices.Contains(h.Roles, RoleController) {
			first = append(first, h)

			continue
		}
		rest = append(rest, h)
	}

	return append(first, rest...)
}
