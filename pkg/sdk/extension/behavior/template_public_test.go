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

package behavior_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type TemplatePublicTestSuite struct {
	suite.Suite
}

func (s *TemplatePublicTestSuite) TestRender() {
	tests := []struct {
		name         string
		text         string
		validateFunc func(out string, err error)
	}{
		{
			name: "when the template names the data, it is rendered",
			text: "{{ .Hostname }} {{ .Vars.env }}",
			validateFunc: func(out string, err error) {
				s.Require().NoError(err)
				s.Equal("web-01 prod", out)
			},
		},
		{
			name: "when the template names a key that the data does not have, an error",
			text: "{{ .Vars.none }}",
			validateFunc: func(_ string, err error) {
				s.Error(err)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(behavior.Render(tc.text, behavior.TemplateData{
				Facts:    &types.Facts{Architecture: "x86_64"},
				Vars:     map[string]string{"env": "prod"},
				Hostname: "web-01",
			}))
		})
	}
}

func (s *TemplatePublicTestSuite) TestRenderTo() {
	tests := []struct {
		name         string
		text         string
		validateFunc func(out string, err error)
	}{
		{
			name: "when the template names the data, it is rendered to the writer",
			text: "{{ .Hostname }} {{ .Vars.env }}",
			validateFunc: func(out string, err error) {
				s.Require().NoError(err)
				s.Equal("web-01 prod", out)
			},
		},
		{
			name: "when the template does not parse, an error",
			text: "{{ .Hostname",
			validateFunc: func(_ string, err error) {
				s.ErrorContains(err, "parse template")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var out strings.Builder
			err := behavior.RenderTo(&out, tc.text, behavior.TemplateData{
				Vars:     map[string]string{"env": "prod"},
				Hostname: "web-01",
			})

			tc.validateFunc(out.String(), err)
		})
	}
}

func (s *TemplatePublicTestSuite) TestJob() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a job runs, it is when the controller made the job",
			validateFunc: func() {
				created := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
				ctx := internalbehavior.WithJob(context.Background(), "j-1", "ops", created)
				s.Equal(created, behavior.JobCreated(ctx))
				s.True(behavior.JobCreated(context.Background()).IsZero())
			},
		},
		{
			name: "when a list is cut, the most items is that of the agent",
			validateFunc: func() {
				s.Equal(internalbehavior.MaxLimit, behavior.MaxLimit)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestTemplatePublicTestSuite(t *testing.T) {
	suite.Run(t, new(TemplatePublicTestSuite))
}
