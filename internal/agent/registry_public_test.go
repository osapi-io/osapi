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

package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/agent"
	"github.com/osapi-io/osapi/internal/job"
)

type RegistryPublicTestSuite struct {
	suite.Suite
}

func (s *RegistryPublicTestSuite) TestTakes() {
	refused := errors.New("not on this platform")

	tests := []struct {
		name         string
		category     string
		validateFunc func(err error)
	}{
		{
			name:     "when the category has a processor and no takes, the agent takes the job",
			category: "node",
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name:     "when the takes of the category refuses the job, it gives the reason",
			category: "behavior",
			validateFunc: func(err error) {
				s.ErrorIs(err, refused)
			},
		},
		{
			name:     "when no processor has the category, the agent does not take the job",
			category: "acme",
			validateFunc: func(err error) {
				s.ErrorContains(err, "unsupported job category: acme")
			},
		},
	}

	r := agent.NewProviderRegistry()
	process := func(context.Context, job.Request) (json.RawMessage, error) { return nil, nil }
	r.Register("node", process)
	r.Register("behavior", process)
	r.RegisterTakes("behavior", func(job.Request) error { return refused })
	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(r.Takes(job.Request{Category: tt.category}))
		})
	}
}

func TestRegistryPublicTestSuite(t *testing.T) {
	suite.Run(t, new(RegistryPublicTestSuite))
}
