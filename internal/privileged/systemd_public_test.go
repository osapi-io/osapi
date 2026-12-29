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
package privileged_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/privileged/mocks"
)

type SystemdPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	bus  *mocks.MockBus
	sd   *mocks.MockSystemd
}

func TestSystemdPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SystemdPublicTestSuite))
}

func (s *SystemdPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.bus = mocks.NewMockBus(s.ctrl)
	s.sd = mocks.NewMockSystemd(s.ctrl)
	privileged.SetPollTicksFn(func() (<-chan time.Time, func()) {
		ch := make(chan time.Time, 1)
		ch <- time.Now()

		return ch, func() {}
	})
}

func (s *SystemdPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
	privileged.ResetPollTicksFn()
	privileged.ResetSystemdSocket()
}

const (
	mgr  = "/org/freedesktop/systemd1"
	unit = "/org/freedesktop/systemd1/unit/u_2eservice"
)

var (
	errBus     = errors.New("bus down")
	errNoUnit  = dbus.Error{Name: "org.freedesktop.systemd1.NoSuchUnit"}
	unitPath   = []any{dbus.ObjectPath(unit)}
	noJob      = []any{uint32(0), dbus.ObjectPath("/")}
	startJob   = []any{uint32(7), dbus.ObjectPath("/job/7")}
	getUnitArg = "org.freedesktop.systemd1.Manager.GetUnit"
)

// found expects GetUnit to find the unit.
func found(
	b *mocks.MockBus,
) {
	b.EXPECT().Call(gomock.Any(), mgr, getUnitArg, "u.service").Return(unitPath, nil)
}

// props expects the reads of State: one read of the unit, and one of the
// service when the values have an exit or errs fails it. errs fails the read
// of "Unit" or of "Service".
func props(
	b *mocks.MockBus,
	values map[string]any,
	errs map[string]error,
) {
	u, svc := map[string]any{}, map[string]any{}
	for k, v := range values {
		switch k {
		case "ExecMainCode", "ExecMainStatus", "Result":
			svc[k] = v
		default:
			u[k] = v
		}
	}
	b.EXPECT().GetAll(gomock.Any(), unit, "org.freedesktop.systemd1.Unit").Return(u, errs["Unit"])
	if errs["Unit"] != nil || (len(svc) == 0 && errs["Service"] == nil) {
		return
	}
	b.EXPECT().GetAll(gomock.Any(), unit, "org.freedesktop.systemd1.Service").
		Return(svc, errs["Service"])
}

func (s *SystemdPublicTestSuite) TestStart() {
	start := "org.freedesktop.systemd1.Manager.StartTransientUnit"
	tests := []struct {
		name         string
		err          error
		validateFunc func(error)
	}{
		{
			name: "when systemd starts the unit, the start returns",
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when systemd refuses the start, the start fails",
			err:  errBus,
			validateFunc: func(err error) {
				s.ErrorContains(err, "start u.service: bus down")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.bus.EXPECT().
				Call(gomock.Any(), mgr, start, "u.service", "fail", gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, _, _ string, args ...any) ([]any, error) {
					s.Equal([]privileged.BusProperty{
						privileged.NewBusProperty("User", "x"),
					}, args[2])

					return nil, tc.err
				})
			err := privileged.NewSystemd(s.bus).Start(context.Background(), "u.service",
				[]privileged.Property{{Name: "User", Value: "x"}})
			tc.validateFunc(err)
		})
	}
}

