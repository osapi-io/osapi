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

// Package sink is the kit of a sink type of the audit log: a receiver that
// the controller pushes each audit entry to, such as a webhook, a syslog
// server or an OTLP log receiver. A sink of controller.audit.sinks names
// its type and has the config block of the type. osapi gives each sink a
// durable consumer of the audit stream, the retries, the backlog, a
// reconciler, the spans and the metrics: a type only sends a batch.
//
// The built-in types of osapi are written with this package:
//
//	var Sink = sink.Register(sink.Define(
//		"acme.relay", "Posts each batch to the relay of Acme.",
//		check, // func(cfg Config) error, or nil
//		open,  // func(cfg Config, env sink.Env) (sink.Sender, error)
//	))
//
// Config is the struct of the config block. Each field has a mapstructure
// name, a doc tag and its validate rules, which osapi config validate and
// osapi cluster validate check. The name of a built-in type has no dot. The
// name of the type of an extension is <vendor>.<name>.
package sink

import (
	"context"
	"time"

	"github.com/osapi-io/osapi/internal/audit/sink"
	"github.com/osapi-io/osapi/internal/wiring"
)

// Entry is one audit entry as a sink gets it.
type Entry struct {
	// Seq is the sequence of the entry in the audit stream. A receiver
	// drops an entry that it got again by the id in JSON.
	Seq uint64
	// Time is the time of the entry.
	Time time.Time
	// Action is what the entry did: its action, such as agent.admit, or the
	// operation ID of a request through the API, such as PutNodeHostname.
	Action string
	// JSON is the entry as the stream keeps it, with seq.
	JSON []byte
}

// Env is what osapi gives a type when it opens a sink.
type Env struct {
	// Name is the name of the sink in controller.audit.sinks.
	Name string
	// Hostname is the host of the controller.
	Hostname string
	// Secret reads the value of a reference, secret://<vault>/<key>. Read
	// it for each batch, so a new value takes effect at the next batch, and
	// put it in no error.
	// It reads only a reference that the config block of the sink names,
	// and refuses each other.
	Secret func(ctx context.Context, ref string) ([]byte, error)
}

// Sender is one open sink.
type Sender struct {
	// Destination is where the sink sends, for a person: a URL with no
	// user and no query, or an address. It has no secret.
	Destination string
	// Send sends one batch, oldest first, before ctx ends. An error is a
	// batch that the receiver did not take: osapi tries it again.
	Send func(ctx context.Context, batch []Entry) error
}

// Sink is a defined sink type. Define makes one, and Register adds it to
// osapi.
type Sink struct {
	t sink.Type
}

// Name is the name of the type, such as webhook.
func (s *Sink) Name() string {
	return s.t.Name
}

// Define makes a sink type with its name, a sentence that says what it
// does, check and open. check, when it is not nil, gives each problem of a
// config block that its struct rules cannot give, joined with errors.Join.
// open makes the sender of one sink from its config block. It does not
// connect: Send does.
func Define[C any](
	name string,
	does string,
	check func(cfg C) error,
	open func(cfg C, env Env) (Sender, error),
) *Sink {
	var in func(cfg C, env sink.Env) (sink.Sender, error)
	if open != nil {
		in = func(cfg C, env sink.Env) (sink.Sender, error) {
			out, err := open(cfg, Env(env))
			if err != nil || out.Send == nil {
				return sink.Sender{Destination: out.Destination}, err
			}

			return sink.Sender{
				Destination: out.Destination,
				Send: func(ctx context.Context, batch []sink.Entry) error {
					entries := make([]Entry, len(batch))
					for i, e := range batch {
						entries[i] = Entry(e)
					}

					return out.Send(ctx, entries)
				},
			}, nil
		}
	}

	return &Sink{t: sink.Define(name, does, check, in)}
}

// Register adds s to osapi and returns it, so that a package defines and
// registers its type in one statement, in init:
//
//	var Sink = sink.Register(sink.Define(...))
//
// A second type with the same name stops the start of osapi with an error
// that names the two packages.
func Register(
	s *Sink,
) *Sink {
	sink.RegisterBy(s.t, wiring.Caller())

	return s
}
