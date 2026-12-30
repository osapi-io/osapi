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

// Package limits reads the resource limits of the units of osapi as the
// install read them back after the restart (ADR 0050), for the
// registration, the condition LimitsDiffer and the metrics of a component.
package limits

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Read is the limits in the file path, which the install writes in the
// state of a component, or nil when the host has no such file, as before
// the first install, or a file that does not parse.
func Read(
	path string,
) []job.Limit {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []job.Limit
	if json.Unmarshal(data, &out) != nil {
		return nil
	}

	return out
}

// Unapplied are the keys of maps, each of which sets a directive, that no
// systemd applies: each of them on a host with no systemd, such as macOS,
// where launchd has no cgroups, and none on Linux.
func Unapplied(
	maps map[string]int,
) []string {
	if runtime.GOOS == "linux" {
		return nil
	}
	var keys []string
	for key, n := range maps {
		if n > 0 {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)

	return keys
}

// Condition is LimitsDiffer: true while a directive of limits differs, or
// while a key of unapplied sets a directive that no systemd applies. Its
// reason names each directive and each key. prev are the conditions of the
// last registration, which keep the time of the last change.
func Condition(
	limits []job.Limit,
	unapplied []string,
	prev []job.Condition,
) job.Condition {
	var reasons []string
	for _, l := range limits {
		if l.Differs != "" {
			reasons = append(reasons, fmt.Sprintf("%s %s: %s", l.Unit, l.Directive, l.Differs))
		}
	}
	for _, key := range unapplied {
		reasons = append(reasons, "the host has no systemd, so "+key+" sets no limit")
	}
	on := len(reasons) > 0
	at := time.Now()
	for _, p := range prev {
		if p.Type == types.ConditionLimitsDiffer && p.Status == on {
			at = p.LastTransitionTime
		}
	}

	return job.Condition{
		Type: types.ConditionLimitsDiffer, Status: on, Reason: strings.Join(reasons, "; "),
		LastTransitionTime: at,
	}
}

// Value is l as a number of a metric: the bytes, the weight or the count
// that systemd read back, +Inf for infinity, and the seconds of a time. It
// is false for a value that is not a number, such as a directive that the
// systemd of the host does not have.
func Value(
	l job.Limit,
) (float64, bool) {
	if l.Read == "infinity" {
		return math.Inf(1), true
	}
	if n, err := strconv.ParseFloat(l.Read, 64); err == nil {
		return n, true
	}
	d, err := time.ParseDuration(
		strings.ReplaceAll(strings.ReplaceAll(l.Read, "min", "m"), " ", ""),
	)

	return d.Seconds(), err == nil
}
