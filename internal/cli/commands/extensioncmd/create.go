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

package extensioncmd

import (
	"bytes"
	"cmp"
	"context"
	"embed"
	"errors"
	"fmt"
	"go/format"
	"go/token"
	gotypes "go/types"
	"io/fs"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"text/template"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// embedded are the files of a new extension module: the files at the top,
// and the files of the part of each kind, under the directory of the kind.
//
//go:embed all:template
var embedded embed.FS

// templates is embedded, which a test replaces.
var templates fs.FS = embedded

// createName is the name of a new extension: <vendor>.<name>, two words
// of lowercase letters and digits. The name is the Go package of the part.
var createName = pattern.New(`^[a-z][a-z0-9]*\.[a-z][a-z0-9]*$`)

// reserved are the names that the files of a new module use beside the
// package of the part: the packages that its test imports, the locals of
// the test and of the gen files that generate writes. Create refuses a
// predeclared name of Go, such as new or string, apart. A part with such
// a name does not compile, and no package can import a part named main or
// init. generate skips each package named gen, so a part named gen has no
// gen package.
var reserved = []string{
	"avfs", "c", "cmd", "context", "ctx", "d", "extensiontest", "gen", "in", "init",
	"input", "main", "memfs", "migration", "migrationtest", "o", "osfs", "params",
	"plan", "reconciler", "s", "sink", "suite", "target", "tc", "testing", "tests",
	"vault", "vfs",
}

// goVersion is runtime.Version, which a test replaces.
var goVersion = runtime.Version

// module is what the templates of a new module read.
type module struct {
	// Name is the name of the part, such as acme.hello, Vendor its vendor
	// and Package its name, the Go package of the part.
	Name, Vendor, Package string
	// Title is the package in title case, such as Hello, and Type the Go
	// name of the part, such as AcmeHello.
	Title, Type string
	Kind        string
	// Module is the path of the module.
	Module string
	// GoVersion is the go directive, or "" for a Go that is not a release.
	GoVersion string
	// OSAPIVersion is the osapi that the module requires, and OSAPIPath a
	// checkout of osapi that a replace points to, or "".
	OSAPIVersion, OSAPIPath string
}

// Create writes the module of a new extension with one part of the kind of
// in, and runs go mod tidy in it, so that go tool osapi runs there. The
// module of a collector is gohai's: gohai's create writes it. The run is a
// root span extension.create. It writes no audit entry: it changes no host
// and no store of osapi.
func Create(
	ctx context.Context,
	d Deps,
	in CreateInput,
) (out CreateOutput, err error) {
	vendor, name, _ := strings.Cut(in.Name, ".")
	if !createName.MatchString(in.Name) {
		return CreateOutput{}, fmt.Errorf(
			"name %q must be <vendor>.<name>: two words of lowercase letters and digits, with one dot",
			in.Name,
		)
	}
	if token.IsKeyword(name) {
		return CreateOutput{}, fmt.Errorf(
			"%q is a Go keyword, so it cannot be the Go package of the part: choose another name",
			name)
	}
	// A test of a part names types and constants of Go, such as bool and
	// true, which a package of the same name hides.
	if gotypes.Universe.Lookup(name) != nil {
		return CreateOutput{}, fmt.Errorf(
			"%q is a predeclared name of Go, such as bool or true, so it cannot be the Go "+
				"package of the part: choose another name", name)
	}
	if slices.Contains(reserved, name) {
		return CreateOutput{}, fmt.Errorf(
			"the files of a new module use %q, so it cannot be the Go package of the part: "+
				"choose another name", name)
	}
	prefix := "osapi-"
	if in.Kind == types.ExtensionCollector {
		prefix = "gohai-"
	}
	out = CreateOutput{
		Name:   in.Name,
		Kind:   in.Kind,
		Dir:    cmp.Or(in.Dir, vendor+"-"+name),
		Module: cmp.Or(in.Module, "example.com/"+vendor+"/"+prefix+name),
	}
	stop, err := d.Tracer(ctx, tracerName)
	if err != nil {
		return CreateOutput{}, err
	}
	defer func() { _ = stop(context.WithoutCancel(ctx)) }()
	ctx, span := otel.Tracer(tracerName).Start(ctx, "extension.create",
		trace.WithAttributes(
			attribute.String("osapi.kind", string(in.Kind)),
			attribute.String("osapi.name", in.Name),
		),
	)
	defer span.End()
	defer func() { err = opspan.Status(span, err) }()

	// xbuild runs after the cd of the first step, so its paths are absolute.
	// A module that uses a checkout of osapi needs the same checkout for
	// xbuild, which cannot fetch a development build, and go.mod reads the
	// replace from the module.
	dir, err := d.FS.Abs(out.Dir)
	if err != nil {
		return CreateOutput{}, fmt.Errorf("the directory %s: %w", out.Dir, err)
	}
	with := ""
	if in.OSAPIPath != "" {
		if in.OSAPIPath, err = d.FS.Abs(in.OSAPIPath); err != nil {
			return CreateOutput{}, fmt.Errorf("--osapi-path: %w", err)
		}
		with = "--with github.com/osapi-io/osapi=" + in.OSAPIPath + " "
	}
	xbuildStep := Step{Step: "osapi xbuild " + with + "--with " + out.Module + "=" + dir}
	if in.Kind == types.ExtensionCollector {
		if out.Files, err = d.CreateCollector(in.Name, out.Dir, out.Module); err != nil {
			return CreateOutput{}, err
		}
		out.Next = []Step{{Step: "cd " + out.Dir + " && go test ./..."}, xbuildStep}

		return out, nil
	}
	m := module{
		Name: in.Name, Vendor: vendor, Package: name, Kind: string(in.Kind),
		Title: title(name), Type: title(vendor) + title(name), Module: out.Module,
		GoVersion:    goDirective(),
		OSAPIVersion: in.OSAPIVersion, OSAPIPath: in.OSAPIPath,
	}
	switch {
	case m.OSAPIVersion == "" && m.OSAPIPath != "":
		m.OSAPIVersion = "v0.0.0"
	case m.OSAPIVersion == "":
		m.OSAPIVersion = d.Version()
	}
	if m.OSAPIVersion == "" {
		return CreateOutput{}, errors.New(
			"this osapi is a development build, whose version go get cannot fetch: give " +
				"--osapi-path for a checkout of osapi, or --osapi-version for a release, such as v1.4.0")
	}
	files, err := render(m)
	if err != nil {
		return CreateOutput{}, err
	}
	for _, f := range files {
		if _, err := d.FS.Stat(filepath.Join(out.Dir, f.path)); err == nil {
			return CreateOutput{}, fmt.Errorf(
				"%s has %s: create writes a new module", out.Dir, f.path)
		}
	}
	for _, f := range files {
		p := filepath.Join(out.Dir, f.path)
		err := d.FS.MkdirAll(filepath.Dir(p), 0o755)
		if err == nil {
			err = atomicfile.Write(ctx, d.FS, p, f.data, 0o644)
		}
		if err != nil {
			return CreateOutput{}, fmt.Errorf("write %s: %w", p, err)
		}
		out.Files = append(out.Files, f.path)
	}
	slices.Sort(out.Files)
	// The gen packages that extension.go imports are not there yet.
	r := runner{run: d.Run}
	if _, err := r.Execute(ctx, "go", "-C", out.Dir, "mod", "tidy"); err != nil {
		return CreateOutput{}, fmt.Errorf(
			"create wrote the files, but go mod tidy failed: in %s, run go mod tidy -e: %w",
			out.Dir, err)
	}
	out.Next = []Step{
		{Step: "cd " + out.Dir + " && go tool osapi extension generate"},
		{Step: goTest},
		{Step: "git add each file, and commit"},
		xbuildStep,
	}

	return out, nil
}

// file is a file of a new module: its path in the module and its content.
type file struct {
	path string
	data []byte
}

// render is each file of the module of m: the files at the top of the
// templates, and the files of its kind, with the name of its package.
func render(
	m module,
) ([]file, error) {
	var out []file
	err := fs.WalkDir(templates, "template", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		rel := strings.TrimPrefix(p, "template/")
		top, rest, inKind := strings.Cut(rel, "/")
		switch {
		case inKind && top == m.Kind:
			rel = path.Join(m.Package, strings.Replace(rest, "part", m.Package, 1))
		case inKind && top != ".github":
			return nil
		}
		data, err := fs.ReadFile(templates, p)
		if err != nil {
			return err
		}
		if name, ok := strings.CutSuffix(rel, ".tmpl"); ok {
			t, err := template.New(rel).Parse(string(data))
			if err != nil {
				return fmt.Errorf("parse %s: %w", rel, err)
			}
			var buf bytes.Buffer
			if err := t.Execute(&buf, m); err != nil {
				return fmt.Errorf("render %s: %w", rel, err)
			}
			rel, data = name, buf.Bytes()
		}
		if strings.HasSuffix(rel, ".go") {
			if data, err = format.Source(data); err != nil {
				return fmt.Errorf("format %s: %w", rel, err)
			}
		}
		out = append(out, file{path: rel, data: data})

		return nil
	})

	return out, err
}

// title is s with its first letter in upper case.
func title(
	s string,
) string {
	return strings.ToUpper(s[:1]) + s[1:]
}

// goDirective is the version of the go directive of a new module: the Go
// that built osapi, such as 1.27.5, or "" for a Go of another form, such as
// a development toolchain.
func goDirective() string {
	v, ok := strings.CutPrefix(goVersion(), "go")
	if !ok || v == "" || strings.Trim(v, "0123456789.") != "" {
		return ""
	}

	return v
}
