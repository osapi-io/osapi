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
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"
	"golang.org/x/sys/unix"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/network/dns"
	"github.com/osapi-io/osapi/internal/behaviors/sysctl"
	"github.com/osapi-io/osapi/internal/networkmanager"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/internal/rescue/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/netconfig"
)

const (
	// RescueDir is the directory that root keeps for the rescue.
	RescueDir = rescue.RescueDir
	dir       = "/var/lib/osapi/agent/pending"
	job       = "9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35"
	dnsYML    = "/etc/netplan/osapi-dns.yaml"
	newYML    = "/etc/netplan/osapi-eth0.yaml"
	// nmDir is the keyfile directory of NetworkManager, nmFile the profile of
	// osapi of eth0 in it, and nmCheckpoint the checkpoint of its device.
	nmDir        = "/etc/NetworkManager/system-connections"
	nmFile       = nmDir + "/osapi-eth0.nmconnection"
	nmCheckpoint = "/org/freedesktop/NetworkManager/Checkpoint/1"
	// rpConf is the conf file of a key that osapi managed before the change,
	// and fwdConf the conf file of a key that the change sets first.
	rpConf  = "/etc/sysctl.d/osapi-net.ipv4.conf.all.rp_filter.conf"
	rpProc  = "/proc/sys/net/ipv4/conf/all/rp_filter"
	fwdConf = "/etc/sysctl.d/osapi-net.ipv6.conf.all.forwarding.conf"
	fwdProc = "/proc/sys/net/ipv6/conf/all/forwarding"
	// movedSysctl is the directory that behaviors.sysctl.dir moves the conf
	// files to.
	movedSysctl = "/srv/sysctl.d"
)

var start = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

type StorePublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	run  *mocks.MockRunner
	fs   avfs.VFS
	// fail is which operation of the filesystem fails, once failFS ran.
	fail func(fn avfs.FnVFS, path string) bool
}

func (s *StorePublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.run = mocks.NewMockRunner(s.ctrl)
	s.fs = memfs.New()
	s.Require().NoError(s.fs.MkdirAll("/etc/netplan", 0o755))
	s.Require().NoError(s.fs.MkdirAll("/var/lib/osapi", 0o755))
}

func (s *StorePublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
	rescue.ResetAbortTiming()
	rescue.ResetFstat()
}

func (s *StorePublicTestSuite) store() *rescue.Store {
	return rescue.NewAt(s.fs, s.run, dir, func() time.Time { return start }).OnPlatform("debian")
}

// change is a change that updates dnsYML, which existed, and writes newYML.
func change() rescue.Change {
	return rescue.Change{
		JobID: job, Hostname: "web-1", Behavior: "netconfig", Summary: "update",
		Started: start, RescueAt: start.Add(90 * time.Second),
		Files: []rescue.File{
			{Path: dnsYML, Existed: true},
			{Path: newYML},
		},
	}
}

func (s *StorePublicTestSuite) arm() *gomock.Call {
	return s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "systemctl",
		[]string{"start", "osapi-rescue@" + job + ".service"})
}

func (s *StorePublicTestSuite) disarm() *gomock.Call {
	return s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "systemctl",
		[]string{"stop", "osapi-rescue@" + job + ".service"}).Return("", nil)
}

// begun is the store with change begun: dnsYML had old, the rescue unit kept
// its copy, and the change wrote new content to both files.
func (s *StorePublicTestSuite) begun() *rescue.Store {
	st := s.store()
	s.arm().Return("", nil)
	s.Require().NoError(s.fs.WriteFile(dnsYML, []byte("old"), 0o600))
	s.Require().
		NoError(st.Begin(context.Background(), change()))
	s.Require().NoError(st.KeepBefore("netconfig", job))
	s.Require().NoError(s.fs.WriteFile(dnsYML, []byte("new"), 0o644))
	s.Require().NoError(s.fs.WriteFile(newYML, []byte("added"), 0o600))

	return st
}

// sysctlBegun is the store with a change of sysctl begun: rp_filter was 1 in
// its conf file and in the kernel, forwarding was 0 in the kernel with no
// file, the unit kept its copy, and the change set both.
func (s *StorePublicTestSuite) sysctlBegun() *rescue.Store {
	return s.sysctlBegunIn(s.store(), filepath.Dir(rpConf))
}

// sysctlBegunIn is sysctlBegun with st, and the conf files in dir.
func (s *StorePublicTestSuite) sysctlBegunIn(
	st *rescue.Store,
	dir string,
) *rescue.Store {
	rp, fwd := filepath.Join(dir, filepath.Base(rpConf)), filepath.Join(dir, filepath.Base(fwdConf))
	s.arm().Return("", nil)
	s.Require().NoError(s.fs.MkdirAll(dir, 0o755))
	s.Require().NoError(s.fs.MkdirAll("/proc/sys/net/ipv4/conf/all", 0o755))
	s.Require().NoError(s.fs.MkdirAll("/proc/sys/net/ipv6/conf/all", 0o755))
	s.Require().NoError(s.fs.WriteFile(rp, []byte("net.ipv4.conf.all.rp_filter = 1\n"), 0o644))
	s.Require().NoError(s.fs.WriteFile(rpProc, []byte("1\n"), 0o644))
	s.Require().NoError(s.fs.WriteFile(fwdProc, []byte("0\n"), 0o644))
	s.Require().NoError(st.Begin(context.Background(), rescue.Change{
		JobID: job, Hostname: "web-1", Behavior: "sysctl", Summary: "update",
		Started: start, RescueAt: start.Add(90 * time.Second),
		Files: []rescue.File{{Path: rp, Existed: true}, {Path: fwd}},
	}))
	s.Require().NoError(st.KeepBefore("sysctl", job))
	s.Require().NoError(s.fs.WriteFile(rp, []byte("net.ipv4.conf.all.rp_filter = 2\n"), 0o644))
	s.Require().NoError(s.fs.WriteFile(fwd,
		[]byte("# Before: 0\nnet.ipv6.conf.all.forwarding = 1\n"), 0o644))
	s.Require().NoError(s.fs.WriteFile(rpProc, []byte("2\n"), 0o644))
	s.Require().NoError(s.fs.WriteFile(fwdProc, []byte("1\n"), 0o644))

	return st
}

// sysctlChange begins a change of sysctl of files, with forwarding at 0 in
// the kernel.
func (s *StorePublicTestSuite) sysctlChange(
	files ...rescue.File,
) {
	s.Require().NoError(s.fs.MkdirAll("/etc/sysctl.d", 0o755))
	s.Require().NoError(s.fs.MkdirAll("/proc/sys/net/ipv6/conf/all", 0o755))
	s.Require().NoError(s.fs.WriteFile(fwdProc, []byte("0\n"), 0o644))
	s.arm().Return("", nil)
	s.Require().NoError(s.store().Begin(context.Background(), rescue.Change{
		JobID: job, Behavior: "sysctl", RescueAt: start.Add(time.Minute), Files: files,
	}))
}

// setsBack expects the rescue to set rp_filter and forwarding back with
// sysctl -w, and the one of forwarding to give err.
func (s *StorePublicTestSuite) setsBack(
	err error,
) {
	s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "sysctl",
		[]string{"-e", "-w", "net.ipv4.conf.all.rp_filter=1"}).Return("", nil)
	s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "sysctl",
		[]string{"-e", "-w", "net.ipv6.conf.all.forwarding=0"}).Return("no such key", err)
}

// nmStore is the store of a host of the RHEL family, where the rescue of
// netconfig keeps a checkpoint of NetworkManager, with the clock at now.
func (s *StorePublicTestSuite) nmStore(
	now time.Time,
) (*rescue.Store, *mocks.MockCheckpoints) {
	st := rescue.NewAt(s.fs, s.run, dir, func() time.Time { return now }).OnPlatform("rhel")
	cps := mocks.NewMockCheckpoints(s.ctrl)
	st.SetDial(func() (rescue.Checkpoints, func() error, error) {
		return cps, func() error { return nil }, nil
	})

	return st, cps
}

// nmBegun is the store with a change of the profile of eth0 begun: the
// profile had old, the rescue unit kept its copy, and the change wrote new.
// checkpoint is the checkpoint that the unit kept, when it is not nil, and
// more are other files of the record.
func (s *StorePublicTestSuite) nmBegun(
	checkpoint *string,
	more ...rescue.File,
) (*rescue.Store, *mocks.MockCheckpoints) {
	st, cps := s.nmStore(start)
	s.Require().NoError(s.fs.MkdirAll(nmDir, 0o755))
	s.arm().Return("", nil)
	s.Require().NoError(s.fs.WriteFile(nmFile, []byte("old"), 0o600))
	s.Require().NoError(st.Begin(context.Background(), rescue.Change{
		JobID: job, Hostname: "web-1", Behavior: "netconfig", Summary: "update",
		Started: start, RescueAt: start.Add(90 * time.Second),
		Files: append([]rescue.File{{Path: nmFile, Existed: true}}, more...),
	}))
	s.Require().NoError(st.KeepBefore("netconfig", job))
	if checkpoint != nil {
		s.Require().NoError(s.fs.WriteFile(RescueDir+"/"+job+"/checkpoint",
			[]byte(`"`+*checkpoint+`"`), 0o644))
	}
	s.Require().NoError(s.fs.WriteFile(nmFile, []byte("new"), 0o600))

	return st, cps
}

// loads expects the rescue to load the profile of eth0, and to activate it
// when up is true.
func (s *StorePublicTestSuite) loads(
	up bool,
) {
	s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "nmcli",
		[]string{"connection", "load", nmFile}).Return("", nil)
	if up {
		s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "nmcli",
			[]string{"connection", "up", "id", "osapi-eth0"}).Return("", nil)
	}
}

func (s *StorePublicTestSuite) TestBegin() {
	tests := []struct {
		name         string
		job          string
		armErr       error
		fs           func() avfs.VFS
		validateFunc func(*rescue.Store, error)
	}{
		{
			name: "when the timer starts, the snapshot has the change and no content",
			job:  job,
			validateFunc: func(st *rescue.Store, err error) {
				s.Require().NoError(err)
				got, err := st.Get(job)
				s.Require().NoError(err)
				s.Equal(change(), got)
				entries, err := s.fs.ReadDir(dir + "/" + job)
				s.Require().NoError(err)
				s.Len(entries, 1)
			},
		},
		{
			name:   "when the timer does not start, the snapshot is removed",
			job:    job,
			armErr: errors.New("exit status 1"),
			validateFunc: func(_ *rescue.Store, err error) {
				s.ErrorContains(
					err,
					"start the rescue unit osapi-rescue@"+job+".service: exit status 1: Failed to start",
				)
				_, statErr := s.fs.Stat(dir + "/" + job)
				s.Error(statErr)
			},
		},
		{
			name: "when the job is not an ID, nothing is written",
			job:  "../etc",
			validateFunc: func(_ *rescue.Store, err error) {
				s.ErrorContains(err, "not a job ID")
			},
		},
		{
			name: "when the snapshot cannot be made, it is an error",
			job:  job,
			fs:   func() avfs.VFS { return failing(avfs.FnMkdirAll) },
			validateFunc: func(_ *rescue.Store, err error) {
				s.ErrorContains(err, "make the snapshot")
			},
		},
		{
			name: "when the change cannot be written, it is an error",
			job:  job,
			fs:   func() avfs.VFS { return failing(avfs.FnOpenFile) },
			validateFunc: func(_ *rescue.Store, err error) {
				s.ErrorContains(err, "change.json")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.fs != nil {
				s.fs = tc.fs()
			}
			st := s.store()
			c := change()
			c.JobID = tc.job
			if tc.job == job && tc.fs == nil {
				s.arm().Return("Failed to start", tc.armErr)
			}
			tc.validateFunc(
				st,
				st.Begin(context.Background(), c),
			)
		})
	}
}

// TestOnRoot: in the agent, the store sends the start and the stop of the
// rescue unit through the client of the broker, as calls of the behavior
// that made the change. The client takes a call only when the requester
// grants it.
func (s *StorePublicTestSuite) TestOnRoot() {
	tests := []struct {
		name      string
		requester string
		behavior  string
	}{
		{
			name:      "when sysctl makes a change, the calls are the calls of sysctl",
			requester: sysctl.Behavior.Name(),
			behavior:  sysctl.Behavior.Name(),
		},
		{
			name:      "when dns makes a change of netconfig, the calls are the calls of netconfig",
			requester: dns.Behavior.Name(),
			behavior:  netconfig.Behavior.Name(),
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			broker, got := s.broker()
			st := s.store().OnRoot(broker)
			c := change()
			c.Behavior = tc.behavior
			s.Require().NoError(
				st.Begin(behavior.WithRequester(context.Background(), tc.requester), c))
			_, _, err := st.Confirm(context.Background(), job)
			s.Require().NoError(err)
			for _, verb := range []string{"start", "stop"} {
				req := <-got
				s.Equal(tc.requester, req.Requester)
				s.Equal(tc.behavior, req.Owner)
				s.Equal([]string{verb, rescue.Unit(job)}, req.Args)
			}
		})
	}
}

// broker is the client of a broker that answers each request with exit code
// 0, and gives each request that it gets.
func (s *StorePublicTestSuite) broker() (*privileged.Client, <-chan privileged.Request) {
	// A short path: a Unix socket path has a limit of about 100 bytes.
	tmp, err := os.MkdirTemp("", "rs")
	s.Require().NoError(err)
	ln, err := net.Listen("unix", tmp+"/s")
	s.Require().NoError(err)
	s.T().Cleanup(func() {
		_ = ln.Close()
		_ = os.RemoveAll(tmp)
	})
	got := make(chan privileged.Request, 8)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			var req privileged.Request
			if json.NewDecoder(conn).Decode(&req) == nil {
				got <- req
				_, _ = conn.Write([]byte("{}"))
			}
			_ = conn.Close()
		}
	}()

	return &privileged.Client{Platform: behavior.PlatformDebian, Socket: tmp + "/s"}, got
}

func (s *StorePublicTestSuite) TestExtend() {
	tests := []struct {
		name         string
		begin        bool
		validateFunc func(*rescue.Store, error)
	}{
		{
			name:  "when a change is pending, the files are added after its own",
			begin: true,
			validateFunc: func(st *rescue.Store, err error) {
				s.Require().NoError(err)
				got, err := st.Get(job)
				s.Require().NoError(err)
				s.Len(got.Files, 3)
			},
		},
		{
			name: "when no change is pending, it is an error",
			validateFunc: func(_ *rescue.Store, err error) {
				s.ErrorContains(err, "read the change")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			st := s.store()
			if tc.begin {
				st = s.begun()
			}
			tc.validateFunc(st, st.Extend(context.Background(), job,
				[]rescue.File{{Path: "/etc/netplan/osapi-x.yaml", Existed: true}}))
		})
	}
}

