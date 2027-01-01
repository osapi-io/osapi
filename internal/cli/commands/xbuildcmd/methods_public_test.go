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

package xbuildcmd_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/cli/commands/xbuildcmd"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// releases is where the test serves the files of each release.
const releases = "https://github.com/osapi-io/osapi/releases/download/"

// call is a run of the go command, or of the binary, that a test recorded.
type call struct {
	name string
	env  []string
	args []string
}

// file is a file of a UI asset.
type file struct {
	name string
	body string
	dir  bool
}

type MethodsPublicTestSuite struct {
	suite.Suite

	fs    avfs.VFS
	calls []call
	// fail is the error of the run of each subcommand, such as version or
	// mod download.
	fail map[string]error
	env  map[string]string
	// files are the files of the releases, by URL.
	files map[string][]byte
	// copied is the copy of the osapi module that the build replaces osapi
	// with, and index the ui/dist/index.html of it when go build ran.
	copied string
	index  string
	// noBinary makes go build write no binary.
	noBinary bool
	// gets are the URLs that the build downloaded.
	gets []string
	// verified are the files that the check of a release checked, and
	// verifyErr the error of the check.
	verified  []string
	verifyErr error
	// signed is the SHA-256 of each build that the controller signed, and
	// signErr the error of a signature.
	signed  []string
	signErr error
	// parts are the declared powers that the request of a signature sent.
	parts []types.ExtensionPart
	// previous is the tracer provider before the sub-test, and recorder has
	// the spans of the sub-test.
	previous trace.TracerProvider
	recorder *tracetest.SpanRecorder
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.previous, s.recorder = otel.GetTracerProvider(), tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
	s.fs = memfs.New()
	s.calls = nil
	s.fail = map[string]error{}
	s.env = map[string]string{}
	s.files = map[string][]byte{}
	s.copied, s.index, s.noBinary = "", "", false
	s.verified, s.verifyErr, s.gets = nil, nil, nil
	s.signed, s.signErr, s.parts = nil, nil, nil
	for _, v := range []string{"v1.3.0", "v1.4.0", "v1.5.0"} {
		dir := "/mod/osapi@" + v
		s.Require().NoError(s.fs.MkdirAll(dir+"/ui", 0o755))
		s.Require().NoError(s.fs.WriteFile(dir+"/go.mod",
			[]byte("module github.com/osapi-io/osapi\n"), 0o444))
		s.Require().NoError(s.fs.WriteFile(dir+"/ui/embed.go", []byte("package ui\n"), 0o444))
		s.release(v, s.asset(file{name: "ui/dist/index.html", body: "<html>" + v + "</html>"}))
	}
}

func (s *MethodsPublicTestSuite) TearDownSubTest() {
	otel.SetTracerProvider(s.previous)
}

// spans are the name of each span that ended, with its attributes.
func (s *MethodsPublicTestSuite) spans() []string {
	ended := s.recorder.Ended()
	out := make([]string, 0, len(ended))
	for _, sp := range ended {
		line := sp.Name()
		for _, a := range sp.Attributes() {
			line += " " + string(a.Key) + "=" + a.Value.String()
		}
		out = append(out, line)
	}

	return out
}

// release serves the UI asset data and checksums.txt of the release v.
func (s *MethodsPublicTestSuite) release(
	v string,
	data []byte,
) {
	name := "osapi_" + strings.TrimPrefix(v, "v") + "_ui.tar.gz"
	sum := sha256.Sum256(data)
	s.files[releases+v+"/checksums.txt"] = []byte("aaaa  osapi_" + v + "_linux_amd64\n" +
		hex.EncodeToString(sum[:]) + "  " + name + "\n")
	s.files[releases+v+"/"+name] = data
}

// asset is a UI asset with files.
func (s *MethodsPublicTestSuite) asset(
	files ...file,
) []byte {
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	tw := tar.NewWriter(zw)
	for _, f := range files {
		h := &tar.Header{Name: f.name, Mode: 0o644, Size: int64(len(f.body))}
		if f.dir {
			h.Typeflag = tar.TypeDir
		}
		s.Require().NoError(tw.WriteHeader(h))
		_, err := tw.Write([]byte(f.body))
		s.Require().NoError(err)
	}
	s.Require().NoError(tw.Close())
	s.Require().NoError(zw.Close())

	return b.Bytes()
}

// get serves the files of the releases.
func (s *MethodsPublicTestSuite) get(
	_ context.Context,
	url string,
) ([]byte, error) {
	s.gets = append(s.gets, url)
	if data, ok := s.files[url]; ok {
		return data, nil
	}

	return nil, errors.New("404 Not Found")
}

