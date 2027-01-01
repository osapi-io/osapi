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

package xbuildcmd

import (
	"archive/tar"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	iofs "io/fs"
	"path/filepath"
	"strings"

	"github.com/avfs/avfs"
	"github.com/osapi-io/gohai/pkg/gohai/xbuild"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/checkout"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// releases is where the files of each release of osapi are.
const releases = "https://github.com/osapi-io/osapi/releases/download/"

// checksumsFile is the file of a release with the SHA-256 of each asset.
const checksumsFile = "checksums.txt"

// uiDir is the build of the UI in the osapi module, which ui/embed.go
// embeds. git does not have it, so the module that go get fetches does not.
const uiDir = "ui/dist"

// program is the osapi that a build builds from, and its UI.
type program struct {
	// from is where the UI is from, or "" for a binary with no UI.
	from string
	// version is the release version that the binary reports, which the
	// runner sets with -X, or "" for none.
	version string
	// next is the step that gets the UI, for a checkout with no ui/dist.
	next string
}

// withUI gives the build of o the UI of osapi. A --with of osapi with a
// directory is a checkout, and the binary embeds its ui/dist as it is. Else
// the binary builds from a release: the version of a --with of osapi, or of
// this osapi. The module cache is read-only, and a build overlay cannot
// change a file under GOMODCACHE. Thus withUI copies the module of the
// release into work, puts the UI asset of the release in its ui/dist, and
// points the --with of osapi at the copy. A version that is not a release,
// such as a branch, has no UI asset, and builds with no UI.
func withUI(
	ctx context.Context,
	d Deps,
	r runner,
	o *xbuild.Options,
	work func() (string, error),
) (program, error) {
	at := -1
	for i, w := range o.With {
		if w.Package == o.Module {
			at = i
		}
	}
	query := o.Version
	if at >= 0 {
		if dir := o.With[at].Dir; dir != "" {
			dir, err := d.FS.Abs(dir)
			if err != nil {
				return program{}, fmt.Errorf("the directory of %s: %w", o.Module, err)
			}
			if _, err := d.FS.Stat(d.FS.Join(dir, uiDir, "index.html")); err != nil {
				return program{next: "run just react-build in " + dir +
					", then this xbuild again, for a binary with the UI"}, nil
			}

			return program{from: "the checkout " + dir}, nil
		}
		query = cmp.Or(o.With[at].Version, "latest")
	}
	if query == "" {
		// The builder refuses a development build of osapi.
		return program{}, nil
	}
	dir, err := work()
	if err != nil {
		return program{}, err
	}
	out, err := r.Execute(ctx, "go", "-C", dir, "mod", "download", "-json",
		o.Module+"@"+query)
	if err != nil {
		return program{}, fmt.Errorf("download %s@%s: %w", o.Module, query, err)
	}
	var mod struct{ Version, Dir string }
	if err := json.Unmarshal(out, &mod); err != nil {
		return program{}, fmt.Errorf("read go mod download of %s@%s: %w", o.Module, query, err)
	}
	version := xbuild.Version(mod.Version)
	if version == "" {
		return program{}, nil
	}
	data, err := asset(ctx, d, version)
	if err != nil {
		return program{}, err
	}
	copied := d.FS.Join(dir, "osapi")
	if err := copyTree(d.FS, mod.Dir, copied); err != nil {
		return program{}, fmt.Errorf("copy the module of osapi %s: %w", version, err)
	}
	if err := unpack(d.FS, data, copied); err != nil {
		return program{}, err
	}
	w := xbuild.With{Package: checkout.Module, Dir: copied}
	if at >= 0 {
		o.With[at] = w
	} else {
		o.With = append(o.With, w)
	}

	return program{from: "the release " + version, version: version}, nil
}

// asset is the UI asset of the release version, which must have the SHA-256
// that checksums.txt of the release gives for its name. checksums.txt must
// have an attestation of the release workflow, as apply requires of a
// release, so the UI that the controller serves comes from that workflow.
func asset(
	ctx context.Context,
	d Deps,
	version string,
) ([]byte, error) {
	name := "osapi_" + strings.TrimPrefix(version, "v") + "_ui.tar.gz"
	sums, err := get(ctx, d, releases+version+"/"+checksumsFile)
	if err != nil {
		return nil, fmt.Errorf("download %s of the release %s: %w", checksumsFile, version, err)
	}
	if err := d.Verify(ctx, version, checksumsFile, sums); err != nil {
		return nil, fmt.Errorf("the attestation of %s does not pass, so xbuild does not "+
			"trust the UI of the release: %w", checksumsFile, err)
	}
	want := ""
	for line := range strings.SplitSeq(string(sums), "\n") {
		if sum, file, ok := strings.Cut(strings.TrimSpace(line), "  "); ok && file == name {
			want = sum
		}
	}
	if want == "" {
		return nil, fmt.Errorf("%s of the release %s has no %s", checksumsFile, version, name)
	}
	data, err := get(ctx, d, releases+version+"/"+name)
	if err != nil {
		return nil, fmt.Errorf("download %s of the release %s: %w", name, version, err)
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != want {
		return nil, fmt.Errorf("%s does not have the SHA-256 of %s of the release %s",
			name, checksumsFile, version)
	}

	return data, nil
}

// get downloads url. Its span xbuild.download has the URL and the size.
func get(
	ctx context.Context,
	d Deps,
	url string,
) (data []byte, err error) {
	ctx, span := opspan.Tracer(ctx, tracerName).Start(ctx, "xbuild.download",
		trace.WithAttributes(
			attribute.String("osapi.url", url),
		),
	)
	defer span.End()
	defer func() {
		span.SetAttributes(attribute.Int("osapi.size", len(data)))
		err = opspan.Status(span, err)
	}()

	return d.Get(ctx, url)
}

// copyTree copies the directory src to dst, with each file writable: the
// module cache has them read-only.
func copyTree(
	vfs avfs.VFS,
	src string,
	dst string,
) error {
	return vfs.WalkDir(src, func(path string, e iofs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		to := vfs.Join(dst, rel)
		if e.IsDir() {
			return vfs.MkdirAll(to, 0o755)
		}
		data, err := vfs.ReadFile(path)
		if err != nil {
			return err
		}

		return vfs.WriteFile(to, data, 0o644)
	})
}

// unpack writes each file of ui/dist in the UI asset data into ui/dist of
// the module in dir. The asset must have ui/dist/index.html, and no file
// outside ui/dist.
func unpack(
	vfs avfs.VFS,
	data []byte,
	dir string,
) error {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("read the UI asset: %w", err)
	}
	tr := tar.NewReader(zr)
	index := false
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read the UI asset: %w", err)
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		rel, ok := strings.CutPrefix(h.Name, uiDir+"/")
		if !ok || !filepath.IsLocal(rel) {
			return fmt.Errorf("the UI asset has %s, which is not in %s", h.Name, uiDir)
		}
		index = index || rel == "index.html"
		body, err := io.ReadAll(tr)
		if err != nil {
			return fmt.Errorf("read %s of the UI asset: %w", h.Name, err)
		}
		path := vfs.Join(dir, uiDir, rel)
		if err := vfs.MkdirAll(vfs.Dir(path), 0o755); err != nil {
			return err
		}
		if err := vfs.WriteFile(path, body, 0o644); err != nil {
			return err
		}
	}
	if !index {
		return fmt.Errorf("the UI asset has no %s/index.html", uiDir)
	}

	return nil
}
