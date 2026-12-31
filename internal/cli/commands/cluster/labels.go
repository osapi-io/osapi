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
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/client"
)

// joined is a host of the file that had an agent before the run, and its
// open connection.
type joined struct {
	Host
	sh Shell
}

// setLabels gives the agent of each host of hosts the labels of the file,
// in the config that the controller keeps for the agent and signs, after the
// run wrote the spec. The agent applies it at once, with no restart, also
// when its build is the same. Each host names its agent; two hosts with one
// name are an error, and the agent of the name must have the address of its
// host. old are the hosts of the spec before the run. It reads the config of
// each agent, and writes it only when its labels differ. It gives the
// address of each host whose labels it wrote.
func setLabels(
	ctx context.Context,
	c *client.Client,
	hosts []joined,
	old []client.ClusterHost,
) ([]string, error) {
	names := make([]string, 0, len(hosts))
	by := map[string]string{}
	for _, h := range hosts {
		res, err := run(ctx, h.sh, h.Address, []string{"hostname"}, nil)
		if err != nil {
			return nil, err
		}
		name := strings.TrimSpace(string(res.Stdout))
		if other, ok := by[name]; ok {
			return nil, fmt.Errorf("the hosts %s and %s each name their agent %s", other,
				h.Address, name)
		}
		by[name] = h.Address
		names = append(names, name)
	}
	var wrote []string
	for i, h := range hosts {
		changed, err := setLabel(ctx, c, h, names[i], old)
		if err != nil {
			return nil, err
		}
		if changed {
			wrote = append(wrote, h.Address)
		}
	}

	return wrote, nil
}

// setLabel gives the agent name of h the labels of h, when the labels that
// count for it are others, and keeps its other keys. Each label key has one
// owner, and the stored spec is the record: a key of h in old, the spec
// before the run, or in the file is of the file, and each other key is of
// a person, and stays. A key of a person can be of the join token or of the
// config. The write sends only the labels of a person, and the controller
// adds the labels of h from the spec that the run wrote, and removes each
// other key of the join token. The agent must have the address of h. Its
// span has the host, the agent and whether the labels changed, and it gives
// whether they changed.
func setLabel(
	ctx context.Context,
	c *client.Client,
	h joined,
	name string,
	old []client.ClusterHost,
) (changed bool, err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "cluster.agent.labels",
		trace.WithAttributes(
			attribute.String("osapi.host", h.Address),
			attribute.String("osapi.agent", name),
		),
	)
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()
	var info client.AgentInfo
	// The install restarts the controller after a new build: ask again
	// until it answers. An agent that restarts, as after the reconcile of
	// the apply before, is not in the registry until it starts.
	if err := wait(ctx, func() error {
		r, err := c.Agent.Get(ctx, name)
		if err == nil {
			info = r.Data
		}
		if missing := new(client.NotFoundError); errors.As(err, &missing) {
			return err
		}

		return answered(err)
	}); err != nil {
		return false, fmt.Errorf("read the agent %s: %w", name, err)
	}
	if err := ownedBy(ctx, info, h.Address); err != nil {
		return false, err
	}
	r, err := c.Agent.Getconfig(ctx, name)
	if err != nil {
		return false, fmt.Errorf("read the config of the agent %s: %w", name, err)
	}
	cfg := r.Data
	var before map[string]string
	if i := slices.IndexFunc(old, func(o client.ClusterHost) bool {
		return o.MachineID == info.MachineID
	}); i >= 0 {
		before = old[i].Labels
	}
	// The labels that count are of the join token and of the config. The
	// config also gives its keys when the controller could not count them.
	hand := map[string]string{}
	maps.Copy(hand, info.Labels)
	maps.Copy(hand, cfg.Labels)
	maps.DeleteFunc(hand, func(k, _ string) bool {
		_, was := before[k]
		_, is := h.Labels[k]

		return was || is
	})
	want := maps.Clone(hand)
	maps.Copy(want, h.Labels)
	changed = !maps.Equal(info.Labels, want)
	span.SetAttributes(attribute.Bool("osapi.changed", changed))
	if !changed {
		return false, nil
	}
	if _, err := c.Agent.Setconfig(ctx, name, client.AgentSetconfigInput{
		Labels: hand, MaxJobs: cfg.MaxJobs, LogLevel: cfg.LogLevel,
		FactsInterval: cfg.FactsInterval,
	}); err != nil {
		return false, fmt.Errorf("set the labels of the agent %s: %w", name, err)
	}

	return true, nil
}

// lookupHost gives the addresses of a name. Tests swap it.
var lookupHost = net.DefaultResolver.LookupHost

// ownedBy is nil when the agent of info is the agent of the host at
// address, a host or host:port of the file: the name of the host is the
// name or the FQDN of the agent, or an address of the host is an address
// of an interface of the agent. Addresses compare as IPs, so each form of
// one IPv6 address matches.
func ownedBy(
	ctx context.Context,
	info client.AgentInfo,
	address string,
) error {
	host := hostOf(address)
	if hasName(info, host) {
		return nil
	}
	ips, err := addressesOf(ctx, host)
	if err != nil {
		return fmt.Errorf("resolve the host %s, to check that the agent %s is its own: %w",
			host, info.Hostname, err)
	}
	if hasAddress(info, ips) {
		return nil
	}

	return fmt.Errorf("the agent %s does not have the address of the host %s, which names it: "+
		"give the host its own name", info.Hostname, address)
}

// hasName is whether host is the name or the FQDN of the agent of info.
func hasName(
	info client.AgentInfo,
	host string,
) bool {
	return strings.EqualFold(host, info.Hostname) || strings.EqualFold(host, info.FQDN)
}

// addressesOf are the addresses of host, a name or an address.
func addressesOf(
	ctx context.Context,
	host string,
) ([]string, error) {
	if net.ParseIP(host) != nil {
		return []string{host}, nil
	}

	return lookupHost(ctx, host)
}

// hasAddress is whether one of ips is an address of an interface of the
// agent of info.
func hasAddress(
	info client.AgentInfo,
	ips []string,
) bool {
	for _, i := range info.Interfaces {
		for _, a := range []string{i.IPv4, i.IPv6} {
			if ip := net.ParseIP(a); ip != nil && slices.ContainsFunc(ips, func(s string) bool {
				return ip.Equal(net.ParseIP(s))
			}) {
				return true
			}
		}
	}

	return false
}