func (s *SystemdPublicTestSuite) TestState() {
	tests := []struct {
		name         string
		setup        func(b *mocks.MockBus)
		validateFunc func(privileged.UnitState, error)
	}{
		{
			name: "when the process exited, the state has its exit and result",
			setup: func(b *mocks.MockBus) {
				found(b)
				props(b, map[string]any{
					"ActiveState": "failed", "Job": noJob, "ExecMainCode": int32(1),
					"ExecMainStatus": int32(3), "Result": "exit-code",
				}, nil)
			},
			validateFunc: func(got privileged.UnitState, err error) {
				s.Require().NoError(err)
				s.Equal(privileged.UnitState{Ended: true, Exit: 3, Result: "exit-code"}, got)
			},
		},
		{
			name: "when a signal ended the process, the exit is 255",
			setup: func(b *mocks.MockBus) {
				found(b)
				props(b, map[string]any{
					"ActiveState": "failed", "Job": noJob, "ExecMainCode": int32(2),
					"ExecMainStatus": int32(9), "Result": "signal",
				}, nil)
			},
			validateFunc: func(got privileged.UnitState, err error) {
				s.Require().NoError(err)
				s.Equal(privileged.UnitState{Ended: true, Exit: 255, Result: "signal"}, got)
			},
		},
		{
			name: "when the unit is active, it has not ended",
			setup: func(b *mocks.MockBus) {
				found(b)
				props(b, map[string]any{
					"ActiveState": "active", "Job": noJob, "SubState": "running",
				}, nil)
			},
			validateFunc: func(got privileged.UnitState, err error) {
				s.Require().NoError(err)
				s.Zero(got)
			},
		},
		{
			name: "when the process exited and RemainAfterExit keeps the unit, it ended",
			setup: func(b *mocks.MockBus) {
				found(b)
				props(b, map[string]any{
					"ActiveState": "active", "Job": noJob, "SubState": "exited",
					"ExecMainCode": int32(1), "ExecMainStatus": int32(0), "Result": "success",
				}, nil)
			},
			validateFunc: func(got privileged.UnitState, err error) {
				s.Require().NoError(err)
				s.Equal(privileged.UnitState{Ended: true, Exit: 0, Result: "success"}, got)
			},
		},
		{
			name: "when the unit is deactivating, it has not ended",
			setup: func(b *mocks.MockBus) {
				found(b)
				props(b, map[string]any{
					"ActiveState": "deactivating", "Job": noJob, "SubState": "exited",
				}, nil)
			},
			validateFunc: func(got privileged.UnitState, err error) {
				s.Require().NoError(err)
				s.Zero(got)
			},
		},
		{
			name: "when the unit cannot be read, the state fails",
			setup: func(b *mocks.MockBus) {
				found(b)
				props(b, nil, map[string]error{"Unit": errBus})
			},
			validateFunc: func(_ privileged.UnitState, err error) {
				s.ErrorContains(err, "the state of u.service: bus down")
			},
		},
		{
			name: "when one read has the unit inactive with its start job, it has not ended",
			setup: func(b *mocks.MockBus) {
				found(b)
				props(b, map[string]any{"ActiveState": "inactive", "Job": startJob}, nil)
			},
			validateFunc: func(got privileged.UnitState, err error) {
				s.Require().NoError(err)
				s.Zero(got)
			},
		},
		{
			name: "when the job is not a pair, the unit has no job",
			setup: func(b *mocks.MockBus) {
				found(b)
				props(b, map[string]any{
					"ActiveState": "inactive", "Job": nil, "ExecMainCode": int32(1),
					"ExecMainStatus": int32(0), "Result": "success",
				}, nil)
			},
			validateFunc: func(got privileged.UnitState, err error) {
				s.Require().NoError(err)
				s.Equal(privileged.UnitState{Ended: true, Exit: 0, Result: "success"}, got)
			},
		},
		{
			name: "when systemd has no unit, the state is ErrNoUnit",
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(gomock.Any(), mgr, getUnitArg, "u.service").Return(nil, &errNoUnit)
			},
			validateFunc: func(_ privileged.UnitState, err error) {
				s.ErrorIs(err, privileged.ErrNoUnit)
			},
		},
		{
			name: "when GetUnit gives no path, the state fails",
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(gomock.Any(), mgr, getUnitArg, "u.service").Return([]any{"x"}, nil)
			},
			validateFunc: func(_ privileged.UnitState, err error) {
				s.ErrorContains(err, "find u.service: systemd gave [x], not a path")
			},
		},
		{
			name: "when the service cannot be read, the state fails",
			setup: func(b *mocks.MockBus) {
				found(b)
				props(b, map[string]any{"ActiveState": "inactive", "Job": noJob},
					map[string]error{"Service": errBus})
			},
			validateFunc: func(_ privileged.UnitState, err error) {
				s.ErrorContains(err, "the exit of u.service: bus down")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup(s.bus)
			got, err := privileged.NewSystemd(s.bus).State(context.Background(), "u.service")
			tc.validateFunc(got, err)
		})
	}
}

