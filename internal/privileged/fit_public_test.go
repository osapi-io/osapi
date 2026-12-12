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
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/privileged"
)

type FitPublicTestSuite struct {
	suite.Suite
}

func TestFitPublicTestSuite(t *testing.T) {
	suite.Run(t, new(FitPublicTestSuite))
}

// kept is the bytes of a stream that Fit kept, and the bytes that its last
// line says it did not keep.
func (s *FitPublicTestSuite) kept(
	stream string,
) (int, int) {
	i := strings.LastIndex(stream, "\n[")
	s.Require().GreaterOrEqual(i, 0)
	var n int
	_, err := fmt.Sscanf(stream[i:], "\n[%d more bytes of output not kept]\n", &n)
	s.Require().NoError(err)

	return i, n
}

// TestFit: the JSON of the two streams fits in the output of a unit, which
// the broker keeps up to MaxOutput bytes, with each byte that a stream does
// not keep counted on its last line.
func (s *FitPublicTestSuite) TestFit() {
	// mib is 1 MiB of output, as internal/exec keeps of a stream.
	mib := strings.Repeat("y\n", 1<<19)
	tests := []struct {
		name         string
		stdout       string
		stderr       string
		validateFunc func(stdout, stderr string)
	}{
		{
			name:   "when the output is short, Fit keeps it",
			stdout: "hi \"you\"\n",
			stderr: "warn\t\x01\n",
			validateFunc: func(stdout, stderr string) {
				s.Equal("hi \"you\"\n", stdout)
				s.Equal("warn\t\x01\n", stderr)
			},
		},
		{
			name:   "when the command wrote 2 MiB, Fit keeps what fits and counts the rest",
			stdout: mib + fmt.Sprintf("\n[%d more bytes of output not kept]\n", 1<<20),
			stderr: "warn\n",
			validateFunc: func(stdout, stderr string) {
				i, n := s.kept(stdout)
				s.Equal(2<<20, i+n)
				s.Equal("warn\n", stderr)
				b, err := json.Marshal([]string{stdout, stderr})
				s.Require().NoError(err)
				s.LessOrEqual(len(b), privileged.MaxOutput)
			},
		},
		{
			name:   "when each stream is long, each gets half",
			stdout: mib,
			stderr: strings.Repeat("<", 1<<20),
			validateFunc: func(stdout, stderr string) {
				i, n := s.kept(stdout)
				s.Equal(1<<20, i+n)
				i, n = s.kept(stderr)
				s.Equal(1<<20, i+n)
			},
		},
		{
			name:   "when the stream of errors is long and the output short",
			stdout: "hi\n",
			stderr: mib,
			validateFunc: func(stdout, stderr string) {
				s.Equal("hi\n", stdout)
				i, n := s.kept(stderr)
				s.Equal(1<<20, i+n)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(privileged.Fit(tc.stdout, tc.stderr))
		})
	}
}
