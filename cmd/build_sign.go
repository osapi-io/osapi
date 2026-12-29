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
	"context"
	"fmt"

	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// signBuild asks the controller of the config of the CLI to sign the build
// with the SHA-256 sum and the modules that osapi xbuild built in, with the
// declared powers of each extension: osapi xbuild --sign. It reads the URL,
// the token and the TLS of controller.client, as osapi client does.
func signBuild(
	ctx context.Context,
	sum string,
	modules []types.BuildModule,
	parts []types.ExtensionPart,
) (types.BuildSignature, error) {
	if err := resolveReferences(ctx, "controller.client"); err != nil {
		return types.BuildSignature{}, fmt.Errorf("resolve the bearer token: %w", err)
	}
	base, err := cli.TLSTransport(appConfig.Controller.Client.TLS)
	if err != nil {
		return types.BuildSignature{}, fmt.Errorf("read controller.client.tls: %w", err)
	}
	c := client.New(
		appConfig.Controller.Client.URL,
		appConfig.Controller.Client.Security.BearerToken,
		client.WithLogger(logger),
		client.WithHTTPTransport(cli.TraceTransport{Base: base}),
		clientTimeout(),
	)
	resp, err := c.Build.Sign(ctx, client.BuildSignInput{
		SHA256: sum, Extensions: modules, Parts: parts,
	})
	if err != nil {
		return types.BuildSignature{}, err
	}

	return resp.Data, nil
}
