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

// Package telemetry is the endpoint group for what the controller reads
// from the telemetry backends, such as the spans of a trace.
package telemetry

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The attributes of a span that the tree reads, and the status of a span
// that failed.
const (
	attrStatusCode = "http.response.status_code"
	attrJobID      = "job.id"
	attrMachineID  = "osapi.agent.machine_id"
	statusError    = "error"
)

// tree is the answer of a trace from its spans: each span under its
// parent, in start order, with what ran it, its status and what it acted
// on, and the summary of the trace. Without all, it leaves out the spans of
// NATS calls, the bookkeeping of the queue, and counts them: a span under
// one moves up to the span above it. A span whose parent is not in the
// trace, such as one under the span of a CLI that sent none, is a root.
func tree(
	id string,
	spans []TraceSpan,
	all bool,
) TraceResponse {
	out := TraceResponse{TraceID: id, Spans: []TraceNode{}}
	if len(spans) == 0 {
		return out
	}

	spans, shift := deskew(spans)
	byID := make(map[string]TraceSpan, len(spans))
	for _, s := range spans {
		byID[s.SpanID] = s
	}
	start, end := spans[0].StartTime, spans[0].StartTime
	var hidden time.Duration
	for _, s := range spans {
		if s.StartTime.Before(start) {
			start = s.StartTime
		}
		if e := s.StartTime.Add(duration(s)); e.After(end) {
			end = e
		}
		if s.Status == statusError {
			out.FailedSpans++
		}
		if s.Service != "" && !contains(out.Services, s.Service) {
			out.Services = append(out.Services, s.Service)
		}
		if isNATSSpan(s.Name) {
			out.NATSCalls++
			hidden += duration(s)
		}
	}
	out.Started = start
	out.Duration = end.Sub(start).String()
	if all {
		out.NATSCalls, hidden = 0, 0
	}
	if out.NATSCalls > 0 {
		out.NATSTime = hidden.Round(time.Microsecond).String()
	}

	// parentOf is the nearest ancestor that is shown.
	parentOf := func(s TraceSpan) string {
		p := s.ParentSpanID
		for {
			ps, ok := byID[p]
			if !ok {
				return ""
			}
			if all || !isNATSSpan(ps.Name) {
				return p
			}
			p = ps.ParentSpanID
		}
	}
	children := map[string][]TraceSpan{}
	var roots []TraceSpan
	for _, s := range spans {
		if !all && isNATSSpan(s.Name) {
			continue
		}
		if p := parentOf(s); p != "" {
			children[p] = append(children[p], s)

			continue
		}
		roots = append(roots, s)
	}

	var node func(s TraceSpan) TraceNode
	node = func(s TraceSpan) TraceNode {
		n := TraceNode{
			Name:     s.Name,
			On:       spanOn(s),
			Duration: duration(s).Round(time.Microsecond).String(),
			Status:   spanStatus(s),
			Detail:   spanDetail(s),
			Span:     s,
		}
		// The move against the parent that the tree shows: the span's own
		// parent can be a NATS call that the tree leaves out.
		if d := shift[s.SpanID] - shift[parentOf(s)]; d > 0 {
			n.ClockSkew = d.Round(time.Microsecond).String()
		}
		kids := children[s.SpanID]
		byStart(kids)
		for _, k := range kids {
			n.Children = append(n.Children, node(k))
		}

		return n
	}
	byStart(roots)
	for _, r := range roots {
		out.Spans = append(out.Spans, node(r))
	}

	return out
}

// deskew moves forward each span that starts before its parent, and the
// spans under it, to the start of the parent. A span cannot start before the
// span that caused it, so such a span comes from a host whose clock is behind
// the parent's host: an agent's job.process that starts before the
// controller's job.publish. Hosts kept in step by NTP still differ by some
// milliseconds, which is more than many spans last. Without the move, the
// span's bar sits to the left of its cause and the trace is longer than it
// was. shift is how far each span moved in all, with the moves of the spans
// above it. Jaeger's clock skew adjuster does the same for a
// child that outlasts its parent, as a job outlasts its publish.
func deskew(
	spans []TraceSpan,
) ([]TraceSpan, map[string]time.Duration) {
	byID := make(map[string]TraceSpan, len(spans))
	for _, s := range spans {
		byID[s.SpanID] = s
	}
	shift := map[string]time.Duration{}
	var shiftOf func(s TraceSpan, depth int) time.Duration
	shiftOf = func(s TraceSpan, depth int) time.Duration {
		if d, ok := shift[s.SpanID]; ok {
			return d
		}
		p, ok := byID[s.ParentSpanID]
		// A span with no parent here, or a loop in bad data, stays.
		if !ok || depth > len(spans) {
			return 0
		}
		d := shiftOf(p, depth+1)
		// Only a span from another service: spans of one process share a
		// clock, as Jaeger's adjuster assumes for spans of one host.
		if gap := p.StartTime.Sub(s.StartTime); gap > 0 && s.Service != p.Service {
			d += gap
		}
		shift[s.SpanID] = d

		return d
	}

	out := make([]TraceSpan, len(spans))
	for i, s := range spans {
		out[i] = s
		out[i].StartTime = s.StartTime.Add(shiftOf(s, 0))
	}

	return out, shift
}

