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

package initsys

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/osapi-io/osapi/internal/pattern"
)

// spanPart is one part of a time that systemctl show prints, such as 1min
// or 30s, or 1.500000s.
var spanPart = pattern.New(`^([0-9]+(\.[0-9]+)?)(us|ms|s|min|h|d)$`)

// MemoryHigh is MemoryHigh of d in bytes, with memory the bytes of the
// memory of the host for a percent, and false when d has no MemoryHigh, has
// infinity, or has a number that does not fit in 64 bits.
func (d Directives) MemoryHigh(
	memory uint64,
) (uint64, bool) {
	for _, name := range d.names() {
		if canonical, _, _ := directive(name); canonical == memoryHigh {
			s, _ := text(d[name])

			return bytesOf(s, memory)
		}
	}

	return 0, false
}

// bytesOf is s, a value of the kind size, in bytes, with memory the bytes
// of the memory of the host for a percent. It is false for infinity, and
// for a number that does not fit in 64 bits.
func bytesOf(
	s string,
	memory uint64,
) (uint64, bool) {
	if m := percentForm.FindStringSubmatch(s); m != nil {
		p, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			return 0, false
		}

		return uint64(float64(memory) * p / 100), true
	}
	if s == infinity {
		return 0, false
	}
	shift := strings.Index("KMGT", s[len(s)-1:]) + 1
	n, err := strconv.ParseUint(strings.TrimRight(s, "KMGT"), 10, 64)
	if err != nil || n > math.MaxUint64>>(10*shift) {
		return 0, false
	}

	return n << (10 * shift), true
}

// Readback is one directive of a unit as the install set it and as
// systemctl show read it back.
type Readback struct {
	// Directive is the name that systemd gives it, such as MemoryHigh.
	Directive string
	// Property is the property of systemctl show that reads it back, such
	// as LogRateLimitIntervalUSec for LogRateLimitIntervalSec.
	Property string
	// Set is the value that the unit has, such as 512M.
	Set string
	// Controller is the cgroup controller that applies it, such as memory,
	// or "" for a directive of the journal.
	Controller string
}

// Readbacks are the directives of d, in the order of Lines.
func (d Directives) Readbacks() []Readback {
	names := d.names()
	out := make([]Readback, 0, len(names))
	for _, name := range names {
		canonical, r, _ := directive(name)
		s, _ := text(d[name])
		out = append(out, Readback{
			Directive: canonical, Property: r.property, Set: s, Controller: r.controller,
		})
	}

	return out
}

// Differs is why read, the value of the property of r that systemctl show
// gave, is not the value that r sets, or "" when they agree. memory is the
// bytes of the memory of the host, for a percent: systemd rounds it, so a
// read within 0.1 percent of the memory agrees.
func (r Readback) Differs(
	read string,
	memory uint64,
) string {
	if read == "" {
		return "this systemd has no " + r.Directive
	}
	_, res, _ := directive(r.Directive)
	agree := read == r.Set
	switch res.kind {
	case kindSize:
		want, ok := bytesOf(r.Set, memory)
		got, err := strconv.ParseUint(read, 10, 64)
		switch {
		case r.Set == infinity:
			agree = read == infinity
		case !ok || err != nil:
			agree = false
		case percentForm.MatchString(r.Set):
			agree = diff(want, got) <= memory/1000
		default:
			agree = want == got
		}
	case kindDuration:
		want, wantOK := span(r.Set + unitOrSeconds(r.Set))
		got, ok := span(read)
		agree = wantOK && ok && want == got
	}
	if agree {
		return ""
	}

	return fmt.Sprintf("set %s, read %s", r.Set, read)
}

// unitOrSeconds is s for a time with no unit, which systemd reads as
// seconds.
func unitOrSeconds(
	s string,
) string {
	if countForm.MatchString(s) {
		return "s"
	}

	return ""
}

// diff is the distance of a and b.
func diff(
	a uint64,
	b uint64,
) uint64 {
	if a > b {
		return a - b
	}

	return b - a
}

// spanUnits are the microseconds of each unit of a time of systemd.
var spanUnits = map[string]float64{
	"us": 1, "ms": 1e3, "s": 1e6, "min": 60e6, "h": 3600e6, "d": 86400e6,
}

// span is the microseconds of s, a time as systemd writes it, such as
// 1min 30s, or false when s is not one.
func span(
	s string,
) (uint64, bool) {
	var total float64
	parts := strings.Fields(s)
	for _, p := range parts {
		m := spanPart.FindStringSubmatch(p)
		if m == nil {
			return 0, false
		}
		n, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			return 0, false
		}
		total += n * spanUnits[m[3]]
	}

	return uint64(math.Round(total)), len(parts) > 0
}

// Controller is the name of controller, of a Readback, on the cgroup
// version of the host, v1, v2 or hybrid as gohai reads it: the controller
// of IO is blkio on v1.
func Controller(
	controller string,
	version string,
) string {
	if controller == controllerIO && version != "v2" {
		return "blkio"
	}

	return controller
}
