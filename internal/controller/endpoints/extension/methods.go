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

package extension

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ErrNotFound is an extension that the deny list does not have.
var ErrNotFound = errors.New("not on the deny list")

// Disable puts the extension of in on the deny list of the fleet, with the
// subject of the token and the time. The controller then refuses the routes
// and the jobs of the extension and stops its reconcilers, and the agents do
// not run its behaviors and skip its gohai collector. The API audits the
// request. The code of the extension is still in each binary.
func Disable(
	ctx context.Context,
	d Deps,
	in DisableInput,
) (struct{}, error) {
	return struct{}{}, d.Jobs.DisableExtension(ctx, types.ExtensionDenial{
		Name: in.Name, Version: in.Body.Version, Reason: in.Body.Reason,
		By: authtoken.SubjectFrom(ctx), At: now().UTC(),
	})
}

// Enable takes the entry of the extension of in off the deny list. An entry
// that the list does not have is ErrNotFound.
func Enable(
	ctx context.Context,
	d Deps,
	in EnableInput,
) (struct{}, error) {
	err := d.Jobs.EnableExtension(ctx, in.Name, in.Body.Version)
	if errors.Is(err, job.ErrNotFound) {
		return struct{}{}, endpoint.Errorf(ErrNotFound, "%s", err.Error())
	}

	return struct{}{}, err
}

// now is time.Now, which a test replaces.
var now = time.Now

// List is each extension of the fleet: one item for each version of each
// extension that an agent or a controller reports, with the hosts that have
// it, by name and then by version. A scoped token gets only the agents of
// its hosts, and no controller.
func List(
	ctx context.Context,
	d Deps,
	_ ListInput,
) (ListResponse, error) {
	agents, err := d.Jobs.ListAgents(ctx)
	if err != nil {
		return ListResponse{}, err
	}
	components, err := d.Jobs.ListComponents(ctx)
	if err != nil {
		return ListResponse{}, err
	}
	denials, err := d.Jobs.ExtensionDenials(ctx)
	if err != nil {
		return ListResponse{}, err
	}
	items := []Item{}
	add := func(e types.Extension, host string, controller bool) {
		i := slices.IndexFunc(items, func(it Item) bool {
			return it.Name == e.Name && it.Module == e.Module &&
				it.ModuleVersion == e.ModuleVersion && it.Sum == e.Sum
		})
		if i < 0 {
			vendor, _, _ := strings.Cut(e.Name, ".")
			items = append(items, Item{
				Name: e.Name, Kind: e.Kind, Vendor: vendor, Module: e.Module,
				ModuleVersion: e.ModuleVersion, Sum: e.Sum, Hosts: []string{},
			})
			i = len(items) - 1
		}
		if controller {
			items[i].Controllers = append(items[i].Controllers, host)
		} else {
			items[i].Hosts = append(items[i].Hosts, host)
		}
	}
	for _, a := range agents {
		if !authtoken.Sees(ctx, a.Hostname) {
			continue
		}
		for _, e := range a.Extensions {
			add(e, a.Hostname, false)
		}
	}
	if len(authtoken.TargetsFrom(ctx)) == 0 {
		for _, c := range components {
			if types.ComponentType(c.Type) != types.ComponentController {
				continue
			}
			for _, e := range c.Extensions {
				add(e, c.Hostname, true)
			}
		}
	}
	verified := extensions.Mark(d.Extensions.Verify(ctx, asExtensions(items)), denials)
	for i := range items {
		items[i].SumStatus = verified[i].SumStatus
		items[i].Disabled = verified[i].Disabled
		slices.Sort(items[i].Hosts)
		slices.Sort(items[i].Controllers)
	}
	slices.SortFunc(items, func(a, b Item) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), semver.Compare(a.ModuleVersion, b.ModuleVersion))
	})

	return ListResponse{Items: items, TotalItems: len(items)}, nil
}

// asExtensions are the items as extensions, for the check of each hash.
func asExtensions(
	items []Item,
) []types.Extension {
	out := make([]types.Extension, 0, len(items))
	for _, it := range items {
		out = append(out, types.Extension{
			Name: it.Name, Kind: it.Kind, Module: it.Module,
			ModuleVersion: it.ModuleVersion, Sum: it.Sum,
		})
	}

	return out
}
