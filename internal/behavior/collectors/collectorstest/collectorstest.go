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

// Package collectorstest has a gohai extension, test.raid, for the tests of
// osapi that read the gohai extensions of a binary: the facts of the agent,
// the collectors of the spec and the security policy. A package that imports
// it has the extension, as a binary that osapi xbuild builds has one.
package collectorstest

import (
	"context"
	"fmt"
	"strings"

	"github.com/osapi-io/gohai/pkg/gohai"
	"github.com/osapi-io/gohai/pkg/gohai/collector"
	"github.com/osapi-io/gohai/pkg/gohai/source"
)

// Name is the name of the extension.
const Name = "test.raid"

// File is the file that the extension reads: the names of the disks.
const File = "/etc/test-raid.conf"

// Raid is the fact of the extension.
type Raid struct {
	// Disks are the words of File.
	Disks []string `json:"disks"`
}

// Extension is test.raid. It fails when File does not read, and its fact
// is partial when File names no disk. It is opt-in, so it runs only when a
// caller names it, as the agent names each extension of its build.
var Extension = collector.New(
	Name,
	collector.CategoryHardware,
	collect,
	collector.OptIn(),
	collector.Unprivileged(),
)

func init() {
	gohai.Register(Extension)
}

// collect is the fact of the host of src: each word of File, with an error
// when it has none.
func collect(
	_ context.Context,
	src source.Sources,
	_ collector.PriorResults,
) (*Raid, error) {
	data, err := src.FS.ReadFile(File)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", File, err)
	}

	raid := &Raid{Disks: strings.Fields(string(data))}
	if len(raid.Disks) == 0 {
		return raid, fmt.Errorf("%s names no disk", File)
	}

	return raid, nil
}
