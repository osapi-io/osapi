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

package rootpath_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/rootpath"
)

type RootpathPublicTestSuite struct {
	suite.Suite
}

func TestRootpathPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RootpathPublicTestSuite))
}

func (s *RootpathPublicTestSuite) TestPath() {
	tests := []struct {
		name    string
		family  string
		program string
		want    string
		wantOK  bool
	}{
		{
			name:   "when a Linux family has no entry of its own, it gets the linux path",
			family: "debian", program: "shutdown", want: "/usr/sbin/shutdown", wantOK: true,
		},
		{
			name:   "when darwin has its own path",
			family: "darwin", program: "shutdown", want: "/sbin/shutdown", wantOK: true,
		},
		{
			name:   "when darwin has no path, it does not get the linux path",
			family: "darwin", program: "systemctl",
		},
		{name: "when osapi does not know the program", family: "debian", program: "motdctl"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, ok := rootpath.Path(tc.family, tc.program)
			s.Equal(tc.want, got)
			s.Equal(tc.wantOK, ok)
		})
	}
}

func (s *RootpathPublicTestSuite) TestKnown() {
	tests := []struct {
		name    string
		program string
		want    bool
	}{
		{name: "when the program has a path", program: "netplan", want: true},
		{name: "when the program has no path", program: "motdctl"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, rootpath.Known(tc.program))
		})
	}
}
