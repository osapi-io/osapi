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

package updatepackages

import (
	"context"
	"encoding/xml"
	"fmt"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// zypper reads the updates and refreshes the index with zypper, on SUSE.
type zypper struct {
	exec behavior.Exec
	fs   avfs.VFS
}

// zyppRaw is where zypper keeps the metadata it got from each repository.
const zyppRaw = "/var/cache/zypp/raw"

func newZypper(
	h behavior.Host,
) (Provider, error) {
	return &zypper{exec: h.Exec, fs: h.FS}, nil
}

// zypperUpdates is the XML of zypper --xmlout list-updates.
type zypperUpdates struct {
	Updates []struct {
		Kind       string `xml:"kind,attr"`
		Name       string `xml:"name,attr"`
		Edition    string `xml:"edition,attr"`
		EditionOld string `xml:"edition-old,attr"`
	} `xml:"update-status>update-list>update"`
}

// Updates runs zypper list-updates with XML output. It does not refresh
// (--no-refresh): the agent is not root, so zypper cannot refresh the
// index.
func (z *zypper) Updates(
	ctx context.Context,
) ([]Available, error) {
	out, err := z.exec.RunReadCmd(ctx, "zypper",
		[]string{"--non-interactive", "--no-refresh", "--xmlout", "list-updates"})
	if err != nil {
		return nil, fmt.Errorf("list the updates: %w", err)
	}
	var doc zypperUpdates
	if err := xml.Unmarshal(out, &doc); err != nil {
		return nil, fmt.Errorf("read the updates of zypper: %w", err)
	}
	updates := []Available{}
	for _, u := range doc.Updates {
		if u.Kind != "package" {
			continue
		}
		updates = append(updates, Available{
			Name:           u.Name,
			CurrentVersion: u.EditionOld,
			NewVersion:     u.Edition,
		})
	}

	return updates, nil
}

// Refresh runs zypper refresh. It got new data when a repomd.xml of the
// raw metadata changed.
func (z *zypper) Refresh(
	ctx context.Context,
) (bool, error) {
	return refresh(ctx, z.exec, z.fs, zyppRaw+"/*/repodata/repomd.xml",
		"zypper", "--non-interactive", "refresh")
}
