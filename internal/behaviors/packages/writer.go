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

package packages

import (
	"context"
	"errors"
	"fmt"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/validation"
)

// writer reads through gohai, and installs and removes with the package
// manager of the family: apt-get on the Debian family, zypper on SUSE, and
// dnf on Fedora and the RHEL family.
type writer struct {
	*reader
	exec host.Exec
	mgr  manager
}

// manager is how one package manager installs and removes a package.
type manager struct {
	// program is the package manager, which runs as root.
	program string
	// target is the package argument for name at version, such as
	// name=version for apt-get. version is never empty.
	target func(name string, version string) string
	// install and remove are the arguments for one package argument.
	install func(target string) []string
	remove  func(name string) []string
}

// lockTimeout makes apt-get wait for the lock of dpkg, which another apt run
// holds, such as unattended-upgrades or a refresh of the index from another
// job, before it fails: without it, apt-get fails at once with "Could not get
// lock".
const lockTimeout = "DPkg::Lock::Timeout=300"

// apt installs and removes with apt-get, which waits for the lock of dpkg
// and never asks. --allow-downgrades installs a version below the installed
// one, which apt-get refuses with -y otherwise: a create makes the version
// true. With no version, apt-get installs the newest, which is never lower.
var apt = manager{
	program: "apt-get",
	target:  func(name string, version string) string { return name + "=" + version },
	install: func(target string) []string {
		return []string{"install", "-y", "-o", lockTimeout, "--allow-downgrades", "--", target}
	},
	remove: func(name string) []string {
		return []string{"remove", "-y", "-o", lockTimeout, "--", name}
	},
}

// zypp installs and removes with zypper, which never asks. A version is
// the capability name=version. --oldpackage installs a version below the
// installed one, which zypper does not do otherwise.
var zypp = manager{
	program: "zypper",
	target:  func(name string, version string) string { return name + "=" + version },
	install: func(target string) []string {
		return []string{"--non-interactive", "install", "--oldpackage", "--", target}
	},
	remove: func(name string) []string {
		return []string{"--non-interactive", "remove", "--", name}
	},
}

// dnf installs and removes with dnf, which never asks with -y. A version is
// the spec name-version, in the form that rpm gives the installed version:
// [epoch:]version-release. dnf install of a version installs that version,
// also when it is below the installed one. dnf takes no -- after its command, so the
// argument shape, whose first character is never -, keeps it from being an
// option.
var dnf = manager{
	program: "dnf",
	target:  func(name string, version string) string { return name + "-" + version },
	install: func(target string) []string { return []string{"-y", "install", target} },
	remove:  func(name string) []string { return []string{"-y", "remove", name} },
}

func newDebian(
	h host.Host,
) (Provider, error) {
	return newWriter(h, apt), nil
}

func newZypper(
	h host.Host,
) (Provider, error) {
	return newWriter(h, zypp), nil
}

func newDNF(
	h host.Host,
) (Provider, error) {
	return newWriter(h, dnf), nil
}

func newWriter(
	h host.Host,
	mgr manager,
) *writer {
	return &writer{reader: &reader{src: h.Sources()}, exec: h.Exec, mgr: mgr}
}

// Install runs the package manager's install, unless the package is
// installed, at version when it is not empty.
func (w *writer) Install(
	ctx context.Context,
	name string,
	version string,
) (bool, error) {
	if version != "" &&
		(len(version) > 255 || !validation.PackageVersionPattern.MatchString(version)) {
		return false, fmt.Errorf("%q is not a valid package version", version)
	}
	if installed, err := w.installed(ctx, name, version); err != nil || installed {
		return false, err
	}
	target := name
	if version != "" {
		target = w.mgr.target(name, version)
	}
	if _, err := w.exec.RunPrivilegedCmd(ctx, w.mgr.program, w.mgr.install(target)); err != nil {
		return false, fmt.Errorf("install %s: %w", target, err)
	}

	return true, nil
}

// Remove runs the package manager's remove, unless the package is not
// installed.
func (w *writer) Remove(
	ctx context.Context,
	name string,
) (bool, error) {
	if installed, err := w.installed(ctx, name, ""); err != nil || !installed {
		return false, err
	}
	if _, err := w.exec.RunPrivilegedCmd(ctx, w.mgr.program, w.mgr.remove(name)); err != nil {
		return false, fmt.Errorf("remove %s: %w", name, err)
	}

	return true, nil
}

// installed reports whether gohai finds name installed, at version when
// it is not empty.
func (w *writer) installed(
	ctx context.Context,
	name string,
	version string,
) (bool, error) {
	p, err := w.Get(ctx, name)
	if errors.Is(err, behavior.ErrNotFound) {
		return false, nil
	}

	return err == nil && (version == "" || p.Version == version), err
}