func (s *SystemdPublicTestSuite) TestRelease() {
	reset := "org.freedesktop.systemd1.Manager.ResetFailedUnit"
	stopM := "org.freedesktop.systemd1.Manager.StopUnit"
	tests := []struct {
		name         string
		setup        func(b *mocks.MockBus)
		validateFunc func(error)
	}{
		{
			name: "when the unit ended, the broker resets and stops it",
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(gomock.Any(), mgr, reset, "u.service").Return(nil, nil)
				b.EXPECT().Call(gomock.Any(), mgr, stopM, "u.service", "replace").Return(nil, nil)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when systemd removed the unit, there is nothing to release",
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(gomock.Any(), mgr, reset, "u.service").Return(nil, errNoUnit)
				b.EXPECT().
					Call(gomock.Any(), mgr, stopM, "u.service", "replace").
					Return(nil, errNoUnit)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the reset fails, the release still stops the unit and fails",
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(gomock.Any(), mgr, reset, "u.service").Return(nil, errBus)
				b.EXPECT().
					Call(gomock.Any(), mgr, stopM, "u.service", "replace").
					Return(nil, nil)
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "release u.service: bus down")
			},
		},
		{
			name: "when the stop fails, the release fails",
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(gomock.Any(), mgr, reset, "u.service").Return(nil, nil)
				b.EXPECT().
					Call(gomock.Any(), mgr, stopM, "u.service", "replace").
					Return(nil, errBus)
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "release u.service: bus down")
			},
		},
		{
			name: "when the reset and the stop fail, the release gives both errors",
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(gomock.Any(), mgr, reset, "u.service").Return(nil, errBus)
				b.EXPECT().
					Call(gomock.Any(), mgr, stopM, "u.service", "replace").
					Return(nil, errors.New("timeout"))
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "release u.service: bus down")
				s.ErrorContains(err, "release u.service: timeout")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup(s.bus)
			err := privileged.NewSystemd(s.bus).Release(context.Background(), "u.service")
			tc.validateFunc(err)
		})
	}
}