// run is the go command of a test: it records each run, go mod download
// gives a module of /mod, and go build writes the binary at the path of -o.
func (s *MethodsPublicTestSuite) run(
	_ context.Context,
	env []string,
	name string,
	args ...string,
) ([]byte, error) {
	s.calls = append(s.calls, call{name: name, env: env, args: args})
	words := args
	if words[0] == "-C" {
		words = words[2:]
	}
	sub := words[0]
	if sub == "mod" || sub == "extension" {
		sub += " " + words[1]
	}
	if err := s.fail[sub]; err != nil {
		return nil, err
	}
	switch sub {
	case "mod download":
		_, v, _ := strings.Cut(words[len(words)-1], "@")
		if v == "latest" {
			v = "v1.5.0"
		}

		return json.Marshal(map[string]string{"Version": v, "Dir": "/mod/osapi@" + v})
	case "mod edit":
		for _, a := range words {
			if dir, ok := strings.CutPrefix(a, "-replace=github.com/osapi-io/osapi="); ok {
				s.copied = dir
			}
		}
	case "extension list":
		return []byte(`{"items":[{"name":"acme.raid","kind":"collector",` +
			`"module":"github.com/acme/gohai-raid","module_version":"v1.2.0"}]}`), nil
	case "extension get":
		return []byte(`{"name":"acme.raid","powers":{"reads_files":["/proc/mdstat"]}}`), nil
	case "build":
		data, _ := s.fs.ReadFile(s.copied + "/ui/dist/index.html")
		s.index = string(data)
		if !s.noBinary {
			out := args[slices.Index(args, "-o")+1]
			s.Require().NoError(s.fs.WriteFile(out, []byte("osapi binary"), 0o755))
		}
	}

	return nil, nil
}

func (s *MethodsPublicTestSuite) deps() xbuildcmd.Deps {
	return xbuildcmd.Deps{
		FS:      s.fs,
		Run:     s.run,
		RunBare: s.run,
		Get:     s.get,
		Verify: func(_ context.Context, version string, name string, data []byte) error {
			s.verified = append(s.verified, version+" "+name+" "+string(data[:4]))

			return s.verifyErr
		},
		Getenv: func(key string) string { return s.env[key] },
		BuildInfo: func(io.ReaderAt) (*debug.BuildInfo, error) {
			return &debug.BuildInfo{
				Deps: []*debug.Module{
					{Path: "github.com/acme/gohai-raid", Version: "v1.2.0", Sum: "h1:raid="},
				},
				Settings: []debug.BuildSetting{{
					Key: "-ldflags",
					Value: "-s -w -X main.with=github.com/acme/gohai-raid " +
						extensions.PartsFlag([]types.ExtensionPart{raidPart}),
				}},
			}, nil
		},
		Sign: func(
			_ context.Context,
			sha256 string,
			modules []types.BuildModule,
			parts []types.ExtensionPart,
		) (types.BuildSignature, error) {
			s.signed = append(s.signed, sha256)
			s.parts = parts

			return types.BuildSignature{Key: 2, SHA256: sha256, Extensions: modules}, s.signErr
		},
		Version: "v1.4.0",
		FIPS:    "v1.26.0",
		Tracer: func(context.Context, string) (func(context.Context) error, error) {
			return func(context.Context) error { return nil }, nil
		},
	}
}

// raidPart is the extension of the binary of the tests, with the powers that
// osapi extension get of the binary gives.
var raidPart = types.ExtensionPart{
	Name: "acme.raid", Kind: types.ExtensionCollector, Module: "github.com/acme/gohai-raid",
	Powers: types.ExtensionPowers{ReadsFiles: []string{"/proc/mdstat"}},
}

// builds are the runs of go build.
func (s *MethodsPublicTestSuite) builds() []call {
	var out []call
	for _, c := range s.calls {
		if slices.Contains(c.args, "build") {
			out = append(out, c)
		}
	}

	return out
}

// subcommands are the subcommands of the runs of the go command.
func (s *MethodsPublicTestSuite) subcommands() []string {
	out := make([]string, 0, len(s.calls))
	for _, c := range s.calls {
		words := c.args
		if words[0] == "-C" {
			words = words[2:]
		}
		out = append(out, words[0])
	}

	return out
}

// build is the run of go build, which has the flags of the release.
func (s *MethodsPublicTestSuite) build() call {
	for _, c := range s.calls {
		if slices.Contains(c.args, "build") {
			return c
		}
	}
	s.FailNow("no go build")

	return call{}
}

