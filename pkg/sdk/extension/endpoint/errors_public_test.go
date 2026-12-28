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

package endpoint_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/suite"

	internalendpoint "github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type ErrorsPublicTestSuite struct {
	suite.Suite
}

func (s *ErrorsPublicTestSuite) TearDownTest() {
	unregisterAll()
}

func (s *ErrorsPublicTestSuite) TestErrors() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "when a handler names what failed, errors.Is matches the sentinel",
			validateFunc: func() {
				err := endpoint.Errorf(errMissing, "no note %q", "a")
				s.ErrorIs(err, errMissing)
				s.EqualError(err, `no note "a"`)
			},
		},
		{
			name: "when the controller fails, the answer has the message, not the cause",
			validateFunc: func() {
				err := endpoint.Internal("read the notes", errors.New("nats down"))
				s.Equal(
					internalendpoint.Internal("read the notes", errors.New("nats down")).Error(),
					err.Error(),
				)
			},
		},
		{
			name: "when a method answers with its output, the error carries the code",
			validateFunc: func() {
				s.Equal(internalendpoint.Answer(http.StatusServiceUnavailable),
					endpoint.Answer(http.StatusServiceUnavailable))
			},
		},
		{
			name: "when an error has a reason of its own, the method maps it",
			validateFunc: func() {
				def, _ := groupOf(s.T(), endpoint.Get[getInput, note]("get").Errors(
					endpoint.Conflict(errChanged, "osapi did not deploy it.").
						Because(types.Reason("not_managed")),
				))
				s.Require().Len(def.Methods[0].Mapped(), 1)
				s.Equal(types.Reason("not_managed"), def.Methods[0].Mapped()[0].Reason)
			},
		},
		{
			name: "when a store has no room, the method maps the error to 507",
			validateFunc: func() {
				def, _ := groupOf(s.T(), endpoint.Get[getInput, note]("get").Errors(
					endpoint.InsufficientStorage(errChanged, "The store is full."),
				))
				s.Require().Len(def.Methods[0].Mapped(), 1)
				s.Equal(http.StatusInsufficientStorage, def.Methods[0].Mapped()[0].Code)
				s.Equal(types.ReasonInsufficientStorage, def.Methods[0].Mapped()[0].Reason)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestErrorsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ErrorsPublicTestSuite))
}
