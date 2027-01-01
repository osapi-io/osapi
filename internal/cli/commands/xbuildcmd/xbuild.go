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

// Package xbuildcmd is the xbuild group: osapi xbuild, which builds an osapi
// binary with extensions compiled in.
package xbuildcmd

import "github.com/osapi-io/osapi/internal/cli/command"

// Group is the xbuild group's definition. It is flat, so its method is a
// command of the root: osapi xbuild.
var Group = command.Register(command.Define(
	"xbuild", "Build an osapi binary with extensions compiled in",
	command.Flat(),
	command.Uses[Deps](),
	command.Method[Input, Output]("xbuild").
		Short("Build an osapi binary with extensions compiled in").
		Long("An extension is a Go module whose init registers it, such as a gohai\n"+
			"extension, whose init calls gohai.Register. xbuild writes a main.go that\n"+
			"runs osapi, an extensions.go that imports each --with, and a go.mod, and\n"+
			"runs the go command to build them, so the go command must be on PATH. The\n"+
			"build has the flags of a release: CGO_ENABLED=0, the GOFIPS140 of the\n"+
			"environment or of this osapi, and the version. GOOS and GOARCH of the\n"+
			"environment select the platform.\n\n"+
			"Give --with for each package whose init registers an extension:\n"+
			"<package> for the latest version of its module, <package>@<version> for\n"+
			"that version, or <package>=<dir> for the module in a directory, such as\n"+
			"one that you change. For a private module, set GOPRIVATE, such as\n"+
			"GOPRIVATE=github.com/acme/*.\n\n"+
			"The binary builds from the version of this osapi, and has the UI of that\n"+
			"release: xbuild downloads osapi_<version>_ui.tar.gz of the release,\n"+
			"checks it against checksums.txt of the release, and puts it in a copy of\n"+
			"the osapi module. checksums.txt must have an attestation of the release\n"+
			"workflow of osapi, as osapi cluster apply checks a release, so a download\n"+
			"needs GitHub and tuf-repo-cdn.sigstore.dev. A development build of osapi has no version that go get\n"+
			"can fetch: give --with github.com/osapi-io/osapi=<dir> for a checkout,\n"+
			"whose ui/dist the binary gets. Run just react-build there first. With no\n"+
			"ui/dist, the binary has no UI, and the output says so.\n\n"+
			"The build information of the binary keeps each --with, so a signature of\n"+
			"the build can name the module of each. --sign asks the controller of the\n"+
			"config of the CLI to sign the build, which needs build:sign, and writes\n"+
			"the signature beside the binary as <output>.sig. An agent installs only a\n"+
			"release or a build that the fleet signed, and osapi install checks the\n"+
			"file. osapi cluster apply also signs each binary that it puts on a host.\n\n"+
			"The binary also keeps the powers that each extension declares: xbuild\n"+
			"runs osapi extension list and get of the binary, or of a build of the\n"+
			"same source for this computer when GOOS or GOARCH is another platform,\n"+
			"and links the binary again with them. Thus xbuild runs the code of each\n"+
			"extension on this computer, before an admin approved it: build only with\n"+
			"a module that you trust. That run gets PATH, a HOME of its own and\n"+
			"GOSUMDB=off, and no other variable of this process, such as a token of\n"+
			"controller.client. The controller signs a build only when an admin\n"+
			"approved each module at its version with its go.sum hash. A module with\n"+
			"no decision gets a request with those powers, and --sign fails with the\n"+
			"ID of the request. An admin approves it with osapi client extension\n"+
			"approval approve --id <id>. Then run xbuild --sign again: the approval\n"+
			"covers each module at its version and hash, so the controller signs the\n"+
			"new build. A module of a directory has no hash, and no approval covers\n"+
			"it: install such a build with --allow-unsigned.\n\n"+
			"It prints the path of the binary, its SHA-256, its platform, each --with,\n"+
			"whether it has the UI, the build key that signed it, and the steps after\n"+
			"it. It writes no audit entry: it changes no host and no store of osapi,\n"+
			"and the controller audits the signature. With tracing on, the build is a\n"+
			"span xbuild.build, with a span for each run of the go command, each\n"+
			"download, the read of the powers, xbuild.parts, and the signature,\n"+
			"xbuild.sign.").
		Example("--with github.com/acme/gohai-raid@v1.2.0").
		Prints(sampleBuild).
		Example("--with github.com/acme/gohai-raid@v1.2.0 -o ./dist/osapi-linux-arm64 --sign --json").
		Example("--with github.com/acme/gohai-raid --with github.com/osapi-io/osapi=. --dir ./build").
		Fails("no --with", Input{Output: "osapi"}).
		Fails("a --with that is not a package", Input{With: []string{"-x"}, Output: "osapi"}).
		Fails("an empty --output", Input{With: []string{"github.com/acme/gohai-raid"}}).
		NoAudit("writes a binary that the operator names on this computer, which is not a state of osapi").
		Handle(Build),
))
