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
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/bus/kvconflict"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// ExtensionDenials is the deny list of the extensions, in an
// extension.denied.get span: each extension that a person disabled in the
// fleet. A list that no person wrote is empty.
func (c *Client) ExtensionDenials(
	ctx context.Context,
) ([]types.ExtensionDenial, error) {
	ctx, span := opspan.Start(ctx, tracerName, "extension.denied.get")
	list, _, err := c.denials(ctx)

	return list, opspan.End(span, err)
}

// DisableExtension puts d on the deny list, in place of an entry of the same
// name and version, in an extension.disable span.
func (c *Client) DisableExtension(
	ctx context.Context,
	d types.ExtensionDenial,
) error {
	ctx, span := opspan.Start(ctx, tracerName, "extension.disable",
		attribute.String("osapi.extension.name", d.Name),
		attribute.String("osapi.extension.version", d.Version),
	)
	err := c.writeDenials(ctx, func(list []types.ExtensionDenial) ([]types.ExtensionDenial, error) {
		return append(slices.DeleteFunc(list, same(d.Name, d.Version)), d), nil
	})

	return opspan.End(span, err)
}

// EnableExtension takes the entry of name and version off the deny list, in
// an extension.enable span. A list with no such entry is job.ErrNotFound.
func (c *Client) EnableExtension(
	ctx context.Context,
	name string,
	version string,
) error {
	ctx, span := opspan.Start(ctx, tracerName, "extension.enable",
		attribute.String("osapi.extension.name", name),
		attribute.String("osapi.extension.version", version),
	)
	err := c.writeDenials(ctx, func(list []types.ExtensionDenial) ([]types.ExtensionDenial, error) {
		if !slices.ContainsFunc(list, same(name, version)) {
			return nil, fmt.Errorf("%w: the deny list has no entry of %s", job.ErrNotFound,
				nameAt(name, version))
		}

		return slices.DeleteFunc(list, same(name, version)), nil
	})

	return opspan.End(span, err)
}

// same matches the entry of name at version, where an empty version is
// each version.
func same(
	name string,
	version string,
) func(types.ExtensionDenial) bool {
	return func(d types.ExtensionDenial) bool { return d.Name == name && d.Version == version }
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

// denials reads the deny list, and its revision, 0 when there is none.
func (c *Client) denials(
	ctx context.Context,
) ([]types.ExtensionDenial, uint64, error) {
	if c.configBucket == "" {
		return nil, 0, fmt.Errorf("reconcile bucket not configured")
	}
	entry, err := c.natsClient.KVGet(ctx, c.configBucket, bus.ExtensionsDeniedKey)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return []types.ExtensionDenial{}, 0, nil
	}
	if err != nil {
		return nil, 0, fmt.Errorf("read the deny list of the extensions: %w", err)
	}
	var list []types.ExtensionDenial
	if err := json.Unmarshal(entry.Value(), &list); err != nil {
		return nil, 0, fmt.Errorf("the deny list of the extensions: %w", err)
	}

	return list, entry.Revision(), nil
}

// writeDenials writes the list that change makes of the deny list, only
// over the revision that it read: a change at the same time reads the list
// again, so neither change is lost. A change that fails writes nothing.
func (c *Client) writeDenials(
	ctx context.Context,
	change func([]types.ExtensionDenial) ([]types.ExtensionDenial, error),
) error {
	for range configWriteAttempts {
		list, revision, err := c.denials(ctx)
		if err != nil {
			return err
		}
		list, err = change(list)
		if err != nil {
			return err
		}
		data, err := c.JSONMarshalFn(list)
		if err != nil {
			return fmt.Errorf("marshal the deny list of the extensions: %w", err)
		}
		if revision == 0 {
			_, err = c.natsClient.KVCreate(ctx, c.configBucket, bus.ExtensionsDeniedKey, data)
		} else {
			_, err = c.natsClient.KVUpdate(ctx, c.configBucket, bus.ExtensionsDeniedKey, data,
				revision)
		}
		if err == nil {
			return nil
		}
		if !kvconflict.Is(err) {
			return fmt.Errorf("write the deny list of the extensions: %w", err)
		}
	}

	return fmt.Errorf(
		"write the deny list of the extensions: it changed %d times while it was written",
		configWriteAttempts,
	)
}
