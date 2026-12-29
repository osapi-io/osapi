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

package audit_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/controller/endpoints/audit"
)

type TypesPublicTestSuite struct {
	suite.Suite
}

func TestTypesPublicTestSuite(t *testing.T) {
	suite.Run(t, new(TypesPublicTestSuite))
}

func (s *TypesPublicTestSuite) TestValues() {
	tests := []struct {
		name string
		want []audit.SinkType
	}{
		{
			name: "when the types of a sink are listed they are webhook and syslog",
			want: []audit.SinkType{audit.SinkWebhook, audit.SinkSyslog},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, audit.SinkType("").Values())
		})
	}
}

func (s *TypesPublicTestSuite) TestValid() {
	tests := []struct {
		name string
		t    audit.SinkType
		want bool
	}{
		{name: "when the type is webhook it is valid", t: audit.SinkWebhook, want: true},
		{name: "when the type is syslog it is valid", t: audit.SinkSyslog, want: true},
		{name: "when the type is not a sink it is not valid", t: "kafka", want: false},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, tt.t.Valid())
		})
	}
}
