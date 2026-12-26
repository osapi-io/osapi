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

package collectorstest_test

import (
	"context"
	"testing"

	"github.com/osapi-io/gohai/pkg/gohai"
	"github.com/osapi-io/gohai/pkg/gohai/extensiontest"
	"github.com/osapi-io/gohai/pkg/gohai/source"
	"github.com/osapi-io/gohai/pkg/gohai/sourcetest"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior/collectors/collectorstest"
)

type CollectorstestPublicTestSuite struct {
	suite.Suite
}

func (s *CollectorstestPublicTestSuite) TestExtension() {
	tests := []struct {
		name         string
		files        map[string]string
		validateFunc func(f *gohai.Facts)
	}{
		{
			name:  "when the file has disks, the fact has each",
			files: map[string]string{collectorstest.File: "sda sdb\n"},
			validateFunc: func(f *gohai.Facts) {
				s.Equal(gohai.StatusOK, f.Status[collectorstest.Name])
				raid, err := collectorstest.Extension.From(f)
				s.Require().NoError(err)
				s.Equal([]string{"sda", "sdb"}, raid.Disks)
			},
		},
		{
			name:  "when the file names no disk, the fact is partial",
			files: map[string]string{collectorstest.File: "\n"},
			validateFunc: func(f *gohai.Facts) {
				s.Equal(gohai.StatusPartial, f.Status[collectorstest.Name])
				s.Equal(collectorstest.File+" names no disk", f.Errors[collectorstest.Name])
			},
		},
		{
			name:  "when the file does not read, it fails",
			files: map[string]string{},
			validateFunc: func(f *gohai.Facts) {
				s.Equal(gohai.StatusFailed, f.Status[collectorstest.Name])
				s.Contains(f.Errors[collectorstest.Name], "read "+collectorstest.File)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			g, err := gohai.New(
				gohai.WithCollectors(collectorstest.Name),
				gohai.WithSources(source.Sources{
					FS:     sourcetest.FS(s.T(), tc.files),
					Family: "debian",
				}),
			)
			s.Require().NoError(err)
			f, err := g.Collect(context.Background())
			s.Require().NoError(err)
			tc.validateFunc(f)
		})
	}
}

func (s *CollectorstestPublicTestSuite) TestRules() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when gohai checks the extension, it keeps each rule",
			validateFunc: func() {
				extensiontest.Check(s.T(), collectorstest.Extension)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestCollectorstestPublicTestSuite(t *testing.T) {
	suite.Run(t, new(CollectorstestPublicTestSuite))
}
