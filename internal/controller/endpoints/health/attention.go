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
	"fmt"
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/cli"
)

// rollup gives each component of registry, the request's own clone, its
// health and its parts: the worst tone of its status, its conditions and
// its sub-components, and the count of the sub-components that are ok, of
// all.
func rollup(
	registry []ComponentEntry,
) {
	for i, e := range registry {
		tone := worse(cli.ToneOK, toneOf(e.Status))
		if len(e.Conditions) > 0 {
			tone = worse(tone, cli.ToneWarn)
		}
		ok := 0
		for _, c := range e.Components {
			t := toneOf(c.Status)
			if t == cli.ToneOK {
				ok++
			}
			tone = worse(tone, t)
		}
		registry[i].Health = tone
		if len(e.Components) > 0 {
			registry[i].Parts = fmt.Sprintf("%d/%d", ok, len(e.Components))
		}
	}
}

// attention is each thing of out that needs a person, the worst first: each
// check that is not ok, each component that is not Ready or has a
// condition, each sub-component that is not ok, and the lines of certs.
func attention(
	out StatusResponse,
	certs []Attention,
) []Attention {
	var lines []Attention
	for _, c := range out.Checks {
		if tone := toneOf(c.Status); tone != cli.ToneOK {
			text := c.Name + " is " + c.Status
			if c.Error != "" {
				text = c.Name + ": " + c.Error
			}
			lines = append(lines, Attention{Tone: tone, Kind: "check", Name: c.Name, Text: text})
		}
	}
	for _, e := range out.Registry {
		switch tone := toneOf(e.Status); {
		case tone != cli.ToneOK:
			lines = append(lines, Attention{
				Tone: tone, Kind: e.Type, Hostname: e.Hostname,
				Text: e.Hostname + " is " + e.Status,
			})
		case len(e.Conditions) > 0:
			conds := make([]string, 0, len(e.Conditions))
			for _, c := range e.Conditions {
				conds = append(conds, string(c))
			}
			lines = append(lines, Attention{
				Tone: cli.ToneWarn, Kind: e.Type, Hostname: e.Hostname,
				Text: e.Hostname + " has " + strings.Join(conds, ", "),
			})
		}
		for _, c := range e.Components {
			tone := toneOf(c.Status)
			if tone == cli.ToneOK {
				continue
			}
			text := c.Type + " on " + e.Hostname + " is " + c.Status
			if c.Error != "" {
				text += ": " + c.Error
			}
			lines = append(lines, Attention{
				Tone: tone, Kind: e.Type, Hostname: e.Hostname, Name: c.Type, Text: text,
			})
		}
	}
	lines = append(lines, certs...)
	slices.SortStableFunc(lines, func(a, b Attention) int {
		return rank(a.Tone) - rank(b.Tone)
	})

	return lines
}

// toneOf is the tone of a status. A word with no tone needs attention; no
// word says nothing.
func toneOf(
	status string,
) string {
	if tone := cli.ToneOf(status); tone != "" || status == "" {
		return cmp.Or(tone, cli.ToneOK)
	}

	return cli.ToneWarn
}

// worse is the worse of the tones a and b.
func worse(
	a string,
	b string,
) string {
	if rank(b) < rank(a) {
		return b
	}

	return a
}

// rank orders the tones, the worst first.
func rank(
	tone string,
) int {
	switch tone {
	case cli.ToneErr:
		return 0
	case cli.ToneWarn:
		return 1
	default:
		return 2
	}
}
