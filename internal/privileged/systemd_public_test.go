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

func TestSystemdPublicTestSuite(
	t *testing.T,
) {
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
	b.EXPECT().Call(mgr, getUnitArg, "u.service").Return(unitPath, nil)
}

// props expects the reads of State, with the values that are not nil.
func props(
	b *mocks.MockBus,
	values map[string]any,
	errs map[string]error,
) {
	for _, p := range []string{
		"org.freedesktop.systemd1.Unit.ActiveState", "org.freedesktop.systemd1.Unit.Job",
		"org.freedesktop.systemd1.Unit.SubState",
		"org.freedesktop.systemd1.Service.ExecMainCode",
		"org.freedesktop.systemd1.Service.ExecMainStatus",
		"org.freedesktop.systemd1.Service.Result",
	} {
		short := p[strings.LastIndex(p, ".")+1:]
		v, ok := values[short]
		err := errs[short]
		if !ok && err == nil {
			continue
		}
		b.EXPECT().Get(unit, p).Return(v, err)
		if err != nil {
			return
		}
	}
}

func (s *SystemdPublicTestSuite) TestStart() {
	start := "org.freedesktop.systemd1.Manager.StartTransientUnit"
	tests := []struct {
		name    string
		err     error
		wantErr string
	}{
		{
			name: "when systemd starts the unit, the start returns",
		},
		{
			name:    "when systemd refuses the start, the start fails",
			err:     errBus,
			wantErr: "start u.service: bus down",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.bus.EXPECT().Call(mgr, start, "u.service", "fail", gomock.Any(), gomock.Any()).
				DoAndReturn(func(_, _ string, args ...any) ([]any, error) {
					s.Equal([]privileged.BusProperty{
						privileged.NewBusProperty("User", "x"),
					}, args[2])

					return nil, tc.err
				})
			err := privileged.NewSystemd(s.bus).Start("u.service",
				[]privileged.Property{{Name: "User", Value: "x"}})
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
		})
	}
}