// duration is how long a span took.
func duration(
	s TraceSpan,
) time.Duration {
	return time.Duration(s.DurationMs * float64(time.Millisecond))
}

// byStart sorts spans by their start, the first first.
func byStart(
	list []TraceSpan,
) {
	sort.SliceStable(list, func(a, b int) bool {
		return list[a].StartTime.Before(list[b].StartTime)
	})
}

// contains reports whether list has s.
func contains(
	list []string,
	s string,
) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}

	return false
}

// traceDetail are the attributes a span's DETAIL cell shows, the first one it
// has: what the span acted on. A KV key is shown by what it means.
var traceDetail = []string{
	"file.path",
	"nats.object.name",
	"messaging.destination.name",
	"db.namespace",
	attrStatusCode,
}

// opDetail is the attribute that a store or client operation's DETAIL shows,
// by span name: what it acted on. Its first attribute that is set wins.
var opDetail = map[string][]string{
	"job.get":                   {attrJobID},
	"job.retry":                 {attrJobID},
	"job.delete":                {attrJobID},
	"agent.get":                 {targetAttr},
	"agent.timeline":            {"osapi.agent.hostname"},
	"admission.get":             {attrMachineID},
	"admission.admit":           {attrMachineID},
	"admission.reject":          {attrMachineID},
	"admission.revoke":          {attrMachineID},
	"admission.delete":          {attrMachineID},
	"audit.get":                 {"osapi.audit.id"},
	"traces.read":               {"osapi.trace.id"},
	"validate.target":           {targetAttr},
	"validate.hostname":         {targetAttr},
	"validate.one_host":         {targetAttr},
	"validate.install_object":   {targetAttr},
	"validate.idle_components":  {targetAttr},
	"validate.schedule_command": {targetAttr},
	"target.resolve":            {targetAttr},
}

// opCounts are the attributes that count what an operation read, and the
// key of the count in DETAIL: job.list's job.count is jobs=2.
var opCounts = []struct{ attr, key string }{
	{"job.count", "jobs"},
	{"osapi.agent.count", "agents"},
	{"osapi.audit.count", "entries"},
	{"osapi.timeline.count", "events"},
	{"osapi.trace.spans", "spans"},
	{"osapi.reconciler.count", "reconcilers"},
	{"osapi.reconciler.results", "results"},
	{"osapi.loop.count", "loops"},
	{"osapi.component.count", "components"},
	{"osapi.response.items", "items"},
}

// spanStatus is the job's status on a job.process, the code and its words
// on an HTTP request that the client got wrong, such as 404 not found, and ok
// or error on other spans.
func spanStatus(
	s TraceSpan,
) string {
	if st := s.Attributes["job.status"]; s.Name == "job.process" && st != "" {
		return st
	}
	// The request span of a 404 has no error: its answer does.
	if code, err := strconv.Atoi(s.Attributes[attrStatusCode]); err == nil && code >= 400 {
		if code >= 500 {
			return statusError
		}

		return strings.TrimSpace(strconv.Itoa(code) + " " + strings.ToLower(http.StatusText(code)))
	}
	if s.Status == statusError {
		return statusError
	}
	// A behavior write says whether it changed the host.
	switch s.Attributes["osapi.behavior.changed"] {
	case "true":
		return "changed"
	case "false":
		return "unchanged"
	}

	return "ok"
}

// spanOn is what ran a span: the role of the service that made it, such as
// controller for osapi-controller, agent or cli. The host an agent span ran
// on is host= in its job.process's DETAIL, not here, so each column says one
// kind of thing.
func spanOn(
	s TraceSpan,
) string {
	return strings.TrimPrefix(s.Service, "osapi-")
}

// spanDetail is what a span acted on, as key=value pairs, so each value
// says what it is: target=_all, agents=3, host=debian-1. A failed span
// leads with error=. A value with a space is quoted, as in logfmt.
func spanDetail(
	s TraceSpan,
) string {
	var pairs [][2]string
	if s.Status == statusError && s.StatusMessage != "" {
		pairs = append(pairs, [2]string{statusError, s.StatusMessage})
	}
	pairs = append(pairs, actedOn(s)...)

	parts := make([]string, 0, len(pairs))
	for _, p := range pairs {
		parts = append(parts, p[0]+"="+logfmtValue(p[1]))
	}

	return strings.Join(parts, " ")
}

