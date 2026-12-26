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
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/osapi-io/gohai/pkg/gohai/xbuild"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/checkout"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// tracerName names the spans of osapi xbuild.
const tracerName = "osapi-xbuild"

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
// builder of gohai, with the flags of a release and the UI of osapi, and
// gives its path, its SHA-256 and the steps after it. The build is a root
// span xbuild.build with each --with. It writes no audit entry: it changes
// no host and no store of osapi.
func Build(
	ctx context.Context,
	d Deps,
	in Input,
) (out Output, err error) {
	stop, err := d.Tracer(ctx, tracerName)
	if err != nil {
		return Output{}, err
	}
	//nolint:errcheck // the build is done: a flush that fails loses only its spans
	defer func() { _ = stop(context.WithoutCancel(ctx)) }()
	ctx, span := opspan.Root(ctx, tracerName, "xbuild.build",
		attribute.StringSlice("osapi.with", in.With))
	defer func() { err = opspan.End(span, err) }()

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
	// work is the directory of the copy of the osapi module: the directory of
	// --dir, which xbuild keeps, or a temporary one, which it removes.
	tmp := ""
	work := func() (string, error) {
		if in.Dir != "" {
			return in.Dir, d.FS.MkdirAll(in.Dir, 0o755)
		}
		var err error
		tmp, err = d.FS.MkdirTemp("", "osapi-xbuild-")

		return tmp, err
	}
	defer func() {
		if tmp != "" {
			//nolint:errcheck // a copy left in the temporary directory changes nothing
			_ = d.FS.RemoveAll(tmp)
		}
	}()
	// withUI downloads and verifies a release, so the refusals of the builder
	// that need neither come first: no extension, and no go command.
	if !slices.ContainsFunc(o.With, func(w xbuild.With) bool { return w.Package != o.Module }) {
		return Output{}, errors.New(
			"xbuild: no extension: give --with <package> for each extension",
		)
	}
	if _, err := r.Execute(ctx, "go", "version"); err != nil {
		return Output{}, fmt.Errorf(
			"xbuild: osapi xbuild runs the go command: install Go from https://go.dev/dl "+
				"and put it on PATH: %w", err)
	}
	p, err := withUI(ctx, d, r, &o, work)
	if err != nil {
		return Output{}, fmt.Errorf("xbuild: %w", err)
	}
	if p.version != "" {
		r.ldflags += " -X " + versionVar + "=" + strings.TrimPrefix(p.version, "v")
	}
	if err := xbuild.Build(ctx, d.FS, r, o); err != nil {
		return Output{}, fmt.Errorf("xbuild: %w", err)
	}

	return result(d, in, p)
}

// result is the output of a build of in that wrote its binary, with the
// UI of p.
func result(
	d Deps,
	in Input,
	p program,
) (Output, error) {
	//nolint:errcheck // the builder wrote the binary at the Abs of the output
	path, _ := d.FS.Abs(in.Output)
	data, err := d.FS.ReadFile(path)
	if err != nil {
		return Output{}, fmt.Errorf("read the binary: %w", err)
	}
	sum := sha256.Sum256(data)
	goos := cmp.Or(d.Getenv("GOOS"), runtime.GOOS)
	platform := goos + "/" + cmp.Or(d.Getenv("GOARCH"), runtime.GOARCH)
	next := []Step{
		{Step: path + " version"},
		{Step: path + " agent extension validate"},
	}
	// binaries of a cluster file has only the platforms of the hosts, which
	// are Linux.
	if goos == "linux" {
		next = append(next, Step{
			Step: "put " + platform + ": " + path + " in binaries, then osapi cluster apply",
		})
	}
	if p.next != "" {
		next = append([]Step{{Step: p.next}}, next...)
	}

	return Output{
		Path:     path,
		SHA256:   hex.EncodeToString(sum[:]),
		Platform: platform,
		With:     in.With,
		UI:       p.from != "",
		UIFrom:   p.from,
		Next:     next,
	}, nil
}