func (s *SystemdPublicTestSuite) TestStop() {
	stopM := "org.freedesktop.systemd1.Manager.StopUnit"
	active := map[string]any{"ActiveState": "deactivating", "Job": startJob}
	ended := map[string]any{
		"ActiveState": "inactive", "Job": noJob, "ExecMainCode": int32(2),
		"ExecMainStatus": int32(15), "Result": "signal",
	}
	tests := []struct {
		name         string
		cancel       bool
		ticker       bool
		setup        func(b *mocks.MockBus)
		validateFunc func(error)
	}{
		{
			name: "when the unit ends after a tick, the stop resets it",
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(gomock.Any(), mgr, stopM, "u.service", "replace").Return(nil, nil)
				found(b)
				props(b, active, nil)
				found(b)
				props(b, ended, nil)
				b.EXPECT().
					Call(gomock.Any(), mgr, "org.freedesktop.systemd1.Manager.ResetFailedUnit",
						"u.service").
					Return(nil, nil)
				b.EXPECT().
					Call(gomock.Any(), mgr, stopM, "u.service", "replace").
					Return(nil, errNoUnit)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:   "when systemd removed the unit, the stop returns",
			ticker: true,
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(gomock.Any(), mgr, stopM, "u.service", "replace").Return(nil, nil)
				b.EXPECT().Call(gomock.Any(), mgr, getUnitArg, "u.service").Return(nil, errNoUnit)
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when systemd has no unit to stop, the stop is ErrNoUnit",
			setup: func(b *mocks.MockBus) {
				b.EXPECT().
					Call(gomock.Any(), mgr, stopM, "u.service", "replace").
					Return(nil, errNoUnit)
			},
			validateFunc: func(err error) {
				s.ErrorIs(err, privileged.ErrNoUnit)
			},
		},
		{
			name: "when the state cannot be read, the stop fails",
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(gomock.Any(), mgr, stopM, "u.service", "replace").Return(nil, nil)
				b.EXPECT().Call(gomock.Any(), mgr, getUnitArg, "u.service").Return(nil, errBus)
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "find u.service: bus down")
			},
		},
		{
			name:   "when ctx ends before the unit ends, the stop fails",
			cancel: true,
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(gomock.Any(), mgr, stopM, "u.service", "replace").Return(nil, nil)
				found(b)
				props(b, active, nil)
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "stop u.service: context canceled")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup(s.bus)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.cancel {
				privileged.SetPollTicksFn(func() (<-chan time.Time, func()) {
					return make(chan time.Time), func() {}
				})
				cancel()
			}
			if tc.ticker {
				privileged.ResetPollTicksFn()
			}
			err := privileged.NewSystemd(s.bus).Stop(ctx, "u.service")
			tc.validateFunc(err)
		})
	}
}

func (s *SystemdPublicTestSuite) TestKill() {
	kill := "org.freedesktop.systemd1.Manager.KillUnit"
	tests := []struct {
		name         string
		err          error
		validateFunc func(error)
	}{
		{
			name: "when systemd kills the unit, the kill returns",
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when systemd refuses, the kill fails",
			err:  errBus,
			validateFunc: func(err error) {
				s.ErrorContains(err, "kill u.service: bus down")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.bus.EXPECT().
				Call(gomock.Any(), mgr, kill, "u.service", "all", int32(9)).
				Return(nil, tc.err)
			err := privileged.NewSystemd(s.bus).Kill(context.Background(), "u.service")
			tc.validateFunc(err)
		})
	}
}

