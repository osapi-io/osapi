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

package job_test

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/cli/command"
	jobgroup "github.com/osapi-io/osapi/internal/controller/endpoints/job"
)

type TypesPublicTestSuite struct {
	suite.Suite
}

func TestTypesPublicTestSuite(t *testing.T) { suite.Run(t, new(TypesPublicTestSuite)) }

// TestColumns checks the fields of a dead letter that the table of a list
// prints.
func (s *TypesPublicTestSuite) TestColumns() {
	tests := []struct {
		name    string
		json    string
		noTable bool
	}{
		{name: "the list prints the operation of a dead letter", json: "operation"},
		{
			name:    "the list leaves out the consumer of a dead letter",
			json:    "consumer",
			noTable: true,
		},
	}

	cols := map[string]command.Column{}
	for _, c := range command.Columns(reflect.TypeFor[jobgroup.DeadLetter]()) {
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
