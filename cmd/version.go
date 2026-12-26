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

package cmd

import (
	"cmp"
	"runtime/debug"
	"strings"

	goversion "github.com/caarlos0/go-version"
	"github.com/osapi-io/gohai/pkg/gohai/xbuild"
	"go.opentelemetry.io/otel/attribute"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"

	"github.com/osapi-io/osapi/internal/checkout"
	versioncmd "github.com/osapi-io/osapi/internal/cli/commands/version"
)

func buildVersion(
	version, commit, date, builtBy, treeState string,
) goversion.Info {
	version = cmp.Or(version, moduleVersion())

	return goversion.GetVersionInfo(
		goversion.WithAppDetails(
			"osapi",
			"Typed, repeatable operations for Linux hosts.\n",
			"https://github.com/osapi-io/osapi",
		),
		func(i *goversion.Info) {
			if commit != "" {
				i.GitCommit = commit
			}
			if treeState != "" {
				i.GitTreeState = treeState
			}
			if date != "" {
				i.BuildDate = date
			}
			if version != "" {
				i.GitVersion = version
			}
			if builtBy != "" {
				i.BuiltBy = builtBy
			}
		},
	)
}

// appVersion is the build version of this binary, such as
// v0.2.1-0.20261119003517-f6bc5af55ceb, which each component reports.
func appVersion() string {
	return buildVersion(version, commit, date, builtBy, treeState).GitVersion
}

// versionAttr is the version of this binary, for the resource of each span.
func versionAttr() attribute.KeyValue {
	return semconv.ServiceVersion(appVersion())
}

// The build of this binary, which the release sets with -ldflags.
var (
	version   = ""
	commit    = ""
	treeState = ""
	date      = ""
	builtBy   = ""
)

// buildInfo is the build of this binary, for osapi version.
func buildInfo() versioncmd.Info {
	v := buildVersion(version, commit, date, builtBy, treeState)

	return versioncmd.Info{
		Version:   v.GitVersion,
		Commit:    v.GitCommit,
		TreeState: v.GitTreeState,
		BuildDate: v.BuildDate,
		BuiltBy:   v.BuiltBy,
		GoVersion: v.GoVersion,
		Platform:  v.Platform,
		Compiler:  v.Compiler,
		ModuleSum: v.ModuleSum,
	}
}

// readBuildInfo is debug.ReadBuildInfo, which a test replaces.
var readBuildInfo = debug.ReadBuildInfo

// releaseVersion is the release version of this osapi, such as v1.2.0, which
// osapi xbuild builds from: the version that the release or osapi xbuild set
// with -ldflags, or else the version of the main module of a binary that go
// install built. It is "" for a development build, whose version go get
// cannot fetch.
func releaseVersion() string {
	if v := xbuild.Version(version); v != "" {
		return v
	}
	info, ok := readBuildInfo()
	if !ok || info.Main.Path != checkout.Module || info.Main.Replace != nil {
		return ""
	}

	return xbuild.Version(info.Main.Version)
}

// buildFIPS is the GOFIPS140 of the build of this binary, from its build
// info, or "" when it has none. osapi xbuild builds with it, as the release
// builds with the GOFIPS140 of .mise.toml. The build info names the snapshot
// of the module, such as v1.26.0-cd900eea, which a go command before
// go1.27.5 refuses as a value of GOFIPS140. Thus the suffix goes: v1.26.0.
func buildFIPS() string {
	info, ok := readBuildInfo()
	if !ok {
		return ""
	}
	for _, s := range info.Settings {
		if s.Key == "GOFIPS140" {
			version, _, _ := strings.Cut(s.Value, "-")

			return version
		}
	}

	return ""
}

// moduleVersion is the version of the osapi module in the build info of a
// binary whose main package is not osapi, such as one that osapi xbuild
// built from a version that is not a release, which the runner sets with no
// -X. go-version reads only the version of the main module, which is
// (devel) there. It is "" for osapi itself, and for an osapi module that a
// replace points to a directory.
func moduleVersion() string {
	info, ok := readBuildInfo()
	if !ok || info.Main.Path == checkout.Module {
		return ""
	}
	for _, d := range info.Deps {
		if d.Path == checkout.Module && d.Replace == nil {
			return d.Version
		}
	}

	return ""
}