func (s *SystemdPublicTestSuite) TestBusRun() {
	argv := privileged.UnitArgv("u.service", []string{"User=x"}, []string{"/bin/x"})
	tests := []struct {
		name         string
		argv         []string
		cancel       bool
		noTick       bool
		setup        func(sd *mocks.MockSystemd)
		validateFunc func(privileged.Output, error)
	}{
		{
			name: "when the unit ends after a tick, the run gives its exit",
			argv: argv,
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Start(gomock.Any(), "u.service", gomock.Any()).Return(nil)
				sd.EXPECT().State(gomock.Any(), "u.service").Return(privileged.UnitState{}, nil)
				sd.EXPECT().State(gomock.Any(), "u.service").
					Return(privileged.UnitState{Ended: true, Exit: 2, Result: "exit-code"}, nil)
				sd.EXPECT().Release(gomock.Any(), "u.service").Return(nil)
			},
			validateFunc: func(got privileged.Output, err error) {
				s.Require().NoError(err)
				s.Equal(privileged.Output{Exit: 2}, got)
			},
		},
		{
			name: "when the process did not exit, the run says the result",
			argv: argv,
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Start(gomock.Any(), "u.service", gomock.Any()).Return(nil)
				sd.EXPECT().State(gomock.Any(), "u.service").
					Return(privileged.UnitState{Ended: true, Exit: 255, Result: "resources"}, nil)
				sd.EXPECT().Release(gomock.Any(), "u.service").Return(errBus)
			},
			validateFunc: func(got privileged.Output, err error) {
				s.Require().NoError(err)
				s.Equal(privileged.Output{
					Exit:   255,
					Stderr: "systemd: u.service ended with the result resources\n",
				}, got)
			},
		},
		{
			name: "when the process exited 255, the run gives no result",
			argv: argv,
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Start(gomock.Any(), "u.service", gomock.Any()).Return(nil)
				sd.EXPECT().State(gomock.Any(), "u.service").
					Return(privileged.UnitState{Ended: true, Exit: 255, Result: "success"}, nil)
				sd.EXPECT().Release(gomock.Any(), "u.service").Return(nil)
			},
			validateFunc: func(got privileged.Output, err error) {
				s.Require().NoError(err)
				s.Equal(privileged.Output{Exit: 255}, got)
			},
		},
		{
			name:  "when the argv is not a unit, the run fails",
			argv:  []string{"/bin/x"},
			setup: func(*mocks.MockSystemd) {},
			validateFunc: func(_ privileged.Output, err error) {
				s.ErrorContains(err, "the unit has no command")
			},
		},
		{
			name:   "when ctx ended before the start, the broker starts no unit",
			argv:   argv,
			cancel: true,
			setup:  func(*mocks.MockSystemd) {},
			validateFunc: func(_ privileged.Output, err error) {
				s.ErrorContains(err, "context canceled")
			},
		},
		{
			name: "when the start fails, the run releases the unit and fails",
			argv: argv,
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Start(gomock.Any(), "u.service", gomock.Any()).Return(errBus)
				sd.EXPECT().Release(gomock.Any(), "u.service").
					DoAndReturn(func(ctx context.Context, _ string) error {
						s.Nil(ctx.Done())

						return nil
					})
			},
			validateFunc: func(_ privileged.Output, err error) {
				s.ErrorContains(err, "bus down")
			},
		},
		{
			name: "when systemd removed the unit, the run ends with exit 255 and no error",
			argv: argv,
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Start(gomock.Any(), "u.service", gomock.Any()).Return(nil)
				sd.EXPECT().State(gomock.Any(), "u.service").
					Return(privileged.UnitState{}, fmt.Errorf("find u.service: %w", privileged.ErrNoUnit))
			},
			validateFunc: func(got privileged.Output, err error) {
				s.Require().NoError(err)
				s.Equal(privileged.Output{Exit: 255}, got)
			},
		},
		{
			name: "when the state cannot be read, the run fails and releases the unit",
			argv: argv,
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Start(gomock.Any(), "u.service", gomock.Any()).Return(nil)
				sd.EXPECT().State(gomock.Any(), "u.service").Return(privileged.UnitState{}, errBus)
				sd.EXPECT().Release(gomock.Any(), "u.service").
					DoAndReturn(func(ctx context.Context, _ string) error {
						s.Nil(ctx.Done())

						return nil
					})
			},
			validateFunc: func(_ privileged.Output, err error) {
				s.ErrorContains(err, "bus down")
			},
		},
		{
			name: "when systemd does not answer a read in time, the run reads the unit again",
			argv: argv,
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Start(gomock.Any(), "u.service", gomock.Any()).Return(nil)
				sd.EXPECT().State(gomock.Any(), "u.service").Return(privileged.UnitState{},
					fmt.Errorf("the state of u.service: %w", context.DeadlineExceeded))
				sd.EXPECT().State(gomock.Any(), "u.service").
					Return(privileged.UnitState{Ended: true, Exit: 0, Result: "success"}, nil)
				sd.EXPECT().Release(gomock.Any(), "u.service").Return(nil)
			},
			validateFunc: func(got privileged.Output, err error) {
				s.Require().NoError(err)
				s.Equal(privileged.Output{Exit: 0}, got)
			},
		},
		{
			name:   "when ctx ends while the unit runs, the run returns and leaves the stop",
			argv:   argv,
			noTick: true,
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Start(gomock.Any(), "u.service", gomock.Any()).
					DoAndReturn(func(ctx context.Context, _ string, _ []privileged.Property) error {
						s.Nil(ctx.Done())

						return nil
					})
				sd.EXPECT().State(gomock.Any(), "u.service").Return(privileged.UnitState{}, nil)
			},
			validateFunc: func(_ privileged.Output, err error) {
				s.ErrorContains(err, "context deadline exceeded")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup(s.sd)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.cancel {
				cancel()
			}
			if tc.noTick {
				privileged.SetPollTicksFn(func() (<-chan time.Time, func()) {
					return make(chan time.Time), func() {}
				})
				var c context.CancelFunc
				ctx, c = context.WithTimeout(ctx, time.Millisecond)
				defer c()
			}
			got, err := privileged.BusRun(s.sd)(ctx, tc.argv, "")
			tc.validateFunc(got, err)
		})
	}
}

