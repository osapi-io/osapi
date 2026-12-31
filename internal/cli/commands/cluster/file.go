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
	"fmt"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/avfs/avfs"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"gopkg.in/yaml.v3"

	"github.com/osapi-io/osapi/internal/cli/commands/controllercmd"
	"github.com/osapi-io/osapi/internal/cli/commands/natsserver"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/internal/validation"
)

// defaultFile is the name of the cluster file when --file names none, in the
// directory of the config file of osapi.
//
//hiddendefault:allow the name of the file beside the config file, which the doc of --file names
const defaultFile = "osapi-cluster.yaml"

// Load reads the cluster file at path, and checks it before the command
// connects to a host, as osapi cluster validate does: the rules of the file,
// then the config of each host. Each problem of the config is in the error.
func Load(
	ctx context.Context,
	fs avfs.VFS,
	path string,
) (File, error) {
	f, problems, err := check(ctx, fs, path)
	if err != nil {
		return File{}, err
	}
	if len(problems) > 0 {
		msgs := make([]string, 0, len(problems))
		for _, p := range problems {
			msgs = append(msgs, p.String())
		}

		return File{}, fmt.Errorf("%s: %s", path, strings.Join(msgs, "; "))
	}

	return f, nil
}

// check is the cluster file at path, read and checked, with each problem of
// the config of each host that stays, as the Cluster spec gives it to the
// host: the config of the file with the keys of tracing and of tls.api, then
// the config of the host over it, through clusterspec.HostProblems. A file
// that breaks a rule of the file is the error. It makes the span
// cluster.validate, with the count of the problems and no value of a key.
func check(
	ctx context.Context,
	fs avfs.VFS,
	path string,
) (f File, problems []clusterspec.Problem, err error) {
	ctx, span := otel.Tracer(tracerName).Start(ctx, "cluster.validate")
	defer span.End()
	defer func() {
		span.SetAttributes(attribute.Int("osapi.cluster.problems", len(problems)))
		err = opspan.Status(span, err)
	}()
	f, err = parse(ctx, fs, path)
	if err != nil {
		return File{}, nil, err
	}
	cluster := clusterspec.Spec{Config: specConfig(f)}
	for _, h := range f.Hosts {
		if h.Remove {
			continue
		}
		host := clusterspec.Host{Config: h.Config}
		problems = append(problems, clusterspec.HostProblems(
			ctx,
			h.Address,
			specRoles(h.Roles),
			h.Config,
			func(r clusterspec.HostRole) map[string]any { return cluster.KeysOf(host, r) },
		)...)
	}

	return f, problems, nil
}

