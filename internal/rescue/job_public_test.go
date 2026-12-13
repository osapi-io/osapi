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

package rescue_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/internal/rescue/mocks"
)

type JobPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	run  *mocks.MockRunner
}

func (s *JobPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.run = mocks.NewMockRunner(s.ctrl)
}

func (s *JobPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
}

func (s *JobPublicTestSuite) job(
	onBegin func(),
) *rescue.Job {
	fs := memfs.New()
	s.Require().NoError(fs.MkdirAll("/etc/netplan", 0o755))
	s.Require().NoError(fs.MkdirAll("/var/lib/osapi", 0o755))

	return &rescue.Job{
		ID: job, Hostname: "web-1", Delay: 90 * time.Second, OnBegin: onBegin,
		Store: rescue.NewAt(fs, s.run, dir, func() time.Time { return start }).OnPlatform("debian"),
	}
}

func (s *JobPublicTestSuite) TestBegin() {
	tests := []struct {
		name   string
		armErr error
		twice  bool
		// broken is whether the snapshot is confirmed before the second
		// change, so it has no change.json to add the second change to.
		broken       bool
		validateFunc func(*rescue.Job, int, error)
	}{
		{
			name: "when the change begins, the agent is told once and the rescue time is set",
			validateFunc: func(j *rescue.Job, told int, err error) {
				s.Require().NoError(err)
				s.Equal(1, told)
				s.True(j.Began())
				s.Equal(start.Add(90*time.Second), j.RescueAt())
				s.Equal([]rescue.File{{Path: dnsYML}}, j.Files())
			},
		},
		{
			name:  "when the job changes a second file, the change has both",
			twice: true,
			validateFunc: func(j *rescue.Job, told int, err error) {
				s.Require().NoError(err)
				s.Equal(1, told)
				s.Len(j.Files(), 2)
				c, err := j.Store.Get(job)
				s.Require().NoError(err)
				s.Len(c.Files, 2)
			},
		},
		{
			name:   "when the second change cannot be added, it is an error",
			broken: true,
			validateFunc: func(_ *rescue.Job, _ int, err error) {
				s.ErrorContains(err, "read the change")
			},
		},
		{
			name:   "when the unit does not start, the job has no change",
			armErr: errors.New("exit status 1"),
			validateFunc: func(j *rescue.Job, told int, err error) {
				s.ErrorContains(err, "start the rescue unit")
				s.Zero(told)
				s.False(j.Began())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			told := 0
			j := s.job(func() { told++ })
			s.run.EXPECT().
				RunPrivilegedCmd(gomock.Any(), "systemctl", gomock.Any()).
				Return("", tc.armErr)
			err := j.Begin(
				context.Background(),
				"netconfig",
				"update",
				[]rescue.File{{Path: dnsYML}},
			)
			if tc.broken {
				s.Require().NoError(j.Store.SaveResult(job, nil))
				s.run.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "systemctl", gomock.Any()).Return("", nil)
				_, _, err := j.Store.Confirm(context.Background(), job)
				s.Require().NoError(err)
			}
			if tc.twice || tc.broken {
				err = j.Begin(context.Background(), "netconfig", "update",
					[]rescue.File{{Path: newYML}})
			}
			tc.validateFunc(j, told, err)
		})
	}
}

func (s *JobPublicTestSuite) TestPendingFor() {
	const other = "b9a5c3e2-7b1d-4c8e-a0f6-2d4b8e1c7a35"
	tests := []struct {
		name  string
		begin string
		path  string
		want  bool
	}{
		{
			name:  "when another job has a pending change on the path, it is found",
			begin: other,
			path:  dnsYML,
			want:  true,
		},
		{
			name:  "when the pending change is on another path, none is found",
			begin: other,
			path:  "/etc/netplan/osapi-other.yaml",
		},
		{
			name:  "when the pending change is the job's own, none is found",
			begin: job,
			path:  dnsYML,
		},
		{
			name: "when nothing is pending, none is found",
			path: dnsYML,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			j := s.job(nil)
			s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "systemctl", gomock.Any()).
				Return("", nil).AnyTimes()
			if tc.begin != "" {
				owner := &rescue.Job{ID: tc.begin, Delay: time.Minute, Store: j.Store}
				s.Require().NoError(owner.Begin(context.Background(), "netconfig", "update",
					[]rescue.File{{Path: dnsYML}}))
			}

			c, found, err := j.PendingFor(tc.path)

			s.Require().NoError(err)
			s.Equal(tc.want, found)
			if tc.want {
				s.Equal(tc.begin, c.JobID)
			}
		})
	}

	s.Run("when the store cannot be read, it is an error", func() {
		j := &rescue.Job{
			ID:    job,
			Store: rescue.NewAt(failing(avfs.FnReadDir), s.run, dir, time.Now).OnPlatform("debian"),
		}

		_, found, err := j.PendingFor(dnsYML)

		s.False(found)
		s.ErrorContains(err, "read the pending changes")
	})
}

