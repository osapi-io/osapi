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

// Package server is the route server of osapi, as the generated code of a
// behavior or of an endpoint group calls it: the routes, the handlers and
// the decoders of gen/api.go and gen/decode.go. It re-exports
// internal/controller/endpoint/server, which an extension cannot import.
//
// It is for generated code only. An author does not call it. It has no
// promise of compatibility, because an extension generates its code again
// with the osapi that it pins, and the SDK catalog does not list it.
package server

import (
	"context"

	"github.com/labstack/echo/v5"

	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/controller/endpoint/server"
)

// Server is what each generated route shares.
type Server = server.Server

// Route is one generated endpoint.
type Route = server.Route

// The functions of the routes and the decoders. A function that is not
// generic is a variable that holds the function of osapi.
var (
	New      = server.New
	Register = server.Register
	Form     = server.Form
	Body     = server.Body
	Valid    = server.Valid
	Defaults = server.Defaults
)

// Serve is the handler of method of g: it decodes the request, runs run and
// writes its answer.
func Serve[D, In, Out any](
	s *Server,
	g *endpoint.Group,
	method string,
	run func(context.Context, D, In) (Out, error),
	decode server.Decoder[In],
) echo.HandlerFunc {
	return server.Serve(s, g, method, run, decode)
}

// Param sets *field from the path parameter name.
func Param[T any](
	c *echo.Context,
	name string,
	field *T,
) (string, bool) {
	return server.Param(c, name, field)
}

// Query sets *field from the query parameter name.
func Query[T any](
	c *echo.Context,
	name string,
	field *T,
) (string, bool) {
	return server.Query(c, name, field)
}
