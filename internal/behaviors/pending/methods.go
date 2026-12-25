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

package pending

import (
	"context"
	"strings"
	"time"
)

// List gives each pending change, with the seconds until its rescue.
func List(
	ctx context.Context,
	p Provider,
	_ ListInput,
) ([]Entry, error) {
	changes, err := p.List(ctx)
	if err != nil {
		return nil, err
	}
	now := p.Now()
	entries := make([]Entry, 0, len(changes))
	for _, c := range changes {
		entries = append(entries, Entry{
			Job:         c.JobID,
			Behavior:    c.Behavior,
			Summary:     c.Summary,
			RescueAt:    c.RescueAt.UTC().Format(time.RFC3339),
			SecondsLeft: secondsLeft(now, c.RescueAt),
		})
	}

	return entries, nil
}

// Get gives the pending change of in.Job, and what its rescue does.
func Get(
	ctx context.Context,
	p Provider,
	in GetInput,
) (Detail, error) {
	c, err := p.Get(ctx, in.Job)
	if err != nil {
		return Detail{}, err
	}
	steps := make([]string, 0, 2*len(c.Files)+1)
	for _, f := range c.Files {
		if f.Existed {
			steps = append(steps, "put back "+f.Path)
		} else {
			steps = append(steps, "remove "+f.Path)
		}
	}
	if argv := p.Reapply(c.Behavior, "<tried config>"); len(argv) > 0 {
		steps = append(steps, "run "+strings.Join(argv[:len(argv)-1], " ")+" with the tried config")
	}
	// The rescue sets a key back after it puts back all the files, in the
	// order of the files.
	for _, f := range c.Files {
		if argv := p.SetBack(c.Behavior, f.Path, "<value before the change>"); len(argv) > 0 {
			steps = append(steps, "run "+strings.Join(argv, " "))
		}
	}

	return Detail{
		Job:         c.JobID,
		Behavior:    c.Behavior,
		Summary:     c.Summary,
		Started:     c.Started.UTC().Format(time.RFC3339),
		RescueAt:    c.RescueAt.UTC().Format(time.RFC3339),
		SecondsLeft: secondsLeft(p.Now(), c.RescueAt),
		Rescue:      steps,
	}, nil
}

// secondsLeft is the whole seconds from now to at, and 0 when at has passed.
func secondsLeft(
	now time.Time,
	at time.Time,
) int {
	if left := at.Sub(now); left > 0 {
		return int(left.Seconds())
	}

	return 0
}
