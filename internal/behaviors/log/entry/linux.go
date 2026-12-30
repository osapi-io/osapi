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

package entry

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// linux reads the journal with journalctl. The journal is what journald
// holds now, not a fact of the host, so it is not gohai's.
type linux struct {
	exec behavior.Exec
}

// newLinux is the provider on each Linux host. A container has no journald
// of its own, so its methods report skipped there, as the hand-written log
// domain did.
func newLinux(
	h behavior.Host,
) (Provider, error) {
	if h.Container {
		return nil, behavior.ErrUnsupported
	}

	return &linux{exec: h.Exec}, nil
}

// Entries runs journalctl --output=json with the filters of opts. A
// component of osapi logs into the namespace of osapi on systemd 245 or
// later, so journalctl reads that namespace and the default one for a unit
// of osapi there.
func (l *linux) Entries(
	ctx context.Context,
	opts ListInput,
) ([]Entry, error) {
	a := args(opts)
	if strings.HasPrefix(opts.Unit, "osapi-") && l.namespaced(ctx) {
		a = append([]string{"--namespace=+" + initsys.Namespace}, a...)
	}
	out, err := l.exec.RunCmd(ctx, "journalctl", a)
	if err != nil {
		return nil, fmt.Errorf("read the journal: %w", err)
	}

	return parse(out), nil
}

// namespaced is whether the journalctl of the host reads a namespace: its
// systemd is 245 or later. The first line of journalctl --version is
// systemd and its version, such as systemd 255 (255.4-1ubuntu8).
func (l *linux) namespaced(
	ctx context.Context,
) bool {
	out, err := l.exec.RunCmd(ctx, "journalctl", []string{"--version"})
	fields := strings.Fields(out)
	if err != nil || len(fields) < 2 {
		return false
	}
	v, err := strconv.Atoi(fields[1])

	return err == nil && v >= initsys.NamespaceSystemd
}

// newest is how many entries journalctl reads: one more than the largest
// limit of a list, so the agent knows when the journal has more entries than
// the limit keeps.
const newest = behavior.MaxLimit + 1

// args is journalctl's arguments for opts: the newest entries that its
// filters pass, newest first.
func args(
	opts ListInput,
) []string {
	out := []string{"--output=json"}
	// Each value is in the same argument as its option, so a value that
	// starts with - is never read as an option.
	if opts.Unit != "" {
		out = append(out, "--unit="+opts.Unit)
	}
	if opts.Since != "" {
		out = append(out, "--since="+opts.Since)
	}
	if opts.Priority != "" {
		out = append(out, "--priority="+string(opts.Priority))
	}

	return append(out, "--reverse", "-n", strconv.Itoa(newest))
}

// journalEntry is one line of journalctl --output=json.
type journalEntry struct {
	Timestamp string `json:"__REALTIME_TIMESTAMP"`
	Unit      string `json:"SYSLOG_IDENTIFIER"`
	Priority  string `json:"PRIORITY"`
	Message   field  `json:"MESSAGE"`
	PID       string `json:"_PID"`
}

// field is a journald field. journalctl writes a field that is not valid
// UTF-8, or has control characters, as an array of its bytes, not as a
// string, and one too large to show as null (journalctl(1), --output=json).
type field string

// UnmarshalJSON reads a field as a string or as an array of bytes. null is
// an empty field.
func (f *field) UnmarshalJSON(
	data []byte,
) error {
	var s *string
	if err := json.Unmarshal(data, &s); err == nil {
		if s != nil {
			*f = field(*s)
		}

		return nil
	}
	var b []byte
	if err := json.Unmarshal(data, &b); err != nil {
		return err
	}
	*f = field(strings.ToValidUTF8(string(b), "\uFFFD"))

	return nil
}

// parse reads journalctl --output=json, one entry a line. A line that is
// not an entry is left out.
func parse(
	out string,
) []Entry {
	entries := []Entry{}
	for _, line := range strings.Split(out, "\n") {
		var je journalEntry
		if json.Unmarshal([]byte(strings.TrimSpace(line)), &je) != nil {
			continue
		}
		// journald gives the number of a syslog priority. An entry with no
		// PRIORITY, or one that is not 0 to 7, has none: the name is one
		// of journald's or nothing (osapi-io/osapi#1434).
		var priority Priority
		if n, err := strconv.Atoi(je.Priority); err == nil && n >= 0 && n < len(Priorities()) {
			priority = Priorities()[n]
		}
		//nolint:errcheck // a PID that journald does not give is 0
		pid, _ := strconv.Atoi(je.PID)
		entries = append(entries, Entry{
			Timestamp: timestamp(je.Timestamp),
			Unit:      je.Unit,
			Priority:  priority,
			Message:   string(je.Message),
			PID:       pid,
		})
	}

	return entries
}

// timestamp is journald's time in microseconds as RFC 3339, or the time as
// journald gave it when it is not a number.
func timestamp(
	usec string,
) string {
	micros, err := strconv.ParseInt(usec, 10, 64)
	if err != nil {
		return usec
	}

	return time.UnixMicro(micros).UTC().Format(time.RFC3339Nano)
}