func (s *StorePublicTestSuite) TestConfirm() {
	tests := []struct {
		name         string
		setup        func() *rescue.Store
		job          string
		validateFunc func(*rescue.Store, rescue.Change, []byte, error)
	}{
		{
			name: "when a change of NetworkManager is confirmed, the broker destroys its checkpoint",
			setup: func() *rescue.Store {
				cp := nmCheckpoint
				st, _ := s.nmBegun(&cp)
				s.disarm()
				broker := mocks.NewMockEscalator(s.ctrl)
				broker.EXPECT().Escalate(gomock.Any(), "netconfig", "checkpoint-destroy",
					rescue.CheckpointInput{Job: job}).Return([]byte(`{"destroyed":true}`), nil)

				return st.OnBroker(broker)
			},
			job: job,
			validateFunc: func(_ *rescue.Store, _ rescue.Change, _ []byte, err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the broker cannot destroy the checkpoint, the confirm fails and stays for the next one",
			setup: func() *rescue.Store {
				cp := nmCheckpoint
				st, _ := s.nmBegun(&cp)
				s.disarm()
				broker := mocks.NewMockEscalator(s.ctrl)
				broker.EXPECT().
					Escalate(gomock.Any(), "netconfig", "checkpoint-destroy", gomock.Any()).
					Return(nil, errors.New("refused"))

				return st.OnBroker(broker)
			},
			job: job,
			validateFunc: func(st *rescue.Store, _ rescue.Change, _ []byte, err error) {
				s.EqualError(err, "destroy the checkpoint of "+job+": refused")
				jobs, err := st.Confirming()
				s.Require().NoError(err)
				s.Equal([]string{job}, jobs)
			},
		},
		{
			name: "when the agent has no broker, the confirm of a change of NetworkManager fails",
			setup: func() *rescue.Store {
				st, _ := s.nmBegun(nil)
				s.disarm()

				return st
			},
			job: job,
			validateFunc: func(_ *rescue.Store, _ rescue.Change, _ []byte, err error) {
				s.ErrorContains(err, "the agent has no broker")
			},
		},
		{
			name: "when the change is pending, the unit stops and the snapshot is kept until it finishes",
			setup: func() *rescue.Store {
				st := s.begun()
				s.Require().NoError(st.SaveResult(job, []byte(`{"changed":true}`)))
				s.disarm()

				return st
			},
			job: job,
			validateFunc: func(st *rescue.Store, c rescue.Change, result []byte, err error) {
				s.Require().NoError(err)
				s.Equal(job, c.JobID)
				s.JSONEq(`{"changed":true}`, string(result))
				_, getErr := st.Get(job)
				s.ErrorIs(getErr, rescue.ErrNotPending)
				content, err := s.fs.ReadFile(dnsYML)
				s.Require().NoError(err)
				s.Equal("new", string(content), "a confirm keeps the change")
				confirming, err := st.Confirming()
				s.Require().NoError(err)
				s.Equal([]string{job}, confirming)
				s.NoError(st.FinishConfirm(job))
				confirming, err = st.Confirming()
				s.Require().NoError(err)
				s.Empty(confirming)
			},
		},
		{
			name: "when the change began in a method, the confirm stops the unit for that requester",
			setup: func() *rescue.Store {
				st := s.store()
				s.arm().Return("", nil)
				ctx := behavior.WithRequester(context.Background(), "dns")
				s.Require().NoError(st.Begin(ctx, change()))
				s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "systemctl",
					[]string{"stop", "osapi-rescue@" + job + ".service"}).
					DoAndReturn(func(ctx context.Context, _ string, _ []string) (string, error) {
						s.Equal("dns", behavior.RequesterOf(ctx))

						return "", nil
					})

				return st
			},
			job: job,
			validateFunc: func(_ *rescue.Store, c rescue.Change, _ []byte, err error) {
				s.Require().NoError(err)
				s.Equal("dns", c.Requester)
			},
		},
		{
			name: "when the confirm comes again before it finished, it gives the same change and result",
			setup: func() *rescue.Store {
				st := s.begun()
				s.Require().NoError(st.SaveResult(job, []byte(`{"changed":true}`)))
				s.disarm().Times(2)
				_, _, err := st.Confirm(context.Background(), job)
				s.Require().NoError(err)

				return st
			},
			job: job,
			validateFunc: func(st *rescue.Store, c rescue.Change, result []byte, err error) {
				s.Require().NoError(err)
				s.Equal(job, c.JobID)
				s.JSONEq(`{"changed":true}`, string(result))
				again, againResult, err := st.Confirmed(job)
				s.Require().NoError(err)
				s.Equal(c, again)
				s.Equal(result, againResult)
			},
		},
		{
			name: "when the confirm finished, a confirm that comes again finds no change",
			setup: func() *rescue.Store {
				st := s.begun()
				s.disarm()
				_, _, err := st.Confirm(context.Background(), job)
				s.Require().NoError(err)
				s.Require().NoError(st.FinishConfirm(job))

				return st
			},
			job: job,
			validateFunc: func(st *rescue.Store, _ rescue.Change, _ []byte, err error) {
				s.ErrorIs(err, rescue.ErrNotPending)
				_, _, confirmedErr := st.Confirmed(job)
				s.ErrorIs(confirmedErr, rescue.ErrNotPending)
			},
		},
		{
			name: "when the rescue rolled the change back, it says so",
			setup: func() *rescue.Store {
				st := s.begun()
				s.disarm()
				s.run.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
					Return("", nil)
				_, err := st.Rescue(context.Background(), job, "")
				s.Require().NoError(err)

				return st
			},
			job: job,
			validateFunc: func(_ *rescue.Store, _ rescue.Change, _ []byte, err error) {
				s.ErrorIs(err, rescue.ErrRolledBack)
			},
		},
		{
			name:  "when no change is pending, it says so",
			setup: s.store,
			job:   job,
			validateFunc: func(_ *rescue.Store, _ rescue.Change, _ []byte, err error) {
				s.ErrorIs(err, rescue.ErrNotPending)
			},
		},
		{
			name: "when the snapshot of a pending change cannot be renamed, the confirm fails",
			setup: func() *rescue.Store {
				s.begun()
				f := failfs.New(s.fs)
				_ = f.SetFailFunc(func(_ avfs.VFSBase, fn avfs.FnVFS, _ *failfs.FailParam) error {
					if fn == avfs.FnRename {
						return &os.LinkError{Op: "rename", Err: fs.ErrPermission}
					}

					return nil
				})
				s.fs = f

				return s.store()
			},
			job: job,
			validateFunc: func(st *rescue.Store, _ rescue.Change, _ []byte, err error) {
				s.ErrorIs(err, fs.ErrPermission)
				s.NotErrorIs(err, rescue.ErrNotPending)
				_, getErr := st.Get(job)
				s.NoError(getErr)
			},
		},
		{
			name:  "when the job is not an ID, it is an error",
			setup: s.store,
			job:   "a.b",
			validateFunc: func(_ *rescue.Store, _ rescue.Change, _ []byte, err error) {
				s.ErrorContains(err, "not a job ID")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			st := tc.setup()
			c, result, err := st.Confirm(context.Background(), tc.job)
			tc.validateFunc(st, c, result, err)
		})
	}

	errorsTests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the job ID has capitals, Confirm refuses it",
			validateFunc: func() {
				_, _, err := s.store().Confirm(
					context.Background(),
					"9A5C3E2F-7B1D-4C8E-A0F6-2D4B8E1C7A35",
				)
				s.ErrorContains(err, "not a job ID")
			},
		},
		{
			name: "when the job is not an ID, Confirmed and FinishConfirm refuse it",
			validateFunc: func() {
				_, _, err := s.store().Confirmed("a.b")
				s.ErrorContains(err, "not a job ID")
				s.ErrorContains(s.store().FinishConfirm("a.b"), "not a job ID")
			},
		},
		{
			name: "when no confirm began, there is none to list",
			validateFunc: func() {
				jobs, err := s.store().Confirming()
				s.NoError(err)
				s.Empty(jobs)
			},
		},
		{
			name: "when the store cannot be read, listing the confirms is an error",
			validateFunc: func() {
				s.fs = failing(avfs.FnReadDir)
				_, err := s.store().Confirming()
				s.ErrorContains(err, "read "+dir)
			},
		},
		{
			name: "when the result of a confirm does not read, Confirmed says so",
			validateFunc: func() {
				st := s.begun()
				s.disarm()
				_, _, err := st.Confirm(context.Background(), job)
				s.Require().NoError(err)
				// A result that is a directory does not read.
				s.Require().NoError(s.fs.MkdirAll(dir+"/"+job+".confirm/result.json", 0o700))
				_, _, err = st.Confirmed(job)
				s.ErrorContains(err, "read the result")
			},
		},
		{
			name: "when the confirm has no change, Confirmed says so and still gives the job",
			validateFunc: func() {
				s.Require().NoError(s.fs.MkdirAll(dir+"/"+job+".confirm", 0o700))
				_, _, err := s.store().Confirmed(job)
				s.ErrorContains(err, "read the change")
				jobs, err := s.store().Confirming()
				s.Require().NoError(err)
				s.Equal([]string{job}, jobs)
			},
		},
		{
			name: "when the store directory cannot be read, the rescue still keeps its outcome",
			validateFunc: func() {
				s.fs = failing(avfs.FnStat)
				st := s.store()
				s.arm().Return("", nil)
				s.Require().NoError(st.Begin(context.Background(), change()))
				s.disarm()
				s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
					Return("", nil)
				_, err := st.Rescue(context.Background(), job, "")
				s.NoError(err)
			},
		},
	}

	for _, tc := range errorsTests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *StorePublicTestSuite) TestRescue() {
	tests := []struct {
		name     string
		setup    func() *rescue.Store
		job      string
		applyErr error
		// pending is whether the rescue claims a change, so the timer stops.
		pending bool
		// applies is whether the rescue then runs netplan apply.
		applies      bool
		validateFunc func(*rescue.Store, rescue.Outcome, error)
	}{
		{
			name: "when a change of NetworkManager has a checkpoint, it rolls back, and the profile goes back and loads",
			setup: func() *rescue.Store {
				cp := nmCheckpoint
				st, cps := s.nmBegun(&cp)
				cps.EXPECT().Rollback(gomock.Any(), nmCheckpoint).Return(nil)
				s.loads(false)

				return st
			},
			job:     job,
			pending: true,
			validateFunc: func(_ *rescue.Store, o rescue.Outcome, err error) {
				s.Require().NoError(err)
				s.Empty(o.Errors)
				old, err := s.fs.ReadFile(nmFile)
				s.Require().NoError(err)
				s.Equal("old", string(old))
			},
		},
		{
			name: "when NetworkManager lost the checkpoint, the profile goes back, loads and is activated",
			setup: func() *rescue.Store {
				cp := nmCheckpoint
				st, cps := s.nmBegun(&cp)
				cps.EXPECT().Rollback(gomock.Any(), nmCheckpoint).
					Return(networkmanager.ErrNoCheckpoint)
				s.loads(true)

				return st
			},
			job:     job,
			pending: true,
			validateFunc: func(_ *rescue.Store, o rescue.Outcome, err error) {
				s.Require().NoError(err)
				s.Empty(o.Errors)
			},
		},
		{
			name: "when a change of NetworkManager has no checkpoint, the profile goes back, loads and is activated",
			setup: func() *rescue.Store {
				st, _ := s.nmBegun(nil)
				s.loads(true)

				return st
			},
			job:     job,
			pending: true,
			validateFunc: func(_ *rescue.Store, o rescue.Outcome, err error) {
				s.Require().NoError(err)
				s.Empty(o.Errors)
			},
		},
		{
			name: "when the checkpoint does not roll back, the outcome has it, and the profile is activated",
			setup: func() *rescue.Store {
				cp := nmCheckpoint
				st, cps := s.nmBegun(&cp)
				cps.EXPECT().Rollback(gomock.Any(), nmCheckpoint).Return(errors.New("busy"))
				s.loads(true)

				return st
			},
			job:     job,
			pending: true,
			validateFunc: func(_ *rescue.Store, o rescue.Outcome, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"busy"}, o.Errors)
			},
		},
		{
			name: "when NetworkManager cannot be reached, the outcome has it, and the profile is activated",
			setup: func() *rescue.Store {
				cp := nmCheckpoint
				st, _ := s.nmBegun(&cp)
				st.SetDial(func() (rescue.Checkpoints, func() error, error) {
					return nil, nil, errors.New("no bus")
				})
				s.loads(true)

				return st
			},
			job:     job,
			pending: true,
			validateFunc: func(_ *rescue.Store, o rescue.Outcome, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"no bus"}, o.Errors)
			},
		},
		{
			name: "when a change of sysctl is pending, each conf file goes back and each key gets the value it had",
			setup: func() *rescue.Store {
				st := s.sysctlBegun()
				s.setsBack(nil)

				return st
			},
			job:     job,
			pending: true,
			validateFunc: func(_ *rescue.Store, o rescue.Outcome, err error) {
				s.Require().NoError(err)
				s.Empty(o.Errors)
				data, err := s.fs.ReadFile(rpConf)
				s.Require().NoError(err)
				s.Equal("net.ipv4.conf.all.rp_filter = 1\n", string(data))
				info, err := s.fs.Stat(rpConf)
				s.Require().NoError(err)
				s.Equal("-rw-r--r--", info.Mode().Perm().String())
				_, err = s.fs.Stat(fwdConf)
				s.ErrorIs(err, fs.ErrNotExist)
			},
		},
		{
			name: "when behaviors.sysctl.dir moved the conf files, each goes back there and each key gets the value it had",
			setup: func() *rescue.Store {
				st := s.sysctlBegunIn(s.store().OnConfigDir("sysctl", movedSysctl), movedSysctl)
				s.setsBack(nil)

				return st
			},
			job:     job,
			pending: true,
			validateFunc: func(_ *rescue.Store, o rescue.Outcome, err error) {
				s.Require().NoError(err)
				s.Empty(o.Errors)
				data, err := s.fs.ReadFile(filepath.Join(movedSysctl, filepath.Base(rpConf)))
				s.Require().NoError(err)
				s.Equal("net.ipv4.conf.all.rp_filter = 1\n", string(data))
				_, err = s.fs.Stat(filepath.Join(movedSysctl, filepath.Base(fwdConf)))
				s.ErrorIs(err, fs.ErrNotExist)
			},
		},
		{
			name: "when the kernel gave no value of a key, or the file names no key, the rescue only removes the file",
			setup: func() *rescue.Store {
				const (
					nosuch = "/etc/sysctl.d/osapi-vm.nosuch.conf"
					flag   = "/etc/sysctl.d/osapi--w.conf"
				)
				s.sysctlChange(rescue.File{Path: nosuch}, rescue.File{Path: flag})
				st := s.store()
				s.Require().NoError(st.KeepBefore("sysctl", job))
				s.Require().NoError(s.fs.WriteFile(nosuch, []byte("vm.nosuch = 1\n"), 0o644))
				s.Require().NoError(s.fs.WriteFile(flag, []byte("x"), 0o644))

				return st
			},
			job:     job,
			pending: true,
			validateFunc: func(_ *rescue.Store, o rescue.Outcome, err error) {
				s.Require().NoError(err)
				s.Empty(o.Errors)
				_, err = s.fs.Stat("/etc/sysctl.d/osapi-vm.nosuch.conf")
				s.ErrorIs(err, fs.ErrNotExist)
			},
		},
		{
			name: "when sysctl does not set a key back, the outcome has it",
			setup: func() *rescue.Store {
				st := s.sysctlBegun()
				s.setsBack(errors.New("exit status 255"))

				return st
			},
			job:     job,
			pending: true,
			validateFunc: func(_ *rescue.Store, o rescue.Outcome, err error) {
				s.Require().NoError(err)
				s.Equal([]string{
					"sysctl -e -w net.ipv6.conf.all.forwarding=0: exit status 255: no such key",
				}, o.Errors)
			},
		},
		{
			name:    "when the change is pending, the files go back and netplan applies the tried config as the state",
			setup:   s.begun,
			job:     job,
			pending: true,
			applies: true,
			validateFunc: func(st *rescue.Store, o rescue.Outcome, err error) {
				s.Require().NoError(err)
				s.Equal(rescue.Outcome{At: start, Reason: "too late"}, o)
				old, err := s.fs.ReadFile(dnsYML)
				s.Require().NoError(err)
				s.Equal("old", string(old))
				info, err := s.fs.Stat(dnsYML)
				s.Require().NoError(err)
				s.Equal("-rw-------", info.Mode().Perm().String())
				_, statErr := s.fs.Stat(newYML)
				s.Error(statErr, "a file that the change added is removed")
				tried, err := s.fs.ReadFile(
					RescueDir + "/" + job + "/state/etc/netplan/osapi-eth0.yaml",
				)
				s.Require().NoError(err)
				s.Equal("added", string(tried), "the state is the config that the change tried")
				rolled, err := st.RolledBack()
				s.Require().NoError(err)
				s.Require().Len(rolled, 1)
				s.Equal(job, rolled[0].Change.JobID)
				s.Equal("too late", rolled[0].Outcome.Reason)
			},
		},
		{
			name:     "when netplan apply fails, the outcome says so and the files are back",
			setup:    s.begun,
			job:      job,
			applyErr: errors.New("exit status 1"),
			pending:  true,
			applies:  true,
			validateFunc: func(_ *rescue.Store, o rescue.Outcome, err error) {
				s.Require().NoError(err)
				s.Require().Len(o.Errors, 1)
				s.Contains(
					o.Errors[0],
					"netplan apply --state "+RescueDir+"/"+job+"/state: exit status 1: bad",
				)
				old, err := s.fs.ReadFile(dnsYML)
				s.Require().NoError(err)
				s.Equal("old", string(old))
			},
		},
		{
			name:  "when no change is pending, it says so",
			setup: s.store,
			job:   job,
			validateFunc: func(_ *rescue.Store, _ rescue.Outcome, err error) {
				s.ErrorIs(err, rescue.ErrNotPending)
			},
		},
		{
			name:  "when the job is not an ID, it is an error",
			setup: s.store,
			job:   "/",
			validateFunc: func(_ *rescue.Store, _ rescue.Outcome, err error) {
				s.ErrorContains(err, "not a job ID")
			},
		},
		{
			name: "when the snapshot has no change, the outcome says so",
			setup: func() *rescue.Store {
				s.Require().NoError(s.fs.MkdirAll(dir+"/"+job, 0o700))

				return s.store()
			},
			job:     job,
			pending: true,
			validateFunc: func(_ *rescue.Store, o rescue.Outcome, err error) {
				s.Require().NoError(err)
				s.Require().Len(o.Errors, 1)
				s.Contains(o.Errors[0], "read the change")
			},
		},
		{
			name: "when a file is in the change two times, it is put back one time",
			setup: func() *rescue.Store {
				st := s.begun()
				s.Require().NoError(st.Extend(context.Background(), job,
					[]rescue.File{{Path: dnsYML, Existed: true}}))

				return st
			},
			job:     job,
			pending: true,
			applies: true,
			validateFunc: func(_ *rescue.Store, o rescue.Outcome, err error) {
				s.Require().NoError(err)
				s.Empty(o.Errors)
				data, err := s.fs.ReadFile(dnsYML)
				s.Require().NoError(err)
				s.Equal("old", string(data))
			},
		},
		{
			name: "when the copy from before the change is gone, the outcome says so",
			setup: func() *rescue.Store {
				st := s.begun()
				s.Require().NoError(s.fs.RemoveAll(RescueDir + "/" + job + "/before"))

				return st
			},
			job:     job,
			pending: true,
			applies: true,
			validateFunc: func(_ *rescue.Store, o rescue.Outcome, err error) {
				s.Require().NoError(err)
				s.Require().Len(o.Errors, 2)
				s.Contains(o.Errors[0], "put back "+dnsYML+": no copy from before the change")
			},
		},
		{
			name: "when the directory of root above the rescue is gone, it is made again",
			setup: func() *rescue.Store {
				st := s.begun()
				s.Require().NoError(s.fs.RemoveAll("/var/lib/osapi/privileged"))

				return st
			},
			job:     job,
			pending: true,
			applies: true,
			validateFunc: func(_ *rescue.Store, _ rescue.Outcome, err error) {
				s.Require().NoError(err)
				info, statErr := s.fs.Lstat("/var/lib/osapi/privileged")
				s.Require().NoError(statErr)
				s.True(info.IsDir())
			},
		},
		{
			name: "when the directory above the rescue is gone, the rescue is refused",
			setup: func() *rescue.Store {
				st := s.begun()
				st.SetRescueRoot("/srv/none/privileged/rescue")

				return st
			},
			job:     job,
			pending: true,
			validateFunc: func(_ *rescue.Store, _ rescue.Outcome, err error) {
				s.ErrorContains(err, "refuse /srv/none: ")
			},
		},
		{
			name: "when other users can write a directory above the rescue, it is refused",
			setup: func() *rescue.Store {
				st := s.begun()
				s.Require().NoError(s.fs.Chmod("/var/lib", 0o777))

				return st
			},
			job:     job,
			pending: true,
			validateFunc: func(_ *rescue.Store, _ rescue.Outcome, err error) {
				s.ErrorContains(err,
					"refuse /var/lib: it must be a directory of root that only root writes")
			},
		},
		{
			name: "when a group other than root's can write a directory above the rescue, it is refused",
			setup: func() *rescue.Store {
				st := s.begun()
				s.Require().NoError(s.fs.Lchown("/var/lib", 0, 1000))
				s.Require().NoError(s.fs.Chmod("/var/lib", 0o775))

				return st
			},
			job:     job,
			pending: true,
			validateFunc: func(_ *rescue.Store, _ rescue.Outcome, err error) {
				s.ErrorContains(err,
					"refuse /var/lib: it must be a directory of root that only root writes")
			},
		},
		{
			name: "when only root and its group can write a directory above the rescue, it is taken",
			setup: func() *rescue.Store {
				st := s.begun()
				s.Require().NoError(s.fs.Chmod("/", 0o775))
				s.run.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
					Return("", nil)

				return st
			},
			job:     job,
			pending: true,
			validateFunc: func(_ *rescue.Store, o rescue.Outcome, err error) {
				s.Require().NoError(err)
				s.Empty(o.Errors)
			},
		},
		{
			name: "when the directory of root above the rescue is a link, it is refused",
			setup: func() *rescue.Store {
				st := s.begun()
				s.Require().NoError(s.fs.MkdirAll("/tmp/elsewhere", 0o755))
				s.Require().NoError(s.fs.RemoveAll("/var/lib/osapi/privileged"))
				s.Require().NoError(s.fs.Symlink("/tmp/elsewhere", "/var/lib/osapi/privileged"))

				return st
			},
			job:     job,
			pending: true,
			validateFunc: func(_ *rescue.Store, _ rescue.Outcome, err error) {
				s.ErrorContains(err,
					"refuse /var/lib/osapi/privileged: it must be a directory of root")
			},
		},
		{
			name: "when a user other than root owns the path to the rescue, it is refused",
			setup: func() *rescue.Store {
				st := s.begun()
				st.SetOwnerCheck(func(uint32, uint32) bool { return false })

				return st
			},
			job:     job,
			pending: true,
			validateFunc: func(_ *rescue.Store, _ rescue.Outcome, err error) {
				s.ErrorContains(err, "refuse /var/lib/osapi: it must be a directory of root")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			st := tc.setup()
			if tc.pending {
				s.disarm()
			}
			if tc.applies {
				s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan",
					[]string{
						"apply",
						"--state",
						RescueDir + "/" + job + "/state",
					}).
					Return("bad", tc.applyErr)
			}
			o, err := st.Rescue(context.Background(), tc.job, "too late")
			tc.validateFunc(st, o, err)
		})
	}

	// Holds the rescue, which runs as root, to the files
	// that it writes and reads in a directory that the agent owns: a link that
	// the agent plants in the snapshot is never written through and never read.
	const (
		secret  = "/etc/secret.conf"
		elsewhr = "/etc/elsewhere"
	)
	plantedLinksTests := []struct {
		name  string
		plant func(p string)
		want  string
	}{
		{
			name: "when the outcome file is a link, the target keeps its content",
			plant: func(p string) {
				s.Require().NoError(s.fs.Symlink(secret, p+"/rolled-back.json"))
			},
		},
		{
			name: "when the state directory is a link, nothing is written under its target",
			plant: func(p string) {
				s.Require().NoError(s.fs.MkdirAll(elsewhr, 0o755))
				s.Require().NoError(s.fs.Symlink(elsewhr, p+"/state"))
			},
		},
		{
			name: "when change.json is a link, the rescue refuses it",
			plant: func(p string) {
				s.Require().NoError(s.fs.Remove(p + "/change.json"))
				s.Require().NoError(s.fs.Symlink(secret, p+"/change.json"))
			},
			want: "read the change: refuse",
		},
		{
			name: "when change.json is a directory, the rescue refuses it",
			plant: func(p string) {
				s.Require().NoError(s.fs.Remove(p + "/change.json"))
				s.Require().NoError(s.fs.MkdirAll(p+"/change.json", 0o700))
			},
			want: "not a regular file",
		},
		{
			name: "when change.json is too large, the rescue refuses it",
			plant: func(p string) {
				s.Require().NoError(s.fs.WriteFile(p+"/change.json", make([]byte, 2<<20), 0o600))
			},
			want: "not a regular file of a size",
		},
		{
			name: "when the copy from before the change is a link, the rescue refuses it",
			plant: func(string) {
				before := RescueDir + "/" + job + "/before"
				s.Require().NoError(s.fs.RemoveAll(before))
				s.Require().NoError(s.fs.Symlink(elsewhr, before))
			},
			want: "refuse " + RescueDir + "/" + job + "/before: not a directory",
		},
	}

	for _, tc := range plantedLinksTests {
		s.Run(tc.name, func() {
			st := s.begun()
			s.Require().NoError(s.fs.WriteFile(secret, []byte("keep"), 0o600))
			tc.plant(dir + "/" + job)
			s.disarm()
			s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
				Return("", nil).AnyTimes()

			o, err := st.Rescue(context.Background(), job, "test")

			s.Require().NoError(err)
			s.Contains(strings.Join(o.Errors, "; "), tc.want)
			data, readErr := s.fs.ReadFile(secret)
			s.Require().NoError(readErr)
			s.Equal("keep", string(data), "root wrote nothing through a link")
			if _, statErr := s.fs.Stat(elsewhr + "/etc/netplan"); statErr == nil {
				s.Fail("root wrote under the target of a link")
			}
			rolled, err := st.RolledBack()
			s.Require().NoError(err)
			s.Require().Len(rolled, 1)
			s.Equal("test", rolled[0].Outcome.Reason, "the outcome is in the directory of root")
		})
	}

	s.Run("when the snapshot directory is a link, the rescue refuses it", func() {
		st := s.begun()
		s.Require().NoError(s.fs.MkdirAll(elsewhr, 0o755))
		s.Require().NoError(s.fs.Rename(dir+"/"+job, elsewhr+"/snap"))
		s.Require().NoError(s.fs.Symlink(elsewhr+"/snap", dir+"/"+job))
		s.disarm()
		s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
			Return("", nil).AnyTimes()

		o, err := st.Rescue(context.Background(), job, "test")

		s.Require().NoError(err)
		s.Contains(strings.Join(o.Errors, "; "), "not a directory")
	})

	s.Run("when the directory of root is a link, the rescue refuses it", func() {
		st := s.begun()
		s.Require().NoError(s.fs.MkdirAll(elsewhr, 0o755))
		s.Require().NoError(s.fs.RemoveAll(RescueDir))
		s.Require().NoError(s.fs.Symlink(elsewhr, RescueDir))
		s.disarm()

		_, err := st.Rescue(context.Background(), job, "test")

		s.ErrorContains(err, "not a directory")
	})

	s.Run("when the directory of root cannot be made, it is an error", func() {
		s.failFS()
		st := s.store()
		s.Require().NoError(st.Begin(context.Background(), change()))
		s.fail = on(avfs.FnMkdirAll, "privileged/rescue")

		_, err := st.Rescue(context.Background(), job, "test")

		s.ErrorContains(err, "make "+RescueDir)
	})

	s.Run("when the directory of root above the rescue cannot be made, it is an error", func() {
		s.failFS()
		st := s.begunChange(change())
		s.fail = on(avfs.FnMkdir, "/var/lib/osapi/privileged")

		_, err := st.Rescue(context.Background(), job, "test")

		s.ErrorContains(err, "make /var/lib/osapi/privileged")
	})

	s.Run("when the old copy cannot be removed, the outcome says so", func() {
		s.failFS()
		st := s.begunChange(change())
		s.fail = on(avfs.FnRemoveAll, "state.partial")

		o, err := st.Rescue(context.Background(), job, "test")

		s.Require().NoError(err)
		s.Contains(strings.Join(o.Errors, "; "), "keep the tried config")
	})

	s.Run("when the copy cannot be kept, the outcome says so", func() {
		s.failFS()
		st := s.begunChange(change())
		s.fail = on(avfs.FnRename, "state.partial")

		o, err := st.Rescue(context.Background(), job, "test")

		s.Require().NoError(err)
		s.Contains(strings.Join(o.Errors, "; "), "keep the tried config")
	})

	s.Run("when the directory of the job cannot be made, it is an error", func() {
		s.failFS()
		st := s.store()
		s.Require().NoError(st.Begin(context.Background(), change()))
		s.fail = on(avfs.FnMkdirAll, job)

		_, err := st.Rescue(context.Background(), job, "test")

		s.Error(err)
	})

	// Holds the directory of root: it keeps what the agent has
	// not reported, and removes what the agent forgot.
	s.Run("when the directory of root cannot be listed, nothing is removed", func() {
		s.failFS()
		st := s.begunChange(change())
		s.Require().NoError(s.fs.MkdirAll(RescueDir+"/"+other, 0o755))
		s.fail = on(avfs.FnReadDir, "privileged/rescue")

		_, err := st.Rescue(context.Background(), job, "test")

		s.Require().NoError(err)
		_, statErr := s.fs.Stat(RescueDir + "/" + other)
		s.NoError(statErr)
	})

	s.Run("when a rescue runs, the directories of forgotten rescues are removed", func() {
		forgotten := "7e1d4c8a-2b3f-4a9c-8d5e-6f0a1b2c3d4e"
		kept := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
		s.Require().NoError(s.fs.MkdirAll(RescueDir+"/"+forgotten, 0o755))
		s.Require().NoError(s.fs.MkdirAll(RescueDir+"/"+kept, 0o755))
		s.Require().NoError(s.fs.MkdirAll(RescueDir+"/not-a-job", 0o755))
		s.Require().NoError(s.fs.MkdirAll(dir+"/"+kept+".rolled-back", 0o700))
		const pending = "bbbbbbbb-bbbb-cccc-dddd-eeeeeeeeeeee"
		const confirming = "cccccccc-bbbb-cccc-dddd-eeeeeeeeeeee"
		for _, j := range []string{pending, confirming} {
			s.Require().NoError(s.fs.MkdirAll(RescueDir+"/"+j+"/before", 0o700))
		}
		s.Require().NoError(s.fs.MkdirAll(dir+"/"+pending, 0o700))
		s.Require().NoError(s.fs.MkdirAll(dir+"/"+confirming+".confirm", 0o700))
		st := s.begun()
		s.disarm()
		s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).Return("", nil)

		_, err := st.Rescue(context.Background(), job, "test")

		s.Require().NoError(err)
		_, statErr := s.fs.Stat(RescueDir + "/" + forgotten)
		s.Error(statErr, "the agent forgot it")
		_, statErr = s.fs.Stat(RescueDir + "/" + kept)
		s.NoError(statErr, "the agent has not reported it")
		_, statErr = s.fs.Stat(RescueDir + "/" + pending + "/before")
		s.NoError(statErr)
		_, statErr = s.fs.Stat(RescueDir + "/" + confirming + "/before")
		s.NoError(statErr)
		_, statErr = s.fs.Stat(RescueDir + "/not-a-job")
		s.NoError(statErr, "root removes only a directory of a job")
	})

	// Holds a rescue that was killed: the next run finishes it
	// from the step that it reached, and the files are as one run leaves them.
	resumeTests := []struct {
		name string
		// killed is the state that a kill after a step leaves.
		killed func()
		// tried is what the state directory has after the rescue.
		tried string
	}{
		{
			name:   "when the kill came after the rename, the whole rescue runs",
			killed: func() {},
			tried:  "new",
		},
		{
			name: "when the kill came after the copy of the tried config, it is not copied again",
			killed: func() {
				s.Require().NoError(
					s.fs.MkdirAll(RescueDir+"/"+job+"/state/etc/netplan", 0o700))
				s.Require().NoError(s.fs.WriteFile(
					RescueDir+"/"+job+"/state/etc/netplan/osapi-dns.yaml", []byte("tried"), 0o600))
			},
			tried: "tried",
		},
		{
			name: "when the kill came while the copy was written, the half copy is made again",
			killed: func() {
				s.Require().NoError(s.fs.MkdirAll(
					RescueDir+"/"+job+"/state.partial/etc/netplan", 0o700))
				s.Require().NoError(s.fs.WriteFile(
					RescueDir+"/"+job+"/state.partial/etc/netplan/stale.yaml", []byte("x"), 0o600))
			},
			tried: "new",
		},
		{
			name: "when the kill came after the files were put back, they are put back again",
			killed: func() {
				s.Require().NoError(s.fs.MkdirAll(
					RescueDir+"/"+job+"/state/etc/netplan", 0o700))
				s.Require().NoError(s.fs.WriteFile(
					RescueDir+"/"+job+"/state/etc/netplan/osapi-dns.yaml", []byte("tried"), 0o600))
				s.Require().NoError(s.fs.WriteFile(dnsYML, []byte("old"), 0o600))
				s.Require().NoError(s.fs.Remove(newYML))
			},
			tried: "tried",
		},
		{
			name: "when the kill came after the outcome was written, it is written again",
			killed: func() {
				s.Require().NoError(s.fs.MkdirAll(RescueDir+"/"+job, 0o755))
				s.Require().NoError(s.fs.WriteFile(
					RescueDir+"/"+job+"/rolled-back.json", []byte(`{"reason":"first"}`), 0o644))
			},
			tried: "new",
		},
	}

	for _, tc := range resumeTests {
		s.Run(tc.name, func() {
			st := s.begun()
			s.Require().NoError(s.fs.Rename(dir+"/"+job, dir+"/"+job+".rescue"))
			tc.killed()
			s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan",
				[]string{"apply", "--state", RescueDir + "/" + job + "/state"}).Return("", nil)

			rolled, err := st.RescueWhenDue(context.Background(), job, func() {})

			s.Require().NoError(err)
			s.True(rolled)
			data, err := s.fs.ReadFile(dnsYML)
			s.Require().NoError(err)
			s.Equal("old", string(data))
			_, statErr := s.fs.Stat(newYML)
			s.Error(statErr)
			state, err := s.fs.ReadFile(RescueDir + "/" + job + "/state/etc/netplan/osapi-dns.yaml")
			s.Require().NoError(err)
			s.Equal(tc.tried, string(state))
			_, statErr = s.fs.Stat(RescueDir + "/" + job + "/state/etc/netplan/stale.yaml")
			s.Error(statErr)
			_, statErr = s.fs.Stat(dir + "/" + job + ".rescue")
			s.Error(statErr)
			got, err := st.RolledBack()
			s.Require().NoError(err)
			s.Require().Len(got, 1)
			s.NotEqual("first", got[0].Outcome.Reason)
		})
	}

	s.Run("when a rescue is killed, the new change on its file waits", func() {
		st := s.begun()
		s.Require().NoError(s.fs.Rename(dir+"/"+job, dir+"/"+job+".rescue"))
		j := &rescue.Job{ID: follower, Store: st}

		c, held, err := j.PendingFor(dnsYML)

		s.Require().NoError(err)
		s.True(held)
		s.Equal(job, c.JobID)
	})

	s.Run("when a confirm did not finish, the new change on its file waits", func() {
		st := s.begun()
		s.disarm()
		_, _, err := st.Confirm(context.Background(), job)
		s.Require().NoError(err)
		j := &rescue.Job{ID: follower, Store: st}

		c, held, err := j.PendingFor(dnsYML)

		s.Require().NoError(err)
		s.True(held)
		s.Equal(job, c.JobID)
	})

	stepsTests := []struct {
		name   string
		change func() rescue.Change
		setup  func()
		want   string
	}{
		{
			name:   "when the config cannot be copied, the outcome says so",
			change: change,
			setup:  func() { s.fail = on(avfs.FnMkdirAll, "/state") },
			want:   "keep the tried config",
		},
		{
			name:   "when the config cannot be read, the outcome says so",
			change: change,
			setup:  func() { s.fail = on(avfs.FnReadDir, "/etc/netplan") },
			want:   "keep the tried config",
		},
		{
			name:   "when a file of the config cannot be read, the outcome says so",
			change: change,
			setup:  func() { s.fail = on(avfs.FnOpenFile, dnsYML) },
			want:   "keep the tried config",
		},
		{
			name:   "when the copy cannot be written, the outcome says so",
			change: change,
			setup:  func() { s.fail = on(avfs.FnOpenFile, "/state.partial/") },
			want:   "keep the tried config",
		},
		{
			name:   "when the copy from before the change cannot be read, the outcome says so",
			change: change,
			setup:  func() { s.fail = on(avfs.FnOpenFile, "/before/osapi-dns.yaml") },
			want:   "put back " + dnsYML,
		},
		{
			name: "when a new file cannot be removed, the outcome says so",
			change: func() rescue.Change {
				c := change()
				c.Files = []rescue.File{{Path: newYML}}

				return c
			},
			setup: func() { s.fail = on(avfs.FnRemove, newYML) },
			want:  "remove " + newYML,
		},
		{
			name: "when an old file cannot be put back, the outcome says so",
			change: func() rescue.Change {
				c := change()
				c.Files = []rescue.File{{Path: dnsYML, Existed: true}}

				return c
			},
			setup: func() { s.fail = on(avfs.FnOpenFile, "/etc/netplan/") },
			want:  "put back " + dnsYML,
		},
	}

	for _, tc := range stepsTests {
		s.Run(tc.name, func() {
			s.failFS()
			s.Require().NoError(s.fs.WriteFile(dnsYML, []byte("old"), 0o600))
			st := s.begunChange(tc.change())
			s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
				Return("", nil).AnyTimes()
			s.Require().NoError(s.fs.MkdirAll("/etc/netplan/sub", 0o700))
			tc.setup()
			o, err := st.Rescue(context.Background(), job, "")
			s.Require().NoError(err)
			s.Require().NotEmpty(o.Errors)
			s.Contains(strings.Join(o.Errors, "; "), tc.want)
		})
	}

	// Holds the rescue, which runs as root and reads a
	// snapshot that the agent owns, to the files of its behavior: it writes or
	// removes a regular file directly in the config directory, and nothing else.
	const restoreConfinementSecret = "/etc/sudoers.d/x"
	restoreConfinementTests := []struct {
		name     string
		behavior string
		// sysctlDir is the directory of behaviors.sysctl.dir, or "" for the
		// default.
		sysctlDir string
		files     []rescue.File
		setup     func()
		want      string
		validate  func()
	}{
		{
			name:      "when behaviors.sysctl.dir moved the conf files, a conf file in /etc/sysctl.d is refused and keeps its content",
			behavior:  "sysctl",
			sysctlDir: movedSysctl,
			files:     []rescue.File{{Path: fwdConf}},
			setup: func() {
				s.Require().NoError(s.fs.MkdirAll(movedSysctl, 0o755))
				s.Require().NoError(s.fs.MkdirAll(filepath.Dir(fwdConf), 0o755))
				s.Require().NoError(s.fs.WriteFile(fwdConf, []byte("keep"), 0o644))
			},
			want: "refuse " + fwdConf + ": not a file directly in " + movedSysctl,
			validate: func() {
				data, err := s.fs.ReadFile(fwdConf)
				s.Require().NoError(err)
				s.Equal("keep", string(data))
			},
		},
		{
			name:     "when a file is outside the config directory, it is refused and not written",
			behavior: "netconfig",
			files:    []rescue.File{{Path: restoreConfinementSecret, Existed: true}},
			want:     "refuse " + restoreConfinementSecret + ": not a file directly in /etc/netplan",
			validate: func() {
				_, err := s.fs.Stat(restoreConfinementSecret)
				s.Error(err)
			},
		},
		{
			name:     "when a file is outside the config directory, it is not removed",
			behavior: "netconfig",
			files:    []rescue.File{{Path: restoreConfinementSecret}},
			setup: func() {
				s.Require().NoError(s.fs.MkdirAll("/etc/sudoers.d", 0o755))
				s.Require().NoError(s.fs.WriteFile(restoreConfinementSecret, []byte("keep"), 0o440))
			},
			want: "refuse " + restoreConfinementSecret,
			validate: func() {
				data, err := s.fs.ReadFile(restoreConfinementSecret)
				s.Require().NoError(err)
				s.Equal("keep", string(data))
			},
		},
		{
			name:     "when the file is a file of the host that osapi does not write, that existed, it is refused and keeps its content",
			behavior: "netconfig",
			files:    []rescue.File{{Path: "/etc/netplan/50-cloud-init.yaml", Existed: true}},
			setup: func() {
				s.Require().
					NoError(s.fs.WriteFile("/etc/netplan/50-cloud-init.yaml", []byte("host"), 0o600))
			},
			want: "refuse /etc/netplan/50-cloud-init.yaml: not a file that osapi writes (osapi-*.yaml)",
			validate: func() {
				data, err := s.fs.ReadFile("/etc/netplan/50-cloud-init.yaml")
				s.Require().NoError(err)
				s.Equal("host", string(data))
			},
		},
		{
			name:     "when the file is a file of the host that osapi does not write, that did not exist, it is refused and keeps its content",
			behavior: "netconfig",
			files:    []rescue.File{{Path: "/etc/netplan/50-cloud-init.yaml", Existed: false}},
			setup: func() {
				s.Require().
					NoError(s.fs.WriteFile("/etc/netplan/50-cloud-init.yaml", []byte("host"), 0o600))
			},
			want: "refuse /etc/netplan/50-cloud-init.yaml: not a file that osapi writes (osapi-*.yaml)",
			validate: func() {
				data, err := s.fs.ReadFile("/etc/netplan/50-cloud-init.yaml")
				s.Require().NoError(err)
				s.Equal("host", string(data))
			},
		},
		{
			name:     "when the file is a name that is not YAML, that existed, it is refused and keeps its content",
			behavior: "netconfig",
			files:    []rescue.File{{Path: "/etc/netplan/osapi-dns.conf", Existed: true}},
			setup: func() {
				s.Require().
					NoError(s.fs.WriteFile("/etc/netplan/osapi-dns.conf", []byte("host"), 0o600))
			},
			want: "refuse /etc/netplan/osapi-dns.conf: not a file that osapi writes (osapi-*.yaml)",
			validate: func() {
				data, err := s.fs.ReadFile("/etc/netplan/osapi-dns.conf")
				s.Require().NoError(err)
				s.Equal("host", string(data))
			},
		},
		{
			name:     "when the file is a name that is not YAML, that did not exist, it is refused and keeps its content",
			behavior: "netconfig",
			files:    []rescue.File{{Path: "/etc/netplan/osapi-dns.conf", Existed: false}},
			setup: func() {
				s.Require().
					NoError(s.fs.WriteFile("/etc/netplan/osapi-dns.conf", []byte("host"), 0o600))
			},
			want: "refuse /etc/netplan/osapi-dns.conf: not a file that osapi writes (osapi-*.yaml)",
			validate: func() {
				data, err := s.fs.ReadFile("/etc/netplan/osapi-dns.conf")
				s.Require().NoError(err)
				s.Equal("host", string(data))
			},
		},
		{
			name:     "when a path climbs out with dot dot, it is refused",
			behavior: "netconfig",
			files:    []rescue.File{{Path: "/etc/netplan/../sudoers.d/x", Existed: true}},
			want:     "not a file directly in /etc/netplan",
			validate: func() {
				_, err := s.fs.Stat(restoreConfinementSecret)
				s.Error(err)
			},
		},
		{
			name:     "when a path is in a subdirectory, it is refused",
			behavior: "netconfig",
			files:    []rescue.File{{Path: "/etc/netplan/sub/a.yaml", Existed: true}},
			want:     "not a file directly in /etc/netplan",
		},
		{
			name:     "when a path is the config directory, it is refused",
			behavior: "netconfig",
			files:    []rescue.File{{Path: "/etc/netplan"}},
			want:     "not a file directly in /etc/netplan",
		},
		{
			name:     "when a path has a double slash, it is refused",
			behavior: "netconfig",
			files:    []rescue.File{{Path: "/etc/netplan//a.yaml", Existed: true}},
			want:     "not a file directly in /etc/netplan",
		},
		{
			name:     "when the file is a link, it is refused and its target is not removed",
			behavior: "netconfig",
			files:    []rescue.File{{Path: "/etc/netplan/osapi-link.yaml"}},
			setup: func() {
				s.Require().NoError(s.fs.MkdirAll("/etc/sudoers.d", 0o755))
				s.Require().NoError(s.fs.WriteFile(restoreConfinementSecret, []byte("keep"), 0o440))
				s.Require().
					NoError(s.fs.Symlink(restoreConfinementSecret, "/etc/netplan/osapi-link.yaml"))
			},
			want: "not a regular file",
			validate: func() {
				data, err := s.fs.ReadFile(restoreConfinementSecret)
				s.Require().NoError(err)
				s.Equal("keep", string(data))
			},
		},
		{
			name:     "when the file is a link, its target is not written",
			behavior: "netconfig",
			files:    []rescue.File{{Path: "/etc/netplan/osapi-link.yaml", Existed: true}},
			setup: func() {
				s.Require().NoError(s.fs.MkdirAll("/etc/sudoers.d", 0o755))
				s.Require().NoError(s.fs.WriteFile(restoreConfinementSecret, []byte("keep"), 0o440))
				s.Require().
					NoError(s.fs.Symlink(restoreConfinementSecret, "/etc/netplan/osapi-link.yaml"))
			},
			want: "not a regular file",
			validate: func() {
				data, err := s.fs.ReadFile(restoreConfinementSecret)
				s.Require().NoError(err)
				s.Equal("keep", string(data))
			},
		},
		{
			name:     "when the config directory is a link, it is refused",
			behavior: "netconfig",
			files:    []rescue.File{{Path: dnsYML, Existed: true}},
			setup: func() {
				s.Require().NoError(s.fs.RemoveAll("/etc/netplan"))
				s.Require().NoError(s.fs.MkdirAll("/etc/elsewhere", 0o755))
				s.Require().NoError(s.fs.Symlink("/etc/elsewhere", "/etc/netplan"))
			},
			want: "/etc/netplan is not a directory",
		},
		{
			name:     "when the copy from before the change is a link, it is refused and the file keeps its content",
			behavior: "netconfig",
			files:    []rescue.File{{Path: dnsYML, Existed: true}},
			setup: func() {
				kept := RescueDir + "/" + job + "/before/osapi-dns.yaml"
				s.Require().NoError(s.fs.Remove(kept))
				s.Require().NoError(s.fs.Symlink("/etc/netplan/osapi-eth0.yaml", kept))
			},
			want: "put back " + dnsYML + ": the copy is not a regular file",
			validate: func() {
				data, err := s.fs.ReadFile(dnsYML)
				s.Require().NoError(err)
				s.Equal("new", string(data))
			},
		},
		{
			name:     "when the behavior has no rescue, no file is written",
			behavior: "other",
			files:    []rescue.File{{Path: dnsYML, Existed: true}},
			want:     `behavior "other" has no rescue`,
			validate: func() {
				data, err := s.fs.ReadFile(dnsYML)
				s.Require().NoError(err)
				s.Equal("new", string(data))
			},
		},
	}

	for _, tc := range restoreConfinementTests {
		s.Run(tc.name, func() {
			c := change()
			c.Behavior = tc.behavior
			c.Files = tc.files
			s.arm().Return("", nil)
			st := s.store().OnConfigDir("sysctl", tc.sysctlDir)
			s.Require().NoError(s.fs.WriteFile(dnsYML, []byte("old"), 0o600))
			s.Require().
				NoError(st.Begin(context.Background(), c))
			if tc.behavior == "netconfig" {
				s.Require().NoError(st.KeepBefore("netconfig", job))
			}
			s.Require().NoError(s.fs.WriteFile(dnsYML, []byte("new"), 0o644))
			if tc.setup != nil {
				tc.setup()
			}
			s.disarm()
			s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
				Return("", nil).AnyTimes()
			o, err := st.Rescue(context.Background(), job, "test")
			s.Require().NoError(err)
			s.Contains(strings.Join(o.Errors, "; "), tc.want)
			if tc.validate != nil {
				tc.validate()
			}
		})
	}

	s.Run("when the config directory has a link, the copy of the tried config skips it", func() {
		s.Require().NoError(s.fs.MkdirAll("/etc/sudoers.d", 0o755))
		s.Require().
			NoError(s.fs.WriteFile(restoreConfinementSecret, []byte("restoreConfinementSecret"), 0o440))
		s.Require().NoError(s.fs.Symlink(restoreConfinementSecret, "/etc/netplan/osapi-link.yaml"))
		s.arm().Return("", nil)
		st := s.store()
		s.Require().NoError(st.Begin(context.Background(), change()))
		s.disarm()
		s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).Return("", nil)
		_, err := st.Rescue(context.Background(), job, "test")
		s.Require().NoError(err)
		_, err = s.fs.Lstat(dir + "/" + job + ".rolled-back/state/etc/netplan/osapi-link.yaml")
		s.Error(err)
	})
}

