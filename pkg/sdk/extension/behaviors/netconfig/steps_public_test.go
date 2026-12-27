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

package netconfig_test

import (
	"context"
	"errors"
	"io/fs"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/netconfig"
)

type StepsPublicTestSuite struct {
	suite.Suite
}

func (s *StepsPublicTestSuite) TestCheckpointStep() {
	const job = "9a5c3e2f-7b1d-4c8e-a0f6-2d4b8e1c7a35"
	tests := []struct {
		name    string
		job     string
		file    string
		want    rescue.CheckpointResult
		wantErr string
	}{
		{name: "when the job keeps no checkpoint, nothing is destroyed", job: job},
		{name: "when the job made no checkpoint, nothing is destroyed", job: job, file: `""`},
		{name: "when the job is not an ID, it is refused", job: "../x", wantErr: "../x"},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			fs := memfs.New()
			if tc.file != "" {
				s.Require().NoError(fs.MkdirAll(rescue.RescueDir+"/"+job, 0o755))
				s.Require().NoError(fs.WriteFile(rescue.RescueDir+"/"+job+"/checkpoint",
					[]byte(tc.file), 0o644))
			}
			got, err := netconfig.ExportDestroyCheckpoint(
				context.Background(),
				behavior.Host{FS: fs},
				rescue.CheckpointInput{Job: tc.job},
			)
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func TestStepsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(StepsPublicTestSuite))
}

// ownFile is a netplan file of osapi.
const ownFile = netconfig.NetplanDir + "/osapi-dns-eth0.yaml"

// failing is a filesystem whose call fn fails, with the file ownFile.
func failing(
	s *StepsPublicTestSuite,
	fn avfs.FnVFS,
) avfs.VFS {
	base := memfs.New()
	s.Require().NoError(base.MkdirAll(netconfig.NetplanDir, 0o755))
	s.Require().NoError(base.WriteFile(ownFile, []byte("x"), 0o600))
	broken := failfs.New(base)
	//nolint:errcheck // SetFailFunc always returns nil
	_ = broken.SetFailFunc(func(_ avfs.VFSBase, f avfs.FnVFS, _ *failfs.FailParam) error {
		if f == fn {
			return errors.New("denied")
		}

		return nil
	})

	return broken
}

// TestReadStep: the step reads only osapi's own files, a file that is not
// there is no file, and a failure of the read is the error.
func (s *StepsPublicTestSuite) TestReadStep() {
	tests := []struct {
		name    string
		path    string
		dir     bool
		fail    avfs.FnVFS
		want    netconfig.ReadResult
		wantErr string
	}{
		{
			name: "when the file is there",
			path: ownFile,
			want: netconfig.ReadResult{Exists: true, Content: []byte("x"), Mode: 0o600},
		},
		{name: "when the file is not there", path: netconfig.NetplanDir + "/osapi-other.yaml"},
		{
			name:    "when the file is not osapi's",
			path:    netconfig.NetplanDir + "/50-cloud-init.yaml",
			wantErr: "is not one of osapi's netplan files",
		},
		{
			name:    "when the path is a directory",
			path:    netconfig.NetplanDir + "/osapi-dir.yaml",
			dir:     true,
			wantErr: "not a regular file",
		},
		{name: "when the stat fails", path: ownFile, fail: avfs.FnLstat, wantErr: "denied"},
		{name: "when the read fails", path: ownFile, fail: avfs.FnReadFile, wantErr: "denied"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			vfs := failing(s, tc.fail)
			if tc.dir {
				s.Require().NoError(vfs.MkdirAll(tc.path, 0o755))
			}
			got, err := netconfig.ReadStep(context.Background(),
				behavior.Host{FS: vfs}, netconfig.ReadInput{Path: tc.path})
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

// TestReadFile: a host with a broker reads through the step, and one with
// none reads its own filesystem.
func (s *StepsPublicTestSuite) TestReadFile() {
	tests := []struct {
		name      string
		escalate  func(e *hostmocks.MockEscalator)
		fail      avfs.FnVFS
		path      string
		want      []byte
		wantMode  fs.FileMode
		wantErr   string
		wantNoEnt bool
	}{
		{
			name: "when the step reads the file",
			escalate: func(e *hostmocks.MockEscalator) {
				e.EXPECT().Escalate(gomock.Any(), "netconfig", "read",
					netconfig.ReadInput{Path: ownFile}).
					Return([]byte(`{"exists":true,"content":"eQ==","mode":384}`), nil)
			},
			path:     ownFile,
			want:     []byte("y"),
			wantMode: 0o600,
		},
		{
			name: "when the step finds no file",
			escalate: func(e *hostmocks.MockEscalator) {
				e.EXPECT().Escalate(gomock.Any(), "netconfig", "read", gomock.Any()).
					Return([]byte(`{"exists":false}`), nil)
			},
			path:      ownFile,
			wantNoEnt: true,
		},
		{
			name: "when the step fails",
			escalate: func(e *hostmocks.MockEscalator) {
				e.EXPECT().Escalate(gomock.Any(), "netconfig", "read", gomock.Any()).
					Return(nil, errors.New("refused"))
			},
			path:    ownFile,
			wantErr: "refused",
		},
		{name: "when there is no broker", path: ownFile, want: []byte("x"), wantMode: 0o600},
		{
			name:      "when there is no broker and no file",
			path:      netconfig.NetplanDir + "/osapi-other.yaml",
			wantNoEnt: true,
		},
		{
			name:    "when there is no broker and the stat fails",
			path:    ownFile,
			fail:    avfs.FnStat,
			wantErr: "denied",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			h := behavior.Host{FS: failing(s, tc.fail)}
			if tc.escalate != nil {
				e := hostmocks.NewMockEscalator(gomock.NewController(s.T()))
				tc.escalate(e)
				h.Escalator = e
			}
			got, mode, err := netconfig.ReadFile(context.Background(), h, tc.path)
			switch {
			case tc.wantNoEnt:
				s.ErrorIs(err, fs.ErrNotExist)
			case tc.wantErr != "":
				s.ErrorContains(err, tc.wantErr)
			default:
				s.Require().NoError(err)
				s.Equal(tc.want, got)
				s.Equal(tc.wantMode, mode)
			}
		})
	}
}
