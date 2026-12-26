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

package install

import (
	"bytes"
	"fmt"
	"io"
	"runtime/debug"
	"slices"
	"strings"
)

// mainPackage is the main package of osapi, which go build . records.
const mainPackage = "github.com/osapi-io/osapi"

// xbuildPackage is the main package of a binary that osapi xbuild built:
// osapi with extensions, whose build info has the osapi module.
const xbuildPackage = "osapi.invalid/xbuild"

// Build is what a Go binary records of its build: its main package, and the
// system and the CPU that it is for, as Go names them. It is empty for a file
// that is not a Go binary.
type Build struct {
	Main string
	OS   string
	Arch string
}

// BuildOf is the build of data, the content of a binary, whose build info read
// reads, such as debug/buildinfo.Read. The main package of a binary that
// osapi xbuild built is osapi.
func BuildOf(
	read func(r io.ReaderAt) (*debug.BuildInfo, error),
	data []byte,
) Build {
	info, err := read(bytes.NewReader(data))
	if err != nil {
		return Build{}
	}
	b := Build{Main: info.Path}
	if info.Path == xbuildPackage && slices.ContainsFunc(info.Deps, func(m *debug.Module) bool {
		return m.Path == mainPackage
	}) {
		b.Main = mainPackage
	}
	for _, s := range info.Settings {
		switch s.Key {
		case "GOOS":
			b.OS = s.Value
		case "GOARCH":
			b.Arch = s.Value
		}
	}

	return b
}

// Refusal says why a Linux host with the CPU arch, as uname or Go names it,
// cannot run b as osapi, or nothing when it can. An empty arch is a CPU that
// is not known, which refuses no osapi for Linux.
func (b Build) Refusal(
	arch string,
) string {
	switch arch {
	case "x86_64":
		arch = "amd64"
	case "aarch64":
		arch = "arm64"
	}
	switch {
	case b.Main != mainPackage:
		return "is not an osapi binary"
	case b.OS != "linux" || arch != "" && b.Arch != arch:
		return fmt.Sprintf("is osapi for %s/%s, not for %s", b.OS, b.Arch,
			strings.TrimSuffix("linux/"+arch, "/"))
	}

	return ""
}
