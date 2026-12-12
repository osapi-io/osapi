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

package networkmanager_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/networkmanager"
	"github.com/osapi-io/osapi/internal/networkmanager/mocks"
)

const (
	nm     = "/org/freedesktop/NetworkManager"
	device = dbus.ObjectPath("/org/freedesktop/NetworkManager/Devices/4")
	cp     = "/org/freedesktop/NetworkManager/Checkpoint/1"
)

type CheckpointsPublicTestSuite struct {
	suite.Suite

	bus *mocks.MockBus
}

func (s *CheckpointsPublicTestSuite) SetupSubTest() {
	s.bus = mocks.NewMockBus(gomock.NewController(s.T()))
}

// checkpoints expects the read of the checkpoints of NetworkManager, which
// gives paths.
func (s *CheckpointsPublicTestSuite) checkpoints(
	paths ...dbus.ObjectPath,
) {
	s.bus.EXPECT().Property(gomock.Any(), nm, "org.freedesktop.NetworkManager", "Checkpoints").
		Return(paths, nil)
}

func (s *CheckpointsPublicTestSuite) TestCreate() {
	tests := []struct {
		name    string
		ifaces  []string
		setup   func()
		want    string
		wantErr string
	}{
		{
			name:   "when the interface has a device, the checkpoint holds it and rolls back after the timeout",
			ifaces: []string{"eth0"},
			setup: func() {
				s.bus.EXPECT().
					Call(gomock.Any(), nm, "org.freedesktop.NetworkManager.GetDeviceByIpIface", "eth0").
					Return([]any{device}, nil)
				s.bus.EXPECT().
					Call(gomock.Any(), nm, "org.freedesktop.NetworkManager.CheckpointCreate",
						[]dbus.ObjectPath{device}, uint32(120), uint32(0)).
					Return([]any{dbus.ObjectPath(cp)}, nil)
			},
			want: cp,
		},
		{
			name:   "when NetworkManager has no device of the interface, there is no checkpoint",
			ifaces: []string{"osapi0"},
			setup: func() {
				s.bus.EXPECT().
					Call(gomock.Any(), nm, "org.freedesktop.NetworkManager.GetDeviceByIpIface", "osapi0").
					Return(nil, dbus.Error{Name: "org.freedesktop.NetworkManager.UnknownDevice"})
			},
		},
		{
			name:   "when NetworkManager has no device, and gives the error as a pointer, there is no checkpoint",
			ifaces: []string{"osapi0"},
			setup: func() {
				s.bus.EXPECT().
					Call(gomock.Any(), nm, "org.freedesktop.NetworkManager.GetDeviceByIpIface", "osapi0").
					Return(nil, &dbus.Error{Name: "org.freedesktop.NetworkManager.UnknownDevice"})
			},
		},
		{
			name:   "when the reply of the checkpoint has no path, there is none",
			ifaces: []string{"eth0"},
			setup: func() {
				s.bus.EXPECT().
					Call(gomock.Any(), nm, "org.freedesktop.NetworkManager.GetDeviceByIpIface", "eth0").
					Return([]any{device}, nil)
				s.bus.EXPECT().
					Call(gomock.Any(), nm, "org.freedesktop.NetworkManager.CheckpointCreate",
						gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil, nil)
			},
		},
		{
			name:   "when the device cannot be found, it fails",
			ifaces: []string{"eth0"},
			setup: func() {
				s.bus.EXPECT().
					Call(gomock.Any(), nm, "org.freedesktop.NetworkManager.GetDeviceByIpIface", "eth0").
					Return(nil, errors.New("no bus"))
			},
			wantErr: "find the device of eth0: no bus",
		},
		{
			name:   "when NetworkManager refuses the checkpoint, it fails",
			ifaces: []string{"eth0"},
			setup: func() {
				s.bus.EXPECT().
					Call(gomock.Any(), nm, "org.freedesktop.NetworkManager.GetDeviceByIpIface", "eth0").
					Return([]any{device}, nil)
				s.bus.EXPECT().
					Call(gomock.Any(), nm, "org.freedesktop.NetworkManager.CheckpointCreate",
						gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil, errors.New("device already in a checkpoint"))
			},
			wantErr: "make a checkpoint: device already in a checkpoint",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			got, err := networkmanager.New(s.bus).
				Create(context.Background(), tc.ifaces, 2*time.Minute)
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *CheckpointsPublicTestSuite) TestRollback() {
	tests := []struct {
		name      string
		setup     func()
		wantErrIs error
		wantErr   string
	}{
		{
			name: "when each device rolls back, it succeeds",
			setup: func() {
				s.checkpoints(cp)
				s.bus.EXPECT().
					Call(gomock.Any(), nm, "org.freedesktop.NetworkManager.CheckpointRollback",
						dbus.ObjectPath(cp)).
					Return([]any{map[string]uint32{string(device): 0}}, nil)
			},
		},
		{
			name: "when a device does not roll back, it fails with the device",
			setup: func() {
				s.checkpoints(cp)
				s.bus.EXPECT().
					Call(gomock.Any(), nm, "org.freedesktop.NetworkManager.CheckpointRollback",
						dbus.ObjectPath(cp)).
					Return([]any{map[string]uint32{string(device): 1}}, nil)
			},
			wantErr: "devices failed: [/org/freedesktop/NetworkManager/Devices/4 (1)]",
		},
		{
			name:      "when NetworkManager has no such checkpoint, it is ErrNoCheckpoint",
			setup:     func() { s.checkpoints() },
			wantErrIs: networkmanager.ErrNoCheckpoint,
		},
		{
			name: "when the checkpoints cannot be read, it fails",
			setup: func() {
				s.bus.EXPECT().
					Property(gomock.Any(), nm, "org.freedesktop.NetworkManager", "Checkpoints").
					Return(nil, errors.New("no bus"))
			},
			wantErr: "read the checkpoints: no bus",
		},
		{
			name: "when the roll back fails, it fails",
			setup: func() {
				s.checkpoints(cp)
				s.bus.EXPECT().
					Call(gomock.Any(), nm, "org.freedesktop.NetworkManager.CheckpointRollback",
						dbus.ObjectPath(cp)).
					Return(nil, errors.New("busy"))
			},
			wantErr: "roll back /org/freedesktop/NetworkManager/Checkpoint/1: busy",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			err := networkmanager.New(s.bus).Rollback(context.Background(), cp)
			switch {
			case tc.wantErrIs != nil:
				s.ErrorIs(err, tc.wantErrIs)
			case tc.wantErr != "":
				s.ErrorContains(err, tc.wantErr)
			default:
				s.NoError(err)
			}
		})
	}
}

func (s *CheckpointsPublicTestSuite) TestDestroy() {
	tests := []struct {
		name    string
		setup   func()
		wantErr string
	}{
		{
			name: "when NetworkManager has the checkpoint, it is destroyed",
			setup: func() {
				s.checkpoints(cp)
				s.bus.EXPECT().
					Call(gomock.Any(), nm, "org.freedesktop.NetworkManager.CheckpointDestroy",
						dbus.ObjectPath(cp)).
					Return(nil, nil)
			},
		},
		{
			name:  "when NetworkManager has no such checkpoint, it is destroyed already",
			setup: func() { s.checkpoints() },
		},
		{
			name: "when the checkpoints cannot be read, it fails",
			setup: func() {
				s.bus.EXPECT().
					Property(gomock.Any(), nm, "org.freedesktop.NetworkManager", "Checkpoints").
					Return(nil, errors.New("no bus"))
			},
			wantErr: "read the checkpoints: no bus",
		},
		{
			name: "when the destroy fails, it fails",
			setup: func() {
				s.checkpoints(cp)
				s.bus.EXPECT().
					Call(gomock.Any(), nm, "org.freedesktop.NetworkManager.CheckpointDestroy",
						dbus.ObjectPath(cp)).
					Return(nil, errors.New("busy"))
			},
			wantErr: "destroy /org/freedesktop/NetworkManager/Checkpoint/1: busy",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			err := networkmanager.New(s.bus).Destroy(context.Background(), cp)
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.NoError(err)
		})
	}
}

func TestCheckpointsPublicTestSuite(t *testing.T) { suite.Run(t, new(CheckpointsPublicTestSuite)) }
