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

package hostname_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/hostname"
	"github.com/osapi-io/osapi/internal/behaviors/hostname/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/extensiontest"
)

type ProviderPublicTestSuite struct {
	suite.Suite
}

// exec is the output of each command line, and the error of each line
// that fails. mock makes the generated behavior.Exec that answers it.
type exec struct {
	out map[string]string
	err map[string]error
}

func (e exec) mock(
	t *testing.T,
) behavior.Exec {
	answer := func(_ context.Context, name string, args []string) (string, error) {
		line := strings.Join(append([]string{name}, args...), " ")

		return e.out[line], e.err[line]
	}
	m := hostmocks.NewMockExec(gomock.NewController(t))
	extensiontest.ReadsThroughRunCmd(m)
	m.EXPECT().RunCmd(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(answer).AnyTimes()
	m.EXPECT().
		RunPrivilegedCmd(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(answer).
		AnyTimes()

	return m
}

// build is the provider on platform, with files, and commands that answer
// as e says.
func (s *ProviderPublicTestSuite) build(
	platform behavior.PlatformName,
	files map[string]string,
	e exec,
	container bool,
) hostname.Provider {
	fs := memfs.New()
	for path, content := range files {
		s.Require().NoError(fs.MkdirAll(filepath.Dir(path), 0o755))
		s.Require().NoError(fs.WriteFile(path, []byte(content), 0o444))
	}
	p, err := internalbehavior.Lookup(hostname.Behavior.Name()).Provider(
		internalbehavior.PlatformName(platform),
		behavior.Host{FS: fs, Exec: e.mock(s.T()), Container: container},
	)
	s.Require().NoError(err)

	return p.(hostname.Provider)
}

func (s *ProviderPublicTestSuite) TestHostname() {
	tests := []struct {
		name     string
		platform behavior.PlatformName
		exec     exec
		want     string
	}{
		{
			name:     "when hostname fails and /proc/sys/kernel/hostname is missing",
			platform: behavior.PlatformLinux,
			exec: exec{
				err: map[string]error{
					"hostname -s": errors.New("boom"),
					"hostname":    errors.New("boom"),
				},
			},
			want: "read the hostname",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			_, err := s.build(tc.platform, nil, tc.exec, false).Hostname(context.Background())
			s.ErrorContains(err, tc.want)
		})
	}
}

func (s *ProviderPublicTestSuite) TestSetHostname() {
	tests := []struct {
		name      string
		platform  behavior.PlatformName
		exec      exec
		container bool
		want      error
		wantText  string
	}{
		{
			name: "when the host is a container", platform: behavior.PlatformLinux,
			container: true, want: behavior.ErrUnsupported,
		},
		{
			name: "when gohai cannot read the name", platform: behavior.PlatformLinux,
			exec:     exec{err: map[string]error{"hostname": errors.New("boom")}},
			wantText: "read the hostname",
		},
		{
			name: "when root cannot set the name", platform: behavior.PlatformLinux,
			exec: exec{
				out: map[string]string{"hostname": "web-01\n", "hostname -s": "web-01\n"},
			},
			wantText: "set the hostname: the host runs no privileged step",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			p := s.build(tc.platform, nil, tc.exec, tc.container)
			_, err := p.SetHostname(context.Background(), "web-02")
			if tc.want != nil {
				s.ErrorIs(err, tc.want)

				return
			}
			s.ErrorContains(err, tc.wantText)
		})
	}
}

func (s *ProviderPublicTestSuite) TestMethodErrors() {
	tests := []struct {
		name string
		call func(hostname.Provider) error
	}{
		{
			name: "when the provider cannot read the name, get fails",
			call: func(p hostname.Provider) error {
				_, err := hostname.Get(context.Background(), p, hostname.GetInput{})

				return err
			},
		},
		{
			name: "when the provider cannot set the name, update fails",
			call: func(p hostname.Provider) error {
				_, err := hostname.Update(
					context.Background(),
					p,
					hostname.UpdateInput{Name: "web-02"},
				)

				return err
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			m := mocks.NewMockProvider(gomock.NewController(s.T()))
			m.EXPECT().Hostname(gomock.Any()).Return("", errors.New("boom")).AnyTimes()
			m.EXPECT().
				SetHostname(gomock.Any(), "web-02").
				Return(false, errors.New("boom")).
				AnyTimes()

			s.EqualError(tc.call(m), "boom")
		})
	}
}

func TestProviderPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ProviderPublicTestSuite))
}