// actedOn is what a span acted on, as key and value, by the first rule that
// fits it.
func actedOn(
	s TraceSpan,
) [][2]string {
	a := s.Attributes
	if inputs := behaviorInputs(a); len(inputs) > 0 {
		return inputs
	}
	if s.Name == "job.process" {
		if h := a["osapi.agent.hostname"]; h != "" {
			return [][2]string{{"host", h}}
		}
	}
	if key := a["nats.kv.key"]; key != "" {
		return [][2]string{{"key", keyMeaning(key, a["db.namespace"])}}
	}
	for _, c := range opCounts {
		if _, err := strconv.Atoi(a[c.attr]); err == nil {
			return [][2]string{{c.key, a[c.attr]}}
		}
	}
	for _, k := range opDetail[s.Name] {
		if v := a[k]; v != "" {
			return [][2]string{{attrKeys[k], v}}
		}
	}
	if s.Name == "kv.keys" {
		return [][2]string{{"bucket", a["db.namespace"]}}
	}
	// The request span has the size too, from otelecho; it shows its status.
	if size, err := strconv.Atoi(a["http.response.body.size"]); err == nil &&
		s.Name == "response.write" {
		return [][2]string{{"size", strconv.Itoa(size)}}
	}
	// A job's subject names a host by its machine ID; the operation and the
	// target that the caller gave say the same thing in words.
	if op, target := a["job.type"], a[targetAttr]; op != "" && target != "" {
		return [][2]string{{"op", op}, {"target", target}}
	}
	for _, k := range traceDetail {
		if v := a[k]; v != "" {
			return [][2]string{{attrKeys[k], v}}
		}
	}

	return nil
}

// attrKeys is the key that each attribute has in DETAIL: the word a reader
// uses for it, not the OpenTelemetry name.
var attrKeys = map[string]string{
	"file.path":                  "path",
	"nats.object.name":           "object",
	"messaging.destination.name": "subject",
	"db.namespace":               "bucket",
	attrStatusCode:               "status",
	attrJobID:                    "job",
	targetAttr:                   "target",
	"osapi.agent.hostname":       "host",
	"osapi.agent.fingerprint":    "fingerprint",
	attrMachineID:                "machine",
	"osapi.audit.id":             "entry",
	"osapi.trace.id":             "trace",
}

// logfmtValue quotes a value that has a space, an equals sign or a quote,
// as logfmt does, so a reader can tell where it ends.
func logfmtValue(
	v string,
) string {
	if v == "" || strings.ContainsAny(v, " =\"") {
		return strconv.Quote(v)
	}

	return v
}

// behaviorInputs are the inputs a behavior recorded on its span, as key
// and value, in key order: key=vm.swappiness value=10.
func behaviorInputs(
	attrs map[string]string,
) [][2]string {
	const prefix = "osapi.behavior.input."
	var pairs [][2]string
	for k, v := range attrs {
		if name, ok := strings.CutPrefix(k, prefix); ok {
			pairs = append(pairs, [2]string{name, v})
		}
	}
	sort.Slice(pairs, func(a, b int) bool { return pairs[a][0] < pairs[b][0] })

	return pairs
}

// keyMeaning says what an osapi key in bucket is for, from the shape of the
// key: status: started for status.<job>.started.<host>.<time>. A key of no
// known shape is itself.
func keyMeaning(
	key string,
	bucket string,
) string {
	parts := strings.Split(key, ".")
	switch {
	case parts[0] == "jobs" && len(parts) == 2:
		return "job"
	case parts[0] == "status" && len(parts) >= 3:
		return "status: " + parts[2]
	case parts[0] == "responses" && strings.HasSuffix(key, ".>"):
		return "answers"
	case parts[0] == "responses":
		return "response"
	case parts[0] == "agents":
		return "registration"
	case parts[0] == "facts":
		return "facts"
	case parts[0] == "drain":
		return "drain flag"
	case parts[0] == "timeline" && len(parts) >= 3:
		return "timeline: " + parts[2]
	case strings.HasSuffix(bucket, "file-state"):
		return "file record"
	default:
		return key
	}
}

// isNATSSpan reports whether name is the span of a NATS call, which
// nats-client makes: kv.*, objectstore.*, stream.* and nats.*.
func isNATSSpan(
	name string,
) bool {
	for _, p := range []string{"kv.", "objectstore.", "stream.", "nats."} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}

	return false
}
