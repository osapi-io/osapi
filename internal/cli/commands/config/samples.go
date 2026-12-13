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

package config

import (
	osapiconfig "github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/guide"
)

// sampleComponent is the component of the samples.
const sampleComponent = "controller"

// The sample outputs of the examples, which the docs page of each command
// shows as the CLI prints it.
var (
	sampleDefault = DefaultOutput{
		Content: "controller:\n  api:\n    # Port the REST API server listens on.\n    port: 8080\n",
	}

	// sampleSpec is two keys of the controller, written here: the defaults
	// come from the groups that own them, which register after this
	// package's variables are set, so a sample computed from the spec at
	// that time had none.
	sampleSpec = SpecOutput{Kinds: []guide.Section{{
		Kind:  sampleComponent,
		Title: sampleComponent,
		Terms: []guide.Term{
			{
				Kind: sampleComponent,
				Name: "controller.api.port",
				Does: "Port the REST API server listens on. Type: int. Default: 8080.",
				When: "In osapi.yaml, or with OSAPI_CONTROLLER_API_PORT, which wins over the file. " +
					"Rules: min=1,max=65535.",
			},
			{
				Kind: sampleComponent,
				Name: "controller.ui.enabled",
				Does: "Serve the embedded UI. Type: bool. Default: true.",
				When: "In osapi.yaml, or with OSAPI_CONTROLLER_UI_ENABLED, which wins over the file.",
			},
		},
	}}}

	samplePort = Setting{
		Name:     "controller.api.port",
		Value:    8080,
		Source:   "file",
		Env:      "OSAPI_CONTROLLER_API_PORT",
		Type:     "int",
		Default:  8080,
		Validate: "min=1,max=65535",
		Doc:      "Port the REST API server listens on.",
	}

	sampleList = ListOutput{
		File: osapiconfig.DefaultFile,
		Items: []Setting{
			samplePort,
			{
				Name:   "controller.api.security.signing_keys",
				Value:  "********",
				Source: "env",
				Env:    "OSAPI_CONTROLLER_API_SECURITY_SIGNING_KEYS",
				Type:   "list",
				Secret: true,
			},
			{
				Name:    "nats.server.port",
				Value:   4222,
				Source:  "default",
				Env:     "OSAPI_NATS_SERVER_PORT",
				Type:    "int",
				Default: 4222,
			},
		},
	}

	sampleGet = GetOutput{File: osapiconfig.DefaultFile, Setting: samplePort}

	sampleValidate = ValidateOutput{
		File:     osapiconfig.DefaultFile,
		Valid:    true,
		Problems: []osapiconfig.Problem{},
	}
)
