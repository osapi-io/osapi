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
// Package relay is the sink type acme.relay of the audit log.
package relay

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/osapi-io/osapi/pkg/sdk/extension/sink"
)

// Config is the config block of a sink of acme.relay.
type Config struct {
	// Path is the file that the sink appends each entry to.
	Path string `mapstructure:"path" validate:"required" doc:"The absolute path of the file that the sink appends each entry to, as one line of JSON."`
}

// Sink is the definition of acme.relay.
var Sink = sink.Register(sink.Define(
	"acme.relay",
	"Appends each audit entry to a file, as one line of JSON.",
	Check,
	Open,
))

// Check refuses a path that is not absolute. The struct rule refuses an
// empty path.
func Check(
	c Config,
) error {
	if c.Path != "" && !filepath.IsAbs(c.Path) {
		return errors.New("path is not absolute: give the full path of the file")
	}

	return nil
}

// Open is the sender of a sink of c. It does not open the file: each batch
// does.
func Open(
	c Config,
	_ sink.Env,
) (sink.Sender, error) {
	send := func(_ context.Context, batch []sink.Entry) error {
		var buf bytes.Buffer
		for _, e := range batch {
			buf.Write(e.JSON)
			buf.WriteByte('\n')
		}
		f, err := os.OpenFile(c.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		if _, err := f.Write(buf.Bytes()); err != nil {
			_ = f.Close()

			return err
		}

		return f.Close()
	}

	return sink.Sender{Destination: c.Path, Send: send}, nil
}
