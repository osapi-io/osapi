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

// Package apicommand runs a command of a method of the API, as a generated
// gen/cli.go of a behavior or of an endpoint group calls it: it sends the
// request of the method, and gives the answer to the command layer to print.
// Rows sends the request of a typed step, as the generated gen/step of an
// extension module calls it. It re-exports
// internal/controller/endpoint/command, which an extension cannot import.
// Its name is apicommand, not command, because the command layer is the
// package command.
//
// It is for generated code only. An author does not call it. It has no
// promise of compatibility, because an extension generates its code again
// with the osapi that it pins, and the SDK catalog does not list it.
package apicommand

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/controller/endpoint/command"
	"github.com/osapi-io/osapi/pkg/sdk/client"
)

// Run sends method of g with in, and prints the answer.
func Run[In any](
	cmd *cobra.Command,
	g *endpoint.Group,
	method string,
	in In,
) {
	command.Run(cmd, g, method, in)
}

// Rows sends in to method of g through c, and decodes a row of Row for each
// host.
func Rows[Row any](
	ctx context.Context,
	c *client.Client,
	g *endpoint.Group,
	method string,
	in any,
) (*client.Response[client.Collection[Row]], error) {
	return command.Rows[Row](ctx, c, g, method, in)
}
