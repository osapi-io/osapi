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

package entry_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/behaviors/log/entry"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
)

type LinuxPublicTestSuite struct {
	suite.Suite
}

// TestEntries holds the parsing that the hand-written log provider's tests
// held: a malformed line is left out, and a timestamp or a priority that is
// not a number is kept as journald gave it.
func (s *LinuxPublicTestSuite) TestEntries() {
	tests := []struct {
		name    string
		out     string
		err     error
		want    []entry.Entry
		wantErr string
		// unit is the unit of the list, and version what journalctl
		// --version prints for it, or versionErr its error.
		unit       string
		version    string
		versionErr error
		// args are the arguments of the read, when they are not the
		// defaults.
		args []string
	}{
		{
			name:    "when the unit is of osapi on systemd 245 or later, the read has the namespace of osapi",
			unit:    "osapi-agent.service",
			version: "systemd 255 (255.4-1ubuntu8)\n+PAM +AUDIT\n",
			args: []string{
				"--namespace=+osapi", "--output=json", "--unit=osapi-agent.service",
				"--reverse", "-n", "1001",
			},
			want: []entry.Entry{},
		},
		{
			name:    "when the unit is of osapi on systemd 239, the read has no namespace",
			unit:    "osapi-agent.service",
			version: "systemd 239 (239-82.el8)\n",
			args: []string{
				"--output=json",
				"--unit=osapi-agent.service",
				"--reverse",
				"-n",
				"1001",
			},
			want: []entry.Entry{},
		},
		{
			name:       "when the version of journalctl does not read, the read has no namespace",
			unit:       "osapi-nats.service",
			versionErr: errors.New("exit 1"),
			args: []string{
				"--output=json",
				"--unit=osapi-nats.service",
				"--reverse",
				"-n",
				"1001",
			},
			want: []entry.Entry{},
		},
		{
			name:    "when the version of journalctl is not a number, the read has no namespace",
			unit:    "osapi-nats.service",
			version: "systemd x\n",
			args: []string{
				"--output=json",
				"--unit=osapi-nats.service",
				"--reverse",
				"-n",
				"1001",
			},
			want: []entry.Entry{},
		},
		{
			name: "when a line is not JSON it is left out",
			out:  "not json\n" + `{"MESSAGE":"ok","PRIORITY":"3"}` + "\n\n",
			want: []entry.Entry{{Message: "ok", Priority: "err"}},
		},
		{
			name: "when the time is not a number it stays as given, and a priority that is not one is left out",
			out:  `{"__REALTIME_TIMESTAMP":"yesterday","PRIORITY":"weird","MESSAGE":"m","_PID":"x"}`,
			want: []entry.Entry{{Timestamp: "yesterday", Message: "m"}},
		},
		{
			name: "when the priority is a number that journald does not have the entry has none",
			out:  `{"PRIORITY":"8","MESSAGE":"m"}` + "\n" + `{"PRIORITY":"-1","MESSAGE":"n"}`,
			want: []entry.Entry{{Message: "m"}, {Message: "n"}},
		},
		{
			name: "when an entry has no priority it has none, so the response keeps to the spec",
			out:  `{"MESSAGE":"audit: type=1400"}`,
			want: []entry.Entry{{Message: "audit: type=1400"}},
		},
		{
			name: "when a message is bytes, as journalctl writes one that is not UTF-8, it is read",
			out: `{"MESSAGE":[104,105,255,10],"PRIORITY":"6"}` + "\n" +
				`{"MESSAGE":null,"PRIORITY":"6"}` + "\n" + `{"MESSAGE":[300],"PRIORITY":"6"}`,
			want: []entry.Entry{
				{Message: "hi\uFFFD\n", Priority: "info"},
				{Priority: "info"},
			},
		},
		{
			name: "when the journal has no entries",
			want: []entry.Entry{},
		},
		{
			name:    "when journalctl fails",
			err:     errors.New("exit 1"),
			wantErr: "read the journal: exit 1",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			exec := hostmocks.NewMockExec(gomock.NewController(s.T()))
			args := tc.args
			if args == nil {
				args = []string{"--output=json", "--reverse", "-n", "1001"}
			}
			if tc.unit != "" {
				exec.EXPECT().RunCmd(gomock.Any(), "journalctl", []string{"--version"}).
					Return(tc.version, tc.versionErr)
			}
			exec.EXPECT().RunCmd(gomock.Any(), "journalctl", args).Return(tc.out, tc.err)
			p, err := entry.ExportNewLinux(behavior.Host{Exec: exec})
			s.Require().NoError(err)

			got, err := p.Entries(context.Background(), entry.ListInput{Unit: tc.unit})
			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *LinuxPublicTestSuite) TestNewLinux() {
	tests := []struct {
		name string
		h    behavior.Host
	}{
		{name: "a container has no journald of its own", h: behavior.Host{Container: true}},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			_, err := entry.ExportNewLinux(tc.h)
			s.ErrorIs(err, behavior.ErrUnsupported)
		})
	}
}

func TestLinuxPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LinuxPublicTestSuite))
}
