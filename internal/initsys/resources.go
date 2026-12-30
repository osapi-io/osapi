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
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/osapi-io/osapi/internal/pattern"
)

// Directives are the resource directives of systemd that a unit of osapi
// takes from a map of its config, such as <component>.resources.systemd,
// by the name of each directive, such as MemoryHigh: 512M (ADR 0050). A name
// is not case sensitive, as viper reads each key of a config in lower
// case: the unit gets the name that systemd gives the directive.
type Directives map[string]any

// The kinds of the value of a resource directive.
const (
	// kindSize is a size in bytes, with K, M, G or T for 1024 to the power
	// of 1 to 4, a percent of the memory of the host, or infinity.
	kindSize = "size"
	// kindWeight is a weight from 1 to 10000.
	kindWeight = "weight"
	// kindTasks is a count of tasks, or infinity.
	kindTasks = "tasks"
	// kindCount is a count.
	kindCount = "count"
	// kindDuration is a time in seconds, or a number with us, ms, s, min
	// or h.
	kindDuration = "duration"
)

// The cgroup controllers of the directives.
const (
	controllerMemory = "memory"
	controllerCPU    = "cpu"
	controllerIO     = "io"
	controllerPIDs   = "pids"
)

// resource is one directive of the allowlist: the kind of its value, the
// cgroup controller that applies it, or "" for a directive of the journal,
// and the property of systemctl show that reads it back.
type resource struct {
	kind       string
	controller string
	property   string
}

// resources is the allowlist: the resource directives of systemd that a map
// takes. A directive that changes what a unit runs, or its sandbox, such as
// ExecStart or User, is not in it.
var resources = map[string]resource{
	"MemoryMin":               {kindSize, controllerMemory, "MemoryMin"},
	"MemoryLow":               {kindSize, controllerMemory, "MemoryLow"},
	memoryHigh:                {kindSize, controllerMemory, memoryHigh},
	"MemoryMax":               {kindSize, controllerMemory, "MemoryMax"},
	"MemorySwapMax":           {kindSize, controllerMemory, "MemorySwapMax"},
	"CPUWeight":               {kindWeight, controllerCPU, "CPUWeight"},
	"StartupCPUWeight":        {kindWeight, controllerCPU, "StartupCPUWeight"},
	"IOWeight":                {kindWeight, controllerIO, "IOWeight"},
	"StartupIOWeight":         {kindWeight, controllerIO, "StartupIOWeight"},
	"TasksMax":                {kindTasks, controllerPIDs, "TasksMax"},
	"LogRateLimitIntervalSec": {kindDuration, "", "LogRateLimitIntervalUSec"},
	"LogRateLimitBurst":       {kindCount, "", "LogRateLimitBurst"},
}

// The forms of the value of each kind.
var (
	sizeForm     = pattern.New(`^[0-9]+[KMGT]?$`)
	percentForm  = pattern.New(`^([0-9]+(\.[0-9]+)?)%$`)
	countForm    = pattern.New(`^[0-9]+$`)
	durationForm = pattern.New(`^([0-9]+)(us|ms|s|min|h)?$`)
)

// infinity is the value of systemd for no limit.
const infinity = "infinity"

// memoryHigh is the directive that GOMEMLIMIT follows.
const memoryHigh = "MemoryHigh"

// kindDocs say what a value of each kind is, in a refusal.
var kindDocs = map[string]string{
	kindSize: "a size in bytes, with K, M, G or T, a percent of the memory, such as 50%, " +
		"or infinity",
	kindWeight:   "a weight from 1 to 10000",
	kindTasks:    "a count of tasks, or infinity",
	kindCount:    "a count",
	kindDuration: "a time in seconds, or a number with us, ms, s, min or h, such as 30s",
}

// ResourceNames are the directives that a map takes, in order.
func ResourceNames() []string {
	return slices.Sorted(maps.Keys(resources))
}

// directive is the name that systemd gives the directive name, in any case,
// and its entry of the allowlist.
func directive(
	name string,
) (string, resource, bool) {
	for n, r := range resources {
		if strings.EqualFold(n, name) {
			return n, r, true
		}
	}

	return "", resource{}, false
}

// Problem is why d is not a map of resource directives, or "" when it is:
// each directive that the allowlist does not have, each value that is not
// a text or a whole number of zero or more, each value with a line break,
// and each value that is not of the kind of its directive.
func (d Directives) Problem() string {
	var problems []string
	for _, name := range slices.Sorted(maps.Keys(d)) {
		if p := problem(name, d[name]); p != "" {
			problems = append(problems, p)
		}
	}

	return strings.Join(problems, "; ")
}

// problem is why v is not a value of the directive name, or "".
func problem(
	name string,
	v any,
) string {
	canonical, r, ok := directive(name)
	if !ok {
		return fmt.Sprintf("%s is not a resource directive that osapi takes; give one of %s",
			name, strings.Join(ResourceNames(), ", "))
	}
	s, ok := text(v)
	switch {
	case !ok:
		return fmt.Sprintf("the value of %s is not a text or a whole number of zero or more",
			canonical)
	case strings.ContainsAny(s, "\r\n"):
		return fmt.Sprintf("the value of %s has a line break, which adds a line to the unit",
			canonical)
	case !valid(r.kind, s):
		return fmt.Sprintf("%s=%s is not %s", canonical, s, kindDocs[r.kind])
	}

	return ""
}

// text is v, a value of YAML or JSON, as the text of a unit: a text as it
// is, and a whole number of zero or more in decimal.
func text(
	v any,
) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case int:
		return strconv.Itoa(x), x >= 0
	case int64:
		return strconv.FormatInt(x, 10), x >= 0
	case uint64:
		return strconv.FormatUint(x, 10), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), x >= 0 && x == math.Trunc(x) && x < 1<<63
	}

	return "", false
}

// valid is whether s is a value of kind.
func valid(
	kind string,
	s string,
) bool {
	switch kind {
	case kindSize:
		if m := percentForm.FindStringSubmatch(s); m != nil {
			p, err := strconv.ParseFloat(m[1], 64)

			return err == nil && p <= 100
		}

		return s == infinity || sizeForm.MatchString(s)
	case kindWeight:
		n, err := strconv.Atoi(s)

		return countForm.MatchString(s) && err == nil && n >= 1 && n <= 10000
	case kindTasks:
		return s == infinity || countForm.MatchString(s)
	case kindCount:
		return countForm.MatchString(s)
	default:
		return durationForm.MatchString(s)
	}
}

// Lines are the lines of d in a unit, Name=value, by the name that systemd
// gives each directive, in the order of the names. A directive that Problem
// refuses is not in them.
func (d Directives) Lines() []string {
	names := d.names()
	lines := make([]string, 0, len(names))
	for _, name := range names {
		canonical, _, _ := directive(name)
		s, _ := text(d[name])
		lines = append(lines, canonical+"="+s)
	}

	return lines
}

// names are the names of the directives of d that Problem takes, in the
// order of the names that systemd gives them.
func (d Directives) names() []string {
	var out []string
	for name, v := range d {
		if problem(name, v) == "" {
			out = append(out, name)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		x, _, _ := directive(a)
		y, _, _ := directive(b)

		return strings.Compare(x, y)
	})

	return out
}
