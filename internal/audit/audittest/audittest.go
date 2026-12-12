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

// Package audittest has what a test uses for the audit log: to expect the
// audit entry of a local command from a mockgen mocks.MockWriter, to read the
// pending entries of an audit.Pending, and to find a secret in an entry or a
// span.
package audittest

import (
	"fmt"

	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/audit"
)

// Action matches an audit.Entry of action, such as token.generate:
//
//	w.EXPECT().Write(gomock.Any(), audittest.Action("token.generate")).Return(nil)
//
// TestAuditsTested in internal/cli/commands/all finds this call for each
// action that a local method declares with .Audits.
func Action(
	action string,
) gomock.Matcher {
	return actionMatcher(action)
}

type actionMatcher string

// Matches is true for an audit.Entry whose Action is the action.
func (a actionMatcher) Matches(
	x any,
) bool {
	e, ok := x.(audit.Entry)

	return ok && e.Action == string(a)
}

// String says what the matcher wants, for the message of a failed match.
func (a actionMatcher) String() string {
	return fmt.Sprintf("is an audit entry of action %s", string(a))
}
