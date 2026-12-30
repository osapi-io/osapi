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

package sinkdsl

import "github.com/osapi-io/osapi/internal/audit/sink"

// sampleDoes is what the webhook type does.
const sampleDoes = "Posts each batch as one JSON document to an HTTPS URL, signed with HMAC-SHA256."

// The sample answers of the examples, which the docs page of each command
// shows as the CLI prints them.
var (
	sampleList = ListOutput{Items: []Summary{
		{
			Name: "otlp",
			Does: "Sends each entry as one OTLP log record, over HTTP or gRPC, to an OTLP log receiver or an OpenTelemetry Collector.",
		},
		{
			Name: "syslog",
			Does: "Sends each entry as one RFC 5424 message to a syslog server, over TCP or TLS.",
		},
		{Name: "webhook", Does: sampleDoes},
	}}

	sampleGet = GetOutput{
		Name: "webhook",
		Does: sampleDoes,
		Keys: []Key{
			{
				Name: "url", Type: "string", Required: true, Validate: "required,http_url",
				Doc: "The HTTPS URL that the webhook posts each batch to.",
			},
			{
				Name: "secret", Type: "string", Required: true, Validate: "required",
				Doc: "The reference, secret://<vault>/<key>, of the key of the HMAC-SHA256 " +
					"signature of each batch, which the header X-Osapi-Signature carries.",
			},
			{
				Name: "tls.enabled", Type: "bool", Default: false,
				Doc: "Connect with TLS. A URL that starts with https:// uses TLS without it.",
			},
		},
	}

	// sampleSpec is the first part of the spec that spec get prints.
	sampleSpec = SpecOutput{Kinds: sink.Spec.Sections()[:1]}

	sampleValidate = ValidateOutput{Types: 3, Valid: true}
)
