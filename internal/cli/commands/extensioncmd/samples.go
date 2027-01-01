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

import "github.com/osapi-io/osapi/pkg/sdk/types"

// sampleName is the name of the extension of the samples.
const sampleName = "acme.hello"

// sampleModule is the module of the extension of the samples, and
// sampleVersion its version.
const (
	sampleModule  = "github.com/acme/osapi-hello"
	sampleVersion = "v0.4.0"
	sampleSum     = "h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs="
)

// The sample answers of the examples, which the docs page of each command
// shows as the CLI prints it.
var (
	sampleList = ListOutput{Items: []types.Extension{
		{
			Name: "acme.raid", Kind: types.ExtensionCollector,
			Module: "github.com/acme/gohai-raid", ModuleVersion: "v1.2.0",
			Sum: "h1:Hq0e0ftbNvd7vCMBkD3jWl0HhD1a7rfiVnKmNDb3jHQ=", SumStatus: types.SumVerified,
		},
		{
			Name: sampleName, Kind: types.ExtensionBehavior,
			Module: sampleModule, ModuleVersion: sampleVersion,
			Sum: sampleSum, SumStatus: types.SumVerified,
		},
		{
			Name: "acme.greet", Kind: types.ExtensionEndpoint,
			Module: sampleModule, ModuleVersion: sampleVersion,
			Sum: sampleSum, SumStatus: types.SumVerified,
		},
		{
			Name: "acme.tick", Kind: types.ExtensionReconciler,
			Module: sampleModule, ModuleVersion: sampleVersion,
			Sum: sampleSum, SumStatus: types.SumVerified,
		},
	}}

	sampleGet = GetOutput{
		Name: sampleName, Kind: types.ExtensionBehavior,
		Module: sampleModule, ModuleVersion: sampleVersion,
		Sum: sampleSum, SumStatus: types.SumVerified, Privileged: true,
		Powers: types.ExtensionPowers{
			ReadsFiles: []string{"/etc/hello.conf"}, RunsAsRoot: []string{"systemctl"},
			Groups: []string{"systemd-journal"},
			Confined: []string{
				"systemctl: osapi_call_acme_hello_systemctl_t, osapi-call-acme.hello-systemctl",
			},
			Routes:      []string{"GET /api/node/{hostname}/" + sampleName},
			Permissions: []string{sampleName + ":read"},
		},
		More: []Step{
			{Step: "osapi dsl behavior get --name " + sampleName},
			{Step: "osapi dsl behavior privileges get --name " + sampleName},
		},
	}

	// sampleSpec is the first part of the spec that spec get prints.
	sampleSpec = SpecOutput{Kinds: extensionSpec.Sections()[:1]}

	sampleValidate = ValidateOutput{Extensions: 4, Valid: true}

	sampleCreate = CreateOutput{
		Name: sampleName, Kind: types.ExtensionBehavior, Module: "example.com/acme/osapi-hello",
		Dir: "acme-hello",
		Files: []string{
			".github/workflows/test.yml",
			"extension.go",
			"go.mod",
			"hello/hello.go",
			"hello/hello_public_test.go",
		},
		Next: []Step{
			{Step: "cd acme-hello && go tool osapi extension generate"},
			{Step: goTest},
			{Step: "git add each file, and commit"},
			{Step: "osapi xbuild --with example.com/acme/osapi-hello=/home/alice/acme-hello"},
		},
	}
)

// sampleGenerate is the sample output of the first example, which the docs
// page of the command shows as the CLI prints it.
var sampleGenerate = GenerateOutput{
	Module: "github.com/acme/osapi-hello",
	Dir:    "/home/alice/osapi-hello",
	OSAPI:  "v1.4.0",
	Parts: []Part{
		{Kind: "behavior", Name: "acme.hello"},
		{Kind: "endpoint", Name: "acme.greet"},
		{Kind: "reconciler", Name: "acme.tick"},
	},
	Generated: []string{
		"github.com/acme/osapi-hello/greet/gen",
		"github.com/acme/osapi-hello/hello/gen",
		"github.com/acme/osapi-hello/gen/step",
	},
	Next: []Step{
		{Step: goTest},
		{Step: "git add each gen directory, go.mod and go.sum, and commit"},
		{Step: "osapi xbuild --with github.com/acme/osapi-hello=/home/alice/osapi-hello"},
	},
}
