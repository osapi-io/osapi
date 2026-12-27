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

package ntp

import (
	"context"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// The parsers and the builder, for the tests of linux.go.
var (
	ParseTracking = parseTracking
	ParseSources  = parseSources
	NewLinux      = newLinux
)

// Confdir is the confdir method of the provider on h, for the tests of a
// host with no root broker.
func Confdir(
	ctx context.Context,
	h behavior.Host,
) (bool, error) {
	return (&linux{fs: h.FS, h: h}).confdir(ctx)
}

// Constants of the config that the confdir step changes.
const (
	ChronyConf   = chronyConf
	ConfdirLines = confdirLines
	ConfDir      = confDir
)