func (s *SystemdPublicTestSuite) TestState() {
	tests := []struct {
		name    string
		setup   func(b *mocks.MockBus)
		want    privileged.UnitState
		wantErr string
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
			want: privileged.UnitState{Ended: true, Exit: 3, Result: "exit-code"},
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
			want: privileged.UnitState{Ended: true, Exit: 255, Result: "signal"},
		},
		{
			name: "when the unit is active, it has not ended",
			setup: func(b *mocks.MockBus) {
				found(b)
				props(b, map[string]any{
					"ActiveState": "active", "Job": noJob, "SubState": "running",
				}, nil)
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
			want: privileged.UnitState{Ended: true, Exit: 0, Result: "success"},
		},
		{
			name: "when the unit is deactivating, it has not ended",
			setup: func(b *mocks.MockBus) {
				found(b)
				props(b, map[string]any{
					"ActiveState": "deactivating", "Job": noJob, "SubState": "exited",
				}, nil)
			},
		},
		{
			name: "when the sub-state cannot be read, the state fails",
			setup: func(b *mocks.MockBus) {
				found(b)
				props(b, map[string]any{"ActiveState": "active", "Job": noJob},
					map[string]error{"SubState": errBus})
			},
			wantErr: "the state of u.service: bus down",
		},
		{
			name: "when the unit is inactive with its start job, it has not ended",
			setup: func(b *mocks.MockBus) {
				found(b)
				props(b, map[string]any{"ActiveState": "inactive", "Job": startJob}, nil)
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
			want: privileged.UnitState{Ended: true, Exit: 0, Result: "success"},
		},
		{
			name: "when systemd has no unit, the state is ErrNoUnit",
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(mgr, getUnitArg, "u.service").Return(nil, &errNoUnit)
			},
			wantErr: "systemd has no such unit",
		},
		{
			name: "when GetUnit gives no path, the state fails",
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(mgr, getUnitArg, "u.service").Return([]any{"x"}, nil)
			},
			wantErr: "find u.service: systemd gave [x], not a path",
		},
		{
			name: "when the active state cannot be read, the state fails",
			setup: func(b *mocks.MockBus) {
				found(b)
				props(b, nil, map[string]error{"ActiveState": errBus})
			},
			wantErr: "the state of u.service: bus down",
		},
		{
			name: "when the job cannot be read, the state fails",
			setup: func(b *mocks.MockBus) {
				found(b)
				props(b, map[string]any{"ActiveState": "inactive"},
					map[string]error{"Job": errBus})
			},
			wantErr: "the job of u.service: bus down",
		},
		{
			name: "when the exit code cannot be read, the state fails",
			setup: func(b *mocks.MockBus) {
				found(b)
				props(b, map[string]any{"ActiveState": "inactive", "Job": noJob},
					map[string]error{"ExecMainCode": errBus})
			},
			wantErr: "the exit of u.service: bus down",
		},
		{
			name: "when the exit status cannot be read, the state fails",
			setup: func(b *mocks.MockBus) {
				found(b)
				props(b, map[string]any{
					"ActiveState": "inactive", "Job": noJob, "ExecMainCode": int32(1),
				}, map[string]error{"ExecMainStatus": errBus})
			},
			wantErr: "the exit of u.service: bus down",
		},
		{
			name: "when the result cannot be read, the state fails",
			setup: func(b *mocks.MockBus) {
				found(b)
				props(b, map[string]any{
					"ActiveState": "inactive", "Job": noJob, "ExecMainCode": int32(1),
					"ExecMainStatus": int32(0),
				}, map[string]error{"Result": errBus})
			},
			wantErr: "the result of u.service: bus down",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup(s.bus)
			got, err := privileged.NewSystemd(s.bus).State("u.service")
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *SystemdPublicTestSuite) TestRelease() {
	reset := "org.freedesktop.systemd1.Manager.ResetFailedUnit"
	stopM := "org.freedesktop.systemd1.Manager.StopUnit"
	tests := []struct {
		name    string
		setup   func(b *mocks.MockBus)
		wantErr string
	}{
		{
			name: "when the unit ended, the broker resets and stops it",
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(mgr, reset, "u.service").Return(nil, nil)
				b.EXPECT().Call(mgr, stopM, "u.service", "replace").Return(nil, nil)
			},
		},
		{
			name: "when systemd removed the unit, there is nothing to release",
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(mgr, reset, "u.service").Return(nil, errNoUnit)
				b.EXPECT().Call(mgr, stopM, "u.service", "replace").Return(nil, errNoUnit)
			},
		},
		{
			name: "when the reset fails, the release fails",
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(mgr, reset, "u.service").Return(nil, errBus)
			},
			wantErr: "release u.service: bus down",
		},
		{
			name: "when the stop fails, the release fails",
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(mgr, reset, "u.service").Return(nil, nil)
				b.EXPECT().Call(mgr, stopM, "u.service", "replace").Return(nil, errBus)
			},
			wantErr: "release u.service: bus down",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup(s.bus)
			err := privileged.NewSystemd(s.bus).Release("u.service")
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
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
		name    string
		cancel  bool
		ticker  bool
		setup   func(b *mocks.MockBus)
		wantErr string
	}{
		{
			name: "when the unit ends after a tick, the stop resets it",
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(mgr, stopM, "u.service", "replace").Return(nil, nil)
				found(b)
				props(b, active, nil)
				found(b)
				props(b, ended, nil)
				b.EXPECT().Call(mgr, "org.freedesktop.systemd1.Manager.ResetFailedUnit",
					"u.service").Return(nil, nil)
				b.EXPECT().Call(mgr, stopM, "u.service", "replace").Return(nil, errNoUnit)
			},
		},
		{
			name:   "when systemd removed the unit, the stop returns",
			ticker: true,
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(mgr, stopM, "u.service", "replace").Return(nil, nil)
				b.EXPECT().Call(mgr, getUnitArg, "u.service").Return(nil, errNoUnit)
			},
		},
		{
			name: "when systemd has no unit to stop, the stop is ErrNoUnit",
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(mgr, stopM, "u.service", "replace").Return(nil, errNoUnit)
			},
			wantErr: "systemd has no such unit",
		},
		{
			name: "when the state cannot be read, the stop fails",
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(mgr, stopM, "u.service", "replace").Return(nil, nil)
				b.EXPECT().Call(mgr, getUnitArg, "u.service").Return(nil, errBus)
			},
			wantErr: "find u.service: bus down",
		},
		{
			name:   "when ctx ends before the unit ends, the stop fails",
			cancel: true,
			setup: func(b *mocks.MockBus) {
				b.EXPECT().Call(mgr, stopM, "u.service", "replace").Return(nil, nil)
				found(b)
				props(b, active, nil)
			},
			wantErr: "stop u.service: context canceled",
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
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
		})
	}
}