func (s *SystemdPublicTestSuite) TestStopUnit() {
	record := "failed: bus down; the broker kills it with SIGKILL"
	tests := []struct {
		name         string
		setup        func(sd *mocks.MockSystemd)
		validateFunc func([]privileged.Entry, error)
	}{
		{
			name: "when systemd stops the unit, the broker does not kill it",
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Stop(gomock.Any(), "u.service").Return(nil)
			},
			validateFunc: func(records []privileged.Entry, err error) {
				s.Empty(records)
				s.NoError(err)
			},
		},
		{
			name: "when the unit ended already, the broker does not kill it",
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Stop(gomock.Any(), "u.service").Return(privileged.ErrNoUnit)
			},
			validateFunc: func(records []privileged.Entry, err error) {
				s.Empty(records)
				s.NoError(err)
			},
		},
		{
			name: "when the stop fails, the broker records it, kills the unit and removes it",
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Stop(gomock.Any(), "u.service").Return(errBus)
				sd.EXPECT().Kill(gomock.Any(), "u.service").
					DoAndReturn(func(ctx context.Context, _ string) error {
						s.Nil(ctx.Done())

						return nil
					})
				sd.EXPECT().Stop(gomock.Any(), "u.service").Return(nil)
			},
			validateFunc: func(records []privileged.Entry, err error) {
				s.Equal([]privileged.Entry{{
					Behavior: "broker", What: "stop u.service", Result: record,
				}}, records)
				s.NoError(err)
			},
		},
		{
			name: "when the unit ended before the kill, the kill takes it as stopped",
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Stop(gomock.Any(), "u.service").Return(errBus)
				sd.EXPECT().Kill(gomock.Any(), "u.service").Return(privileged.ErrNoUnit)
			},
			validateFunc: func(records []privileged.Entry, err error) {
				s.Equal([]privileged.Entry{{
					Behavior: "broker", What: "stop u.service", Result: record,
				}}, records)
				s.NoError(err)
			},
		},
		{
			name: "when the unit stays after the kill, the stop fails",
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Stop(gomock.Any(), "u.service").Return(errBus)
				sd.EXPECT().Kill(gomock.Any(), "u.service").Return(nil)
				sd.EXPECT().Stop(gomock.Any(), "u.service").Return(errors.New("still there"))
			},
			validateFunc: func(records []privileged.Entry, err error) {
				s.Equal([]privileged.Entry{{
					Behavior: "broker", What: "stop u.service", Result: record,
				}}, records)
				s.EqualError(err, "bus down\nstill there")
			},
		},
		{
			name: "when the kill fails too, the stop fails",
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Stop(gomock.Any(), "u.service").Return(errBus)
				sd.EXPECT().Kill(gomock.Any(), "u.service").Return(errors.New("denied"))
			},
			validateFunc: func(records []privileged.Entry, err error) {
				s.Equal([]privileged.Entry{{
					Behavior: "broker", What: "stop u.service", Result: record,
				}}, records)
				s.EqualError(err, "bus down\ndenied")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup(s.sd)
			var records []privileged.Entry
			err := privileged.StopUnit(s.sd, func(e privileged.Entry) {
				records = append(records, e)
			})("u.service")
			tc.validateFunc(records, err)
		})
	}
}

