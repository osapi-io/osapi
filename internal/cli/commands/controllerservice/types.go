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

package controllerservice

// InstallInput is whether to replace a config file that exists.
type InstallInput struct {
	Force bool `json:"force" validate:"omitempty" doc:"Replace a config file that exists."`
}

// InstallOutput is what install wrote, the NATS files that it copied, and
// whether the controller made the certificate of its API.
type InstallOutput struct {
	_           struct{} `title:"Service"`
	Service     string   `                json:"service"`
	ConfigFile  string   `                json:"config_file"    label:"Config"`
	Credentials []string `                json:"credentials"                   none:"none"`
	Ready       bool     `                json:"ready"`
	Next        string   `                json:"next,omitempty"`
}

// UninstallInput is whether to remove the config and the state too.
type UninstallInput struct {
	Purge bool `json:"purge" validate:"omitempty" doc:"Also remove the config file and /var/lib/osapi/controller, with the keys and the vault key."`
}

// UninstallOutput is each file that uninstall removed.
type UninstallOutput struct {
	_       struct{} `title:"Removed"`
	Removed []string `                json:"removed"`
}
