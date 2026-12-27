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

package managedfile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// Settle ends the pending change that job made to path. A confirmed change
// becomes the managed version: its content and metadata, or the file's
// removal. A change that is not confirmed is dropped, and the managed version
// stays as it was. A record with no pending change of job is left as it is.
// The times of the record are now, the time of the host's clock. The
// host's machine ID keys the record.
func Settle(
	ctx context.Context,
	state behavior.FileState,
	bucket string,
	machineID string,
	path string,
	job string,
	confirmed bool,
	now time.Time,
) error {
	key := StateKey(machineID, path)
	entry, err := state.KVGet(ctx, bucket, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read state: %w", err)
	}
	var s State
	if err := json.Unmarshal(entry.Value(), &s); err != nil {
		return fmt.Errorf("%s: %w", path, ErrUnreadable)
	}
	if s.Pending == nil || s.Pending.JobID != job {
		return nil
	}
	if confirmed {
		at := now.UTC().Format(time.RFC3339)
		if s.Pending.Removal {
			s.UndeployedAt = at
		} else {
			s.SHA256 = s.Pending.SHA256
			s.Metadata = s.Pending.Metadata
			s.DeployedAt = at
			s.UndeployedAt = ""
		}
	}
	s.Pending = nil
	data, err := marshalJSON(s)
	if err != nil {
		return fmt.Errorf("marshal state: %w", err)
	}
	if _, err := state.KVPut(ctx, bucket, key, data); err != nil {
		return fmt.Errorf("update state: %w", err)
	}

	return nil
}