// manager is the object of systemd that the peer of TestNewBus exports.
type manager struct{}

func (manager) GetUnit(
	name string,
) (dbus.ObjectPath, *dbus.Error) {
	if name != "u.service" {
		return "", &dbus.Error{Name: "org.freedesktop.systemd1.NoSuchUnit"}
	}

	return dbus.ObjectPath(unit), nil
}

func (manager) KillUnit(
	_ string,
	_ string,
	_ int32,
) *dbus.Error {
	return &dbus.Error{Name: "org.freedesktop.systemd1.NoSuchUnit"}
}

// properties are the properties of the unit that the peer exports.
type properties struct{}

func (properties) GetAll(
	iface string,
) (map[string]dbus.Variant, *dbus.Error) {
	if iface != "org.freedesktop.systemd1.Unit" {
		return nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownInterface"}
	}

	return map[string]dbus.Variant{"ActiveState": dbus.MakeVariant("active")}, nil
}

// serve answers the handshake of a D-Bus client on r and w as a server
// does, and agrees to pass descriptors when agree is true. It answers
// REJECTED to EXTERNAL when reject is true.
func serve(
	r *bufio.Reader,
	w io.Writer,
	agree bool,
	reject bool,
) error {
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		line = strings.TrimPrefix(strings.TrimSpace(line), "\x00")
		switch {
		case line == "AUTH":
			_, err = io.WriteString(w, "REJECTED EXTERNAL\r\n")
		case strings.HasPrefix(line, "AUTH EXTERNAL") && reject:
			_, err = io.WriteString(w, "REJECTED\r\n")
		case strings.HasPrefix(line, "AUTH EXTERNAL"):
			_, err = io.WriteString(w, "OK 0123456789abcdef0123456789abcdef\r\n")
		case line == "NEGOTIATE_UNIX_FD" && agree:
			_, err = io.WriteString(w, "AGREE_UNIX_FD\r\n")
		case line == "NEGOTIATE_UNIX_FD":
			_, err = io.WriteString(w, "ERROR\r\n")
		case line == "BEGIN":
			return nil
		default:
			_, err = io.WriteString(w, "ERROR\r\n")
		}
		if err != nil {
			return err
		}
	}
}

// pair connects two godbus connections through a broker of the handshake,
// so that one is systemd and the other is the broker.
func (s *SystemdPublicTestSuite) pair() (*dbus.Conn, *dbus.Conn) {
	conns := make([]*dbus.Conn, 2)
	ends := make([]net.Conn, 2)
	readers := make([]*bufio.Reader, 2)
	errs := make(chan error, 4)
	for i := range conns {
		a, b := net.Pipe()
		ends[i], readers[i] = b, bufio.NewReader(b)
		conn, err := dbus.NewConn(a)
		s.Require().NoError(err)
		conns[i] = conn
		go func() { errs <- serve(readers[i], b, false, false) }()
		go func() { errs <- conn.Auth([]dbus.Auth{dbus.AuthExternal("0")}) }()
	}
	for range 4 {
		s.Require().NoError(<-errs)
	}
	//nolint:errcheck // the copy ends when the test closes the pipe
	go func() { _, _ = io.Copy(ends[1], readers[0]) }()
	//nolint:errcheck // the copy ends when the test closes the pipe
	go func() { _, _ = io.Copy(ends[0], readers[1]) }()

	return conns[0], conns[1]
}

