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

package health

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/buildkey"
	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Liveness says the process is alive. It checks nothing.
func Liveness(
	_ context.Context,
	_ Deps,
	_ LivenessInput,
) (Response, error) {
	return Response{Status: "ok"}, nil
}

// notReady is the error of a Ready that fails.
const notReady = "a dependency of the controller failed its check: the controller log has the cause"

// Ready says whether the controller can take traffic, and why not with a
// 503.
func Ready(
	ctx context.Context,
	d Deps,
	_ ReadyInput,
) (ReadyResponse, error) {
	// The probe answers with no token, so the answer does not give the
	// cause, which can name a URL of NATS or a bucket. Ready logs it.
	if err := d.Health.Ready(ctx); err != nil {
		return ReadyResponse{Status: "not_ready", Error: notReady},
			endpoint.Answer(http.StatusServiceUnavailable)
	}

	return ReadyResponse{Status: "ready"}, nil
}

// Status is the health of each component. A component that is not healthy
// makes the status degraded; the request still succeeds, because it is a
// report and not a probe. Ready is the probe. A scoped token gets only the
// components of its hosts, and no count of the agents, which is of each host.
func Status(
	ctx context.Context,
	d Deps,
	in StatusInput,
) (StatusResponse, error) {
	out := d.Health.Status(ctx)
	// A clone, because requests share the registry of the cached status.
	out.Registry = slices.DeleteFunc(slices.Clone(out.Registry), func(e ComponentEntry) bool {
		return (in.Component != "" && types.ComponentType(e.Type) != in.Component) ||
			!authtoken.Sees(ctx, e.Hostname)
	})
	if len(authtoken.TargetsFrom(ctx)) > 0 {
		out.Agents = nil
	}
	var denials []types.ExtensionDenial
	if d.Denials != nil {
		// A list that cannot be read leaves the marks out: the status is a
		// report.
		if list, err := d.Denials.ExtensionDenials(ctx); err == nil {
			denials = list
		}
	}
	for i := range out.Registry {
		if d.Builds != nil {
			out.Registry[i].Build = buildkey.Of(ctx, d.Builds, out.Registry[i].BinarySHA256)
		}
		if len(out.Registry[i].Extensions) == 0 {
			continue
		}
		if d.Extensions != nil {
			out.Registry[i].Extensions = d.Extensions.Verify(ctx, out.Registry[i].Extensions)
		}
		out.Registry[i].Extensions = extensions.Mark(out.Registry[i].Extensions, denials)
	}
	rollup(out.Registry)
	certs := certLines(ctx, d)
	out.Attention = attention(out, append(recordLines(ctx, d, in), certs...))
	if out.Agents != nil {
		// A copy, because requests share the agents of the cached status.
		agents := *out.Agents
		agents.Tone = agentTone(agents, out.Attention)
		out.Agents = &agents
	}
	out.FIPS = fipsOf(out.Registry)
	if certs != nil {
		out.Certificates = &CertStats{Tone: worst(certs)}
	}

	return out, nil
}

// certLines are the lines of the attention of each certificate that
// expires soon or that expired, for a token that may read the
// certificates, and nil for another token. A list that cannot be read is
// one line.
func certLines(
	ctx context.Context,
	d Deps,
) []Attention {
	if d.Certs == nil || !authtoken.Granted(ctx, types.PermPkiRead) {
		return nil
	}
	certs, err := d.Certs(ctx)
	if err != nil {
		return []Attention{
			{Tone: cli.ToneWarn, Kind: kindCert, Text: "certificates: " + err.Error()},
		}
	}
	lines := make([]Attention, 0, len(certs))
	for _, c := range certs {
		unit := "days"
		if c.DaysLeft == 1 {
			unit = "day"
		}
		text := fmt.Sprintf(
			"Certificate %s on %s expires in %d %s",
			c.Name,
			c.Hostname,
			c.DaysLeft,
			unit,
		)
		if c.Expired {
			text = fmt.Sprintf("Certificate %s on %s expired", c.Name, c.Hostname)
		}
		lines = append(lines, Attention{
			Tone: cli.ToneErr, Kind: kindCert, Hostname: c.Hostname, Name: c.Name, Text: text,
		})
	}

	return lines
}

// kindCert is the kind of a line of a certificate in the attention.
const kindCert = "cert"

// recordLines are the lines of the attention of each admitted machine whose
// records the controller ignored, of each host that the token sees, for a
// request of each component or of the agents: the kind of the records, how
// many and why. A record of a machine that is not admitted is only in the
// metric records_ignored_total, because the list of the admissions shows
// such a machine.
func recordLines(
	ctx context.Context,
	d Deps,
	in StatusInput,
) []Attention {
	if d.Records == nil || in.Component != "" && in.Component != types.ComponentAgent {
		return nil
	}
	var lines []Attention
	for _, r := range d.Records.IgnoredRecords() {
		if !authtoken.Sees(ctx, r.Hostname) {
			continue
		}
		noun := "records"
		if r.Count == 1 {
			noun = "record"
		}
		lines = append(lines, Attention{
			Tone:     cli.ToneWarn,
			Kind:     string(types.ComponentAgent),
			Hostname: r.Hostname,
			Name:     r.Kind,
			Text: fmt.Sprintf("%s: the controller ignored %d %s %s: %s",
				r.Hostname, r.Count, r.Kind, noun, r.Reason),
		})
	}

	return lines
}

// timelineLimit is the size of a page of the timeline when the request names
// none.
const timelineLimit = 100

// Timeline is a page of the timeline of the controllers and the NATS servers,
// newest first. A page does not end between two events with the same time, so
// it can hold more than the limit. A scoped token gets only the events of its
// hosts.
func Timeline(
	ctx context.Context,
	d Deps,
	in TimelineInput,
) (TimelineResponse, error) {
	if d.Timeline == nil {
		return TimelineResponse{}, endpoint.Internal("failed to read the timeline", errNoTimeline)
	}
	all, err := d.Timeline.ComponentTimeline(ctx, string(in.Component), in.Host)
	if err != nil {
		return TimelineResponse{}, endpoint.Internal("failed to read the timeline", err)
	}
	limit := cmp.Or(in.Limit, timelineLimit)
	after, err := strconv.ParseInt(cmp.Or(in.After, "0"), 10, 64)
	if err != nil {
		return TimelineResponse{}, endpoint.Internal("failed to read the after of the page", err)
	}
	out := TimelineResponse{Items: []ComponentEvent{}}
	for _, ev := range all {
		at := ev.Timestamp.UnixNano()
		if after > 0 && at >= after || !authtoken.Sees(ctx, ev.Hostname) {
			continue
		}
		if n := len(out.Items); n >= limit {
			if last := out.Items[n-1].Time.UnixNano(); at != last {
				out.Next = strconv.FormatInt(last, 10)

				break
			}
		}
		out.Items = append(out.Items, ComponentEvent{
			Time: ev.Timestamp, Component: ev.Component, Host: ev.Hostname,
			Event: ev.Event, Message: ev.Message,
		})
	}

	return out, nil
}

// errNoTimeline is a controller with no reader of the timeline, such as one in
// a test.
var errNoTimeline = errors.New("the controller has no reader of the timeline")
