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

package privileged

import (
	"fmt"
	"io"
	"log/syslog"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
)

// journalSocket is the socket of the journal of systemd, which takes one
// entry in each datagram.
var journalSocket = "/run/systemd/journal/socket"

// newSyslog opens the system log, where a host with no journal keeps the
// record.
var newSyslog = func() (io.WriteCloser, error) {
	return syslog.New(syslog.LOG_AUTHPRIV|syslog.LOG_NOTICE, "osapi-privileged")
}

// stderr is where the record goes when the host has no log for it.
var stderr io.Writer = os.Stderr

// Record writes the record of one request to the log of the host: the
// journal, or the system log on a host with no journal, where the agent
// cannot remove it. A secret has its length, not its value.
func Record(
	e Entry,
) {
	fields := map[string]string{
		"MESSAGE": fmt.Sprintf("osapi privileged %s %s: %s", e.Behavior, e.What,
			e.Result),
		"PRIORITY":          "5",
		"SYSLOG_IDENTIFIER": "osapi-privileged",
		"OSAPI_BEHAVIOR":    e.Behavior,
		"OSAPI_RUN":         e.What,
		"OSAPI_INPUT":       e.Input,
		"OSAPI_RESULT":      e.Result,
	}
	for k, v := range map[string]string{
		"OSAPI_JOB_ID":       e.JobID,
		"OSAPI_REQUESTED_BY": e.RequestedBy,
		"OSAPI_TRACE_ID":     e.TraceID,
		"OSAPI_PEER_UID":     e.PeerUID,
		"OSAPI_UNIT":         e.Unit,
	} {
		if v != "" {
			fields[k] = v
		}
	}
	if e.Duration > 0 {
		fields["OSAPI_DURATION_MS"] = strconv.FormatInt(e.Duration.Milliseconds(), 10)
	}
	if journal(fields) == nil {
		return
	}
	line := fields["MESSAGE"] + " input=" + fields["OSAPI_INPUT"]
	for _, k := range []string{"job_id", "requested_by", "trace_id", "peer_uid", "unit"} {
		if v := fields["OSAPI_"+strings.ToUpper(k)]; v != "" {
			line += " " + k + "=" + v
		}
	}
	if w, err := newSyslog(); err == nil {
		//nolint:errcheck // syslog is the last record that the entry can go to
		_, _ = io.WriteString(w, oneLine(line))
		_ = w.Close()

		return
	}
	_, _ = fmt.Fprintln(stderr, oneLine(line))
}

// journal writes fields as one entry of the journal, in its native form:
// one KEY=value line for each field.
func journal(
	fields map[string]string,
) error {
	conn, err := net.Dial("unixgram", journalSocket)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&sb, "%s=%s\n", k, oneLine(fields[k]))
	}
	_, err = conn.Write([]byte(sb.String()))

	return err
}

// oneLine is s with each line break as a space: a value of the native form
// of the journal holds no line break.
func oneLine(
	s string,
) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
}