func (s *SystemdPublicTestSuite) TestNewBus() {
	tests := []struct {
		name         string
		run          func(b privileged.Bus) (any, error)
		validateFunc func(any, error)
	}{
		{
			name: "when the broker calls a method, it gets the body of the reply",
			run: func(b privileged.Bus) (any, error) {
				return b.Call(
					context.Background(),
					mgr,
					"org.freedesktop.systemd1.Manager.GetUnit",
					"u.service",
				)
			},
			validateFunc: func(got any, err error) {
				s.Require().NoError(err)
				s.Equal([]any{dbus.ObjectPath(unit)}, got)
			},
		},
		{
			name: "when systemd has no unit, the error has the name of systemd",
			run: func(b privileged.Bus) (any, error) {
				err := privileged.NewSystemd(b).Kill(context.Background(), "x.service")

				return nil, err
			},
			validateFunc: func(_ any, err error) {
				s.ErrorIs(err, privileged.ErrNoUnit)
			},
		},
		{
			name: "when the broker reads an interface, it gets each property",
			run: func(b privileged.Bus) (any, error) {
				return b.GetAll(context.Background(), unit, "org.freedesktop.systemd1.Unit")
			},
			validateFunc: func(got any, err error) {
				s.Require().NoError(err)
				s.Equal(map[string]any{"ActiveState": "active"}, got)
			},
		},
		{
			name: "when the interface is not there, the read fails",
			run: func(b privileged.Bus) (any, error) {
				return b.GetAll(context.Background(), unit, "org.freedesktop.systemd1.Nope")
			},
			validateFunc: func(_ any, err error) {
				s.ErrorContains(err, "UnknownInterface")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			client, server := s.pair()
			defer func() { _ = client.Close() }()
			defer func() { _ = server.Close() }()
			s.Require().NoError(server.Export(manager{}, mgr, "org.freedesktop.systemd1.Manager"))
			s.Require().NoError(server.Export(properties{}, unit,
				"org.freedesktop.DBus.Properties"))
			got, err := tc.run(privileged.NewBus(client))
			tc.validateFunc(got, err)
		})
	}
}

func (s *SystemdPublicTestSuite) TestDialSystemd() {
	tests := []struct {
		name         string
		listen       bool
		reject       bool
		validateFunc func(privileged.Systemd, func() error, error)
	}{
		{
			name:   "when systemd answers, the broker connects",
			listen: true,
			validateFunc: func(sd privileged.Systemd, closeFn func() error, err error) {
				s.Require().NoError(err)
				s.NotNil(sd)
				s.NoError(closeFn())
			},
		},
		{
			name: "when no socket is there, the broker cannot connect",
			validateFunc: func(_ privileged.Systemd, _ func() error, err error) {
				s.ErrorContains(err, "connect to systemd")
			},
		},
		{
			name:   "when systemd refuses the user, the broker cannot connect",
			listen: true,
			reject: true,
			validateFunc: func(_ privileged.Systemd, _ func() error, err error) {
				s.ErrorContains(err, "connect to systemd")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			dir, err := os.MkdirTemp("/tmp", "sd")
			s.Require().NoError(err)
			defer func() { _ = os.RemoveAll(dir) }()
			path := filepath.Join(dir, "private")
			privileged.SetSystemdSocket(path)
			if tc.listen {
				l, err := net.Listen("unix", path)
				s.Require().NoError(err)
				defer func() { _ = l.Close() }()
				go func() {
					c, err := l.Accept()
					if err != nil {
						return
					}
					defer func() { _ = c.Close() }()
					//nolint:errcheck // the test reads the answer of serve on the other end
					_ = serve(bufio.NewReader(c), c, true, tc.reject)
					//nolint:errcheck // the copy ends when the test closes the pipe
					_, _ = io.Copy(io.Discard, c)
				}()
			}
			sd, closeFn, err := privileged.DialSystemd()
			tc.validateFunc(sd, closeFn, err)
		})
	}
}