func (s *StorePublicTestSuite) TestRescueAll() {
	tests := []struct {
		name         string
		setup        func(*rescue.Store)
		validateFunc func([]string, error)
	}{
		{
			name: "when changes are pending, each one is rolled back",
			setup: func(st *rescue.Store) {
				s.arm().Return("", nil)
				s.Require().
					NoError(st.Begin(context.Background(), change()))
				s.disarm()
				s.run.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
					Return("", nil)
			},
			validateFunc: func(jobs []string, err error) {
				s.Require().NoError(err)
				s.Equal([]string{job}, jobs)
			},
		},
		{
			name: "when a reboot stopped a rescue, it is finished",
			setup: func(*rescue.Store) {
				s.Require().NoError(s.fs.MkdirAll(dir+"/"+job+".rescue", 0o700))
				data, err := json.Marshal(rescue.Change{JobID: job, Behavior: "other"})
				s.Require().NoError(err)
				s.Require().NoError(s.fs.WriteFile(dir+"/"+job+".rescue/change.json", data, 0o600))
				s.disarm()
			},
			validateFunc: func(jobs []string, err error) {
				s.Require().NoError(err)
				s.Equal([]string{job}, jobs)
				_, statErr := s.fs.Stat(dir + "/" + job + ".rolled-back")
				s.NoError(statErr)
			},
		},
		{
			name: "when a reboot stopped a confirm, the snapshot stays for the agent to finish",
			setup: func(*rescue.Store) {
				s.Require().NoError(s.fs.MkdirAll(dir+"/"+job+".confirm", 0o700))
			},
			validateFunc: func(jobs []string, err error) {
				s.Require().NoError(err)
				s.Empty(jobs)
				_, statErr := s.fs.Stat(dir + "/" + job + ".confirm")
				s.NoError(statErr)
			},
		},
		{
			name:  "when there is no store, nothing is rolled back",
			setup: func(*rescue.Store) {},
			validateFunc: func(jobs []string, err error) {
				s.NoError(err)
				s.Empty(jobs)
			},
		},
		{
			name: "when a rescue cannot be kept, it is an error",
			setup: func(*rescue.Store) {
				s.failFS()
				s.fail = on(avfs.FnRename, ".rescue")
				s.Require().NoError(s.fs.MkdirAll(dir+"/"+job+".rescue", 0o700))
			},
			validateFunc: func(jobs []string, err error) {
				s.ErrorContains(err, "keep the rescue")
				s.Empty(jobs)
			},
		},
		{
			name: "when the store cannot be read, it is an error",
			setup: func(*rescue.Store) {
				s.fs = failing(avfs.FnReadDir)
			},
			validateFunc: func(_ []string, err error) {
				s.ErrorContains(err, "read "+dir)
			},
		},
		{
			name: "when a pending change cannot be claimed, it is an error",
			setup: func(*rescue.Store) {
				s.fs = failing(avfs.FnRename)
				s.Require().NoError(s.fs.MkdirAll(dir+"/"+job, 0o700))
			},
			validateFunc: func(jobs []string, err error) {
				s.ErrorIs(err, rescue.ErrNotPending)
				s.Empty(jobs)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			st := s.store()
			tc.setup(st)
			tc.validateFunc(s.store().RescueAll(context.Background(), "boot"))
		})
	}
}

