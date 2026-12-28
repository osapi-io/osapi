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
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/osapi-io/gohai/pkg/gohai/xbuild"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/checkout"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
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

// with is the package of each extension, which osapi xbuild sets with
// -ldflags -X: the build information of the binary keeps it, and a
// signature of the build names the module of each.
var with string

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
		if tmp != "" {
			return tmp, nil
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
		r.ldflags += " -X " + versionVar + "=" + p.version
	}
	r.ldflags += " -X " + extensions.WithVar + "=" + strings.Join(packages(o), ",")
	// The source stays in the work directory: the binary links again with
	// the powers that it declares.
	if o.Dir, err = work(); err != nil {
		return Output{}, fmt.Errorf("xbuild: %w", err)
	}
	if err := xbuild.Build(ctx, d.FS, r, o); err != nil {
		return Output{}, fmt.Errorf("xbuild: %w", err)
	}
	parts, err := declared(ctx, d, r, o)
	if err != nil {
		return Output{}, fmt.Errorf("xbuild: %w", err)
	}
	r.ldflags += " " + extensions.PartsFlag(parts)
	//nolint:errcheck // the builder wrote the binary at the Abs of the output
	bin, _ := d.FS.Abs(o.Output)
	if _, err := r.Execute(ctx, "go", "-C", o.Dir, "build", "-o", bin, "."); err != nil {
		return Output{}, fmt.Errorf("xbuild: go build with the declared powers: %w", err)
	}

	return result(ctx, d, in, p)
}

// declared are the extensions of the binary that the build of o wrote, each
// with its module and the powers that its definition declares, as the
// binary gives them with osapi extension list and get, in a span
// xbuild.parts. A binary of another platform does not run here, so declared
// builds the source of o for this computer, and runs that one.
//
// shortcut: a part that only a build tag of the other platform registers is
// not in the binary of this computer; read it from a binary of that
// platform when an extension registers a part in that way.
func declared(
	ctx context.Context,
	d Deps,
	r runner,
	o xbuild.Options,
) (_ []types.ExtensionPart, err error) {
	ctx, span := opspan.Start(ctx, tracerName, "xbuild.parts")
	defer func() { err = opspan.End(span, err) }()
	//nolint:errcheck // the builder wrote the binary at the Abs of the output
	bin, _ := d.FS.Abs(o.Output)
	if cmp.Or(d.Getenv("GOOS"), runtime.GOOS) != runtime.GOOS ||
		cmp.Or(d.Getenv("GOARCH"), runtime.GOARCH) != runtime.GOARCH {
		bin = d.FS.Join(o.Dir, "osapi-declared")
		//nolint:errcheck // the binary of this computer is in the work directory
		defer func() { _ = d.FS.Remove(bin) }()
		here := r
		here.env = append(slices.Clone(r.env), "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH)
		if _, err := here.Execute(ctx, "go", "-C", o.Dir, "build", "-o", bin, "."); err != nil {
			return nil, fmt.Errorf("build the binary of this computer, which gives the powers "+
				"of the extensions: %w", err)
		}
	}
	// The binary has the code of each extension, which no admin approved
	// yet: it gets PATH, a HOME of its own and GOSUMDB=off, and no other
	// variable of this process, such as a token of controller.client.
	// GOSUMDB=off: the binary needs no status of a hash to give its powers.
	home := d.FS.Join(o.Dir, ".home")
	//nolint:errcheck // a HOME left in the work directory changes no build
	defer func() { _ = d.FS.RemoveAll(home) }()
	env := []string{"PATH=" + d.Getenv("PATH"), "HOME=" + home, "GOSUMDB=off"}
	run := func(out any, args ...string) error {
		data, err := d.RunBare(ctx, env, bin, args...)
		if err != nil {
			return fmt.Errorf("osapi %s: %w", strings.Join(args, " "), err)
		}
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("read osapi %s: %w", strings.Join(args, " "), err)
		}

		return nil
	}
	var list struct {
		Items []types.Extension `json:"items"`
	}
	if err := run(&list, "extension", "list", "--json"); err != nil {
		return nil, err
	}
	parts := make([]types.ExtensionPart, 0, len(list.Items))
	for _, e := range list.Items {
		var got struct {
			Powers types.ExtensionPowers `json:"powers"`
		}
		if err := run(&got, "extension", "get", "--name", e.Name, "--json"); err != nil {
			return nil, err
		}
		parts = append(parts, types.ExtensionPart{
			Name: e.Name, Kind: e.Kind, Module: e.Module, Powers: got.Powers,
		})
	}
	span.SetAttributes(attribute.Int("osapi.extension.count", len(parts)))

	return parts, nil
}

// packages is the package of each extension of o: each --with but the
// program.
func packages(
	o xbuild.Options,
) []string {
	var out []string
	for _, w := range o.With {
		if w.Package != o.Module {
			out = append(out, w.Package)
		}
	}

	return out
}

// result is the output of a build of in that wrote its binary, with the
// UI of p, and with --sign the signature of the build.
func result(
	ctx context.Context,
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
		{Step: path + " extension validate"},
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

	out := Output{
		Path:     path,
		SHA256:   hex.EncodeToString(sum[:]),
		Platform: platform,
		With:     in.With,
		UI:       p.from != "",
		UIFrom:   p.from,
		Next:     next,
	}
	if !in.Sign {
		return out, nil
	}

	return signed(ctx, d, out, data)
}

// signed is out with the signature of the build, data, by the controller of
// the config of the CLI, which it writes beside the binary as <path>.sig:
// the file that osapi install checks. The signature names the SHA-256 and
// each module that xbuild built in. The request has the declared powers of
// each extension, from the build information, for an admin who approves a
// module that waits. The request is a span xbuild.sign, and the controller
// audits it.
func signed(
	ctx context.Context,
	d Deps,
	out Output,
	data []byte,
) (_ Output, err error) {
	ctx, span := opspan.Start(ctx, tracerName, "xbuild.sign",
		attribute.String("osapi.sha256", out.SHA256))
	defer func() { err = opspan.End(span, err) }()
	info, err := d.BuildInfo(bytes.NewReader(data))
	if err != nil {
		return out, fmt.Errorf("read the build information of the binary: %w", err)
	}
	parts, err := extensions.Parts(info)
	if err != nil {
		return out, err
	}
	sig, err := d.Sign(ctx, out.SHA256, extensions.Built(info), parts)
	if err != nil {
		return out, fmt.Errorf("sign the build: %w", err)
	}
	//nolint:errcheck // a signature has no type that does not marshal
	b, _ := json.MarshalIndent(sig, "", "  ")
	file := out.Path + ".sig"
	if err := d.FS.WriteFile(file, append(b, '\n'), 0o644); err != nil {
		return out, fmt.Errorf("write the signature: %w", err)
	}
	span.SetAttributes(attribute.Int("osapi.build.key", sig.Key))
	out.Key, out.Signature = sig.Key, file

	return out, nil
}
