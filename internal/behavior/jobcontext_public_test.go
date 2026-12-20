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
package behavior_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
)

type JobContextPublicTestSuite struct {
	suite.Suite
}

func TestJobContextPublicTestSuite(t *testing.T) {
	suite.Run(t, new(JobContextPublicTestSuite))
}

func (s *JobContextPublicTestSuite) TestWithJob() {
	created := time.Date(2026, 12, 20, 8, 57, 42, 0, time.UTC)
	tests := []struct {
		name   string
		ctx    func() context.Context
		wantID string
		wantBy string
		// wantCreated is when the controller made the job.
		wantCreated time.Time
	}{
		{
			name: "when a job runs, it gives its ID, who made it and when",
			ctx: func() context.Context {
				return behavior.WithJob(context.Background(),
					"6f1c1f5a-1d7e-4b8e-9a43-2b1d2c3e4f50", "ops@example.com", created)
			},
			wantID: "6f1c1f5a-1d7e-4b8e-9a43-2b1d2c3e4f50", wantBy: "ops@example.com",
			wantCreated: created,
		},
		{
			name: "when no job runs, it gives nothing",
			ctx:  context.Background,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			id, by := behavior.JobOf(tc.ctx())
			s.Equal(tc.wantID, id)
			s.Equal(tc.wantBy, by)
			s.Equal(tc.wantCreated, behavior.JobCreated(tc.ctx()))
		})
	}
}