func (s *StorePublicTestSuite) TestRescueWhenDue() {
	tests := []struct {
		name  string
		setup func() (*rescue.Store, context.Context)
		// wantReady is whether the unit told systemd that it runs.
		wantReady    bool
		validateFunc func(bool, error)
	}{
		{
			name: "when a change of NetworkManager is due, the unit keeps a checkpoint before it is ready, and rolls it back",
			setup: func() (*rescue.Store, context.Context) {
				s.nmBegun(nil)
				st, cps := s.nmStore(start.Add(time.Hour))
				cps.EXPECT().Create(gomock.Any(), []string{"eth0"}, 30*time.Second).
					Return(nmCheckpoint, nil)
				cps.EXPECT().Rollback(gomock.Any(), nmCheckpoint).Return(nil)
				s.loads(false)

				return st, context.Background()
			},
			wantReady: true,
			validateFunc: func(rolled bool, err error) {
				s.Require().NoError(err)
				s.True(rolled)
			},
		},
		{
			name: "when the record has a path out of place, the checkpoint and nmcli leave it out",
			setup: func() (*rescue.Store, context.Context) {
				s.nmBegun(nil, rescue.File{Path: "/etc/osapi-evil.nmconnection", Existed: true})
				st, cps := s.nmStore(start.Add(time.Hour))
				cps.EXPECT().Create(gomock.Any(), []string{"eth0"}, 30*time.Second).
					Return(nmCheckpoint, nil)
				cps.EXPECT().Rollback(gomock.Any(), nmCheckpoint).Return(nil)
				// Only the profile of eth0 loads: a load of the other path
				// is a call that no expectation takes.
				s.loads(false)

				return st, context.Background()
			},
			wantReady: true,
			validateFunc: func(rolled bool, err error) {
				s.Require().NoError(err)
				s.True(rolled)
			},
		},
		{
			name: "when the unit starts again, it uses the checkpoint of its first start and makes none",
			setup: func() (*rescue.Store, context.Context) {
				first, cps := s.nmBegun(nil)
				cps.EXPECT().Create(gomock.Any(), []string{"eth0"}, 120*time.Second).
					Return(nmCheckpoint, nil).Times(1)
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				rolled, err := first.RescueWhenDue(ctx, job, func() {})
				s.Require().NoError(err)
				s.Require().False(rolled)
				st, again := s.nmStore(start.Add(time.Hour))
				again.EXPECT().Rollback(gomock.Any(), nmCheckpoint).Return(nil)
				s.loads(false)

				return st, context.Background()
			},
			wantReady: true,
			validateFunc: func(rolled bool, err error) {
				s.Require().NoError(err)
				s.True(rolled)
			},
		},
		{
			name: "when NetworkManager refuses the checkpoint, the unit fails before it is ready",
			setup: func() (*rescue.Store, context.Context) {
				st, cps := s.nmBegun(nil)
				cps.EXPECT().Create(gomock.Any(), []string{"eth0"}, gomock.Any()).
					Return("", errors.New("device already in a checkpoint"))

				return st, context.Background()
			},
			validateFunc: func(rolled bool, err error) {
				s.EqualError(err, "device already in a checkpoint")
				s.False(rolled)
			},
		},
		{
			name: "when NetworkManager cannot be reached, the unit fails before it is ready",
			setup: func() (*rescue.Store, context.Context) {
				st, _ := s.nmBegun(nil)
				st.SetDial(func() (rescue.Checkpoints, func() error, error) {
					return nil, nil, errors.New("no bus")
				})

				return st, context.Background()
			},
			validateFunc: func(_ bool, err error) {
				s.EqualError(err, "no bus")
			},
		},
		{
			name: "when the rescue time passed, the change is rolled back and the unit is not stopped",
			setup: func() (*rescue.Store, context.Context) {
				s.begun()
				// The unit is the process that runs this: no stop of it.
				s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
					Return("", nil)

				return rescue.NewAt(s.fs, s.run, dir, func() time.Time {
					return start.Add(time.Hour)
				}).OnPlatform("debian"), context.Background()
			},
			wantReady: true,
			validateFunc: func(rolled bool, err error) {
				s.Require().NoError(err)
				s.True(rolled)
				old, err := s.fs.ReadFile(dnsYML)
				s.Require().NoError(err)
				s.Equal("old", string(old))
			},
		},
		{
			name: "when the rescue unit starts, it keeps its own copy before it runs",
			setup: func() (*rescue.Store, context.Context) {
				st := s.store()
				s.arm().Return("", nil)
				s.Require().NoError(s.fs.WriteFile(dnsYML, []byte("old"), 0o600))
				s.Require().NoError(st.Begin(context.Background(), change()))
				s.Require().NoError(s.fs.WriteFile(dnsYML, []byte("new"), 0o600))
				s.Require().NoError(s.fs.WriteFile(newYML, []byte("added"), 0o600))
				s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
					Return("", nil)

				return rescue.NewAt(s.fs, s.run, dir, func() time.Time {
					return start.Add(time.Hour)
				}).OnPlatform("debian"), context.Background()
			},
			wantReady: true,
			validateFunc: func(rolled bool, err error) {
				s.Require().NoError(err)
				s.True(rolled)
				data, err := s.fs.ReadFile(dnsYML)
				s.Require().NoError(err)
				s.Equal("new", string(data))
				data, err = s.fs.ReadFile(newYML)
				s.Require().NoError(err)
				s.Equal("added", string(data))
			},
		},
		{
			name: "when the copy cannot be kept, the unit does not run",
			setup: func() (*rescue.Store, context.Context) {
				st := s.store()
				s.arm().Return("", nil)
				s.Require().NoError(st.Begin(context.Background(), change()))
				s.Require().NoError(s.fs.Symlink("/etc/hostname", dnsYML))

				return st, context.Background()
			},
			validateFunc: func(rolled bool, err error) {
				s.ErrorContains(err, "refuse "+dnsYML+": not a regular file")
				s.False(rolled)
			},
		},
		{
			name: "when the rescue time is ahead, it waits for it",
			setup: func() (*rescue.Store, context.Context) {
				st := rescue.NewAt(s.fs, s.run, dir, time.Now).OnPlatform("debian")
				c := change()
				c.Started = time.Now()
				c.RescueAt = c.Started.Add(20 * time.Millisecond)
				s.arm().Return("", nil)
				s.Require().NoError(st.Begin(context.Background(), c))
				s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
					Return("", nil)

				return st, context.Background()
			},
			wantReady: true,
			validateFunc: func(rolled bool, err error) {
				s.NoError(err)
				s.True(rolled)
				rolledBack, err := s.store().RolledBack()
				s.Require().NoError(err)
				s.Len(rolledBack, 1)
			},
		},
		{
			name: "when the unit is stopped while it waits, it ends with no error and no roll back",
			setup: func() (*rescue.Store, context.Context) {
				st := s.begun()
				ctx, cancel := context.WithCancel(context.Background())
				cancel()

				return st, ctx
			},
			wantReady: true,
			validateFunc: func(rolled bool, err error) {
				s.NoError(err)
				s.False(rolled)
			},
		},
		{
			name: "when the controller confirmed the change first, there is nothing to roll back",
			setup: func() (*rescue.Store, context.Context) {
				return s.store(), context.Background()
			},
			validateFunc: func(_ bool, err error) {
				s.ErrorIs(err, rescue.ErrNotPending)
			},
		},
		{
			name: "when the job is not an ID, it is refused",
			setup: func() (*rescue.Store, context.Context) {
				return s.store(), context.Background()
			},
			validateFunc: func(_ bool, err error) {
				s.ErrorContains(err, "not a job ID")
			},
		},
		{
			name: "when the behavior has no rescue, the unit does not run",
			setup: func() (*rescue.Store, context.Context) {
				c := change()
				c.Behavior = "other"
				s.arm().Return("", nil)
				st := s.store()
				s.Require().NoError(st.Begin(context.Background(), c))

				return st, context.Background()
			},
			validateFunc: func(_ bool, err error) {
				s.ErrorContains(err, `behavior "other" has no rescue`)
			},
		},
		{
			name: "when the change is claimed after the wait, there is nothing to roll back",
			setup: func() (*rescue.Store, context.Context) {
				s.failFSOnly()
				s.fail = on(avfs.FnRename, dir+"/"+job)
				s.Require().NoError(s.fs.MkdirAll(dir+"/"+job, 0o700))
				data, err := json.Marshal(change())
				s.Require().NoError(err)
				s.Require().NoError(s.fs.WriteFile(dir+"/"+job+"/change.json", data, 0o600))

				return rescue.NewAt(s.fs, s.run, dir, func() time.Time {
					return start.Add(time.Hour)
				}).OnPlatform("debian"), context.Background()
			},
			wantReady: true,
			validateFunc: func(_ bool, err error) {
				s.ErrorIs(err, rescue.ErrNotPending)
			},
		},
		{
			name: "when a rescue was killed half way, the next run finishes it with no wait",
			setup: func() (*rescue.Store, context.Context) {
				s.begun()
				s.Require().NoError(s.fs.Rename(dir+"/"+job, dir+"/"+job+".rescue"))
				s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
					Return("", nil)

				return s.store(), context.Background()
			},
			wantReady: true,
			validateFunc: func(rolled bool, err error) {
				s.Require().NoError(err)
				s.True(rolled)
				old, err := s.fs.ReadFile(dnsYML)
				s.Require().NoError(err)
				s.Equal("old", string(old))
				_, statErr := s.fs.Stat(dir + "/" + job + ".rescue")
				s.Error(statErr)
			},
		},
		{
			name: "when the change asks to roll back at once, it does not wait for the time",
			setup: func() (*rescue.Store, context.Context) {
				st := s.begun()
				s.Require().
					NoError(s.fs.WriteFile(dir+"/"+job+"/abort", []byte("apply failed"), 0o600))
				s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
					Return("", nil)

				return st, context.Background()
			},
			wantReady: true,
			validateFunc: func(rolled bool, err error) {
				s.Require().NoError(err)
				s.True(rolled)
				rolledBack, err := s.store().RolledBack()
				s.Require().NoError(err)
				s.Require().Len(rolledBack, 1)
				s.Equal("apply failed", rolledBack[0].Outcome.Reason)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			st, ctx := tc.setup()
			id := job
			if tc.name == "when the job is not an ID, it is refused" {
				id = "../x"
			}
			ready := 0
			rolled, err := st.RescueWhenDue(ctx, id, func() { ready++ })
			tc.validateFunc(rolled, err)
			s.Equal(
				tc.wantReady,
				ready == 1,
				"the unit tells systemd once, after it loaded the job",
			)
		})
	}
}

