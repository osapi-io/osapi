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

package client

import (
	"context"
	"fmt"
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// waitInterval is the time between two reads of Wait.
var waitInterval = time.Second

// Wait reads the job with Get each second until its status is final, and
// returns the last read: the job of a call with NoWait in its params, when
// its hosts answered. It stops with the error of ctx when ctx ends first.
func (s *JobService) Wait(
	ctx context.Context,
	id string,
) (*Response[JobDetailResponse], error) {
	tick := time.NewTicker(waitInterval)
	defer tick.Stop()
	for {
		resp, err := s.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		if status := resp.Data.Status; status != types.JobStatusSubmitted &&
			status != types.JobStatusProcessing {
			return resp, nil
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("wait for job %s: %w", id, ctx.Err())
		case <-tick.C:
		}
	}
}
