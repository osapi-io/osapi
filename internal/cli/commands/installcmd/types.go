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

package installcmd

import (
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/secret"
)

// InstallInput is what osapi install puts on the host.
type InstallInput struct {
	Agent             bool              `json:"agent"               validate:"omitempty"                                                                                                   doc:"Install only the agent, which joins the controller of --join."`
	Join              secret.Value      `json:"join"                validate:"excluded_without=Agent,max=8192"                                                                             doc:"The NATS join string (nats:// or tls://) that osapi controller join token create printed, with --agent. The install refuses an osapi:// join string. Give - to read it from standard input."`
	NATS              bool              `json:"nats"                validate:"excluded_with=Agent Controller"                                                                              doc:"Install only NATS, for a controller on another host."`
	Controller        bool              `json:"controller"          validate:"excluded_with=Agent"                                                                                         doc:"Install only the controller and the agent of its host, with NATS on another host."`
	URL               string            `json:"url"                 validate:"required_without_all=Agent NATS,excluded_with=Agent NATS,omitempty,http_url"                                 doc:"Where a person reaches the controller, such as https://ops.example.com: its API and its UI. Required without --agent and --nats."`
	NATSURL           string            `json:"nats_url"            validate:"required_with=NATS Controller,excluded_without_all=NATS Controller,omitempty,url,startswith=tls://,max=2048" doc:"Where each host reaches NATS, with --nats or --controller: the address of the host of NATS, such as tls://192.0.2.10:4222."`
	NATSAuth          secret.Value      `json:"nats_auth"           validate:"required_with=Controller,excluded_without=Controller,omitempty,max=65536,nats_files"                         doc:"The files that the controller takes from the host of NATS, with --controller: a JSON object of each file name and its content. The names are controller.creds and the other files of nats-auth that the controller uses, and nats.crt, the certificate of NATS. Give - to read it from standard input."`
	Privileged        []string          `json:"privileged"          validate:"omitempty,dive,max=64,behavior_name"                                                                         doc:"The behaviors that the root broker runs work for, as osapi agent privileged enable does. Empty keeps the enabled list."`
	Labels            map[string]string `json:"labels"              validate:"omitempty,max=5"                                                                                             doc:"Labels of the host, as key=value, at most five, beside the labels of the join token."`
	Tracing           string            `json:"tracing"             validate:"omitempty,max=255,no_linebreak"                                                                              doc:"The OTLP endpoint, host:port, that NATS, the controller and the agent send their traces to, such as collector.example.com:4317. The install writes it in a new config of NATS and of the controller, and sets it in the config of the agent, also one that the host has."`
	TracingTLS        bool              `json:"tracing_tls"         validate:"omitempty"                                                                                                   doc:"Send the traces with TLS, as telemetry.tracing.tls.enabled of the config of each component."`
	TracingServerName string            `json:"tracing_server_name" validate:"omitempty,max=255,no_linebreak"                                                                              doc:"The name to check the certificate of the collector against, when it is not the host of --tracing: telemetry.tracing.tls.server_name."`
	TracingCAFile     string            `json:"tracing_ca_file"     validate:"omitempty,startswith=/,max=4096,no_linebreak"                                                                doc:"A PEM certificate on this host to trust for the collector, besides the roots of the system: telemetry.tracing.tls.ca_file."`
	TLSCredentials    []string          `json:"tls_credentials"     validate:"omitempty,dive,oneof=api nats"                                                                               doc:"The servers, api and nats, whose certificate and key the unit of each component loads as the credentials name.crt and name.key, with LoadCredential= in a drop-in that the host has. The install names them in the TLS of the config of NATS and of the controller, also of one that the host has, in place of a self-signed certificate. With nats on the host of the controller, the controller connects to NATS at the host of --url, which the certificate names."`
	Restart           bool              `json:"restart"             validate:"omitempty"                                                                                                   doc:"Restart each component, also when nothing changed."`
	AllowUnsigned     bool              `json:"allow_unsigned"      validate:"omitempty"                                                                                                   doc:"Put this binary in place of the osapi of the host when it is not a release whose attestation verifies, and has no signature of the fleet beside it: a development build."`
	DryRun            bool              `json:"dry_run"             validate:"omitempty"                                                                                                   doc:"Print each step that the install would change, and change nothing."`
}

// InstallOutput is each step of the install, and what to do next.
type InstallOutput struct {
	_         struct{}       `title:"Install"`
	Changed   bool           `                json:"changed"`
	Restarted []string       `                json:"restarted" none:"none"`
	Steps     []install.Step `                json:"steps"`
	// Limits are the resource limits of the units, as the install read them
	// back after the restart.
	Limits []install.Limit `json:"limits"`
	// Migrations are the migrations of the build on this host: what each
	// pending one would change with --dry-run, and what each run did.
	Migrations []install.Migration `json:"migrations"     none:"none"`
	UI         string              `json:"ui,omitempty"               label:"UI"`
	Next       string              `json:"next,omitempty"`
}

// UninstallInput is whether to remove the configs and the state too.
type UninstallInput struct {
	Purge bool `json:"purge" validate:"omitempty" doc:"Also remove the configs and the state of each component."`
}

// UninstallOutput is each step of the uninstall.
type UninstallOutput struct {
	_       struct{}       `title:"Uninstall"`
	Changed bool           `                  json:"changed"`
	Steps   []install.Step `                  json:"steps"`
}