func (s *SystemdPublicTestSuite) TestKill() {
	kill := "org.freedesktop.systemd1.Manager.KillUnit"
	tests := []struct {
		name    string
		err     error
		wantErr string
	}{
		{
			name: "when systemd kills the unit, the kill returns",
		},
		{
			name:    "when systemd refuses, the kill fails",
			err:     errBus,
			wantErr: "kill u.service: bus down",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.bus.EXPECT().Call(mgr, kill, "u.service", "all", int32(9)).Return(nil, tc.err)
			err := privileged.NewSystemd(s.bus).Kill("u.service")
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.NoError(err)
		})
	}
}

func (s *SystemdPublicTestSuite) TestBusRun() {
	argv := privileged.UnitArgv("u.service", []string{"User=x"}, []string{"/bin/x"})
	tests := []struct {
		name    string
		argv    []string
		cancel  bool
		noTick  bool
		setup   func(sd *mocks.MockSystemd)
		want    privileged.Output
		wantErr string
	}{
		{
			name: "when the unit ends after a tick, the run gives its exit",
			argv: argv,
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Start("u.service", gomock.Any()).Return(nil)
				sd.EXPECT().State("u.service").Return(privileged.UnitState{}, nil)
				sd.EXPECT().State("u.service").
					Return(privileged.UnitState{Ended: true, Exit: 2, Result: "exit-code"}, nil)
				sd.EXPECT().Release("u.service").Return(nil)
			},
			want: privileged.Output{Exit: 2},
		},
		{
			name: "when the process did not exit, the run says the result",
			argv: argv,
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Start("u.service", gomock.Any()).Return(nil)
				sd.EXPECT().State("u.service").
					Return(privileged.UnitState{Ended: true, Exit: 255, Result: "resources"}, nil)
				sd.EXPECT().Release("u.service").Return(errBus)
			},
			want: privileged.Output{
				Exit:   255,
				Stderr: "systemd: u.service ended with the result resources\n",
			},
		},
		{
			name: "when the process exited 255, the run gives no result",
			argv: argv,
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Start("u.service", gomock.Any()).Return(nil)
				sd.EXPECT().State("u.service").
					Return(privileged.UnitState{Ended: true, Exit: 255, Result: "success"}, nil)
				sd.EXPECT().Release("u.service").Return(nil)
			},
			want: privileged.Output{Exit: 255},
		},
		{
			name:    "when the argv is not a unit, the run fails",
			argv:    []string{"/bin/x"},
			setup:   func(*mocks.MockSystemd) {},
			wantErr: "the unit has no command",
		},
		{
			name:    "when ctx ended before the start, the broker starts no unit",
			argv:    argv,
			cancel:  true,
			setup:   func(*mocks.MockSystemd) {},
			wantErr: "context canceled",
		},
		{
			name: "when the start fails, the run fails",
			argv: argv,
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Start("u.service", gomock.Any()).Return(errBus)
			},
			wantErr: "bus down",
		},
		{
			name: "when the state cannot be read, the run fails and releases the unit",
			argv: argv,
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Start("u.service", gomock.Any()).Return(nil)
				sd.EXPECT().State("u.service").Return(privileged.UnitState{}, errBus)
				sd.EXPECT().Release("u.service").Return(nil)
			},
			wantErr: "bus down",
		},
		{
			name:   "when ctx ends while the unit runs, the run returns and leaves the stop",
			argv:   argv,
			noTick: true,
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Start("u.service", gomock.Any()).Return(nil)
				sd.EXPECT().State("u.service").Return(privileged.UnitState{}, nil)
			},
			wantErr: "context deadline exceeded",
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
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *SystemdPublicTestSuite) TestStopUnit() {
	record := "failed: bus down; the broker kills it with SIGKILL"
	tests := []struct {
		name       string
		setup      func(sd *mocks.MockSystemd)
		wantRecord string
		wantErr    string
	}{
		{
			name: "when systemd stops the unit, the broker does not kill it",
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Stop(gomock.Any(), "u.service").Return(nil)
			},
		},
		{
			name: "when the unit ended already, the broker does not kill it",
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Stop(gomock.Any(), "u.service").Return(privileged.ErrNoUnit)
			},
		},
		{
			name: "when the stop fails, the broker records it and kills the unit",
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Stop(gomock.Any(), "u.service").Return(errBus)
				sd.EXPECT().Kill("u.service").Return(nil)
			},
			wantRecord: record,
		},
		{
			name: "when the unit ended before the kill, the kill takes it as stopped",
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Stop(gomock.Any(), "u.service").Return(errBus)
				sd.EXPECT().Kill("u.service").Return(privileged.ErrNoUnit)
			},
			wantRecord: record,
		},
		{
			name: "when the kill fails too, the stop fails",
			setup: func(sd *mocks.MockSystemd) {
				sd.EXPECT().Stop(gomock.Any(), "u.service").Return(errBus)
				sd.EXPECT().Kill("u.service").Return(errors.New("denied"))
			},
			wantRecord: record,
			wantErr:    "bus down\ndenied",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup(s.sd)
			var records []privileged.Entry
			err := privileged.StopUnit(s.sd, func(e privileged.Entry) {
				records = append(records, e)
			})("u.service")
			if tc.wantRecord == "" {
				s.Empty(records)
			} else {
				s.Equal([]privileged.Entry{{
					Behavior: "broker", What: "stop u.service", Result: tc.wantRecord,
				}}, records)
			}
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.NoError(err)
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

// properties are the properties of the unit that the peer exports.
type properties struct{}

func (properties) Get(
	_ string,
	prop string,
) (dbus.Variant, *dbus.Error) {
	if prop != "ActiveState" {
		return dbus.Variant{}, &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownProperty"}
	}

	return dbus.MakeVariant("active"), nil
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
	go func() { _, _ = io.Copy(ends[1], readers[0]) }()
	go func() { _, _ = io.Copy(ends[0], readers[1]) }()

	return conns[0], conns[1]
}

func (s *SystemdPublicTestSuite) TestNewBus() {
	tests := []struct {
		name    string
		run     func(b privileged.Bus) (any, error)
		want    any
		wantErr string
	}{
		{
			name: "when the broker calls a method, it gets the body of the reply",
			run: func(b privileged.Bus) (any, error) {
				return b.Call(mgr, "org.freedesktop.systemd1.Manager.GetUnit", "u.service")
			},
			want: []any{dbus.ObjectPath(unit)},
		},
		{
			name: "when systemd has no unit, the error has the name of systemd",
			run: func(b privileged.Bus) (any, error) {
				err := privileged.NewSystemd(b).Kill("x.service")

				return nil, err
			},
			wantErr: "kill x.service",
		},
		{
			name: "when the broker reads a property, it gets its value",
			run: func(b privileged.Bus) (any, error) {
				return b.Get(unit, "org.freedesktop.systemd1.Unit.ActiveState")
			},
			want: "active",
		},
		{
			name: "when the property is not there, the read fails",
			run: func(b privileged.Bus) (any, error) {
				return b.Get(unit, "org.freedesktop.systemd1.Unit.Nope")
			},
			wantErr: "UnknownProperty",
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
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *SystemdPublicTestSuite) TestDialSystemd() {
	tests := []struct {
		name    string
		listen  bool
		reject  bool
		wantErr string
	}{
		{
			name:   "when systemd answers, the broker connects",
			listen: true,
		},
		{
			name:    "when no socket is there, the broker cannot connect",
			wantErr: "connect to systemd",
		},
		{
			name:    "when systemd refuses the user, the broker cannot connect",
			listen:  true,
			reject:  true,
			wantErr: "connect to systemd",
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
					_ = serve(bufio.NewReader(c), c, true, tc.reject)
					_, _ = io.Copy(io.Discard, c)
				}()
			}
			sd, closeFn, err := privileged.DialSystemd()
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.NotNil(sd)
			s.NoError(closeFn())
		})
	}
}
