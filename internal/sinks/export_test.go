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

package sinks

import (
	"context"
	"time"

	"github.com/osapi-io/osapi/internal/audit/sink"
	"github.com/osapi-io/osapi/internal/config"
)

// Send sends entries, each a JSON document with the time at, as one batch
// to the sink spec: through the sender of its type, with resolve for the
// secret of a webhook and hostname for each syslog message.
func Send(
	ctx context.Context,
	spec config.AuditSink,
	resolve config.Resolver,
	hostname string,
	at time.Time,
	entries ...string,
) error {
	r := &Runner{opts: Options{Resolve: resolve, Hostname: hostname}}
	s, err := r.sinkOf(spec)
	if err != nil {
		return err
	}
	batch := make([]sink.Entry, 0, len(entries))
	for _, e := range entries {
		batch = append(batch, sink.Entry{Time: at, JSON: []byte(e)})
	}

	return s.send(ctx, batch)
}

// Destination is destination, for the tests of what a webhook shows of its
// URL.
func Destination(
	raw string,
) string {
	return destination(raw)
}

// Secret is the value of ref, as a sink whose config block is block reads
// it through its Env, with resolve as the vaults.
func Secret(
	ctx context.Context,
	resolve config.Resolver,
	block map[string]any,
	ref string,
) ([]byte, error) {
	r := &Runner{opts: Options{Resolve: resolve}}

	return r.secretOf(config.AuditSink{Name: "hook", Config: block})(ctx, ref)
}