func (s *StorePublicTestSuite) TestReported() {
	tests := []struct {
		name         string
		validateFunc func(*rescue.Store)
	}{
		{
			name: "when the agent marks a report, it is reported until the rescue is forgotten",
			validateFunc: func(st *rescue.Store) {
				s.Require().NoError(s.fs.MkdirAll(dir, 0o755))
				s.False(st.Reported(job))
				s.Require().NoError(st.MarkReported(job))
				s.True(st.Reported(job))
				s.Require().NoError(st.Forget(job))
				s.False(st.Reported(job))
			},
		},
		{
			name: "when the job is not an ID, it cannot be marked",
			validateFunc: func(st *rescue.Store) {
				s.ErrorContains(st.MarkReported("../x"), "not a job ID")
			},
		},
		{
			name: "when what the rescue kept cannot be removed, Forget fails and the mark stays",
			validateFunc: func(_ *rescue.Store) {
				s.failFS()
				s.Require().NoError(s.fs.MkdirAll(dir, 0o755))
				st := s.store()
				s.Require().NoError(st.MarkReported(job))
				s.fail = on(avfs.FnRemoveAll, ".rolled-back")
				s.ErrorContains(st.Forget(job), "remove the rescue of "+job)
				s.True(st.Reported(job))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(s.store())
		})
	}
}

func (s *StorePublicTestSuite) TestAbort() {
	tests := []struct {
		name  string
		setup func() *rescue.Store
		// unit is whether the rescue unit of the job runs.
		unit         bool
		applyErr     error
		validateFunc func(*rescue.Store, error)
	}{
		{
			name:  "when the unit rolls back, nothing is kept for the agent",
			setup: s.begun,
			unit:  true,
			validateFunc: func(st *rescue.Store, err error) {
				s.Require().NoError(err)
				rolled, err := st.RolledBack()
				s.Require().NoError(err)
				s.Empty(rolled)
				old, err := s.fs.ReadFile(dnsYML)
				s.Require().NoError(err)
				s.Equal("old", string(old))
			},
		},
		{
			name:     "when a step of the roll back fails, it is an error",
			setup:    s.begun,
			unit:     true,
			applyErr: errors.New("exit status 1"),
			validateFunc: func(_ *rescue.Store, err error) {
				s.ErrorContains(err, "roll back: netplan apply --state")
			},
		},
		{
			name:  "when no unit runs, it says that the rescue time rolls back",
			setup: s.begun,
			validateFunc: func(_ *rescue.Store, err error) {
				s.ErrorContains(err, "did not roll the change back")
			},
		},
		{
			name:  "when no change is pending, it says so",
			setup: s.store,
			validateFunc: func(_ *rescue.Store, err error) {
				s.ErrorIs(err, rescue.ErrNotPending)
			},
		},
		{
			name:  "when the job is not an ID, it is refused",
			setup: s.store,
			validateFunc: func(_ *rescue.Store, err error) {
				s.ErrorContains(err, "not a job ID")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			rescue.SetAbortTiming(5*time.Millisecond, 100*time.Millisecond)
			st := tc.setup()
			id := job
			if tc.name == "when the job is not an ID, it is refused" {
				id = "../x"
			}
			if tc.unit {
				s.run.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
					Return("", tc.applyErr)
				go func() {
					_, _ = rescue.NewAt(s.fs, s.run, dir, func() time.Time { return start }).
						OnPlatform("debian").
						RescueWhenDue(context.Background(), job, func() {})
				}()
			}
			tc.validateFunc(st, st.Abort(context.Background(), id, "apply failed"))
		})
	}

	s.Run("when the ctx ends while it waits, it is the error of the ctx", func() {
		rescue.SetAbortTiming(5*time.Millisecond, time.Minute)
		st := s.begun()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		s.ErrorIs(st.Abort(ctx, job, "apply failed"), context.Canceled)
	})

	s.Run("when the ask cannot be written, it is an error", func() {
		s.failFS()
		st := s.begunChange(change())
		s.fail = on(avfs.FnOpenFile, "/abort")
		s.ErrorContains(st.Abort(context.Background(), job, "x"), "ask the rescue")
	})
}

func (s *StorePublicTestSuite) TestList() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when changes are pending, each one is listed, the first rescue first",
			validateFunc: func() {
				st := s.begun()
				later := change()
				later.JobID = "b" + job[1:]
				later.RescueAt = start.Add(time.Hour)
				s.run.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "systemctl", gomock.Any()).
					Return("", nil)
				s.Require().NoError(st.Begin(context.Background(), later))
				s.Require().NoError(s.fs.MkdirAll(dir+"/"+job+".confirm", 0o700))
				s.Require().NoError(s.fs.MkdirAll(dir+"/c"+job[1:], 0o700))
				changes, err := st.List()
				s.Require().NoError(err)
				s.Require().Len(changes, 2)
				s.Equal(job, changes[0].JobID)
			},
		},
		{
			name: "when there is no store, nothing is pending",
			validateFunc: func() {
				changes, err := s.store().List()
				s.NoError(err)
				s.Empty(changes)
				rolled, err := s.store().RolledBack()
				s.NoError(err)
				s.Empty(rolled)
			},
		},
		{
			name: "when the store cannot be read, it is an error",
			validateFunc: func() {
				s.fs = failing(avfs.FnReadDir)
				_, err := s.store().List()
				s.ErrorContains(err, "read "+dir)
				_, err = s.store().RolledBack()
				s.ErrorContains(err, "read "+dir)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc()
		})
	}
}

func (s *StorePublicTestSuite) TestSaveResult() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a result is saved, it reads back, and the announce is kept",
			validateFunc: func() {
				st := s.begun()
				s.False(st.Announced(job))
				s.Require().NoError(st.SaveResult(job, []byte("{}")))
				s.Require().NoError(st.MarkAnnounced(job))
				s.False(st.Handled(job))
				s.Require().NoError(st.MarkHandled(job))
				s.True(st.Handled(job))
				got, err := st.Result(job)
				s.Require().NoError(err)
				s.Equal("{}", string(got))
				s.True(st.Announced(job))
			},
		},
		{
			name: "when no change is pending, a result is not saved",
			validateFunc: func() {
				s.ErrorContains(s.store().SaveResult(job, nil), "save the result")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc()
		})
	}
}

func (s *StorePublicTestSuite) TestGet() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the job is not an ID, a get is an error",
			validateFunc: func() {
				_, err := s.store().Get("..")
				s.ErrorContains(err, "not a job ID")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc()
		})
	}
}

func (s *StorePublicTestSuite) TestReapply() {
	tests := []struct {
		name     string
		platform string
		behavior string
		want     []string
	}{
		{
			name:     "when the host is of the Debian family, netconfig runs netplan apply with the state",
			platform: "debian",
			behavior: "netconfig",
			want:     []string{"netplan", "apply", "--state", "/s"},
		},
		{
			name:     "when the behavior has no rescue, it runs nothing",
			platform: "debian",
			behavior: "other",
		},
		{
			name:     "when the family uses NetworkManager, no command restores a tree",
			platform: "fedora",
			behavior: "netconfig",
		},
		{
			name:     "when the platform is not known, the provider of linux has no command either",
			platform: "",
			behavior: "netconfig",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			st := rescue.New(s.fs, s.run).OnPlatform(tc.platform)
			s.Equal(tc.want, st.Reapply(tc.behavior, "/s"))
		})
	}
}

func (s *StorePublicTestSuite) TestSetBack() {
	tests := []struct {
		name     string
		behavior string
		path     string
		want     []string
	}{
		{
			name:     "when the file sets a key, sysctl sets the key back to the value",
			behavior: "sysctl",
			path:     fwdConf,
			want:     []string{"sysctl", "-e", "-w", "net.ipv6.conf.all.forwarding=1"},
		},
		{
			name:     "when the name of the file is not a key, it sets nothing back",
			behavior: "sysctl",
			path:     "/etc/sysctl.d/osapi-net..ipv4.conf",
		},
		{
			name:     "when the behavior sets no key back, it sets nothing back",
			behavior: "netconfig",
			path:     "/etc/netplan/osapi-eth0.yaml",
		},
		{
			name:     "when the behavior has no rescue, it sets nothing back",
			behavior: "other",
			path:     fwdConf,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			st := rescue.New(s.fs, s.run).OnPlatform("debian")
			s.Equal(tc.want, st.SetBack(tc.behavior, tc.path, "1"))
		})
	}
}

