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

package image_test

import (
	"context"
	"encoding/json"
	"errors"
	osexec "os/exec"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/container/image"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	hostmocks "github.com/osapi-io/osapi/pkg/sdk/extension/behavior/mocks"
	"github.com/osapi-io/osapi/pkg/sdk/extension/extensiontest"
)

type HostPublicTestSuite struct {
	suite.Suite
}

func (s *HostPublicTestSuite) TestProvider() {
	ctx := context.Background()
	boom := errors.New("boom")
	inspect := []string{"image", "inspect", "--format", "{{.Id}} {{.Size}}", "--", "alpine"}
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a host whose docker does not answer is skipped",
			validateFunc: func() {
				m := hostmocks.NewMockExec(gomock.NewController(s.T()))
				extensiontest.ReadsThroughRunCmd(m)
				m.EXPECT().RunCmd(gomock.Any(), "docker", gomock.Any()).Return("", boom).AnyTimes()
				p, err := image.NewCLI(behavior.Host{Exec: m})
				s.Require().NoError(err)
				_, err = p.List(ctx)
				s.ErrorIs(err, behavior.ErrUnsupported)
			},
		},
		{
			name: "the images come by repository and tag",
			validateFunc: func() {
				m := hostmocks.NewMockExec(gomock.NewController(s.T()))
				extensiontest.ReadsThroughRunCmd(m)
				m.EXPECT().
					RunCmd(gomock.Any(), "docker", []string{"version", "--format", "{{.Server.Version}}"}).
					Return("29\n", nil)
				m.EXPECT().
					RunCmd(gomock.Any(), "docker", []string{"images", "--format", "{{json .}}"}).
					Return(`{"Repository":"nginx","Tag":"1"}`+"\n"+`{"Repository":"alpine","Tag":"3"}`+"\n", nil)
				m.EXPECT().RunCmd(gomock.Any(), "docker", gomock.Any()).Return("", nil).AnyTimes()
				p, err := image.NewCLI(behavior.Host{Exec: m})
				s.Require().NoError(err)
				got, err := p.List(ctx)
				s.Require().NoError(err)
				s.Equal([]string{"alpine", "nginx"}, []string{got[0].Repository, got[1].Repository})
			},
		},
		{
			name: "a pull that fails is the error",
			validateFunc: func() {
				m := hostmocks.NewMockExec(gomock.NewController(s.T()))
				m.EXPECT().RunCmd(gomock.Any(), "docker", inspect).
					Return("Error: No such image: alpine\n", boom)
				m.EXPECT().
					RunCmd(gomock.Any(), "docker", []string{"pull", "--", "alpine"}).
					Return("denied", boom)
				_, err := s.throughSteps(m).Pull(ctx, "alpine")
				s.ErrorIs(err, boom)
				s.ErrorContains(err, "docker pull alpine")
			},
		},
		{
			name: "an inspect whose size is not a number is the error",
			validateFunc: func() {
				m := hostmocks.NewMockExec(gomock.NewController(s.T()))
				m.EXPECT().RunCmd(gomock.Any(), "docker", inspect).Return("sha256:x big\n", nil)
				_, err := s.throughSteps(m).Delete(ctx, "alpine", true)
				s.ErrorContains(err, "docker image inspect alpine: the size")
			},
		},
		{
			name: "delete with force runs docker rmi -f, and its failure is the error",
			validateFunc: func() {
				m := hostmocks.NewMockExec(gomock.NewController(s.T()))
				m.EXPECT().RunCmd(gomock.Any(), "docker", inspect).Return("sha256:x 1\n", nil)
				m.EXPECT().
					RunCmd(gomock.Any(), "docker", []string{"rmi", "-f", "--", "alpine"}).
					Return("in use", boom)
				_, err := s.throughSteps(m).Delete(ctx, "alpine", true)
				s.ErrorIs(err, boom)
			},
		},
		{
			name: "with no escalator, a write is the error of the escalation",
			validateFunc: func() {
				p, err := image.NewCLI(
					behavior.Host{Exec: hostmocks.NewMockExec(gomock.NewController(s.T()))},
				)
				s.Require().NoError(err)
				_, err = p.Pull(ctx, "alpine")
				s.ErrorIs(err, behavior.ErrNoEscalator)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// throughSteps is the provider of an agent whose escalator runs each step
// of image on a host whose commands, as root, are root.
func (s *HostPublicTestSuite) throughSteps(
	root *hostmocks.MockExec,
) image.Provider {
	esc := hostmocks.NewMockEscalator(gomock.NewController(s.T()))
	esc.EXPECT().Escalate(gomock.Any(), image.Name, gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, _ string, step string, in any) ([]byte, error) {
			out, err := internalbehavior.Lookup(image.Behavior.Name()).
				PrivilegedStep(step).
				Run(ctx, behavior.Host{Exec: root}, in)
			if err != nil {
				return nil, err
			}

			return json.Marshal(out)
		}).AnyTimes()
	p, err := image.NewCLI(behavior.Host{Escalator: esc})
	s.Require().NoError(err)

	return p
}

// TestReadStep: the agent reads the images through the read step, as root.
func (s *HostPublicTestSuite) TestReadStep() {
	ctx := context.Background()
	provider := func(version error, escErr error) image.Provider {
		ctrl := gomock.NewController(s.T())
		root := hostmocks.NewMockExec(ctrl)
		root.EXPECT().RunReadCmd(gomock.Any(), "docker", gomock.Any()).
			DoAndReturn(func(_ context.Context, _ string, args []string) ([]byte, error) {
				if args[0] == "version" {
					return []byte("29\n"), version
				}
				if args[0] == "images" {
					return []byte(`{"Repository":"alpine","Tag":"3"}` + "\n"), nil
				}

				return nil, nil
			}).AnyTimes()
		esc := hostmocks.NewMockEscalator(ctrl)
		esc.EXPECT().Escalate(gomock.Any(), image.Name, "images", gomock.Any()).
			DoAndReturn(func(ctx context.Context, _ string, step string, in any) ([]byte, error) {
				if escErr != nil {
					return nil, escErr
				}
				out, err := internalbehavior.Lookup(image.Behavior.Name()).
					PrivilegedStep(step).
					Run(ctx, behavior.Host{Exec: root}, in)
				s.Require().NoError(err)

				return json.Marshal(out)
			})
		p, err := image.NewCLI(behavior.Host{Exec: hostmocks.NewMockExec(ctrl), Escalator: esc})
		s.Require().NoError(err)

		return p
	}
	tests := []struct {
		name    string
		version error
		escErr  error
		want    []image.Entry
		wantIs  error
		wantErr string
	}{
		{
			name: "when the step reads the images as root",
			want: []image.Entry{{Repository: "alpine", Tag: "3"}},
		},
		{
			name:    "when docker does not answer, it is skipped with the reason",
			version: errors.New("no daemon"),
			wantIs:  behavior.ErrUnsupported,
			wantErr: "no daemon",
		},
		{
			name:    "when the host has no docker command, it is skipped",
			version: osexec.ErrNotFound,
			wantIs:  behavior.ErrUnsupported,
		},
		{
			name:    "when the escalation fails, it is the error",
			escErr:  errors.New("refused"),
			wantErr: "refused",
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, err := provider(tc.version, tc.escErr).List(ctx)
			if tc.wantIs != nil {
				s.ErrorIs(err, tc.wantIs)
			}
			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
			}
			if tc.wantIs != nil || tc.wantErr != "" {
				return
			}
			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

// TestDockerFails: an inspect that fails for a reason other than an image
// that the host does not have, such as a daemon that does not answer, is the
// error: a delete does not report that the image is gone, and a pull does
// not report what it got.
func (s *HostPublicTestSuite) TestDockerFails() {
	ctx := context.Background()
	down := errors.New("exit status 1")
	inspect := []string{"image", "inspect", "--format", "{{.Id}} {{.Size}}", "--", "alpine"}
	daemon := "Cannot connect to the Docker daemon at unix:///var/run/docker.sock.\n"
	tests := []struct {
		name string
		call func(image.Provider) error
		more func(*hostmocks.MockExec)
	}{
		{
			name: "delete",
			call: func(p image.Provider) error {
				_, err := p.Delete(ctx, "alpine", false)

				return err
			},
		},
		{
			name: "pull, before it pulls",
			call: func(p image.Provider) error {
				_, err := p.Pull(ctx, "alpine")

				return err
			},
		},
		{
			name: "pull, after it pulls",
			call: func(p image.Provider) error {
				_, err := p.Pull(ctx, "alpine")

				return err
			},
			more: func(m *hostmocks.MockExec) {
				m.EXPECT().RunCmd(gomock.Any(), "docker", []string{"pull", "--", "alpine"}).
					Return("", nil)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			m := hostmocks.NewMockExec(gomock.NewController(s.T()))
			if tc.more != nil {
				// The first inspect finds no image; the one after the pull fails.
				m.EXPECT().RunCmd(gomock.Any(), "docker", inspect).
					Return("Error: No such image: alpine\n", down)
				tc.more(m)
			}
			m.EXPECT().RunCmd(gomock.Any(), "docker", inspect).Return(daemon, down)

			err := tc.call(s.throughSteps(m))
			s.ErrorIs(err, down)
			s.ErrorContains(err, "Cannot connect to the Docker daemon")
		})
	}
}

func TestHostPublicTestSuite(t *testing.T) {
	suite.Run(t, new(HostPublicTestSuite))
}
