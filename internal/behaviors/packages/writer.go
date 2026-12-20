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
	"slices"
	"strings"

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

// The commands of a package manager that install and remove a package,
// which apt-get, zypper and dnf name the same.
const (
	cmdInstall = "install"
	cmdRemove  = "remove"
)

// zypperNoAsk makes zypper never ask.
const zypperNoAsk = "--non-interactive"

// apt installs and removes with apt-get, which waits for the lock of dpkg
// and never asks. --allow-downgrades installs a version below the installed
// one, which apt-get refuses with -y otherwise: a create makes the version
// true. With no version, apt-get installs the newest, which is never lower.
var apt = manager{
	program: "apt-get",
	target:  func(name string, version string) string { return name + "=" + version },
	install: func(target string) []string {
		return []string{cmdInstall, "-y", "-o", lockTimeout, "--allow-downgrades", "--", target}
	},
	remove: func(name string) []string {
		return []string{cmdRemove, "-y", "-o", lockTimeout, "--", name}
	},
}

// zypp installs and removes with zypper, which never asks. A version is
// name=version. --oldpackage installs a version below the installed one,
// which zypper does not do otherwise. --name takes the argument as the name
// of a package: without it, zypper installs by capability, and a name that a
// package of another name provides installs that package.
var zypp = manager{
	program: "zypper",
	target:  func(name string, version string) string { return name + "=" + version },
	install: func(target string) []string {
		return []string{zypperNoAsk, cmdInstall, "--oldpackage", "--name", "--", target}
	},
	remove: func(name string) []string {
		return []string{zypperNoAsk, cmdRemove, "--", name}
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
	install: func(target string) []string { return []string{"-y", cmdInstall, target} },
	remove:  func(name string) []string { return []string{"-y", cmdRemove, name} },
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
// installed, at version when it is not empty. The package that it installs
// has the name name: a package manager that installs a package of another
// name, which provides name, fails with an error that names both.
func (w *writer) Install(
	ctx context.Context,
	name string,
	version string,
) (bool, error) {
	if version != "" &&
		(len(version) > 255 || !validation.PackageVersionPattern.MatchString(version)) {
		return false, fmt.Errorf("%q is not a valid package version", version)
	}
	if err := check(name); err != nil {
		return false, err
	}
	before, err := w.List(ctx)
	if err != nil {
		return false, err
	}
	if has(before, name, version) {
		return false, nil
	}
	target := name
	if version != "" {
		target = w.mgr.target(name, version)
	}
	if err := RunManager(ctx, w.exec, w.mgr.program, w.mgr.install(target)); err != nil {
		return false, fmt.Errorf("install %s: %w", target, err)
	}
	after, err := w.List(ctx)
	if err != nil {
		return true, fmt.Errorf("read the packages after the install of %s: %w", target, err)
	}
	if !has(after, unqualified(name), "") {
		return true, fmt.Errorf("%s installed %s, not the package %q: name the package itself",
			w.mgr.program, added(before, after), name)
	}

	return true, nil
}

// Remove runs the package manager's remove, unless the package is not
// installed.
func (w *writer) Remove(
	ctx context.Context,
	name string,
) (bool, error) {
	if installed, err := w.installed(ctx, name); err != nil || !installed {
		return false, err
	}
	if err := RunManager(ctx, w.exec, w.mgr.program, w.mgr.remove(name)); err != nil {
		return false, fmt.Errorf("remove %s: %w", name, err)
	}

	return true, nil
}

// kept are the packages that Remove does not take: the host needs each one
// to start its services or to set up its network, so a host without it is out
// of reach of osapi.
var kept = []string{"NetworkManager", "netplan.io", "network-manager", "systemd"}

// removable reports whether name, with or without an architecture, is not
// one of kept.
func removable(
	name string,
) bool {
	return !slices.Contains(kept, unqualified(name))
}

// installed reports whether gohai finds name installed.
func (w *writer) installed(
	ctx context.Context,
	name string,
) (bool, error) {
	_, err := w.Get(ctx, name)
	if errors.Is(err, behavior.ErrNotFound) {
		return false, nil
	}

	return err == nil, err
}

// has reports whether list has the package name, at version when it is not
// empty.
func has(
	list []Installed,
	name string,
	version string,
) bool {
	return slices.ContainsFunc(list, func(p Installed) bool {
		return p.Name == name && (version == "" || p.Version == version)
	})
}

// The architectures of an rpm package for x86 and ARM, in 64 bits.
const (
	archX86 = "x86_64"
	archARM = "aarch64"
)

// arches are the architectures that a package name can end with: name:arch
// for apt-get and name.arch for dnf and zypper.
var arches = []string{
	"amd64", "arm64", "armhf", "i386", archX86, archARM, "i686", "noarch", "ppc64le",
	"s390x",
}

// unqualified is name with no architecture suffix, as the package list
// names the package: libc6 for libc6:i386, and tree for tree.x86_64.
func unqualified(
	name string,
) string {
	for _, a := range arches {
		for _, sep := range []string{":", "."} {
			if base, ok := strings.CutSuffix(name, sep+a); ok && base != "" {
				return base
			}
		}
	}

	return name
}

// added is the names of the packages in after that are not in before, or
// "no package" when there is none.
func added(
	before []Installed,
	after []Installed,
) string {
	var names []string
	for _, p := range after {
		if !has(before, p.Name, "") {
			names = append(names, p.Name)
		}
	}
	if len(names) == 0 {
		return "no package"
	}

	return strings.Join(names, ", ")
}
