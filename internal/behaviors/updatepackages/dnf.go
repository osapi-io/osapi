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
	"fmt"
	"strings"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// dnf reads the updates and refreshes the index with dnf, on Fedora and
// the RHEL family.
type dnf struct {
	exec behavior.Exec
	fs   avfs.VFS
}

// dnfCache is where dnf keeps the index it got from each repository.
const dnfCache = "/var/cache/libdnf5"

// dnfFormat is the query format of each package: its name, its
// architecture and its epoch:version-release. dnf reads the \n.
const dnfFormat = `%{name} %{arch} %{evr}\n`

func newDNF(
	h behavior.Host,
) (Provider, error) {
	return &dnf{exec: h.Exec, fs: h.FS}, nil
}

// Updates runs dnf repoquery for the upgrades and for the installed
// packages, and gives each upgrade the version that is installed. It reads
// the cache of the system only (-C): the agent is not root, so dnf cannot
// refresh that cache, and an index of its own would be a download on each
// read.
func (d *dnf) Updates(
	ctx context.Context,
) ([]Available, error) {
	upgrades, err := d.query(ctx, "--upgrades")
	if err != nil {
		return nil, fmt.Errorf("list the updates: %w", err)
	}
	installed, err := d.query(ctx, "--installed")
	if err != nil {
		return nil, fmt.Errorf("list the installed packages: %w", err)
	}
	current := map[string]string{}
	for _, p := range installed {
		current[p.key()] = p.evr
	}
	updates := []Available{}
	for _, p := range upgrades {
		updates = append(updates, Available{
			Name:           p.name,
			CurrentVersion: current[p.key()],
			NewVersion:     p.evr,
		})
	}

	return updates, nil
}

// Refresh runs dnf makecache --refresh, which gets the metadata of each
// repository again even when it has not expired. It got new data when a
// repomd.xml of the cache changed.
func (d *dnf) Refresh(
	ctx context.Context,
) (bool, error) {
	return refresh(ctx, d.exec, d.fs, dnfCache+"/*/repodata/repomd.xml",
		"dnf", "makecache", "--refresh")
}

// rpm is one package as dnfFormat prints it.
type rpm struct {
	name string
	arch string
	evr  string
}

// key is the package's name and architecture: a host can have a package
// for two architectures, each with its own update.
func (p rpm) key() string {
	return p.name + "." + p.arch
}

// query runs dnf -q -C repoquery with which, such as --upgrades, and reads
// a package from each line.
func (d *dnf) query(
	ctx context.Context,
	which string,
) ([]rpm, error) {
	out, err := d.exec.RunReadCmd(ctx, "dnf",
		[]string{"-q", "-C", "repoquery", which, "--qf", dnfFormat})
	if err != nil {
		return nil, err
	}
	var pkgs []rpm
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 {
			continue
		}
		pkgs = append(pkgs, rpm{name: fields[0], arch: fields[1], evr: fields[2]})
	}

	return pkgs, nil
}
