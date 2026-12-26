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

// Package behavior is the DSL of an osapi behavior: one area of a host that
// osapi manages, such as its timezone. A behavior is a Go value, and osapi
// builds each other part from it: the route, the agent's dispatch, the CLI
// command, the permission, the API spec, the docs page and the tests above
// the provider.
//
// The built-in behaviors of osapi and the behaviors of an extension are
// written with this package in the same way:
//
//	var Behavior = behavior.Register(behavior.Define(
//		"acme.hello", "The greeting of the host",
//		behavior.Node,
//		behavior.API,
//		behavior.CLI,
//		behavior.Area(types.AreaConfig),
//		behavior.Platform(behavior.PlatformLinux, newLinux),
//		behavior.Read("get", Get).
//			Describe("Get the greeting").
//			Example("A host with a greeting", GetInput{}, Entry{Text: "hello"},
//				behavior.Exists("/etc/acme/hello", "hello\n"),
//			),
//	))
//
// A method is a function of the provider, its input and its output. The
// provider is what Platform builds for the platform of the host, from the
// Host. Each example of a method is a test: extensiontest.Check runs it on a
// fake host. The name of an extension's behavior is <vendor>.<name>; a
// built-in name has no dot, so the two cannot clash.
package behavior
