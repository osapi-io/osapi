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

package load_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/provider/gohaitest"
	"github.com/osapi-io/osapi/internal/provider/node/load"
)

type LoadPublicTestSuite struct {
	suite.Suite
}

func TestLoadPublicTestSuite(
	t *testing.T,
) {
	suite.Run(t, new(LoadPublicTestSuite))
}

func (s *LoadPublicTestSuite) TestGetAverageStats() {
	tests := []struct {
		name         string
		files        map[string]string
		validateFunc func(got *load.Result, err error)
	}{
		{
			name:  "when /proc/loadavg has the averages, it returns them",
			files: map[string]string{"/proc/loadavg": "1.00 0.50 0.25 1/100 1234\n"},
			validateFunc: func(got *load.Result, err error) {
				s.Require().NoError(err)
				s.Equal(&load.Result{Load1: 1, Load5: 0.5, Load15: 0.25}, got)
			},
		},
		{
			name: "when the host has no averages, it returns the error",
			validateFunc: func(_ *load.Result, err error) {
				s.ErrorContains(err, "get load")
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			g := &load.Gohai{Sources: gohaitest.Linux(s.T(), tt.files, nil)}
			tt.validateFunc(g.GetAverageStats(context.Background()))
		})
	}
}

func (s *LoadPublicTestSuite) TestNew() {
	tests := []struct {
		name         string
		validateFunc func(got *load.Gohai)
	}{
		{
			name: "when it is made, it returns a provider",
			validateFunc: func(got *load.Gohai) {
				s.NotNil(got)
			},
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(load.New())
		})
	}
}