func (s *StorePublicTestSuite) TestDestroyCheckpoint() {
	const file = RescueDir + "/" + job + "/checkpoint"
	tests := []struct {
		name    string
		job     string
		setup   func(*mocks.MockCheckpoints)
		file    string
		dialErr error
		// link plants a link where the file of the checkpoint goes.
		link bool
		// bus is the address of the system bus, for a store that dials it.
		bus string
		// readFails is whether the read of the file of the checkpoint fails.
		readFails bool
		want      bool
		wantErr   string
	}{
		{name: "when the job is not an ID, it is refused", job: "../x", wantErr: "../x"},
		{
			name:    "when the file of the checkpoint is a link, it is refused",
			job:     job,
			link:    true,
			wantErr: "read the checkpoint of " + job,
		},
		{
			name:      "when the file of the checkpoint cannot be read, it fails",
			job:       job,
			file:      `"` + nmCheckpoint + `"`,
			readFails: true,
			wantErr:   "read the checkpoint of " + job + ": injected",
		},
		{
			name:    "when the system bus does not answer, it fails",
			job:     job,
			file:    `"` + nmCheckpoint + `"`,
			bus:     "unix:path=/nonexistent/system_bus_socket",
			wantErr: "connect to the system bus",
		},
		{name: "when the job keeps no checkpoint, nothing is destroyed", job: job},
		{name: "when the job made no checkpoint, nothing is destroyed", job: job, file: `""`},
		{
			name: "when the job has a checkpoint, NetworkManager destroys it",
			job:  job,
			file: `"` + nmCheckpoint + `"`,
			setup: func(cps *mocks.MockCheckpoints) {
				cps.EXPECT().Destroy(gomock.Any(), nmCheckpoint).Return(nil)
			},
			want: true,
		},
		{
			name: "when the destroy fails, it fails",
			job:  job,
			file: `"` + nmCheckpoint + `"`,
			setup: func(cps *mocks.MockCheckpoints) {
				cps.EXPECT().Destroy(gomock.Any(), nmCheckpoint).Return(errors.New("busy"))
			},
			wantErr: "busy",
		},
		{
			name:    "when NetworkManager cannot be reached, it fails",
			job:     job,
			file:    `"` + nmCheckpoint + `"`,
			dialErr: errors.New("no bus"),
			wantErr: "no bus",
		},
		{
			name:    "when the file of the checkpoint does not parse, it fails",
			job:     job,
			file:    `{`,
			wantErr: "read the checkpoint of " + job,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.readFails {
				s.fs = failing(avfs.FnReadFile)
			}
			st, cps := s.nmStore(start)
			if tc.bus != "" {
				s.T().Setenv("DBUS_SYSTEM_BUS_ADDRESS", tc.bus)
				st = rescue.NewAt(s.fs, s.run, dir, time.Now).OnPlatform("rhel")
			}
			if tc.setup != nil {
				tc.setup(cps)
			}
			if tc.link {
				s.Require().NoError(s.fs.MkdirAll(RescueDir+"/"+job, 0o755))
				s.Require().NoError(s.fs.Symlink("/etc/shadow", file))
			}
			if tc.dialErr != nil {
				st.SetDial(func() (rescue.Checkpoints, func() error, error) {
					return nil, nil, tc.dialErr
				})
			}
			if tc.file != "" {
				s.Require().NoError(s.fs.MkdirAll(RescueDir+"/"+job, 0o755))
				s.Require().NoError(s.fs.WriteFile(file, []byte(tc.file), 0o644))
			}
			got, err := st.DestroyCheckpoint(context.Background(), tc.job)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *StorePublicTestSuite) TestNames() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when names are asked for, they are the unit and the command",
			validateFunc: func() {
				s.Equal("osapi-rescue@"+job+".service", rescue.Unit(job))
				s.Equal(start, s.store().Now())
				s.NotNil(rescue.New(s.fs, s.run))
			},
		},
		{
			name: "when the argument of the unit of a job is asked for, it is the template, a UUID and .service",
			validateFunc: func() {
				hex := func(n int) behavior.Segment {
					return behavior.Segment{Class: "[0-9a-f]", Min: n, Max: n}
				}
				dash := behavior.Segment{Literal: "-"}
				s.Equal(behavior.RootArg{Segments: []behavior.Segment{
					{Literal: rescue.TemplateUnit},
					hex(8), dash, hex(4), dash, hex(4), dash, hex(4),
					dash, hex(12),
					{Literal: ".service"},
				}}, rescue.UnitArg(rescue.TemplateUnit))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *StorePublicTestSuite) TestSpans() {
	recorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	defer otel.SetTracerProvider(previous)

	s.Run(
		"when a change begins, grows, is confirmed and another is rescued, each is a span of the job",
		func() {
			ctx, parent := tp.Tracer("test").Start(context.Background(), "job.process")
			st := s.store()
			s.run.EXPECT().
				RunPrivilegedCmd(gomock.Any(), gomock.Any(), gomock.Any()).
				Return("", nil).
				AnyTimes()
			s.Require().NoError(st.Begin(ctx, change()))
			s.Require().NoError(st.Extend(ctx, job, nil))
			_, _, err := st.Confirm(ctx, job)
			s.Require().NoError(err)
			s.Require().NoError(st.Begin(ctx, change()))
			_, err = st.Rescue(ctx, job, "too late")
			s.Require().NoError(err)
			parent.End()

			names := map[string]map[string]string{}
			for _, span := range recorder.Ended() {
				if span.Parent().SpanID() != parent.SpanContext().SpanID() {
					continue
				}
				attrs := map[string]string{}
				for _, kv := range span.Attributes() {
					attrs[string(kv.Key)] = kv.Value.AsString()
				}
				names[span.Name()] = attrs
			}
			s.Equal(map[string]string{
				"osapi.job.id": job, "osapi.pending.behavior": "netconfig",
				"osapi.pending.rescue_at": "2026-01-01T00:01:30Z",
			}, names["pending.begin"])
			s.Equal(map[string]string{"osapi.job.id": job}, names["pending.extend"])
			s.Equal(map[string]string{"osapi.job.id": job}, names["pending.confirm"])
			s.Equal(map[string]string{"osapi.job.id": job, "osapi.pending.reason": "too late"},
				names["pending.rescue"])
		},
	)
	s.Run(
		"when a change of sysctl is rescued, the begin and the rescue are spans of the job with the behavior",
		func() {
			recorder.Reset()
			ctx, parent := tp.Tracer("test").Start(context.Background(), "job.process")
			st := s.store()
			s.run.EXPECT().
				RunPrivilegedCmd(gomock.Any(), gomock.Any(), gomock.Any()).
				Return("", nil).
				AnyTimes()
			c := change()
			c.Behavior = "sysctl"
			c.Files = []rescue.File{{Path: fwdConf}}
			s.Require().NoError(s.fs.MkdirAll("/etc/sysctl.d", 0o755))
			s.Require().NoError(st.Begin(ctx, c))
			s.Require().NoError(st.KeepBefore("sysctl", job))
			o, err := st.Rescue(ctx, job, "too late")
			s.Require().NoError(err)
			s.Empty(o.Errors)
			parent.End()

			names := map[string]map[string]string{}
			for _, span := range recorder.Ended() {
				attrs := map[string]string{}
				for _, kv := range span.Attributes() {
					attrs[string(kv.Key)] = kv.Value.AsString()
				}
				names[span.Name()] = attrs
			}
			s.Equal("sysctl", names["pending.begin"]["osapi.pending.behavior"])
			s.Equal(map[string]string{"osapi.job.id": job, "osapi.pending.reason": "too late"},
				names["pending.rescue"])
		},
	)
	s.Run(
		"when a change of NetworkManager is rescued, each call of its checkpoint is a span with its path",
		func() {
			recorder.Reset()
			ctx, parent := tp.Tracer("test").Start(context.Background(), "job.process")
			s.nmBegun(nil)
			st, cps := s.nmStore(start.Add(time.Hour))
			cps.EXPECT().
				Create(gomock.Any(), []string{"eth0"}, gomock.Any()).
				Return(nmCheckpoint, nil)
			cps.EXPECT().Rollback(gomock.Any(), nmCheckpoint).Return(nil)
			cps.EXPECT().Destroy(gomock.Any(), nmCheckpoint).Return(nil)
			s.loads(false)
			_, err := st.RescueWhenDue(ctx, job, func() {})
			s.Require().NoError(err)
			_, err = st.DestroyCheckpoint(ctx, job)
			s.Require().NoError(err)
			parent.End()

			names := map[string]map[string]string{}
			for _, span := range recorder.Ended() {
				attrs := map[string]string{}
				for _, kv := range span.Attributes() {
					attrs[string(kv.Key)] = kv.Value.AsString()
				}
				names[span.Name()] = attrs
			}
			want := map[string]string{"osapi.job.id": job, "osapi.pending.checkpoint": nmCheckpoint}
			s.Equal(want, names["pending.checkpoint_create"])
			s.Equal(want, names["pending.checkpoint_rollback"])
			s.Equal(want, names["pending.checkpoint_destroy"])
		},
	)
}

func TestStorePublicTestSuite(t *testing.T) {
	suite.Run(t, new(StorePublicTestSuite))
}

// failing is a filesystem where the operation fn fails.
func failing(
	fn avfs.FnVFS,
) avfs.VFS {
	vfs := failfs.New(memfs.New())
	_ = vfs.MkdirAll("/etc/netplan", 0o755)
	_ = vfs.MkdirAll("/var/lib/osapi", 0o755)
	_ = vfs.SetFailFunc(func(_ avfs.VFSBase, got avfs.FnVFS, _ *failfs.FailParam) error {
		if got == fn {
			return fmt.Errorf("injected %v error", got)
		}

		return nil
	})

	return vfs
}

// failFS makes the filesystem of the store one that fails an operation on a
// path when s.fail says so, with a runner that succeeds, and writes dnsYML.
func (s *StorePublicTestSuite) failFS() {
	s.run.EXPECT().
		RunPrivilegedCmd(gomock.Any(), gomock.Any(), gomock.Any()).
		Return("", nil).
		AnyTimes()
	s.failFSOnly()
}

// failFSOnly is failFS with no answer for the commands: the test sets it.
func (s *StorePublicTestSuite) failFSOnly() {
	s.fail = func(avfs.FnVFS, string) bool { return false }
	f := failfs.New(memfs.New())
	_ = f.SetFailFunc(func(_ avfs.VFSBase, fn avfs.FnVFS, p *failfs.FailParam) error {
		if s.fail(fn, p.Path) {
			return fmt.Errorf("injected %v error", fn)
		}

		return nil
	})
	s.Require().NoError(f.MkdirAll("/etc/netplan", 0o755))
	s.Require().NoError(f.MkdirAll("/var/lib/osapi", 0o755))
	s.Require().NoError(f.WriteFile(dnsYML, []byte("new"), 0o600))
	s.fs = f
}

// on fails fn on each path that has sub.
func on(
	fn avfs.FnVFS,
	sub string,
) func(avfs.FnVFS, string) bool {
	return func(got avfs.FnVFS, path string) bool {
		return got == fn && strings.Contains(path, sub)
	}
}

func (s *StorePublicTestSuite) begunChange(
	c rescue.Change,
) *rescue.Store {
	st := s.store()
	s.Require().NoError(st.Begin(context.Background(), c))
	s.Require().NoError(st.KeepBefore("netconfig", job))

	return st
}

func (s *StorePublicTestSuite) TestFailures() {
	tests := []struct {
		name string
		// act runs the store after the setup, with s.fail set by it.
		act func() error
	}{
		{
			name: "when change.json cannot be written, Begin removes the snapshot",
			act: func() error {
				s.fail = on(avfs.FnOpenFile, "change.json")
				err := s.store().Begin(context.Background(), change())
				_, statErr := s.fs.Stat(dir + "/" + job)
				s.Error(statErr)

				return err
			},
		},
		{
			name: "when the snapshot cannot be removed, FinishConfirm fails",
			act: func() error {
				st := s.begunChange(change())
				_, _, err := st.Confirm(context.Background(), job)
				s.Require().NoError(err)
				s.fail = on(avfs.FnRemoveAll, ".confirm")

				return st.FinishConfirm(job)
			},
		},
		{
			name: "when the outcome cannot be written, Rescue fails",
			act: func() error {
				st := s.begunChange(change())
				s.fail = on(avfs.FnOpenFile, "rolled-back.json")
				_, err := st.Rescue(context.Background(), job, "")

				return err
			},
		},
		{
			name: "when the change.json is not JSON, Get fails",
			act: func() error {
				s.Require().NoError(s.fs.MkdirAll(dir+"/"+job, 0o700))
				s.Require().NoError(s.fs.WriteFile(dir+"/"+job+"/change.json", []byte("{"), 0o600))
				_, err := s.store().Get(job)

				return err
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.failFS()
			s.Error(tc.act())
		})
	}
}

func (s *StorePublicTestSuite) TestRolledBack() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the store has other states, only the rescues are listed",
			validateFunc: func() {
				s.failFS()
				s.begunChange(change())
				rolled, err := s.store().RolledBack()
				s.Require().NoError(err)
				s.Empty(rolled)
			},
		},
		{
			name: "when the outcome of a rescue does not parse, the rescue has its error",
			validateFunc: func() {
				s.Require().NoError(s.fs.MkdirAll(dir+"/"+job+".rolled-back", 0o700))
				s.Require().NoError(s.fs.MkdirAll(RescueDir+"/"+job, 0o700))
				s.Require().
					NoError(s.fs.WriteFile(RescueDir+"/"+job+"/rolled-back.json", []byte("{"), 0o600))
				rolled, err := s.store().RolledBack()
				s.Require().NoError(err)
				s.Require().Len(rolled, 1)
				s.Require().Len(rolled[0].Outcome.Errors, 1)
				s.Contains(rolled[0].Outcome.Errors[0], "read the outcome of the rescue")
			},
		},
		{
			name: "when a rescue has no change, it is still listed, and forgotten after",
			validateFunc: func() {
				s.Require().NoError(s.fs.MkdirAll(dir+"/"+job+".rolled-back", 0o700))
				st := s.store()
				rolled, err := st.RolledBack()
				s.Require().NoError(err)
				s.Require().Len(rolled, 1)
				s.Equal(job, rolled[0].Change.JobID)
				s.Require().NoError(st.Forget(job))
				rolled, err = st.RolledBack()
				s.Require().NoError(err)
				s.Empty(rolled)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

const (
	other    = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	follower = "7e1d4c8a-2b3f-4a9c-8d5e-6f0a1b2c3d4e"
)

// TestFollowers holds a job that repeats a pending change to the job that
// has it: the store keeps the repeat with the change, so the confirm and the
// rescue find it.
func (s *StorePublicTestSuite) TestFollowers() {
	s.Run("when a job follows a pending change, the job and its result are kept", func() {
		st := s.begun()
		s.Require().NoError(st.Follow(job, follower, nil))
		s.Require().NoError(st.Follow(job, follower, []byte(`{"changed":false}`)))
		s.Require().NoError(s.fs.WriteFile(dir+"/"+job+"/followers/not-a-job", nil, 0o600))
		s.Require().NoError(s.fs.MkdirAll(dir+"/"+job+"/followers/"+other, 0o700))
		s.disarm()
		_, _, err := st.Confirm(context.Background(), job)
		s.Require().NoError(err)
		s.Equal(
			[]rescue.Follower{{Job: follower, Result: []byte(`{"changed":false}`)}},
			st.ConfirmFollowers(job),
		)
		s.Require().NoError(st.FinishConfirm(job))
		s.Empty(st.ConfirmFollowers(job))
	})

	s.Run("when the rescue rolls the change back, the followers are listed with it", func() {
		st := s.begun()
		s.Require().NoError(st.Follow(job, follower, []byte("r")))
		s.disarm()
		s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).Return("", nil)
		_, err := st.Rescue(context.Background(), job, "")
		s.Require().NoError(err)
		rolled, err := st.RolledBack()
		s.Require().NoError(err)
		s.Require().Len(rolled, 1)
		s.Equal([]rescue.Follower{{Job: follower, Result: []byte("r")}}, rolled[0].Followers)
	})

	tests := []struct {
		name     string
		job      string
		follower string
		pending  bool
		want     error
		wantMsg  string
	}{
		{
			name: "when the job is not pending, it is ErrNotPending",
			job:  job, follower: follower, want: rescue.ErrNotPending,
		},
		{
			name: "when the job is not an ID, it is refused", job: "../x", follower: follower,
			wantMsg: "not a job ID",
		},
		{
			name: "when the follower is not an ID, it is refused", job: job, follower: "../x",
			wantMsg: "not a job ID",
		},
		{
			name: "when the store cannot be written, it is an error", job: job,
			follower: follower, pending: true, wantMsg: "follow " + job,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			st := s.store()
			if tc.pending {
				s.failFS()
				st = s.begunChange(change())
				s.fail = on(avfs.FnMkdirAll, "/followers")
			}
			err := st.Follow(tc.job, tc.follower, nil)
			if tc.want != nil {
				s.ErrorIs(err, tc.want)
			}
			if tc.wantMsg != "" {
				s.ErrorContains(err, tc.wantMsg)
			}
		})
	}

	s.Run("when the write of the follower fails, it is an error", func() {
		s.failFS()
		st := s.begunChange(change())
		s.fail = on(avfs.FnOpenFile, "/followers/")
		s.ErrorContains(st.Follow(job, follower, nil), "follow "+job)
	})

	s.Run("when the change is in its confirm, a follower is still taken", func() {
		st := s.begun()
		s.disarm()
		_, _, err := st.Confirm(context.Background(), job)
		s.Require().NoError(err)
		s.Require().NoError(st.Follow(job, follower, nil))
		s.Len(st.ConfirmFollowers(job), 1)
	})

	s.Run("when the rescue kept the change, a follower is taken until it is reported", func() {
		st := s.begun()
		s.disarm()
		s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).Return("", nil)
		_, err := st.Rescue(context.Background(), job, "")
		s.Require().NoError(err)
		s.Require().NoError(st.Follow(job, follower, nil))
		s.Require().NoError(st.MarkReported(job))
		s.ErrorIs(st.Follow(job, follower, nil), rescue.ErrNotPending)
	})

	s.Run("when the result of a follower does not read, the follower has the error", func() {
		s.failFS()
		st := s.begunChange(change())
		s.Require().NoError(st.Follow(job, follower, []byte("r")))
		_, _, err := st.Confirm(context.Background(), job)
		s.Require().NoError(err)
		s.fail = on(avfs.FnReadFile, "/followers/"+follower)

		got := st.ConfirmFollowers(job)

		s.Require().Len(got, 1)
		s.Equal(follower, got[0].Job)
		s.ErrorContains(got[0].Err, "injected")
	})

	s.Run("when the job has no ID, ConfirmFollowers has none", func() {
		s.Empty(s.store().ConfirmFollowers("../x"))
	})
}

