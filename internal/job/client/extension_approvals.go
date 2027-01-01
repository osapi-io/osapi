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

package client

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/bus/kvconflict"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ExtensionApprovals is the approval list of the extensions, in an
// extension.approval.list span: each module that a signature of a build
// asked for, with its state, and each extension that a person disabled. A
// list that nothing wrote is empty.
func (c *Client) ExtensionApprovals(
	ctx context.Context,
) ([]types.ExtensionApproval, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "extension.approval.list")
	defer span.End()
	list, _, err := c.approvals(ctx)
	span.SetAttributes(attribute.Int("osapi.extension.approval.count", len(list)))

	return list, opspan.Status(span, err)
}

// ExtensionDenials is the deny list of the extensions, the denied side of
// the approval list, in an extension.denied.get span: each extension that a
// person disabled in the fleet, and each extension of a module that an admin
// denied, at the version of the module. A list that nothing wrote is empty.
func (c *Client) ExtensionDenials(
	ctx context.Context,
) ([]types.ExtensionDenial, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "extension.denied.get")
	defer span.End()
	list, _, err := c.approvals(ctx)
	if err != nil {
		return nil, opspan.Status(span, err)
	}
	out := []types.ExtensionDenial{}
	for _, a := range list {
		if a.State != types.ExtensionDenied {
			continue
		}
		for _, p := range a.Parts {
			out = append(out, types.ExtensionDenial{
				Name: p.Name, Version: a.ModuleVersion, By: a.DecidedBy, At: a.DecidedAt,
				Reason: a.Reason,
			})
		}
	}

	return out, nil
}

// DisableExtension puts the entry of the kill switch of d on the approval
// list, denied, in place of an entry of the same name and version, in an
// extension.disable span.
func (c *Client) DisableExtension(
	ctx context.Context,
	d types.ExtensionDenial,
) error {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "extension.disable",
		trace.WithAttributes(
			attribute.String("osapi.extension.name", d.Name),
			attribute.String("osapi.extension.version", d.Version),
		),
	)
	defer span.End()
	entry := types.ExtensionApproval{
		ID: approvalID("extension", d.Name, d.Version), State: types.ExtensionDenied,
		ModuleVersion: d.Version, Parts: []types.ExtensionPart{{Name: d.Name}},
		DecidedBy: d.By, DecidedAt: d.At, Reason: d.Reason,
	}
	err := c.writeApprovals(
		ctx,
		func(list []types.ExtensionApproval) ([]types.ExtensionApproval, error) {
			return append(slices.DeleteFunc(list, sameID(entry.ID)), entry), nil
		},
	)

	return opspan.Status(span, err)
}

// EnableExtension takes each denied entry that disables name at version off
// the approval list, in an extension.enable span: the entry of the kill
// switch, and the denied entry of a module that has the extension, whose
// decision covers the whole module. A list with no such entry is
// job.ErrNotFound.
func (c *Client) EnableExtension(
	ctx context.Context,
	name string,
	version string,
) error {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "extension.enable",
		trace.WithAttributes(
			attribute.String("osapi.extension.name", name),
			attribute.String("osapi.extension.version", version),
		),
	)
	defer span.End()
	denies := func(a types.ExtensionApproval) bool {
		return a.State == types.ExtensionDenied && a.ModuleVersion == version &&
			slices.ContainsFunc(a.Parts, func(p types.ExtensionPart) bool { return p.Name == name })
	}
	err := c.writeApprovals(
		ctx,
		func(list []types.ExtensionApproval) ([]types.ExtensionApproval, error) {
			if !slices.ContainsFunc(list, denies) {
				return nil, fmt.Errorf("%w: the deny list has no entry of %s", job.ErrNotFound,
					nameAt(name, version))
			}

			return slices.DeleteFunc(list, denies), nil
		},
	)

	return opspan.Status(span, err)
}

// RequestExtensionApprovals puts a pending entry of each module of requests
// on the approval list, with its parts, who asked and when, in an
// extension.approval.request span with each module. A module that the list
// has at its version with its hash keeps its entry. It gives the entry of
// the list of each request, in order.
func (c *Client) RequestExtensionApprovals(
	ctx context.Context,
	requests []types.ExtensionApproval,
) ([]types.ExtensionApproval, error) {
	modules := make([]string, 0, len(requests))
	for _, r := range requests {
		modules = append(modules, r.Module+"@"+r.ModuleVersion)
	}
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "extension.approval.request",
		trace.WithAttributes(
			attribute.StringSlice("osapi.extension.module", modules),
		),
	)
	defer span.End()
	var out []types.ExtensionApproval
	err := c.writeApprovals(
		ctx,
		func(list []types.ExtensionApproval) ([]types.ExtensionApproval, error) {
			out = make([]types.ExtensionApproval, 0, len(requests))
			for _, r := range requests {
				r.ID = approvalID("module", r.Module, r.ModuleVersion, r.Sum)
				i := slices.IndexFunc(list, sameID(r.ID))
				if i < 0 {
					r.State = types.ExtensionPending
					list = append(list, r)
					i = len(list) - 1
				}
				out = append(out, list[i])
			}

			return list, nil
		},
	)

	return out, opspan.Status(span, err)
}

