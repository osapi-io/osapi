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

package snapshot

import (
	"context"

	"github.com/avfs/avfs"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/config"
)

// JetStream is the access to NATS that save and restore use. Dial gives
// one.
type JetStream interface {
	// StreamInfo tells whether the stream name is there.
	StreamInfo(ctx context.Context, name string) (*jetstream.StreamInfo, error)
	// StreamRead reads up to count messages of the stream name from the
	// sequence from, with no wait for more.
	StreamRead(ctx context.Context, name string, from uint64, count int) ([]jetstream.Msg, error)
	// PublishMsg writes msg, with its headers, to the stream of its subject.
	PublishMsg(ctx context.Context, msg *nats.Msg) error
}

// Deps is what save and restore use.
type Deps struct {
	// Config names the stores, and controller.nats the connection.
	Config config.Config
	// FS holds the snapshot file.
	FS avfs.VFS
	// Dial connects to NATS as the controller does, and returns what
	// closes the connection.
	Dial func(ctx context.Context, conn config.NATSConnection) (JetStream, func(), error)
	// Version is the release of this osapi, such as v0.5.0, or empty for a
	// build that is not a release.
	Version func() string
	// Tracer starts the tracer of the service name, and returns what stops
	// it.
	Tracer func(ctx context.Context, name string) (func(context.Context) error, error)
	// Audit writes an entry to the audit log of the controller, or is nil.
	Audit func(ctx context.Context, e audit.Entry) error
}