// parse reads the cluster file at path, and checks the rules of the file:
// one host has NATS and one has the controller, the same or two, each host
// has an agent, no address is in the file two times, the hosts of NATS and
// of the controller have no remove, only a host with remove has a machine
// ID, and each value of the config has one source. A file with no url gets
// the one of defaultURL.
func parse(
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
		switch {
		case h.Remove && (h.has(RoleController) || h.has(RoleNATS)):
			return File{}, fmt.Errorf(
				"%s: the host %s has remove and the role nats or controller: "+
					"the controller and NATS do the removal, so their host cannot leave",
				path,
				h.Address,
			)
		case h.MachineID != "" && !h.Remove:
			return File{}, fmt.Errorf("%s: the host %s has machine_id and no remove: apply reads "+
				"the machine ID of a host that stays from its agent", path, h.Address)
		case !h.has(RoleAgent):
			return File{}, fmt.Errorf("%s: the host %s has no agent: each host that the "+
				"command installs runs one", path, h.Address)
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
	if problem := f.Rollout.problem(); problem != "" {
		return File{}, fmt.Errorf("%s: rollout: %s", path, problem)
	}

	return f, nil
}

// sizeForm is the form of the size of a batch: a count of hosts, 1 to 1000,
// or a percent of the hosts of the plan, 1% to 100%.
var sizeForm = pattern.New(`^([1-9][0-9]{0,2}|1000|[1-9][0-9]?%|100%)$`)

// problem is what is wrong with r that its tags cannot say, or "": the form
// of each size, and each kind of gate one time in an item. A file with no
// rollout has none.
func (r *Rollout) problem() string {
	if r == nil {
		return ""
	}
	for i, b := range r.Batches {
		if !sizeForm.MatchString(b.Size) {
			return fmt.Sprintf("batch %d has the size %q: give a count of hosts, 1 to 1000, "+
				"or a percent, 1%% to 100%%", i+1, b.Size)
		}
		kinds := map[clusterspec.GateKind]bool{}
		for _, g := range b.Gates {
			if kinds[g.Kind] {
				return fmt.Sprintf("batch %d has the gate %s two times", i+1, g.Kind)
			}
			kinds[g.Kind] = true
		}
	}

	return ""
}

// Problem is what is wrong with the roles of hs, or "": one host has NATS,
// and one has the controller, the same or two.
func (hs Hosts) Problem() string {
	for _, r := range []Role{RoleController, RoleNATS} {
		n := 0
		for _, h := range hs {
			if h.has(r) {
				n++
			}
		}
		if n != 1 {
			return fmt.Sprintf("%d hosts have the role %s: give it to one", n, r)
		}
	}

	return ""
}

// with is the host of hs that has the role r. Load checks that there is one.
func (hs Hosts) with(
	r Role,
) Host {
	for _, h := range hs {
		if h.has(r) {
			return h
		}
	}

	return Host{}
}

// staying is the count of the hosts of hs with no remove.
func (hs Hosts) staying() int {
	n := 0
	for _, h := range hs {
		if !h.Remove {
			n++
		}
	}

	return n
}

// has reports whether h has the role r.
func (h Host) has(
	r Role,
) bool {
	return slices.Contains(h.Roles, r)
}

// staged reports whether h is a host that a rollout stages: only the role
// agent, and no remove.
func (h Host) staged() bool {
	return clusterspec.Host{Roles: specRoles(h.Roles), Remove: h.Remove}.Staged()
}

// split reports whether NATS and the controller are on two hosts.
func (f File) split() bool {
	return !f.Hosts.with(RoleNATS).has(RoleController)
}

// natsURL is where each host reaches NATS when it is on a host of its own:
// the address of that host in f.
func (f File) natsURL() string {
	return "tls://" + net.JoinHostPort(hostOf(f.Hosts.with(RoleNATS).Address),
		strconv.Itoa(natsserver.Defaults.Server.Port))
}

// configProblems are the rules of the file that the config of f and the
// config of each host break: no key of the tracing when f has tracing and no
// key of the TLS of the API when f has tls.api, so each value has one
// source, and tls.api only with an https url, as http turns the TLS of the
// API off.
func (f File) configProblems() []string {
	var problems []string
	api := f.TLS.API.CertFile != ""
	if api && !strings.HasPrefix(f.URL, "https://") {
		problems = append(problems, "tls.api needs an https url")
	}
	configs := map[string]clusterspec.Config{"config": f.Config}
	for _, h := range f.Hosts {
		configs["the config of "+h.Address] = h.Config
	}
	for _, at := range slices.Sorted(maps.Keys(configs)) {
		c := configs[at]
		for _, keys := range []map[string]any{c.NATS, c.Controller, c.Agent} {
			for _, k := range slices.Sorted(maps.Keys(keys)) {
				switch {
				case f.Tracing != nil && strings.HasPrefix(k, tracingSection):
					problems = append(problems,
						at+" has "+k+", and the file has tracing: give it in one of them")
				case api && strings.HasPrefix(k, apiTLSSection):
					problems = append(problems,
						at+" has "+k+", and the file has tls.api: give it in one of them")
				}
			}
		}
	}

	return problems
}

// apiTLSSection is the start of each key of the TLS of the API.
const apiTLSSection = "controller.api.tls."

// defaultURL is the API of a new controller on its host in f, or "" when no
// host has the controller. It is https, as an http URL turns the TLS of the
// API off.
func (f File) defaultURL() string {
	h := f.Hosts.with(RoleController)
	if h.Address == "" {
		return ""
	}

	return "https://" + net.JoinHostPort(hostOf(h.Address),
		strconv.Itoa(controllercmd.Defaults.API.Port))
}

// hostOf is address, a host or host:port of the file, with no port of SSH
// and no brackets of an IPv6 address.
func hostOf(
	address string,
) string {
	return clusterspec.HostOf(address)
}

// platforms are the platforms of a host, which a release has a binary of.
var platforms = []string{"linux/amd64", "linux/arm64"}

// ordered are the hosts of f: the host of NATS, then that of the controller,
// which needs NATS, then each other host, which joins the controller.
func (f File) ordered() []Host {
	out := slices.Clone(f.Hosts)
	rank := func(h Host) int {
		switch {
		case h.has(RoleNATS):
			return 0
		case h.has(RoleController):
			return 1
		}

		return 2
	}
	slices.SortStableFunc(out, func(a, b Host) int { return rank(a) - rank(b) })

	return out
}
