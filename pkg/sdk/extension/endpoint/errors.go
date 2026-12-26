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

package endpoint

import (
	"github.com/osapi-io/osapi/internal/controller/endpoint"
)

// Error is an error that a method returns, with its status and a sentence
// that says when it occurs. The method matches it with errors.Is.
type Error struct {
	e endpoint.Error
}

// Invalid answers err with 400: the request is not valid.
func Invalid(
	err error,
	doc string,
) Error {
	return Error{e: endpoint.Invalid(err, doc)}
}

// Forbidden answers err with 403: the caller cannot do it.
func Forbidden(
	err error,
	doc string,
) Error {
	return Error{e: endpoint.Forbidden(err, doc)}
}

// NotFound answers err with 404: the thing that the request names is not
// there.
func NotFound(
	err error,
	doc string,
) Error {
	return Error{e: endpoint.NotFound(err, doc)}
}

// Conflict answers err with 409: the state of the thing refuses the request,
// such as a revision that changed.
func Conflict(
	err error,
	doc string,
) Error {
	return Error{e: endpoint.Conflict(err, doc)}
}

// Unavailable answers err with 503: the controller cannot do it now, such
// as when the config turns the thing off.
func Unavailable(
	err error,
	doc string,
) Error {
	return Error{e: endpoint.Unavailable(err, doc)}
}
