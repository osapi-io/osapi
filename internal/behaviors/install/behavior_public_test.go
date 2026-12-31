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

package install_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/behaviors/service"
	"github.com/osapi-io/osapi/pkg/sdk/extension/extensiontest"
)

type BehaviorPublicTestSuite struct {
	suite.Suite
}

// TestExamples runs every example and refusal on a fake host with each
// platform's provider, through the methods, and checks what each changes.
// A settle of 1 ms watches each start and restart of a component for one
// read, so the examples do not wait the default settle each time.
func (s *BehaviorPublicTestSuite) TestExamples() {
	install.SetExecutable(func() (string, error) { return "/usr/local/bin/osapi", nil })
	behavior.Lookup(service.Behavior.Name()).
		SetSettings(service.Settings{Settle: "1ms", JournalLines: 10})
	s.T().Cleanup(func() { behavior.Lookup(service.Behavior.Name()).SetSettings(nil) })
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "each example holds on each platform",
			validateFunc: func() {
				extensiontest.Check(s.T(), install.Behavior)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// natsFilesField is a field with the rule of --nats-auth, which no request has.
type natsFilesField struct {
	Files string `json:"files" validate:"nats_files"`
}

// TestNATSFilesRule: the spec of a field with the rule of --nats-auth says
// which files it takes.
func (s *BehaviorPublicTestSuite) TestNATSFilesRule() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a field has the rule, its schema names the files",
			validateFunc: func() {
				schema, err := behavior.SchemaFor(reflect.TypeFor[natsFilesField]())
				s.Require().NoError(err)
				s.Contains(schema.Properties["files"].Description, "controller.creds")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestRunningBinary: the host of the examples has the binary that runs, so
// the plan of get reads it from each build.
func (s *BehaviorPublicTestSuite) TestRunningBinary() {
	tests := []struct {
		name         string
		executable   func() (string, error)
		validateFunc func(got string)
	}{
		{
			name:       "when the path of the binary is known, it is that path",
			executable: func() (string, error) { return "/tmp/go-build1/b001/exe/osapi", nil },
			validateFunc: func(got string) {
				s.Equal("/tmp/go-build1/b001/exe/osapi", got)
			},
		},
		{
			name:       "when the path of the binary is not known, it is the path of the install",
			executable: func() (string, error) { return "", errors.New("no path") },
			validateFunc: func(got string) {
				s.Equal("/usr/local/bin/osapi", got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			install.SetExecutable(tc.executable)
			tc.validateFunc(install.RunningBinary())
		})
	}
}

func (s *BehaviorPublicTestSuite) TearDownSubTest() {
	install.ResetExecutable()
}

func (s *BehaviorPublicTestSuite) TearDownTest() {
	install.ResetExecutable()
}

func TestBehaviorPublicTestSuite(t *testing.T) {
	suite.Run(t, new(BehaviorPublicTestSuite))
}
