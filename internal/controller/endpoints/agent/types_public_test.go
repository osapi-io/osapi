// Copyright (c) 2026 John Dewey
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to
// deal in the Software without restriction, including without limitation the
// rights to use, copy, modify, merge, publish, distribute, sublicense, and/or
// sell copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER
// DEALINGS IN THE SOFTWARE.

package agent_test

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/controller/endpoints/agent"
)

type TypesPublicTestSuite struct {
	suite.Suite
}

// TestLabels checks that no two fields of a type that the CLI prints have
// one label, because the key-value block and the table name a field by it.
func (s *TypesPublicTestSuite) TestLabels() {
	tests := []struct {
		name         string
		typ          reflect.Type
		validateFunc func(twice map[string][]string)
	}{
		{
			name: "when the agent is printed, each label names one field",
			typ:  reflect.TypeFor[agent.Info](),
			validateFunc: func(twice map[string][]string) {
				s.Empty(twice)
			},
		},
		{
			name: "when the load average is printed, each label names one field",
			typ:  reflect.TypeFor[agent.LoadAverageResponse](),
			validateFunc: func(twice map[string][]string) {
				s.Empty(twice)
			},
		},
		{
			name: "when a condition is printed, each label names one field",
			typ:  reflect.TypeFor[agent.NodeCondition](),
			validateFunc: func(twice map[string][]string) {
				s.Empty(twice)
			},
		},
		{
			name: "when the config is printed, each label names one field",
			typ:  reflect.TypeFor[agent.ConfigResponse](),
			validateFunc: func(twice map[string][]string) {
				s.Empty(twice)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			fields := map[string][]string{}
			for _, c := range command.Columns(tc.typ) {
				fields[c.Label] = append(fields[c.Label], c.JSON)
			}
			twice := map[string][]string{}
			for label, names := range fields {
				if len(names) > 1 {
					twice[label] = names
				}
			}

			tc.validateFunc(twice)
		})
	}
}

// TestColumns checks the fields of the agent that a get prints and that the
// table of a list leaves out.
func (s *TypesPublicTestSuite) TestColumns() {
	tests := []struct {
		name    string
		json    string
		noTable bool
	}{
		{
			name:    "a get prints the missing programs, and a list leaves them out",
			json:    "missing_programs",
			noTable: true,
		},
		{name: "a get prints the facts, and a list leaves them out", json: "facts", noTable: true},
	}

	cols := map[string]command.Column{}
	for _, c := range command.Columns(reflect.TypeFor[agent.Info]()) {
		cols[c.JSON] = c
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			c, ok := cols[tc.json]
			s.Require().True(ok)
			s.Equal(tc.noTable, c.NoTable)
		})
	}
}

func TestTypesPublicTestSuite(t *testing.T) {
	suite.Run(t, new(TypesPublicTestSuite))
}
