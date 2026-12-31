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
	"debug/buildinfo"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/tuf"
	"github.com/sigstore/sigstore/pkg/httpretry"
	"github.com/spf13/viper"
	"github.com/theupdateframework/go-tuf/v2/metadata/fetcher"
	"golang.org/x/crypto/ssh/agent"

	"github.com/osapi-io/osapi/internal/behavior/collectors"
	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/internal/cli/commands/cluster"
	"github.com/osapi-io/osapi/internal/sshexec"
	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
)

// sshTimeout bounds the connection to a host and its handshake.
const sshTimeout = 30 * time.Second

// maxDownload bounds a download of a binary of a release.
const maxDownload = 512 << 20

// download is the file at url, such as a binary of a release of osapi.
func download(
	ctx context.Context,
	url string,
) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Timeout: 10 * time.Minute}).Do(req)
	if err != nil {
		return nil, err
	}
	//nolint:errcheck // a close of a body that was read has nothing to tell
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}

	return io.ReadAll(io.LimitReader(resp.Body, maxDownload))
}

// rootTimeout bounds the read of the trusted root of Sigstore, with its
// retries.
const rootTimeout = 2 * time.Minute

// tufClient sends each request of a TUF client, whose API takes no ctx.
type tufClient func(*http.Request) (*http.Response, error)

// Do sends r.
func (c tufClient) Do(
	r *http.Request,
) (*http.Response, error) {
	return c(r)
}

// trustedRoot is the trusted root of Sigstore, which sigstore-go reads over
// TUF from url. It starts from the TUF root in this binary, and takes each
// later one that the root before it signed. It keeps no copy.
func trustedRoot(
	ctx context.Context,
	url string,
) (root.TrustedMaterial, error) {
	ctx, cancel := context.WithTimeout(ctx, rootTimeout)
	defer cancel()
	retry := httpretry.NewClient()
	f := fetcher.NewDefaultFetcher()
	f.SetHTTPClient(tufClient(func(r *http.Request) (*http.Response, error) {
		return retry.Do(r.WithContext(ctx))
	}))

	return root.FetchTrustedRootWithOptions(tuf.DefaultOptions().
		WithRepositoryBaseURL(url).WithDisableLocalCache().WithFetcher(f))
}

// clusterDeps are the Deps of osapi cluster apply: SSH to the hosts of the
// file, with the known_hosts of the user.
func clusterDeps() cluster.Deps {
	//nolint:errcheck // with no home, a path under ~/ reads from /, and its read fails with that path
	home, _ := os.UserHomeDir()

	file := func() string { return viper.GetString("osapiFile") }

	return cluster.Deps{
		FS:         appFs,
		File:       file,
		Audit:      cluster.Keep(appFs),
		Hostname:   os.Hostname,
		Migrations: migration.All,
		Home:       home,
		Dial: func(
			ctx context.Context,
			address string,
			user string,
			key []byte,
			ag agent.Agent,
			via ...sshexec.Hop,
		) (cluster.Shell, error) {
			return sshexec.Dial(ctx, address, user, key, ag,
				filepath.Join(home, ".ssh", "known_hosts"), sshTimeout, via...)
		},
		Agent: func() (agent.Agent, func() error) {
			return sshexec.Agent(os.Getenv("SSH_AUTH_SOCK"))
		},
		Binary:      os.Executable,
		Get:         download,
		TrustedRoot: trustedRoot,
		Version:     appVersion(),
		Extensions:  collectors.ExtensionNames,
		Platform:    runtime.GOOS + "/" + runtime.GOARCH,
		BuildInfo:   buildinfo.Read,
		Client: func(url string, token string, t http.RoundTripper) *client.Client {
			return client.New(url, token, client.WithHTTPTransport(t), clientTimeout())
		},
		Tracer:     startTracer,
		Controller: newClient,
		Live: func(title string) *cli.Live {
			return cli.NewLive(os.Stdout, title, jsonOutput)
		},
	}
}