// checkout writes a checkout of osapi at /src/osapi, with the UI when ui is
// true.
func (s *MethodsPublicTestSuite) checkout(
	ui bool,
) {
	s.Require().NoError(s.fs.MkdirAll("/src/osapi/ui/dist", 0o755))
	s.Require().NoError(s.fs.WriteFile("/src/osapi/go.mod",
		[]byte("module github.com/osapi-io/osapi\n"), 0o644))
	if ui {
		s.Require().NoError(s.fs.WriteFile("/src/osapi/ui/dist/index.html",
			[]byte("<html>checkout</html>"), 0o644))
	}
}

func (s *MethodsPublicTestSuite) TestBuild() {
	const raid = "github.com/acme/gohai-raid@v1.2.0"
	const version = "-ldflags=-s -w -X github.com/osapi-io/osapi/cmd.version="
	// with is the record of the package of each extension, after the version.
	const with = " -X main.with=github.com/acme/gohai-raid"
	tests := []struct {
		name         string
		with         []string
		dir          string
		sign         bool
		edit         func(d *xbuildcmd.Deps)
		validateFunc func(out xbuildcmd.Output, err error)
	}{
		{
			name: "when it builds, it gives the path, the SHA-256, the UI and the steps after it",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				s.env = map[string]string{"GOOS": "linux", "GOARCH": "amd64"}
			},
			validateFunc: func(out xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.Equal("/tmp/osapi", out.Path)
				// The SHA-256 of "osapi binary".
				s.Equal("0591c9c8960c122e84fe35618a6a38e51f9e3f13fee8d5c3be3d6449ca2fec5d",
					out.SHA256)
				s.Equal([]string{raid}, out.With)
				s.True(out.UI)
				s.Equal("the release v1.4.0", out.UIFrom)
				s.Equal([]xbuildcmd.Step{
					{Step: "/tmp/osapi version"},
					{Step: "/tmp/osapi extension validate"},
					{Step: "put linux/amd64: /tmp/osapi in binaries, then osapi cluster apply"},
				}, out.Next)
			},
		},
		{
			name: "when it builds from a release, the copy of osapi has the UI, and goes after the build",
			with: []string{raid},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.Equal("<html>v1.4.0</html>", s.index)
				s.True(strings.HasPrefix(s.copied, "/tmp/osapi-xbuild-"))
				_, err = s.fs.Stat(s.copied)
				s.Error(err)
			},
		},
		{
			name: "when it builds with --sign, the controller signs the SHA-256 and the module " +
				"of each extension, and the signature is beside the binary",
			with: []string{raid},
			sign: true,
			validateFunc: func(out xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.Equal([]string{out.SHA256}, s.signed)
				s.Equal(2, out.Key)
				s.Equal("/tmp/osapi.sig", out.Signature)
				data, err := s.fs.ReadFile("/tmp/osapi.sig")
				s.Require().NoError(err)
				var got types.BuildSignature
				s.Require().NoError(json.Unmarshal(data, &got))
				s.Equal(types.BuildSignature{
					Key: 2, SHA256: out.SHA256, Extensions: []types.BuildModule{
						{
							Module:        "github.com/acme/gohai-raid",
							ModuleVersion: "v1.2.0",
							Sum:           "h1:raid=",
						},
					},
				}, got)
				s.Contains(s.spans(), "xbuild.sign osapi.sha256="+out.SHA256+" osapi.build.key=2")
				s.Equal([]types.ExtensionPart{raidPart}, s.parts)
			},
		},
		{
			name: "when the build information has declared powers that do not decode, it asks " +
				"for no signature",
			with: []string{raid},
			sign: true,
			edit: func(d *xbuildcmd.Deps) {
				d.BuildInfo = func(io.ReaderAt) (*debug.BuildInfo, error) {
					return &debug.BuildInfo{Settings: []debug.BuildSetting{
						{Key: "-ldflags", Value: "-X main.parts=a+b"},
					}}, nil
				}
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "the declared powers of the extensions: ")
				s.Empty(s.signed)
			},
		},
		{
			name: "when it builds, the binary gives the powers of each extension with only " +
				"PATH, a HOME of its own and GOSUMDB=off, and links again with them in " +
				"main.parts, in a span",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				s.env = map[string]string{"PATH": "/usr/bin", "OSAPI_CONTROLLER_CLIENT_TOKEN": "t"}
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				var ran []string
				for _, c := range s.calls {
					if c.name == "/tmp/osapi" {
						s.Require().Len(c.env, 3)
						s.Equal("PATH=/usr/bin", c.env[0])
						s.True(strings.HasPrefix(c.env[1], "HOME="))
						s.True(strings.HasSuffix(c.env[1], "/.home"))
						s.Equal("GOSUMDB=off", c.env[2])
						ran = append(ran, strings.Join(c.args, " "))
					}
				}
				s.Equal([]string{
					"extension list --json", "extension get --name acme.raid --json",
				}, ran)
				b := s.builds()
				s.Len(b, 2)
				s.Equal(b[0].args[3]+" "+extensions.PartsFlag([]types.ExtensionPart{raidPart}),
					b[1].args[3])
				s.Equal([]string{"-o", "/tmp/osapi", "."}, b[1].args[4:])
				s.Contains(s.spans(), "xbuild.parts osapi.extension.count=1")
			},
		},
		{
			name: "when the build is for another platform, it builds the binary of this " +
				"computer for the powers, and removes it",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				s.env = map[string]string{"GOOS": "plan9", "GOARCH": "amd64"}
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				b := s.builds()
				s.Len(b, 3)
				here := b[1]
				s.Equal([]string{
					"CGO_ENABLED=0", "GOFIPS140=v1.26.0",
					"GOOS=" + runtime.GOOS, "GOARCH=" + runtime.GOARCH,
				}, here.env)
				bin := here.args[slices.Index(here.args, "-o")+1]
				s.True(strings.HasSuffix(bin, "/osapi-declared"))
				var ran []string
				for _, c := range s.calls {
					if c.name == bin {
						ran = append(ran, strings.Join(c.args, " "))
					}
				}
				s.Len(ran, 2)
				_, err = s.fs.Stat(bin)
				s.Error(err)
				s.Equal("/tmp/osapi", b[2].args[slices.Index(b[2].args, "-o")+1])
			},
		},
		{
			name: "when the binary of this computer does not build, it is the error",
			with: []string{raid},
			edit: func(d *xbuildcmd.Deps) {
				s.env = map[string]string{"GOOS": "plan9"}
				run := d.Run
				d.Run = func(ctx context.Context, env []string, name string, args ...string) ([]byte, error) {
					if slices.Contains(env, "GOOS="+runtime.GOOS) {
						return nil, errors.New("no cgo")
					}

					return run(ctx, env, name, args...)
				}
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.EqualError(err, "xbuild: build the binary of this computer, which gives the "+
					"powers of the extensions: no cgo")
			},
		},
		{
			name: "when osapi extension list of the binary fails, it is the error",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) { s.fail["extension list"] = errors.New("exit status 1") },
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.EqualError(err, "xbuild: osapi extension list --json: exit status 1")
				s.Len(s.builds(), 1)
			},
		},
		{
			name: "when osapi extension get of the binary fails, it is the error",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) { s.fail["extension get"] = errors.New("exit status 1") },
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.EqualError(err, "xbuild: osapi extension get --name acme.raid --json: "+
					"exit status 1")
			},
		},
		{
			name: "when the binary prints no JSON, it is the error",
			with: []string{raid},
			edit: func(d *xbuildcmd.Deps) {
				run := d.RunBare
				d.RunBare = func(ctx context.Context, env []string, name string, args ...string) ([]byte, error) {
					if name == "/tmp/osapi" {
						return []byte("not json"), nil
					}

					return run(ctx, env, name, args...)
				}
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "xbuild: read osapi extension list --json: ")
			},
		},
		{
			name: "when the link with the declared powers fails, it is the error",
			with: []string{raid},
			edit: func(d *xbuildcmd.Deps) {
				run := d.Run
				d.Run = func(ctx context.Context, env []string, name string, args ...string) ([]byte, error) {
					if slices.ContainsFunc(args, func(a string) bool {
						return strings.Contains(a, "main.parts=")
					}) {
						return nil, errors.New("link failed")
					}

					return run(ctx, env, name, args...)
				}
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.EqualError(err, "xbuild: go build with the declared powers: link failed")
			},
		},
		{
			name: "when it builds with no --sign, it asks for no signature",
			with: []string{raid},
			validateFunc: func(out xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.Empty(s.signed)
				s.Zero(out.Key)
				s.Empty(out.Signature)
				_, err = s.fs.Stat("/tmp/osapi.sig")
				s.Error(err)
			},
		},
		{
			name: "when the build information does not read, it asks for no signature",
			with: []string{raid},
			sign: true,
			edit: func(d *xbuildcmd.Deps) {
				d.BuildInfo = func(io.ReaderAt) (*debug.BuildInfo, error) {
					return nil, errors.New("not a Go binary")
				}
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.EqualError(err, "read the build information of the binary: not a Go binary")
				s.Empty(s.signed)
			},
		},
		{
			name: "when the controller does not sign, it is the error, and it writes no signature",
			with: []string{raid},
			sign: true,
			edit: func(*xbuildcmd.Deps) {
				s.signErr = errors.New("403 Forbidden: build:sign")
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.EqualError(err, "sign the build: 403 Forbidden: build:sign")
				_, err = s.fs.Stat("/tmp/osapi.sig")
				s.Error(err)
			},
		},
		{
			name: "when the signature does not write, it is the error",
			with: []string{raid},
			sign: true,
			edit: func(*xbuildcmd.Deps) {
				s.Require().NoError(s.fs.MkdirAll("/tmp/osapi.sig/x", 0o755))
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "write the signature: ")
			},
		},
		{
			name: "when it builds, go build has the flags and the version of a release",
			with: []string{raid},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				b := s.build()
				s.Equal([]string{"CGO_ENABLED=0", "GOFIPS140=v1.26.0"}, b.env)
				s.Equal("build", b.args[2])
				s.Equal(version+"v1.4.0"+with, b.args[3])
			},
		},
		{
			name: "when the environment has GOFIPS140, GOOS and GOARCH, the build has them",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				s.env = map[string]string{
					"GOFIPS140": "latest", "GOOS": "linux", "GOARCH": "arm64",
				}
			},
			validateFunc: func(out xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"CGO_ENABLED=0", "GOFIPS140=latest"}, s.build().env)
				s.Equal("linux/arm64", out.Platform)
			},
		},
		{
			name: "when the platform is not Linux, no step puts the binary in binaries",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				s.env = map[string]string{"GOOS": "darwin", "GOARCH": "arm64"}
			},
			validateFunc: func(out xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.Equal("darwin/arm64", out.Platform)
				s.Equal([]xbuildcmd.Step{
					{Step: "/tmp/osapi version"},
					{Step: "/tmp/osapi extension validate"},
				}, out.Next)
			},
		},
		{
			name: "when a --with names a checkout by a relative path, the output has its absolute path",
			with: []string{raid, "github.com/osapi-io/osapi=osapi"},
			edit: func(_ *xbuildcmd.Deps) {
				s.checkout(true)
				s.Require().NoError(s.fs.Chdir("/src"))
			},
			validateFunc: func(out xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.Equal("the checkout /src/osapi", out.UIFrom)
			},
		},
		{
			name: "when this osapi was built with no GOFIPS140, the build has none",
			with: []string{raid},
			edit: func(d *xbuildcmd.Deps) { d.FIPS = "" },
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"CGO_ENABLED=0"}, s.build().env)
			},
		},
		{
			name: "when a --with names a release of osapi, the binary has its version and its UI",
			with: []string{raid, "github.com/osapi-io/osapi@v1.3.0"},
			validateFunc: func(out xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.Equal(version+"v1.3.0"+with, s.build().args[3])
				s.Equal("<html>v1.3.0</html>", s.index)
				s.Equal("the release v1.3.0", out.UIFrom)
			},
		},
		{
			name: "when a --with names osapi with no version, the binary has the latest release",
			with: []string{raid, "github.com/osapi-io/osapi"},
			validateFunc: func(out xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.Equal(version+"v1.5.0"+with, s.build().args[3])
				s.Equal("the release v1.5.0", out.UIFrom)
			},
		},
		{
			name: "when a --with names osapi at a branch, the binary has no version and no UI",
			with: []string{raid, "github.com/osapi-io/osapi@main"},
			validateFunc: func(out xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.Equal("-ldflags=-s -w"+with, s.build().args[3])
				s.False(out.UI)
				s.Empty(out.UIFrom)
			},
		},
		{
			name: "when a --with names a checkout of osapi, the binary has its UI and no version",
			with: []string{raid, "github.com/osapi-io/osapi=/src/osapi"},
			edit: func(d *xbuildcmd.Deps) {
				d.Version = ""
				s.checkout(true)
			},
			validateFunc: func(out xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.Equal("-ldflags=-s -w"+with, s.build().args[3])
				s.True(out.UI)
				s.Equal("the checkout /src/osapi", out.UIFrom)
				s.Equal("/tmp/osapi version", out.Next[0].Step)
			},
		},
		{
			name: "when the path of the output has no absolute form, it is the error",
			with: []string{raid},
			edit: func(d *xbuildcmd.Deps) { d.FS = absFails(s.fs, "/tmp/osapi") },
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "xbuild: the path of the output: abs failed")
			},
		},
		{
			name: "when the checkout of osapi has no absolute form, it is the error",
			with: []string{raid, "github.com/osapi-io/osapi=/src/osapi"},
			edit: func(d *xbuildcmd.Deps) {
				s.checkout(true)
				d.FS = absFails(s.fs, "/src/osapi")
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "the directory of github.com/osapi-io/osapi: abs failed")
			},
		},
		{
			name: "when the checkout has no ui/dist, the binary has no UI, and the first step builds it",
			with: []string{raid, "github.com/osapi-io/osapi=/src/osapi"},
			edit: func(_ *xbuildcmd.Deps) { s.checkout(false) },
			validateFunc: func(out xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.False(out.UI)
				s.Equal("run just react-build in /src/osapi, then this xbuild again, "+
					"for a binary with the UI", out.Next[0].Step)
			},
		},
		{
			name: "when the build has --dir, the copy of osapi is in it, and stays",
			with: []string{raid},
			dir:  "/build",
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.Equal("/build/osapi", s.copied)
				_, err = s.fs.Stat("/build/osapi/ui/dist/index.html")
				s.NoError(err)
				// The directory has the name of a subcommand.
				s.Equal([]string{"-C", "/build", "build", version + "v1.4.0" + with},
					s.build().args[:4])
			},
		},
		{
			name: "when the build has --dir, the HOME of the binary in it goes after the run",
			with: []string{raid},
			dir:  "/build",
			edit: func(d *xbuildcmd.Deps) {
				run := d.RunBare
				d.RunBare = func(ctx context.Context, env []string, name string, args ...string) ([]byte, error) {
					// The binary writes a file in its HOME.
					home := strings.TrimPrefix(env[1], "HOME=")
					s.Require().NoError(s.fs.MkdirAll(home, 0o755))
					s.Require().NoError(s.fs.WriteFile(home+"/cache", nil, 0o644))

					return run(ctx, env, name, args...)
				}
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				_, err = s.fs.Stat("/build/.home")
				s.ErrorIs(err, fs.ErrNotExist)
			},
		},
		{
			name: "when this osapi is a development build, it is refused with the --with of a checkout",
			with: []string{raid},
			edit: func(d *xbuildcmd.Deps) { d.Version = "" },
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "give --with github.com/osapi-io/osapi=<dir>")
				s.Empty(s.gets)
				s.Empty(s.verified)
				s.Equal([]string{"version"}, s.subcommands())
			},
		},
		{
			name: "when the --with is only osapi, it is refused",
			with: []string{"github.com/osapi-io/osapi@v1.3.0"},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "no extension: give --with <package> for each extension")
				s.Empty(s.calls)
				s.Empty(s.gets)
				s.Empty(s.verified)
			},
		},
		{
			name: "when there is no go command, it is refused",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				s.fail["version"] = errors.New("exec: \"go\": executable file not found in $PATH")
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "osapi xbuild runs the go command: install Go")
				s.Equal([]string{"version"}, s.subcommands())
				s.Empty(s.gets)
				s.Empty(s.verified)
			},
		},
		{
			name: "when a --with is not a package, it is the error",
			with: []string{"-x"},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, `--with "-x"`)
				s.Empty(s.calls)
			},
		},
		{
			name: "when go build writes no binary, it is the error",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) { s.noBinary = true },
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "read the binary")
			},
		},
		{
			name: "when checksums.txt does not download, it is the error",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) { s.files = map[string][]byte{} },
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err,
					"download checksums.txt of the release v1.4.0: 404 Not Found")
			},
		},
		{
			name: "when the directory of --dir cannot be made, it is the error",
			with: []string{raid},
			dir:  "/file/build",
			edit: func(_ *xbuildcmd.Deps) {
				s.Require().NoError(s.fs.WriteFile("/file", nil, 0o644))
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "xbuild: mkdir /file")
			},
		},
		{
			name: "when the directory of --dir cannot be made for a checkout, it builds nothing",
			with: []string{raid, "github.com/osapi-io/osapi=/src/osapi"},
			dir:  "/file/build",
			edit: func(_ *xbuildcmd.Deps) {
				s.checkout(true)
				s.Require().NoError(s.fs.WriteFile("/file", nil, 0o644))
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "xbuild: mkdir /file")
				s.Equal([]string{"version"}, s.subcommands())
			},
		},
		{
			name: "when no temporary directory can be made, it is the error",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				s.Require().NoError(s.fs.RemoveAll("/tmp"))
				s.Require().NoError(s.fs.WriteFile("/tmp", nil, 0o644))
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "xbuild: ")
				s.Equal([]string{"version"}, s.subcommands())
			},
		},
		{
			name: "when go mod download fails, it is the error",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) { s.fail["mod download"] = errors.New("no such version") },
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "download github.com/osapi-io/osapi@v1.4.0: no such version")
			},
		},
		{
			name: "when go mod download prints no JSON, it is the error",
			with: []string{raid},
			edit: func(d *xbuildcmd.Deps) {
				d.Run = func(_ context.Context, _ []string, _ string, _ ...string) ([]byte, error) {
					return []byte("not json"), nil
				}
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "read go mod download of github.com/osapi-io/osapi@v1.4.0")
			},
		},
		{
			name: "when it builds from a release, the attestation of checksums.txt is checked",
			with: []string{raid},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"v1.4.0 checksums.txt aaaa"}, s.verified)
			},
		},
		{
			name: "when the attestation of checksums.txt does not pass, the build is refused",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				s.verifyErr = errors.New("checksums.txt of the release v1.4.0 has no " +
					"attestation that passes")
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "the attestation of checksums.txt does not pass, so xbuild "+
					"does not trust the UI of the release: checksums.txt of the release v1.4.0 "+
					"has no attestation that passes")
				s.Empty(s.copied)
				s.NotContains(s.spans(), "xbuild.go osapi.subcommand=build")
			},
		},
		{
			name: "when it builds from a checkout, no attestation is checked",
			with: []string{raid, "github.com/osapi-io/osapi=/src/osapi"},
			edit: func(_ *xbuildcmd.Deps) { s.checkout(true) },
			validateFunc: func(out xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.True(out.UI)
				s.Empty(s.verified)
			},
		},
		{
			name: "when checksums.txt does not name the UI asset, it is the error",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				s.files[releases+"v1.4.0/checksums.txt"] = []byte("aaaa  osapi_1.4.0_linux_amd64\n")
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err,
					"checksums.txt of the release v1.4.0 has no osapi_1.4.0_ui.tar.gz")
			},
		},
		{
			name: "when the UI asset does not download, it is the error",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				delete(s.files, releases+"v1.4.0/osapi_1.4.0_ui.tar.gz")
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err,
					"download osapi_1.4.0_ui.tar.gz of the release v1.4.0: 404 Not Found")
			},
		},
		{
			name: "when the UI asset does not have the SHA-256 of checksums.txt, it is refused",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				s.files[releases+"v1.4.0/osapi_1.4.0_ui.tar.gz"] = s.asset(
					file{name: "ui/dist/index.html", body: "<html>changed</html>"})
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "osapi_1.4.0_ui.tar.gz does not have the SHA-256 "+
					"of checksums.txt of the release v1.4.0")
				s.Empty(s.copied)
			},
		},
		{
			name: "when the module of the release is not there, it is the error",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				s.Require().NoError(s.fs.RemoveAll("/mod/osapi@v1.4.0"))
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "copy the module of osapi v1.4.0")
			},
		},
		{
			name: "when a file of the module cannot be read, it is the error",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				s.Require().NoError(s.fs.Symlink("/nowhere", "/mod/osapi@v1.4.0/gone"))
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "copy the module of osapi v1.4.0")
			},
		},
		{
			name: "when the directory of the copy is a file, it is the error",
			with: []string{raid},
			dir:  "/build",
			edit: func(_ *xbuildcmd.Deps) {
				s.Require().NoError(s.fs.MkdirAll("/build", 0o755))
				s.Require().NoError(s.fs.WriteFile("/build/osapi", nil, 0o644))
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "copy the module of osapi v1.4.0")
			},
		},
		{
			name: "when a file of the copy is a directory, it is the error",
			with: []string{raid},
			dir:  "/build",
			edit: func(_ *xbuildcmd.Deps) {
				s.Require().NoError(s.fs.MkdirAll("/build/osapi/go.mod", 0o755))
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "copy the module of osapi v1.4.0")
			},
		},
		{
			name: "when the UI asset has a directory, it has the files of the directory",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				s.release("v1.4.0", s.asset(
					file{name: "ui/dist/assets", dir: true},
					file{name: "ui/dist/assets/app.js", body: "app"},
					file{name: "ui/dist/index.html", body: "<html>dir</html>"}))
			},
			validateFunc: func(out xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				s.True(out.UI)
				s.Equal("<html>dir</html>", s.index)
			},
		},
		{
			name: "when the UI asset is not gzip, it is the error",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) { s.release("v1.4.0", []byte("not a gzip stream at all")) },
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "read the UI asset: gzip: invalid header")
			},
		},
		{
			name: "when the UI asset is not a tar, it is the error",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) { s.release("v1.4.0", gzipped([]byte("not a tar"))) },
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "read the UI asset: unexpected EOF")
			},
		},
		{
			name: "when the UI asset ends in a file, it is the error",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				var b bytes.Buffer
				tw := tar.NewWriter(&b)
				s.Require().NoError(tw.WriteHeader(&tar.Header{
					Name: "ui/dist/index.html", Mode: 0o644, Size: 2048,
				}))
				_, err := tw.Write(make([]byte, 2048))
				s.Require().NoError(err)
				s.release("v1.4.0", gzipped(b.Bytes()[:1024]))
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "read ui/dist/index.html of the UI asset: unexpected EOF")
			},
		},
		{
			name: "when the UI asset has a file outside ui/dist, it is refused",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				s.release("v1.4.0", s.asset(file{name: "ui/dist/../../etc/passwd", body: "x"}))
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err,
					"the UI asset has ui/dist/../../etc/passwd, which is not in ui/dist")
			},
		},
		{
			name: "when the UI asset has no index.html, it is refused",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				s.release("v1.4.0", s.asset(file{name: "ui/dist/app.js", body: "app"}))
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "the UI asset has no ui/dist/index.html")
			},
		},
		{
			name: "when ui/dist of the module is a file, it is the error",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				s.Require().NoError(s.fs.WriteFile("/mod/osapi@v1.4.0/ui/dist", nil, 0o444))
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "xbuild: mkdir ")
			},
		},
		{
			name: "when ui/dist/index.html of the module is a directory, it is the error",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) {
				s.Require().NoError(s.fs.MkdirAll("/mod/osapi@v1.4.0/ui/dist/index.html", 0o755))
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "index.html")
			},
		},
		{
			name: "when it builds, it has a span of the build, of each go command and each download",
			with: []string{raid},
			validateFunc: func(out xbuildcmd.Output, err error) {
				s.Require().NoError(err)
				sums := releases + "v1.4.0/checksums.txt"
				asset := releases + "v1.4.0/osapi_1.4.0_ui.tar.gz"
				s.Equal([]string{
					// xbuild runs go version before the download; the builder runs it
					// again.
					"xbuild.go osapi.subcommand=version",
					"xbuild.go osapi.subcommand=mod download",
					"xbuild.download osapi.url=" + sums + " osapi.size=" +
						strconv.Itoa(len(s.files[sums])),
					"xbuild.download osapi.url=" + asset + " osapi.size=" +
						strconv.Itoa(len(s.files[asset])),
					"xbuild.go osapi.subcommand=version",
					"xbuild.go osapi.subcommand=mod init",
					"xbuild.go osapi.subcommand=mod edit",
					"xbuild.go osapi.subcommand=get",
					"xbuild.go osapi.subcommand=mod tidy",
					"xbuild.go osapi.subcommand=build",
					"xbuild.parts osapi.extension.count=1",
					"xbuild.go osapi.subcommand=build",
					`xbuild.build osapi.with=["` + raid + `"]`,
				}, s.spans())
				s.Len(out.SHA256, 64)
			},
		},
		{
			name: "when a go command fails, its span and the span of the build have the error",
			with: []string{raid},
			edit: func(_ *xbuildcmd.Deps) { s.fail["mod tidy"] = errors.New("missing go.sum entry") },
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.ErrorContains(err, "go mod tidy: missing go.sum entry")
				ended := s.recorder.Ended()
				s.Equal("xbuild.go", ended[len(ended)-2].Name())
				s.Equal("missing go.sum entry", ended[len(ended)-2].Status().Description)
				s.Equal("xbuild.build", ended[len(ended)-1].Name())
				s.Contains(ended[len(ended)-1].Status().Description, "missing go.sum entry")
			},
		},
		{
			name: "when the tracer does not start, it is the error",
			with: []string{raid},
			edit: func(d *xbuildcmd.Deps) {
				d.Tracer = func(context.Context, string) (func(context.Context) error, error) {
					return nil, errors.New("no exporter")
				}
			},
			validateFunc: func(_ xbuildcmd.Output, err error) {
				s.EqualError(err, "no exporter")
				s.Empty(s.calls)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			d := s.deps()
			if tc.edit != nil {
				tc.edit(&d)
			}

			out, err := xbuildcmd.Build(context.Background(), d, xbuildcmd.Input{
				With: tc.with, Output: "/tmp/osapi", Dir: tc.dir, Sign: tc.sign,
			})

			tc.validateFunc(out, err)
		})
	}
}

// gzipped is data in gzip.
func gzipped(
	data []byte,
) []byte {
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	_, _ = zw.Write(data)
	_ = zw.Close()

	return b.Bytes()
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

// absFails is vfs, with each Abs of path failing.
func absFails(
	vfs avfs.VFS,
	path string,
) avfs.VFS {
	f := failfs.New(vfs)
	_ = f.SetFailFunc(func(_ avfs.VFSBase, fn avfs.FnVFS, p *failfs.FailParam) error {
		if fn == avfs.FnAbs && p.Path == path {
			return errors.New("abs failed")
		}

		return nil
	})

	return f
}
