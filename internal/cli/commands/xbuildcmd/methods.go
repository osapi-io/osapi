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

package xbuildcmd

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"runtime"
	"strings"

	"github.com/osapi-io/gohai/pkg/gohai/xbuild"

	"github.com/osapi-io/osapi/internal/checkout"
)

// mainFile is the main.go of a binary that osapi xbuild builds: the main of
// osapi.
const mainFile = `// Command osapi is osapi with extensions, which osapi xbuild built.
package main

import (
	"os"

	"github.com/osapi-io/osapi/cmd"
)

func main() {
	os.Exit(cmd.Execute())
}
`

// versionVar is the variable that the release sets to the version of osapi
// with -ldflags -X, as .goreleaser.yaml does.
const versionVar = checkout.Module + "/cmd.version"

// Build builds an osapi binary with the extensions of in, through the
// builder of gohai, with the flags of a release, and gives its path, its
// SHA-256 and the steps after it.
func Build(
	ctx context.Context,
	d Deps,
	in Input,
) (Output, error) {
	o := xbuild.Options{
		Module:  checkout.Module,
		Main:    []byte(mainFile),
		Version: d.Version,
		Output:  in.Output,
		Dir:     in.Dir,
	}
	for _, s := range in.With {
		w, err := xbuild.ParseWith(s)
		if err != nil {
			return Output{}, err
		}
		o.With = append(o.With, w)
	}
	r := runner{run: d.Run, env: []string{"CGO_ENABLED=0"}, ldflags: "-s -w"}
	if fips := cmp.Or(d.Getenv("GOFIPS140"), d.FIPS); fips != "" {
		r.env = append(r.env, "GOFIPS140="+fips)
	}
	if v := programVersion(o); v != "" {
		r.ldflags += " -X " + versionVar + "=" + strings.TrimPrefix(v, "v")
	}
	if err := xbuild.Build(ctx, d.FS, r, o); err != nil {
		return Output{}, fmt.Errorf("xbuild: %w", err)
	}

	return result(d, in)
}

// programVersion is the release version that the binary of o builds osapi
// from: the version of a --with of osapi, or else of this osapi. It is ""
// for a checkout, and for a version that is not a release, such as latest.
func programVersion(
	o xbuild.Options,
) string {
	for _, w := range o.With {
		if w.Package == o.Module {
			return xbuild.Version(w.Version)
		}
	}

	return o.Version
}

// result is the output of a build of in that wrote its binary.
func result(
	d Deps,
	in Input,
) (Output, error) {
	//nolint:errcheck // the builder wrote the binary at the Abs of the output
	path, _ := d.FS.Abs(in.Output)
	data, err := d.FS.ReadFile(path)
	if err != nil {
		return Output{}, fmt.Errorf("read the binary: %w", err)
	}
	sum := sha256.Sum256(data)
	platform := cmp.Or(d.Getenv("GOOS"), runtime.GOOS) + "/" +
		cmp.Or(d.Getenv("GOARCH"), runtime.GOARCH)

	return Output{
		Path:     path,
		SHA256:   hex.EncodeToString(sum[:]),
		Platform: platform,
		With:     in.With,
		Next: []Step{
			{Step: path + " version"},
			{Step: path + " agent extension validate"},
			{Step: "put " + platform + ": " + path + " in binaries, then osapi cluster apply"},
		},
	}, nil
}
