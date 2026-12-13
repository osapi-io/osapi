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

	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
)

// ErrOff is a controller with no bucket for the spec.
var ErrOff = errors.New("the controller keeps no Cluster spec: set nats.cluster.bucket")

// Get is the spec and its revision.
func Get(
	ctx context.Context,
	d Deps,
	_ GetInput,
) (Detail, error) {
	if d.Store == nil {
		return Detail{}, ErrOff
	}
	spec, revision, err := d.Store.Get(ctx)
	if err != nil {
		return Detail{}, err
	}

	return Detail{Revision: int(revision), Spec: spec}, nil
}

// Update checks the spec of the file, and writes it in place of the
// revision that the writer read.
func Update(
	ctx context.Context,
	d Deps,
	in UpdateInput,
) (UpdateResult, error) {
	if d.Store == nil {
		return UpdateResult{}, ErrOff
	}
	spec, err := clusterspec.Parse(in.File)
	if err != nil {
		return UpdateResult{}, endpoint.Errorf(clusterspec.ErrInvalid, "%s", err.Error())
	}
	revision, err := d.Store.Put(ctx, spec, uint64(in.Revision))
	if err != nil {
		return UpdateResult{}, err
	}

	return UpdateResult{Revision: int(revision)}, nil
}
