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

package pending_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behaviors/pending"
	"github.com/osapi-io/osapi/internal/behaviors/pending/mocks"
	"github.com/osapi-io/osapi/internal/rescue"
)

type MethodsPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	mock *mocks.MockProvider
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.mock = mocks.NewMockProvider(s.ctrl)
}

func (s *MethodsPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
}

var (
	start = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	dns   = rescue.Change{
		JobID: "job-1", Behavior: "netconfig", Summary: "update /etc/netplan/osapi-dns.yaml",
		Started: start, RescueAt: start.Add(90 * time.Second),
		Files: []rescue.File{
			{Path: "/etc/netplan/osapi-dns.yaml", Existed: true},
			{Path: "/etc/netplan/osapi-eth0.yaml"},
		},
	}
)

func (s *MethodsPublicTestSuite) TestList() {
	tests := []struct {
		name         string
		changes      []rescue.Change
		err          error
		now          time.Time
		validateFunc func([]pending.Entry, error)
	}{
		{
			name:    "when a change waits, it gives the seconds until its rescue",
			changes: []rescue.Change{dns},
			now:     start.Add(30 * time.Second),
			validateFunc: func(got []pending.Entry, err error) {
				s.Require().NoError(err)
				s.Equal([]pending.Entry{
					{
						Job:         "job-1",
						Behavior:    "netconfig",
						Summary:     "update /etc/netplan/osapi-dns.yaml",
						RescueAt:    "2026-01-01T00:01:30Z",
						SecondsLeft: 60,
					},
				}, got)
			},
		},
		{
			name:    "when the rescue is due, the seconds are 0",
			changes: []rescue.Change{dns},
			now:     start.Add(2 * time.Minute),
			validateFunc: func(got []pending.Entry, err error) {
				s.Require().NoError(err)
				s.Equal(0, got[0].SecondsLeft)
			},
		},
		{
			name: "when the snapshots cannot be read, it is an error",
			err:  errors.New("read /var/lib/osapi/agent/pending: denied"),
			validateFunc: func(got []pending.Entry, err error) {
				s.ErrorContains(err, "denied")
				s.Nil(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.mock.EXPECT().List(gomock.Any()).Return(tc.changes, tc.err)
			if tc.err == nil {
				s.mock.EXPECT().Now().Return(tc.now)
			}
			tc.validateFunc(pending.List(context.Background(), s.mock, pending.ListInput{}))
		})
	}
}

func (s *MethodsPublicTestSuite) TestGet() {
	tests := []struct {
		name         string
		change       rescue.Change
		reapply      []string
		setBack      map[string][]string
		err          error
		validateFunc func(pending.Detail, error)
	}{
		{
			name:    "when a change waits, it says what the rescue does, in order",
			change:  dns,
			reapply: []string{"netplan", "apply", "--state", "<tried config>"},
			validateFunc: func(got pending.Detail, err error) {
				s.Require().NoError(err)
				s.Equal(pending.Detail{
					Job:         "job-1",
					Behavior:    "netconfig",
					Summary:     "update /etc/netplan/osapi-dns.yaml",
					Started:     "2026-01-01T00:00:00Z",
					RescueAt:    "2026-01-01T00:01:30Z",
					SecondsLeft: 90,
					Rescue: []string{
						"put back /etc/netplan/osapi-dns.yaml",
						"remove /etc/netplan/osapi-eth0.yaml",
						"run netplan apply --state with the tried config",
					},
				}, got)
			},
		},
		{
			name: "when the behavior has no rescue command, the steps are the files",
			change: rescue.Change{
				JobID: "job-2", Behavior: "other", Started: start, RescueAt: start,
				Files: []rescue.File{{Path: "/etc/other", Existed: true}},
			},
			validateFunc: func(got pending.Detail, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"put back /etc/other"}, got.Rescue)
			},
		},
		{
			name: "when the rescue sets a key back, it says so after the files",
			change: rescue.Change{
				JobID: "job-3", Behavior: "sysctl", Started: start, RescueAt: start,
				Files: []rescue.File{
					{Path: "/etc/sysctl.d/osapi-net.ipv4.conf.all.rp_filter.conf", Existed: true},
					{Path: "/etc/sysctl.d/osapi-other.conf"},
				},
			},
			setBack: map[string][]string{
				"/etc/sysctl.d/osapi-net.ipv4.conf.all.rp_filter.conf": {
					"sysctl", "-e", "-w", "net.ipv4.conf.all.rp_filter=<value before the change>",
				},
			},
			validateFunc: func(got pending.Detail, err error) {
				s.Require().NoError(err)
				s.Equal([]string{
					"put back /etc/sysctl.d/osapi-net.ipv4.conf.all.rp_filter.conf",
					"remove /etc/sysctl.d/osapi-other.conf",
					"run sysctl -e -w net.ipv4.conf.all.rp_filter=<value before the change>",
				}, got.Rescue)
			},
		},
		{
			name: "when the job has no pending change, it is an error",
			err:  rescue.ErrNotPending,
			validateFunc: func(got pending.Detail, err error) {
				s.ErrorIs(err, rescue.ErrNotPending)
				s.Empty(got.Job)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.mock.EXPECT().Get(gomock.Any(), "job-1").Return(tc.change, tc.err)
			if tc.err == nil {
				s.mock.EXPECT().Reapply(tc.change.Behavior, "<tried config>").Return(tc.reapply)
				for _, f := range tc.change.Files {
					s.mock.EXPECT().
						SetBack(tc.change.Behavior, f.Path, "<value before the change>").
						Return(tc.setBack[f.Path])
				}
				s.mock.EXPECT().Now().Return(start)
			}
			tc.validateFunc(
				pending.Get(context.Background(), s.mock, pending.GetInput{Job: "job-1"}),
			)
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