// TestFollow holds the job that repeats the change of another job: it waits
// for that job, and has its rescue time.
func (s *JobPublicTestSuite) TestFollow() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the job follows a pending change, it has its job and rescue time",
			validateFunc: func() {
				j := s.job(nil)
				s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "systemctl", gomock.Any()).
					Return("", nil).AnyTimes()
				holder := &rescue.Job{ID: other, Delay: time.Minute, Store: j.Store}
				s.Require().NoError(holder.Begin(context.Background(), "netconfig", "update", nil))
				c, err := j.Store.Get(other)
				s.Require().NoError(err)

				j.Follow(c)

				s.Equal(other, j.Follows())
				s.Equal(c.RescueAt, j.RescueAt())
				s.False(j.Began())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *JobPublicTestSuite) TestAbort() {
	rescue.SetAbortTiming(5*time.Millisecond, time.Second)
	tests := []struct {
		name         string
		begin        bool
		validateFunc func(*rescue.Job, error)
	}{
		{
			name:  "when the change began, it rolls back and the job is aborted",
			begin: true,
			validateFunc: func(j *rescue.Job, err error) {
				s.Require().NoError(err)
				s.True(j.Aborted())
				s.False(j.Began())
			},
		},
		{
			name: "when no change began, nothing rolls back",
			validateFunc: func(j *rescue.Job, err error) {
				s.NoError(err)
				s.False(j.Aborted())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			j := s.job(nil)
			if tc.begin {
				s.run.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "systemctl", gomock.Any()).
					Return("", nil)
				s.Require().NoError(j.Begin(context.Background(), "netconfig", "update", nil))
				s.run.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
					Return("", nil)
				// The rescue unit of the job does the roll back.
				go func() {
					//nolint:errcheck // the rescue unit runs on its own, and the row reads what it did
					_, _ = j.Store.RescueWhenDue(context.Background(), job, func() {})
				}()
			}
			tc.validateFunc(j, j.Abort(context.Background(), "apply failed"))
		})
	}
}

func (s *JobPublicTestSuite) TestContext() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a job is in the context, it is found, and not outside it",
			validateFunc: func() {
				j := s.job(nil)
				s.Same(j, rescue.FromContext(rescue.WithJob(context.Background(), j)))
				s.Nil(rescue.FromContext(context.Background()))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *JobPublicTestSuite) TestValidDelay() {
	tests := []struct {
		name  string
		after string
		want  bool
	}{
		{name: "when the delay is the lowest, it is valid", after: "15s", want: true},
		{name: "when the delay is the highest, it is valid", after: "10m", want: true},
		{name: "when the delay is under the lowest, it is not", after: "14s"},
		{name: "when the delay is over the highest, it is not", after: "601s"},
		{name: "when the delay is not a duration, it is not", after: "soon"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, rescue.ValidDelay(tc.after))
		})
	}
}

func (s *JobPublicTestSuite) TestDelay() {
	tests := []struct {
		name         string
		after        string
		began        bool
		validateFunc func(*rescue.Job, error)
	}{
		{
			name:  "when a change asks for its own delay, the job takes it",
			after: "2m",
			validateFunc: func(j *rescue.Job, err error) {
				s.Require().NoError(err)
				s.Equal(2*time.Minute, j.Delay)
			},
		},
		{
			name: "when no delay is asked for, the agent's stays",
			validateFunc: func(j *rescue.Job, err error) {
				s.Require().NoError(err)
				s.Equal(90*time.Second, j.Delay)
			},
		},
		{
			name:  "when the change began, its delay stays",
			after: "2m",
			began: true,
			validateFunc: func(j *rescue.Job, err error) {
				s.Require().NoError(err)
				s.Equal(90*time.Second, j.Delay)
			},
		},
		{
			name:  "when the delay is too short, it is refused",
			after: "5s",
			validateFunc: func(_ *rescue.Job, err error) {
				s.ErrorIs(err, rescue.ErrDelay)
			},
		},
		{
			name:  "when the delay is too long, it is refused",
			after: "11m",
			validateFunc: func(_ *rescue.Job, err error) {
				s.ErrorIs(err, rescue.ErrDelay)
			},
		},
		{
			name:  "when the delay is not a duration, it is refused",
			after: "soon",
			validateFunc: func(_ *rescue.Job, err error) {
				s.ErrorContains(err, `rescue_after "soon"`)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			j := s.job(nil)
			if tc.began {
				s.run.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "systemctl", gomock.Any()).
					Return("", nil)
				s.Require().NoError(j.Begin(context.Background(), "netconfig", "update", nil))
			}
			tc.validateFunc(j, rescue.Delay(rescue.WithJob(context.Background(), j), tc.after))
		})
	}
	s.Run("when there is no job, a good delay is accepted", func() {
		s.NoError(rescue.Delay(context.Background(), "1m"))
	})
}

func TestJobPublicTestSuite(t *testing.T) {
	suite.Run(t, new(JobPublicTestSuite))
}

func (s *JobPublicTestSuite) TearDownTest() {
	rescue.ResetAbortTiming()
}
