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
	"errors"
	"fmt"
	"io/fs"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/avfs/avfs"
	"github.com/osapi-io/gohai/pkg/gohai/collectors/cgroup"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Read is the limits in the file path of vfs, which the install writes in
// the state of a component. They are nil when the host has no such file,
// as before the first install. A file that does not read or does not parse
// is the error, which Condition names.
func Read(
	vfs avfs.VFS,
	path string,
) ([]job.Limit, error) {
	data, err := vfs.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the limits: %w", err)
	}
	var out []job.Limit
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("read the limits %s: %w", path, err)
	}

	return out, nil
}

// Unapplied are the keys of maps, each of which sets a directive, that no
// systemd applies on goos, the runtime.GOOS of the host: each of them on a
// host with no systemd, such as macOS, where launchd has no cgroups, and
// none on Linux.
func Unapplied(
	goos string,
	maps map[string]int,
) []string {
	if goos == "linux" {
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

// Condition is LimitsDiffer: true while a directive of limits differs,
// while a key of unapplied sets a directive that no systemd applies, or
// while readErr says that the limits do not read. Its reason names each
// directive, each key and the error. prev are the conditions of the last
// registration, which keep the time of the last change.
func Condition(
	limits []job.Limit,
	readErr error,
	unapplied []string,
	prev []job.Condition,
) job.Condition {
	var reasons []string
	if readErr != nil {
		reasons = append(reasons, readErr.Error())
	}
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

// caps are the directives whose value is a cap of the memory of a unit,
// which Near compares the RSS of its process with.
var caps = []string{"MemoryHigh", "MemoryMax"}

// Near is LimitsNear: true while rss, the resident memory of the process of
// the .service unit of limits, is percent or more of its MemoryHigh or
// MemoryMax as systemd read it back, or while the some avg60 of a resource
// of pressure is threshold percent or more. A percent or a threshold of 0
// checks nothing. Its reason names each cap and each resource, with the
// numbers. prev are the conditions of the last registration, which keep the
// time of the last change.
func Near(
	limits []job.Limit,
	rss int64,
	percent int,
	pressure *cgroup.Pressure,
	threshold int,
	prev []job.Condition,
) job.Condition {
	var reasons []string
	for _, l := range limits {
		capped, ok := Value(l)
		if percent == 0 || rss <= 0 || !strings.HasSuffix(l.Unit, ".service") ||
			!slices.Contains(caps, l.Directive) || !ok || math.IsInf(capped, 1) || capped <= 0 {
			continue
		}
		if used := float64(rss) / capped * 100; used >= float64(percent) {
			reasons = append(reasons, fmt.Sprintf(
				"%s: RSS %d bytes is %.0f%% of %s %.0f bytes, at or over %d%%",
				l.Unit, rss, used, l.Directive, capped, percent))
		}
	}
	if pressure != nil && threshold > 0 {
		for _, r := range []struct {
			name string
			res  *cgroup.PressureResource
		}{{"cpu", pressure.CPU}, {"memory", pressure.Memory}, {"io", pressure.IO}} {
			if r.res != nil && r.res.Some != nil && r.res.Some.Avg60 >= float64(threshold) {
				reasons = append(reasons, fmt.Sprintf(
					"%s pressure some avg60 %.2f%%, at or over %d%%",
					r.name,
					r.res.Some.Avg60,
					threshold,
				))
			}
		}
	}
	on := len(reasons) > 0
	at := time.Now()
	for _, p := range prev {
		if p.Type == types.ConditionLimitsNear && p.Status == on {
			at = p.LastTransitionTime
		}
	}

	return job.Condition{
		Type: types.ConditionLimitsNear, Status: on, Reason: strings.Join(reasons, "; "),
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