// DecideExtensionApproval puts the decision of d on the pending entry of the
// ID of d: its state, who decided, when and why, in an
// extension.approval.decide span. It gives the entry. An ID with no pending
// entry is job.ErrNotFound.
func (c *Client) DecideExtensionApproval(
	ctx context.Context,
	d types.ExtensionApproval,
) (types.ExtensionApproval, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "extension.approval.decide",
		trace.WithAttributes(
			attribute.String("osapi.extension.approval.id", d.ID),
			attribute.String("osapi.extension.approval.state", string(d.State)),
		),
	)
	defer span.End()
	var got types.ExtensionApproval
	err := c.writeApprovals(
		ctx,
		func(list []types.ExtensionApproval) ([]types.ExtensionApproval, error) {
			i := slices.IndexFunc(list, func(a types.ExtensionApproval) bool {
				return a.ID == d.ID && a.State == types.ExtensionPending
			})
			if i < 0 {
				return nil, fmt.Errorf("%w: the approval list has no pending entry %s",
					job.ErrNotFound, d.ID)
			}
			list[i].State, list[i].DecidedBy, list[i].DecidedAt = d.State, d.DecidedBy, d.DecidedAt
			list[i].Reason = d.Reason
			got = list[i]

			return list, nil
		},
	)

	return got, opspan.Status(span, err)
}

// approvalID is the ID of the entry of fields: the start of their SHA-256,
// so a request of the same module, version and hash finds its entry.
func approvalID(
	fields ...string,
) string {
	sum := sha256.Sum256([]byte(strings.Join(fields, "\n")))

	return hex.EncodeToString(sum[:8])
}

// sameID matches the entry of id.
func sameID(
	id string,
) func(types.ExtensionApproval) bool {
	return func(a types.ExtensionApproval) bool { return a.ID == id }
}

// nameAt is name, with @version when the version is not empty.
func nameAt(
	name string,
	version string,
) string {
	if version == "" {
		return name
	}

	return name + "@" + version
}

// approvals reads the approval list, and its revision, 0 when there is
// none.
//
// shortcut: one key holds the list, so the max payload of NATS, 1 MiB by
// default, limits it to some hundreds of entries with their powers; give
// each entry a key of its own when a fleet comes near it.
func (c *Client) approvals(
	ctx context.Context,
) ([]types.ExtensionApproval, uint64, error) {
	if c.configBucket == "" {
		return nil, 0, fmt.Errorf("reconcile bucket not configured")
	}
	entry, err := c.natsClient.KVGet(ctx, c.configBucket, bus.ExtensionApprovalsKey)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return []types.ExtensionApproval{}, 0, nil
	}
	if err != nil {
		return nil, 0, fmt.Errorf("read the approval list of the extensions: %w", err)
	}
	var list []types.ExtensionApproval
	if err := json.Unmarshal(entry.Value(), &list); err != nil {
		return nil, 0, fmt.Errorf("the approval list of the extensions: %w", err)
	}

	return list, entry.Revision(), nil
}

// writeApprovals writes the list that change makes of the approval list,
// only over the revision that it read: a change at the same time reads the
// list again, so neither change is lost. A change that fails writes
// nothing.
func (c *Client) writeApprovals(
	ctx context.Context,
	change func([]types.ExtensionApproval) ([]types.ExtensionApproval, error),
) error {
	for range configWriteAttempts {
		list, revision, err := c.approvals(ctx)
		if err != nil {
			return err
		}
		list, err = change(list)
		if err != nil {
			return err
		}
		data, err := c.JSONMarshalFn(list)
		if err != nil {
			return fmt.Errorf("marshal the approval list of the extensions: %w", err)
		}
		if revision == 0 {
			_, err = c.natsClient.KVCreate(ctx, c.configBucket, bus.ExtensionApprovalsKey, data)
		} else {
			_, err = c.natsClient.KVUpdate(ctx, c.configBucket, bus.ExtensionApprovalsKey, data,
				revision)
		}
		if err == nil {
			return nil
		}
		if !kvconflict.Is(err) {
			return fmt.Errorf("write the approval list of the extensions: %w", err)
		}
	}

	return fmt.Errorf(
		"write the approval list of the extensions: it changed %d times while it was written",
		configWriteAttempts,
	)
}
