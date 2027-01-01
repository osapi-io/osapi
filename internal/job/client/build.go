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

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/bus/kvconflict"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// BuildKeys are the build keys of the fleet, in a build.key.list span. A
// fleet with no key has none.
func (c *Client) BuildKeys(
	ctx context.Context,
) ([]types.BuildKey, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "build.key.list")
	defer span.End()
	list, _, err := c.buildKeys(ctx)

	return list, opspan.Status(span, err)
}

// ChangeBuildKeys writes the list that change makes of the build keys, in a
// build.key.update span, only over the revision that it read: a change at
// the same time reads the list again, so neither change is lost. A change
// that fails writes nothing.
func (c *Client) ChangeBuildKeys(
	ctx context.Context,
	change func([]types.BuildKey) ([]types.BuildKey, error),
) error {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "build.key.update")
	defer span.End()

	return opspan.Status(span, c.changeBuildKeys(ctx, change))
}

// changeBuildKeys is ChangeBuildKeys with no span.
func (c *Client) changeBuildKeys(
	ctx context.Context,
	change func([]types.BuildKey) ([]types.BuildKey, error),
) error {
	for range configWriteAttempts {
		list, revision, err := c.buildKeys(ctx)
		if err != nil {
			return err
		}
		list, err = change(list)
		if err != nil {
			return err
		}
		data, err := c.JSONMarshalFn(list)
		if err != nil {
			return fmt.Errorf("marshal the build keys: %w", err)
		}
		if revision == 0 {
			_, err = c.natsClient.KVCreate(ctx, c.configBucket, bus.BuildKeysKey, data)
		} else {
			_, err = c.natsClient.KVUpdate(ctx, c.configBucket, bus.BuildKeysKey, data, revision)
		}
		if err == nil {
			return nil
		}
		if !kvconflict.Is(err) {
			return fmt.Errorf("write the build keys: %w", err)
		}
	}

	return fmt.Errorf("write the build keys: they changed %d times while they were written",
		configWriteAttempts)
}

// buildKeys reads the build keys, and their revision, 0 when there are none.
func (c *Client) buildKeys(
	ctx context.Context,
) ([]types.BuildKey, uint64, error) {
	if c.configBucket == "" {
		return nil, 0, fmt.Errorf("reconcile bucket not configured")
	}
	entry, err := c.natsClient.KVGet(ctx, c.configBucket, bus.BuildKeysKey)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return []types.BuildKey{}, 0, nil
	}
	if err != nil {
		return nil, 0, fmt.Errorf("read the build keys: %w", err)
	}
	var list []types.BuildKey
	if err := json.Unmarshal(entry.Value(), &list); err != nil {
		return nil, 0, fmt.Errorf("the build keys: %w", err)
	}

	return list, entry.Revision(), nil
}

// BuildSignature is the signature of the build with the SHA-256 sha256, in
// a build.signature.get span. A build with no signature is
// job.ErrNotFound.
func (c *Client) BuildSignature(
	ctx context.Context,
	sha256 string,
) (types.BuildSignature, error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "build.signature.get",
		trace.WithAttributes(
			attribute.String("osapi.sha256", sha256),
		),
	)
	defer span.End()
	s, err := c.buildSignature(ctx, sha256)

	return s, opspan.Status(span, err)
}

// buildSignature is BuildSignature with no span.
func (c *Client) buildSignature(
	ctx context.Context,
	sha256 string,
) (types.BuildSignature, error) {
	if c.configBucket == "" {
		return types.BuildSignature{}, fmt.Errorf("reconcile bucket not configured")
	}
	entry, err := c.natsClient.KVGet(ctx, c.configBucket, bus.BuildSignaturePrefix+sha256)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return types.BuildSignature{}, fmt.Errorf("%w: no build with the SHA-256 %s has a "+
			"signature of this fleet", job.ErrNotFound, sha256)
	}
	if err != nil {
		return types.BuildSignature{}, fmt.Errorf("read the signature of %s: %w", sha256, err)
	}
	var s types.BuildSignature
	if err := json.Unmarshal(entry.Value(), &s); err != nil {
		return types.BuildSignature{}, fmt.Errorf("the signature of %s: %w", sha256, err)
	}

	return s, nil
}

// PutBuildSignature writes s, in place of a signature of the same build, in
// a build.signature.put span. The fleet keeps the public key with the key,
// so s is written with no public key and no endorsement.
func (c *Client) PutBuildSignature(
	ctx context.Context,
	s types.BuildSignature,
) error {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "build.signature.put",
		trace.WithAttributes(
			attribute.String("osapi.sha256", s.SHA256),
			attribute.Int("osapi.build.key", s.Key),
		),
	)
	defer span.End()

	return opspan.Status(span, c.putBuildSignature(ctx, s))
}

// putBuildSignature is PutBuildSignature with no span.
func (c *Client) putBuildSignature(
	ctx context.Context,
	s types.BuildSignature,
) error {
	if c.configBucket == "" {
		return fmt.Errorf("reconcile bucket not configured")
	}
	s.PublicKey, s.Endorsement = nil, nil
	data, err := c.JSONMarshalFn(s)
	if err != nil {
		return fmt.Errorf("marshal the signature of %s: %w", s.SHA256, err)
	}
	if _, err := c.natsClient.KVPut(ctx, c.configBucket, bus.BuildSignaturePrefix+s.SHA256,
		data); err != nil {
		return fmt.Errorf("write the signature of %s: %w", s.SHA256, err)
	}

	return nil
}
