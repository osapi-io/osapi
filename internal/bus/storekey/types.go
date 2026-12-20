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

package storekey

import (
	"context"

	"github.com/avfs/avfs"
)

// The names in store_dir that a rotation uses.
const (
	// RotateDir is the directory of a rotation in store_dir. It holds the
	// old store, in jetstream/, and the ID of the new key, in key_id.
	RotateDir = "rotate"
	// KeyIDFile is the file in RotateDir with the ID of the new key.
	KeyIDFile = "key_id"
	// StreamsDir is the directory of the streams in a store_dir of NATS.
	StreamsDir = "jetstream"
)

// NATSUnit is the unit of systemd that runs the embedded NATS server.
const NATSUnit = "osapi-nats"

// The actions of systemctl on the unit of NATS that a rotation runs.
const (
	ActionStop     = "stop"
	ActionStart    = "start"
	ActionIsActive = "is-active"
)

// Store is a JetStream store: Dir is the store_dir of NATS, which has
// jetstream/, and Key is the key that encrypts it.
type Store struct {
	Dir string
	Key string
}

// Count is what a copy of one stream holds: the counts of its messages and
// of its consumers, the same on the old store and on the new one.
type Count struct {
	Account   string
	Stream    string
	Messages  uint64
	Consumers int
}

// Rotation is a rotation of the key of the JetStream store of the embedded
// NATS server.
type Rotation struct {
	FS avfs.VFS
	// StoreDir is nats.server.store_dir, and KeyFile is
	// nats.server.jetstream.key_file.
	StoreDir string
	KeyFile  string
	// NewKey is the new key: 32 bytes as hex.
	NewKey string
	// Unit runs systemctl with the action on the unit of NATS, such as
	// ActionStop. The unit is Type=notify, so a start returns when NATS is
	// ready.
	Unit func(ctx context.Context, action string) error
}

// Result is a rotation that completed: the ID of the new key, and each
// stream that the new store has.
type Result struct {
	KeyID   string
	Streams []Count
}
