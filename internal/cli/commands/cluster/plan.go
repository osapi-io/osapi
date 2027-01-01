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

package cluster

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/osapi-io/osapi/internal/clusterspec"
)

// plan is the plan of the rollout r for hosts, the hosts of the spec in the
// order of the file: the machine IDs of each batch, from the hosts that a
// rollout stages. Each item of r makes one batch, and the last item repeats
// until each host has a batch. A file with no rollout, or with no host that a
// rollout stages, has no plan, and the reconciler changes each host at the
// same time.
func plan(
	r *Rollout,
	hosts []clusterspec.Host,
) (*clusterspec.Rollout, error) {
	if r == nil {
		return nil, nil
	}
	var ids []string
	for _, h := range hosts {
		if h.Staged() {
			ids = append(ids, h.MachineID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	out := &clusterspec.Rollout{MaxFailures: *r.MaxFailures}
	total := len(ids)
	for i := 0; len(ids) > 0; i++ {
		b := r.Batches[min(i, len(r.Batches)-1)]
		n, err := b.count(total)
		if err != nil {
			return nil, err
		}
		n = min(n, len(ids))
		out.Batches = append(out.Batches, clusterspec.Batch{Gates: b.Gates, Hosts: ids[:n:n]})
		ids = ids[n:]
	}

	return out, nil
}

// count is the count of hosts of a batch of the size of b, from the hosts of
// a plan of total: a percent is rounded up, and is at least one host. The rule
// sizeForm of parse checked the size.
func (b Batch) count(
	total int,
) (int, error) {
	digits, percent := strings.CutSuffix(b.Size, "%")
	n, err := strconv.Atoi(digits)
	if err != nil {
		return 0, fmt.Errorf("parse the size %q of a batch: %w", b.Size, err)
	}
	if percent {
		return max(1, (n*total+99)/100), nil
	}

	return n, nil
}