// TestHeld holds the changes that keep their files: a pending change, and a
// confirm or a rescue that did not finish.
func (s *StorePublicTestSuite) TestHeld() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the store cannot be read, no change is held",
			validateFunc: func() {
				s.failFS()
				st := s.store()
				s.fail = on(avfs.FnReadDir, dir)

				_, err := st.Held()

				s.ErrorContains(err, "read "+dir)
			},
		},
		{
			name: "when the store has rescues and marks, only the changes are held",
			validateFunc: func() {
				st := s.begun()
				s.Require().NoError(s.fs.MkdirAll(dir+"/"+other+".rolled-back", 0o700))
				s.Require().NoError(s.fs.WriteFile(dir+"/"+other+".reported", nil, 0o600))

				changes, err := st.Held()

				s.Require().NoError(err)
				s.Require().Len(changes, 1)
				s.Equal(job, changes[0].JobID)
			},
		},
		{
			name: "when there is no store, no change is held",
			validateFunc: func() {
				changes, err := s.store().Held()

				s.NoError(err)
				s.Empty(changes)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestRealFS holds the open without a link on the file system of the host.
func (s *StorePublicTestSuite) TestRealFS() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the host has the snapshot, it is read without following a link",
			validateFunc: func() {
				root := s.T().TempDir()
				vfs := osfs.NewWithNoIdm()
				st := rescue.NewAt(vfs, s.run, root, func() time.Time { return start }).
					OnPlatform("debian")
				data, err := json.Marshal(change())
				s.Require().NoError(err)
				s.Require().NoError(vfs.MkdirAll(root+"/"+job, 0o700))
				s.Require().NoError(vfs.WriteFile(root+"/"+job+"/change.json", data, 0o600))

				c, err := st.Get(job)
				s.Require().NoError(err)
				s.Equal(job, c.JobID)

				s.Require().NoError(vfs.Remove(root + "/" + job + "/change.json"))
				s.Require().NoError(vfs.Symlink(root+"/"+job+"/other", root+"/"+job+"/change.json"))
				_, err = st.Get(job)
				s.ErrorContains(err, "read the change")
			},
		},
		{
			name: "when the rescue has a checkpoint, it is read from the directory of root",
			validateFunc: func() {
				root := s.T().TempDir()
				vfs := osfs.NewWithNoIdm()
				st := rescue.NewAt(vfs, s.run, root+"/pending", func() time.Time { return start }).
					OnPlatform("rhel")
				st.SetRescueRoot(root + "/rescue")
				cps := mocks.NewMockCheckpoints(s.ctrl)
				st.SetDial(func() (rescue.Checkpoints, func() error, error) {
					return cps, func() error { return nil }, nil
				})
				s.Require().NoError(vfs.MkdirAll(root+"/rescue/"+job, 0o700))
				s.Require().NoError(vfs.WriteFile(root+"/rescue/"+job+"/checkpoint",
					[]byte(`"`+nmCheckpoint+`"`), 0o644))
				cps.EXPECT().Destroy(gomock.Any(), nmCheckpoint).Return(nil)

				destroyed, err := st.DestroyCheckpoint(context.Background(), job)
				s.Require().NoError(err)
				s.True(destroyed)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestWalk holds the read of the snapshot on the file system of the host: it
// opens the pending root, then each component relative to the one before, with
// no link, so a link that the agent swaps in between two steps does not send
// root elsewhere.
func (s *StorePublicTestSuite) TestWalk() {
	tests := []struct {
		name string
		// hook runs before the walk opens the component part, and swaps what
		// the agent controls.
		hook func(root, part string)
		// strangers is whether the owner check refuses each owner.
		strangers bool
		// fstatErr is the error of the stat of the pending root.
		fstatErr     error
		validateFunc func(rescue.Change, error)
	}{
		{
			name:     "when the stat of the pending root fails, the read is refused",
			fstatErr: errors.New("the stat fails"),
			validateFunc: func(_ rescue.Change, err error) {
				s.ErrorContains(err, "the stat fails")
			},
		},
		{
			name: "when nothing is swapped, the change is read",
			validateFunc: func(c rescue.Change, err error) {
				s.Require().NoError(err)
				s.Equal(job, c.JobID)
			},
		},
		{
			name: "when the pending root is swapped for a link before it is opened, it is refused",
			hook: func(root, part string) {
				if part != "" {
					return
				}
				s.Require().NoError(os.Rename(root, root+"-moved"))
				s.Require().NoError(os.Symlink(root+"-moved", root))
			},
			validateFunc: func(_ rescue.Change, err error) {
				s.ErrorContains(err, "read the change")
			},
		},
		{
			name:      "when a directory is owned by another user, it is refused",
			strangers: true,
			validateFunc: func(_ rescue.Change, err error) {
				s.ErrorContains(err, "owned by user")
			},
		},
		{
			name: "when everything is removed during the walk, it is an error",
			hook: func(root, part string) {
				if part == job {
					s.Require().NoError(os.RemoveAll(root + "/" + job))
				}
			},
			validateFunc: func(_ rescue.Change, err error) {
				s.Error(err)
			},
		},
		{
			name: "when the directory of the job is swapped for a link before it is opened, it is refused",
			hook: func(root, part string) {
				if part != job {
					return
				}
				s.Require().NoError(os.Rename(root+"/"+job, root+"/moved"))
				s.Require().NoError(os.MkdirAll(root+"/evil", 0o700))
				s.Require().NoError(os.WriteFile(root+"/evil/change.json",
					[]byte(`{"job_id":"evil"}`), 0o600))
				s.Require().NoError(os.Symlink(root+"/evil", root+"/"+job))
			},
			validateFunc: func(_ rescue.Change, err error) {
				s.ErrorContains(err, "read the change")
			},
		},
		{
			name: "when the directory is swapped for a link after it is opened, root reads the one that it opened",
			hook: func(root, part string) {
				if part != "change.json" {
					return
				}
				s.Require().NoError(os.Rename(root+"/"+job, root+"/moved"))
				s.Require().NoError(os.MkdirAll(root+"/evil", 0o700))
				s.Require().NoError(os.WriteFile(root+"/evil/change.json",
					[]byte(`{"job_id":"evil"}`), 0o600))
				s.Require().NoError(os.Symlink(root+"/evil", root+"/"+job))
			},
			validateFunc: func(c rescue.Change, err error) {
				s.Require().NoError(err)
				s.Equal(job, c.JobID, "the file of the opened directory, not of the link")
			},
		},
		{
			name: "when the file is swapped for a link before it is opened, it is refused",
			hook: func(root, part string) {
				if part != "change.json" {
					return
				}
				s.Require().NoError(os.Remove(root + "/" + job + "/change.json"))
				s.Require().NoError(os.WriteFile(root+"/other", []byte(`{"job_id":"evil"}`), 0o600))
				s.Require().NoError(os.Symlink(root+"/other", root+"/"+job+"/change.json"))
			},
			validateFunc: func(_ rescue.Change, err error) {
				s.ErrorContains(err, "read the change")
			},
		},
		{
			name: "when the file is a directory, it is refused",
			hook: func(root, part string) {
				if part != "change.json" {
					return
				}
				s.Require().NoError(os.Remove(root + "/" + job + "/change.json"))
				s.Require().NoError(os.Mkdir(root+"/"+job+"/change.json", 0o700))
			},
			validateFunc: func(_ rescue.Change, err error) {
				s.ErrorContains(err, "not a regular file")
			},
		},
		{
			name: "when the file is a FIFO, it is refused and root does not wait for a writer",
			hook: func(root, part string) {
				if part != "change.json" {
					return
				}
				s.Require().NoError(os.Remove(root + "/" + job + "/change.json"))
				s.Require().NoError(unix.Mkfifo(root+"/"+job+"/change.json", 0o600))
			},
			validateFunc: func(_ rescue.Change, err error) {
				s.ErrorContains(err, "not a regular file")
			},
		},
		{
			name: "when the file is larger than a snapshot has, it is refused",
			hook: func(root, part string) {
				if part != "change.json" {
					return
				}
				s.Require().NoError(os.WriteFile(root+"/"+job+"/change.json",
					make([]byte, 2<<20), 0o600))
			},
			validateFunc: func(_ rescue.Change, err error) {
				s.ErrorContains(err, "not a regular file of a size")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			root := s.T().TempDir() + "/pending"
			vfs := osfs.NewWithNoIdm()
			st := rescue.NewAt(vfs, s.run, root, func() time.Time { return start }).
				OnPlatform("debian")
			data, err := json.Marshal(change())
			s.Require().NoError(err)
			s.Require().NoError(os.MkdirAll(root+"/"+job, 0o700))
			s.Require().NoError(os.WriteFile(root+"/"+job+"/change.json", data, 0o600))
			if tc.fstatErr != nil {
				rescue.SetFstat(func(int, *unix.Stat_t) error { return tc.fstatErr })
			}
			if tc.strangers {
				st.SetOwnerCheck(func(uint32, uint32) bool { return false })
			}
			if tc.hook != nil {
				st.SetStepHook(func(part string) { tc.hook(root, part) })
			}

			// A read that waits for ever is a failure, not a hang of the test.
			type answer struct {
				c   rescue.Change
				err error
			}
			done := make(chan answer, 1)
			go func() {
				c, err := st.Get(job)
				done <- answer{c, err}
			}()
			select {
			case got := <-done:
				tc.validateFunc(got.c, got.err)
			case <-time.After(5 * time.Second):
				s.Fail("the read of the snapshot did not return")
			}
		})
	}

	s.Run("when the abort marker is a FIFO, the unit does not wait for a writer", func() {
		rescue.SetAbortTiming(5*time.Millisecond, time.Minute)
		root := s.T().TempDir() + "/pending"
		st := rescue.NewAt(osfs.NewWithNoIdm(), s.run, root,
			func() time.Time { return start }).OnPlatform("debian")
		st.SetRescueRoot(s.T().TempDir() + "/rescue")
		st.SetRootCheck(func(string) error { return nil })
		data, err := json.Marshal(change())
		s.Require().NoError(err)
		s.Require().NoError(os.MkdirAll(root+"/"+job, 0o700))
		s.Require().NoError(os.WriteFile(root+"/"+job+"/change.json", data, 0o600))
		s.Require().NoError(unix.Mkfifo(root+"/"+job+"/abort", 0o600))
		ctx, cancel := context.WithCancel(context.Background())
		type answer struct {
			rolledBack bool
			err        error
		}
		done := make(chan answer, 1)
		go func() {
			rolledBack, err := st.RescueWhenDue(ctx, job, func() {})
			done <- answer{rolledBack, err}
		}()
		time.Sleep(100 * time.Millisecond)
		cancel()

		select {
		case got := <-done:
			s.Require().NoError(got.err)
			s.False(got.rolledBack, "a FIFO is no abort marker")
		case <-time.After(5 * time.Second):
			s.Fail("the unit waits for a writer of the abort marker")
		}
	})
}

// TestOwnerOK holds who owns what root may read: root, or the owner of the
// pending root, which is the agent.
func (s *StorePublicTestSuite) TestOwnerOK() {
	tests := []struct {
		name  string
		owner uint32
		want  bool
	}{
		{name: "when root owns it, it is ok", owner: 0, want: true},
		{name: "when the agent owns it, it is ok", owner: 1001, want: true},
		{name: "when another user owns it, it is not ok", owner: 1002},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, rescue.OwnerOK(tc.owner, 1001))
		})
	}
}

// TestReadRegular holds what the rescue reads from the snapshot to files
// that it opens itself.
func (s *StorePublicTestSuite) TestReadRegular() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when the opened file cannot be read, the change is refused",
			validateFunc: func() {
				s.failFS()
				st := s.begunChange(change())
				s.fail = on(avfs.FnFileStat, "change.json")

				_, err := st.Get(job)

				s.ErrorContains(err, "read the change")
			},
		},
		{
			name: "when a mode is wider than 0600, the file comes back at 0600",
			validateFunc: func() {
				c := change()
				c.Files = []rescue.File{{Path: dnsYML, Existed: true}}
				s.arm().Return("", nil)
				st := s.store()
				s.Require().NoError(s.fs.WriteFile(dnsYML, []byte("old"), 0o666))
				s.Require().NoError(st.Begin(context.Background(), c))
				s.Require().NoError(st.KeepBefore("netconfig", job))
				s.disarm()
				s.run.EXPECT().
					RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
					Return("", nil)

				_, err := st.Rescue(context.Background(), job, "test")

				s.Require().NoError(err)
				info, err := s.fs.Stat(dnsYML)
				s.Require().NoError(err)
				s.Equal("-rw-------", info.Mode().Perm().String())
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *StorePublicTestSuite) TestKeepBefore() {
	const hostYML = "/etc/netplan/50-cloud-init.yaml"
	before := RescueDir + "/" + job + "/before"
	tests := []struct {
		name string
		// behavior is the behavior of the change: netconfig when it is empty.
		behavior     string
		setup        func()
		validateFunc func(error)
	}{
		{
			name:     "when a change of sysctl begins, the unit keeps the value that the kernel has of each key",
			behavior: "sysctl",
			setup: func() {
				s.sysctlChange(
					rescue.File{Path: fwdConf},
					rescue.File{Path: "/etc/sysctl.d/osapi-net.ipv4.ping_group_range.conf"},
					rescue.File{Path: "/etc/sysctl.d/osapi-vm.nosuch.conf"},
					rescue.File{Path: "/etc/netplan/osapi-net.ipv4.ip_forward.conf"},
				)
				s.Require().
					NoError(s.fs.WriteFile(rpConf, []byte("net.ipv4.conf.all.rp_filter = 1\n"), 0o644))
				s.Require().NoError(s.fs.MkdirAll("/proc/sys/net/ipv4", 0o755))
				s.Require().NoError(s.fs.WriteFile("/proc/sys/net/ipv4/ping_group_range",
					[]byte("0\t2147483647\n"), 0o644))
				s.Require().
					NoError(s.fs.WriteFile("/proc/sys/net/ipv4/ip_forward", []byte("1\n"), 0o644))
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
				entries, err := s.fs.ReadDir(before)
				s.Require().NoError(err)
				names := make([]string, 0, len(entries))
				for _, e := range entries {
					names = append(names, e.Name())
				}
				s.ElementsMatch([]string{
					"osapi-net.ipv4.conf.all.rp_filter.conf",
					"osapi-net.ipv6.conf.all.forwarding.conf.value",
					"osapi-net.ipv4.ping_group_range.conf.value",
				}, names)
				data, err := s.fs.ReadFile(before + "/osapi-net.ipv4.ping_group_range.conf.value")
				s.Require().NoError(err)
				s.Equal("0 2147483647", string(data))
			},
		},
		{
			name:     "when the value of a key cannot be kept, it is an error",
			behavior: "sysctl",
			setup: func() {
				s.sysctlChange(rescue.File{Path: fwdConf})
				s.fail = on(avfs.FnOpenFile, ".value")
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "keep the value of net.ipv6.conf.all.forwarding")
			},
		},
		{
			name: "when the config has files, only the files that osapi writes are kept, at 0600",
			setup: func() {
				s.Require().NoError(s.fs.WriteFile(dnsYML, []byte("dns"), 0o644))
				s.Require().NoError(s.fs.WriteFile(newYML, []byte("eth0"), 0o044))
				s.Require().NoError(s.fs.WriteFile(hostYML, []byte("host"), 0o600))
				s.Require().NoError(s.fs.WriteFile("/etc/netplan/osapi-x.conf", []byte("x"), 0o600))
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
				entries, err := s.fs.ReadDir(before)
				s.Require().NoError(err)
				names := make([]string, 0, len(entries))
				for _, e := range entries {
					names = append(names, e.Name())
				}
				s.ElementsMatch([]string{"osapi-dns.yaml", "osapi-eth0.yaml"}, names)
				data, err := s.fs.ReadFile(before + "/osapi-dns.yaml")
				s.Require().NoError(err)
				s.Equal("dns", string(data))
				for _, name := range names {
					info, err := s.fs.Stat(before + "/" + name)
					s.Require().NoError(err)
					s.Equal("-rw-------", info.Mode().Perm().String())
				}
			},
		},
		{
			name: "when a copy was kept, the unit keeps the first copy",
			setup: func() {
				s.Require().NoError(s.fs.MkdirAll(before, 0o700))
				s.Require().NoError(s.fs.WriteFile(dnsYML, []byte("later"), 0o600))
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
				_, statErr := s.fs.Stat(before + "/osapi-dns.yaml")
				s.Error(statErr)
			},
		},
		{
			name: "when the copy is a link, it is refused",
			setup: func() {
				s.Require().NoError(s.fs.MkdirAll(RescueDir+"/"+job, 0o700))
				s.Require().NoError(s.fs.Symlink("/etc", before))
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "refuse "+before+": not a directory")
			},
		},
		{
			name: "when the config directory is gone, the copy has no file",
			setup: func() {
				s.Require().NoError(s.fs.RemoveAll("/etc/netplan"))
			},
			validateFunc: func(err error) {
				s.Require().NoError(err)
				entries, readErr := s.fs.ReadDir(before)
				s.Require().NoError(readErr)
				s.Empty(entries)
			},
		},
		{
			name: "when the config directory is a link, it is refused",
			setup: func() {
				s.Require().NoError(s.fs.RemoveAll("/etc/netplan"))
				s.Require().NoError(s.fs.MkdirAll("/etc/elsewhere", 0o755))
				s.Require().NoError(s.fs.Symlink("/etc/elsewhere", "/etc/netplan"))
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "refuse /etc/netplan: not a directory")
			},
		},
		{
			name: "when a file that osapi writes is a link, it is refused",
			setup: func() {
				s.Require().NoError(s.fs.Remove(dnsYML))
				s.Require().NoError(s.fs.Symlink("/etc/hostname", dnsYML))
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "refuse "+dnsYML+": not a regular file")
			},
		},
		{
			name: "when the directory of root cannot be made, it is an error",
			setup: func() {
				s.fail = on(avfs.FnMkdirAll, "privileged/rescue")
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "make "+RescueDir)
			},
		},
		{
			name: "when the directory of the job cannot be made, it is an error",
			setup: func() {
				s.fail = on(avfs.FnMkdirAll, RescueDir+"/"+job)
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "make "+RescueDir+"/"+job)
			},
		},
		{
			name: "when the config directory cannot be read, it is an error",
			setup: func() {
				s.fail = on(avfs.FnReadDir, "/etc/netplan")
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "keep the config before the change")
			},
		},
		{
			name: "when an old partial copy cannot be removed, it is an error",
			setup: func() {
				s.fail = on(avfs.FnRemoveAll, "before.partial")
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "keep the config before the change")
			},
		},
		{
			name: "when the partial copy cannot be made, it is an error",
			setup: func() {
				s.fail = on(avfs.FnMkdirAll, "before.partial")
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "keep the config before the change")
			},
		},
		{
			name: "when the copy cannot be put in place, it is an error",
			setup: func() {
				s.fail = on(avfs.FnRename, "before.partial")
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "keep the config before the change")
			},
		},
		{
			name: "when a file cannot be looked at, it is an error",
			setup: func() {
				s.Require().NoError(s.fs.WriteFile(dnsYML, []byte("dns"), 0o600))
				s.fail = on(avfs.FnLstat, dnsYML)
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "keep "+dnsYML)
			},
		},
		{
			name: "when a file cannot be read, it is an error",
			setup: func() {
				s.Require().NoError(s.fs.WriteFile(dnsYML, []byte("dns"), 0o600))
				s.fail = on(avfs.FnOpenFile, dnsYML)
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "keep "+dnsYML)
			},
		},
		{
			name: "when a file cannot be copied, it is an error",
			setup: func() {
				s.Require().NoError(s.fs.WriteFile(dnsYML, []byte("dns"), 0o600))
				s.fail = on(avfs.FnOpenFile, "before.partial/")
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "keep "+dnsYML)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.failFSOnly()
			tc.setup()
			if tc.behavior == "" {
				tc.behavior = "netconfig"
			}
			tc.validateFunc(s.store().KeepBefore(tc.behavior, job))
		})
	}
}

// TestCheck holds the check of a new config: the agent asks, and the unit,
// which runs as root, builds a tree of its own, runs the command on it, and
// answers with its exit status and its output.
func (s *StorePublicTestSuite) TestCheck() {
	tests := []struct {
		name    string
		path    string
		content []byte
		// request is a replacement of the request that the agent wrote.
		request func(p string)
		// genErr is the answer of the check command.
		genErr       error
		validateFunc func(error)
	}{
		{
			name:    "when the config is accepted, the check gives no error and the tree is gone",
			path:    newYML,
			content: []byte("network: {}"),
			validateFunc: func(err error) {
				s.NoError(err)
				_, statErr := s.fs.Stat("/run/osapi/rescue-check/" + job)
				s.Error(statErr, "the tree is removed")
				_, statErr = s.fs.Stat(dir + "/" + job + ".check")
				s.Error(statErr, "the request is removed")
			},
		},
		{
			name:    "when the config is refused, the error has the output of the command",
			path:    newYML,
			content: []byte("bad"),
			genErr:  errors.New("exit status 1"),
			validateFunc: func(err error) {
				s.ErrorContains(
					err,
					"exit status 1: netplan refused the config; its output names no file that osapi writes",
				)
			},
		},
		{
			name: "when a file is removed, the tree has the config without it",
			path: dnsYML,
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:    "when the path is outside the config directory, the unit refuses it",
			path:    "/etc/sudoers.d/x",
			content: []byte("x"),
			validateFunc: func(err error) {
				s.ErrorContains(err, "not a file directly in /etc/netplan")
			},
		},
		{
			name:    "when the request is a link, the unit refuses it",
			path:    newYML,
			content: []byte("x"),
			request: func(p string) {
				s.Require().NoError(s.fs.Remove(p + "/request.json"))
				s.Require().
					NoError(s.fs.Symlink("/etc/netplan/50-cloud-init.yaml", p+"/request.json"))
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "read the check request: refuse")
			},
		},
		{
			name:    "when the request is not JSON, the unit refuses it",
			path:    newYML,
			content: []byte("x"),
			request: func(p string) {
				s.Require().NoError(s.fs.WriteFile(p+"/request.json", []byte("{"), 0o600))
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, "read the check request")
			},
		},
		{
			name:    "when the request names a behavior that has no check, the unit refuses it",
			path:    newYML,
			content: []byte("x"),
			request: func(p string) {
				s.Require().NoError(s.fs.WriteFile(p+"/request.json",
					[]byte(`{"behavior":"other","path":"`+newYML+`"}`), 0o600))
			},
			validateFunc: func(err error) {
				s.ErrorContains(err, `behavior "other" has no check`)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			st := s.store()
			s.Require().
				NoError(s.fs.WriteFile("/etc/netplan/50-cloud-init.yaml", []byte("cloud"), 0o600))
			s.Require().NoError(s.fs.WriteFile("/etc/netplan/notes.txt", []byte("x"), 0o600))
			s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "systemctl",
				[]string{"start", "osapi-netplan-check@" + job + ".service"}).
				DoAndReturn(func(ctx context.Context, _ string, _ []string) (string, error) {
					if tc.request != nil {
						tc.request(dir + "/" + job + ".check")
					}

					return "Job failed", st.RunCheck(ctx, job)
				})
			tree := "/run/osapi/rescue-check/" + job
			s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan",
				[]string{"generate", "--root-dir", tree}).
				DoAndReturn(func(context.Context, string, []string) (string, error) {
					copied, err := s.fs.ReadFile(tree + "/etc/netplan/50-cloud-init.yaml")
					s.Require().NoError(err)
					s.Equal("cloud", string(copied), "the tree has the other files")
					info, err := s.fs.Stat(tree + "/etc/netplan/50-cloud-init.yaml")
					s.Require().NoError(err)
					s.Equal("-rw-------", info.Mode().Perm().String())
					_, statErr := s.fs.Stat(tree + "/etc/netplan/notes.txt")
					s.Error(statErr, "only the config files are copied")
					got, readErr := s.fs.ReadFile(tree + tc.path)
					if tc.content == nil {
						s.Error(readErr, "the removed file is not in the tree")
					} else {
						s.Equal(string(tc.content), string(got))
					}

					return "refused key", tc.genErr
				}).AnyTimes()

			err := st.Check(context.Background(), job, "netconfig", tc.path, tc.content)

			tc.validateFunc(err)
		})
	}

	s.Run("when the job is not an ID, the agent refuses it", func() {
		s.ErrorContains(s.store().Check(context.Background(), "../x", "netconfig", dnsYML, nil),
			"not a job ID")
		s.ErrorContains(s.store().RunCheck(context.Background(), "../x"), "not a job ID")
	})

	s.Run("when the behavior has no check, the agent refuses it", func() {
		s.ErrorContains(s.store().Check(context.Background(), job, "other", dnsYML, nil),
			`behavior "other" has no check`)
	})

	s.Run("when the request cannot be made, it is an error", func() {
		s.failFS()
		s.fail = on(avfs.FnMkdirAll, ".check")

		s.ErrorContains(s.store().Check(context.Background(), job, "netconfig", dnsYML, nil),
			"make the check of "+job)
	})

	s.Run("when the request cannot be written, it is an error", func() {
		s.failFS()
		s.fail = on(avfs.FnOpenFile, "request.json")

		s.ErrorContains(s.store().Check(context.Background(), job, "netconfig", dnsYML, nil),
			"request.json")
	})
}

// TestRunCheck holds the unit of the check, which runs as root: it reads the
// request that the agent wrote, builds a tree of its own, and runs the command
// on it.
func (s *StorePublicTestSuite) TestRunCheck() {
	request := func(content string) {
		s.Require().NoError(s.fs.MkdirAll(dir+"/"+job+".check", 0o700))
		s.Require().NoError(s.fs.WriteFile(dir+"/"+job+".check/request.json",
			[]byte(`{"behavior":"netconfig","path":"`+newYML+`","content":"`+content+`"}`), 0o600))
	}

	outputs := []struct {
		name string
		out  string
		want string
	}{
		{
			name: "when the output names a file that osapi writes, the agent gets those lines",
			out: "/run/osapi/rescue-check/" + job + "/etc/netplan/osapi-dns.yaml:3:5: Error in network definition\n" +
				"      nameservers: [x]\n" +
				"/run/osapi/rescue-check/" + job + "/etc/netplan/50-cloud-init.yaml:7:9: Error: password: s3cr3t-value\n",
			want: "/run/osapi/rescue-check/" + job + "/etc/netplan/osapi-dns.yaml:3:5: Error in network definition",
		},
		{
			name: "when the output names only another file with a secret value, the agent gets a summary",
			out: "/run/osapi/rescue-check/" + job + "/etc/netplan/50-cloud-init.yaml:7:9: Error: password: s3cr3t-value\n" +
				"      password: s3cr3t-value\n",
			want: "netplan refused the config; its output names no file that osapi writes",
		},
		{
			name: "when a line has the path of a file that osapi writes after other text, it is not given",
			out:  "  key: s3cr3t-value /etc/netplan/osapi-dns.yaml:1:1\n",
			want: "netplan refused the config; its output names no file that osapi writes",
		},
		{
			name: "when a line starts with a path that has a space, it is not given",
			out:  "/etc/netplan x/etc/netplan/osapi-dns.yaml: s3cr3t-value\n",
			want: "netplan refused the config; its output names no file that osapi writes",
		},
		{
			name: "when a line starts with no path, it is not given",
			out:  "s3cr3t-value: /etc/netplan/osapi-dns.yaml\n",
			want: "netplan refused the config; its output names no file that osapi writes",
		},
		{
			name: "when a line starts with a path that is not a file that osapi writes, it is not given",
			out:  "/etc/netplan/50-cloud-init.yaml: s3cr3t-value\n",
			want: "netplan refused the config; its output names no file that osapi writes",
		},
		{
			name: "when a line names a file in another directory, it is not given",
			out:  "/etc/other/osapi-dns.yaml:1:1: token: s3cr3t-value\n",
			want: "netplan refused the config; its output names no file that osapi writes",
		},
	}
	for _, tc := range outputs {
		s.Run(tc.name, func() {
			s.Require().NoError(s.fs.MkdirAll("/etc/netplan", 0o755))
			request("eA==")
			s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
				Return(tc.out, errors.New("exit status 1"))

			err := s.store().RunCheck(context.Background(), job)

			s.Require().Error(err)
			s.NotContains(err.Error(), "s3cr3t-value")
			data, readErr := s.fs.ReadFile(rescue.CheckDir + "/" + job + ".output")
			s.Require().NoError(readErr)
			s.Equal(tc.want, string(data))
		})
	}

	s.Run("when a check fails before its command, the output of an older check is gone", func() {
		s.Require().NoError(s.fs.MkdirAll("/etc/netplan", 0o755))
		s.Require().NoError(s.fs.MkdirAll(rescue.CheckDir, 0o755))
		s.Require().NoError(s.fs.WriteFile(rescue.CheckDir+"/"+job+".output", []byte("old"), 0o644))
		s.Require().NoError(s.fs.Symlink("/etc/passwd", "/etc/netplan/link.yaml"))
		request("eA==")

		s.Require().Error(s.store().RunCheck(context.Background(), job))

		_, statErr := s.fs.Stat(rescue.CheckDir + "/" + job + ".output")
		s.Error(statErr)
	})

	s.Run("when the output of an older check cannot be removed, the unit fails", func() {
		s.failFSOnly()
		st := s.store()
		s.Require().NoError(s.fs.MkdirAll(rescue.CheckDir, 0o755))
		s.Require().NoError(s.fs.WriteFile(rescue.CheckDir+"/"+job+".output", []byte("old"), 0o644))
		request("eA==")
		s.fail = on(avfs.FnRemove, ".output")

		s.ErrorContains(st.RunCheck(context.Background(), job), "remove the old check output")
	})

	s.Run("when the request is not a directory, the unit refuses it", func() {
		s.Require().NoError(s.fs.MkdirAll(dir, 0o755))
		s.Require().NoError(s.fs.WriteFile(dir+"/"+job+".check", nil, 0o600))

		s.ErrorContains(s.store().RunCheck(context.Background(), job), "not a directory")
	})

	s.Run("when a config file is a link, the check fails and does not skip it", func() {
		s.Require().NoError(s.fs.MkdirAll("/etc/netplan", 0o755))
		s.Require().NoError(s.fs.Symlink("/etc/passwd", "/etc/netplan/link.yaml"))
		request("eA==")
		// The command does not run: a skipped link would check another config.

		err := s.store().RunCheck(context.Background(), job)

		s.ErrorContains(err, "refuse /etc/netplan/link.yaml: a link")
	})

	s.Run("when the file that the change replaces is a link, the unit refuses it", func() {
		s.Require().NoError(s.fs.MkdirAll("/etc/netplan", 0o755))
		s.Require().NoError(s.fs.Symlink("/etc/passwd", newYML))
		request("eA==")

		err := s.store().RunCheck(context.Background(), job)

		s.ErrorContains(err, "refuse "+newYML+": not a regular file")
	})

	s.Run("when a link has another name than a config file, it is not read", func() {
		s.Require().NoError(s.fs.MkdirAll("/etc/netplan", 0o755))
		s.Require().NoError(s.fs.Symlink("/etc/passwd", "/etc/netplan/link.txt"))
		request("eA==")
		s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).Return("", nil)

		s.NoError(s.store().RunCheck(context.Background(), job))
	})

	s.Run("when a directory has the name of a config file, it is not copied", func() {
		s.Require().NoError(s.fs.MkdirAll("/etc/netplan/dir.yaml", 0o755))
		request("eA==")
		s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).Return("", nil)

		s.NoError(s.store().RunCheck(context.Background(), job))
	})

	s.Run("when the outputs of old checks cannot be listed, the check still runs", func() {
		s.failFSOnly()
		st := s.store()
		request("eA==")
		s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).Return("", nil)
		s.fail = on(avfs.FnReadDir, rescue.CheckDir)

		s.NoError(st.RunCheck(context.Background(), job))
	})

	s.Run("when the output of a failed check is large, the agent gets 64 KiB of it", func() {
		s.Require().NoError(s.fs.MkdirAll("/etc/netplan", 0o755))
		request("eA==")
		s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
			Return(strings.Repeat("/etc/netplan/osapi-dns.yaml:1:1: x\n", 8<<10),
				errors.New("exit status 1"))

		err := s.store().RunCheck(context.Background(), job)

		s.Require().Error(err)
		data, readErr := s.fs.ReadFile(rescue.CheckDir + "/" + job + ".output")
		s.Require().NoError(readErr, "the output is in the directory of root")
		s.Equal(64<<10+len("\n[output cut]"), len(data))
		info, err := s.fs.Stat(rescue.CheckDir + "/" + job + ".output")
		s.Require().NoError(err)
		s.Equal("-rw-r--r--", info.Mode().Perm().String())
		_, statErr := s.fs.Stat(rescue.RescueDir + "/" + job)
		s.Error(statErr, "the rescue directory has nothing of a check")
	})

	s.Run("when a check passes, it leaves no output, and old outputs of read checks go", func() {
		s.Require().NoError(s.fs.MkdirAll("/etc/netplan", 0o755))
		s.Require().NoError(s.fs.MkdirAll(rescue.CheckDir, 0o755))
		const gone = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
		const kept = "bbbbbbbb-bbbb-cccc-dddd-eeeeeeeeeeee"
		s.Require().NoError(s.fs.WriteFile(rescue.CheckDir+"/"+gone+".output", []byte("x"), 0o644))
		s.Require().NoError(s.fs.WriteFile(rescue.CheckDir+"/"+kept+".output", []byte("x"), 0o644))
		s.Require().NoError(s.fs.MkdirAll(dir+"/"+kept+".check", 0o700))
		s.Require().NoError(s.fs.WriteFile(rescue.CheckDir+"/notes", []byte("x"), 0o644))
		s.Require().NoError(s.fs.WriteFile(rescue.CheckDir+"/not-a-job.output", nil, 0o644))
		request("eA==")
		s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).Return("", nil)

		s.Require().NoError(s.store().RunCheck(context.Background(), job))

		_, statErr := s.fs.Stat(rescue.CheckDir + "/" + job + ".output")
		s.Error(statErr, "a check that passes has no output")
		_, statErr = s.fs.Stat(rescue.CheckDir + "/" + gone + ".output")
		s.Error(statErr, "the agent read it")
		_, statErr = s.fs.Stat(rescue.CheckDir + "/" + kept + ".output")
		s.NoError(statErr, "the agent has not read it")
		_, statErr = s.fs.Stat(rescue.CheckDir + "/notes")
		s.NoError(statErr, "root removes only an output of a job")
		_, statErr = s.fs.Stat(rescue.CheckDir + "/not-a-job.output")
		s.NoError(statErr, "root removes only an output of a job")
	})

	s.Run("when the job is not an ID, the unit refuses it", func() {
		s.ErrorContains(s.store().RunCheck(context.Background(), "../x"), "not a job ID")
	})

	s.Run("when the unit has no request directory, it is an error", func() {
		s.ErrorContains(s.store().RunCheck(context.Background(), job),
			"no pending check for job "+job)
	})

	steps := []struct {
		name string
		fn   avfs.FnVFS
		on   string
		want string
	}{
		{
			"the directory of checks",
			avfs.FnMkdirAll,
			"osapi/rescue-check",
			"make /run/osapi/rescue-check",
		},
		{"the tree", avfs.FnMkdirAll, "/etc/netplan", "make the check tree"},
		{"the config directory", avfs.FnReadDir, "/etc/netplan", "copy /etc/netplan"},
		{
			"a file of the config",
			avfs.FnOpenFile,
			"50-cloud-init.yaml",
			"copy /etc/netplan/50-cloud-init.yaml",
		},
		{
			"the new content",
			avfs.FnOpenFile,
			"osapi-eth0.yaml",
			"copy /etc/netplan/osapi-eth0.yaml",
		},
		{
			"a file of the tree",
			avfs.FnOpenFile,
			"osapi/rescue-check/",
			"copy /etc/netplan/50-cloud-init.yaml",
		},
		{"the old tree", avfs.FnRemoveAll, "osapi/rescue-check/", "make the check tree"},
	}
	for _, step := range steps {
		s.Run("when "+step.name+" cannot be made, the unit fails", func() {
			s.failFS()
			s.Require().
				NoError(s.fs.WriteFile("/etc/netplan/50-cloud-init.yaml", []byte("c"), 0o600))
			st := s.store()
			s.Require().NoError(s.fs.MkdirAll(dir+"/"+job+".check", 0o700))
			s.Require().NoError(s.fs.WriteFile(dir+"/"+job+".check/request.json",
				[]byte(`{"behavior":"netconfig","path":"`+newYML+`","content":"eA=="}`), 0o600))
			s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
				Return("refused", errors.New("exit status 1")).AnyTimes()
			s.fail = on(step.fn, step.on)

			s.ErrorContains(st.RunCheck(context.Background(), job), step.want)
		})
	}

	s.Run("when the output of a failed check cannot be written, the unit fails", func() {
		s.failFSOnly()
		st := s.store()
		request("eA==")
		s.run.EXPECT().RunPrivilegedCmd(gomock.Any(), "netplan", gomock.Any()).
			Return("refused", errors.New("exit status 1"))
		s.fail = on(avfs.FnOpenFile, ".output")

		s.ErrorContains(st.RunCheck(context.Background(), job), "write the check output")
	})
}

// TestCheckUnit holds the name of the check unit of a job.
func (s *StorePublicTestSuite) TestCheckUnit() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "it is the check unit of netplan, with the job as its instance",
			validateFunc: func() {
				s.Equal("osapi-netplan-check@"+job+".service", rescue.CheckUnit(job))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}
