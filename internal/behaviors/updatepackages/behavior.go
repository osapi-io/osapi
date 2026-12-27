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

// Package updatepackages is the updates behavior: the updates that the
// package index has for the host.
//
//nolint:goconst // the example data of the definition
package updatepackages

import (
	"time"

	"github.com/osapi-io/osapi/internal/behaviors/packages"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// mirrorPublishes is why a refresh that changes nothing is not run on a live
// host.
const mirrorPublishes = "a mirror can publish new metadata between two refreshes, " +
	"and the second refresh then reports changed: true"

// Behavior is the updates the package index has for the host, under the
// packages: package updates. They are not facts about the host but what its
// repositories have, so the package manager reads them, not gohai: apt on the
// Debian family, zypper on SUSE, and dnf on Fedora and the RHEL family. Its
// permissions are the packages': package:read and package:write.
var Behavior = behavior.Register(behavior.Define(
	"updates", "The updates the package index has for the host",
	behavior.Title("Package updates"),
	// The time of the last update of the index of apt.
	behavior.ReadsFiles("/var/lib/apt/lists"),
	behavior.Node,
	behavior.Under(packages.Behavior),
	behavior.API,
	behavior.Area(types.AreaSoftware),
	behavior.CLI,
	behavior.Platform(behavior.PlatformDebian, newDebian),
	behavior.Platform(behavior.PlatformSUSE, newZypper),
	behavior.Platform(behavior.PlatformLinux, newDNF),
	behavior.RunsOnPlatform(behavior.PlatformDebian, "apt"),
	behavior.RunsOnPlatform(behavior.PlatformSUSE, "zypper"),
	behavior.RunsOnPlatform(behavior.PlatformLinux, "dnf"),
	behavior.Read("list", List).
		NotAFact("the updates are what the repositories of the package index have, not a fact of the host").
		Describe("List the packages the index has newer versions of").
		Explain("Lists each package with its installed version and the version the "+
			"index has: with apt list --upgradable on the Debian family, with zypper "+
			"list-updates on SUSE, and with dnf repoquery --upgrades on Fedora and the "+
			"RHEL family. It reads the index that the host has. Refresh the index first "+
			"for what the repositories have now.").
		Example("Two updates", ListInput{}, []Available{
			{Name: "curl", CurrentVersion: "8.5.0-2ubuntu10", NewVersion: "8.5.0-2ubuntu10.1"},
			{Name: "openssl", CurrentVersion: "3.0.13-0ubuntu3", NewVersion: "3.0.13-0ubuntu3.1"},
		},
			behavior.OnPlatform(behavior.PlatformDebian),
			behavior.Prints("apt list --upgradable", "Listing...\n"+
				"curl/noble-updates 8.5.0-2ubuntu10.1 amd64 [upgradable from: 8.5.0-2ubuntu10]\n"+
				"openssl/noble-updates 3.0.13-0ubuntu3.1 amd64 [upgradable from: 3.0.13-0ubuntu3]\n"),
		).
		Example("Two updates on SUSE", ListInput{}, []Available{
			{Name: "curl", CurrentVersion: "8.14.1-160000.9.1", NewVersion: "8.22.0-160000.1.1"},
			{
				Name:           "libcurl4",
				CurrentVersion: "8.14.1-160000.9.1",
				NewVersion:     "8.22.0-160000.1.1",
			},
		},
			behavior.OnPlatform(behavior.PlatformSUSE),
			behavior.Prints("zypper --non-interactive --no-refresh --xmlout list-updates",
				"<?xml version='1.0'?>\n<stream>\n<update-status version=\"0.6\">\n<update-list>\n"+
					`<update kind="package" name="curl" edition="8.22.0-160000.1.1" arch="aarch64" `+
					`edition-old="8.14.1-160000.9.1"><summary>A Tool for Transferring Data from URLs</summary></update>`+
					`<update kind="package" name="libcurl4" edition="8.22.0-160000.1.1" arch="aarch64" `+
					`edition-old="8.14.1-160000.9.1"><summary>Library for transferring data from URLs</summary></update>`+
					"\n</update-list>\n</update-status>\n</stream>\n"),
		).
		Example("Two updates on the RHEL family", ListInput{}, []Available{
			{
				Name:           "NetworkManager",
				CurrentVersion: "1:1.52.0-1.fc42",
				NewVersion:     "1:1.52.2-1.fc42",
			},
			{Name: "curl", CurrentVersion: "8.11.1-4.fc42", NewVersion: "8.11.1-6.fc42"},
		},
			behavior.OnPlatform(behavior.PlatformLinux),
			behavior.Prints(`dnf -q -C repoquery --upgrades --qf %{name} %{arch} %{evr}\n`,
				"NetworkManager aarch64 1:1.52.2-1.fc42\ncurl aarch64 8.11.1-6.fc42\n"),
			behavior.Prints(`dnf -q -C repoquery --installed --qf %{name} %{arch} %{evr}\n`,
				"NetworkManager aarch64 1:1.52.0-1.fc42\nbash aarch64 5.2.37-1.fc42\n"+
					"curl aarch64 8.11.1-4.fc42\n"),
		),
	behavior.Write("update", Update).AdminOnly().
		ReadsNothing("it refreshes the package index, whose updates are what the repositories have: no value of the example is in the read").
		RootCall(behavior.RootOnPlatform(behavior.PlatformDebian, "apt-get", "update").RootEquivalent().
			Writes("/var/lib/apt/*", "/var/cache/apt/*", "/var/log/apt/*").
			// apt-get changes to the user _apt to download the index.
			Needs("CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_FOWNER", "CAP_SETUID", "CAP_SETGID").
			// A slow mirror can take more than the default 5 minutes.
			MaxRuntime(30*time.Minute)).
		RootCall(behavior.RootOnPlatform(behavior.PlatformSUSE, "zypper", "--non-interactive", "refresh").
			RootEquivalent().
			// zypper locks with /run/zypp.pid, and logs to /var/log/zypper.log.
			Writes("/var/cache/zypp/*", "/var/lib/zypp/*", "/var/log/zypper.log", "/run/zypp.pid").
			Needs("CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_FOWNER").
			MaxRuntime(30*time.Minute).
			// zypper changes to the SELinux domain rpm_t.
			Relaxes(behavior.NoNewPrivileges)).
		RootCall(behavior.RootOnPlatform(behavior.PlatformLinux, "dnf", "makecache", "--refresh").
			RootEquivalent().
			// dnf5 logs to /var/log/dnf5.log, and turns it over to dnf5.log.1.
			Writes("/var/cache/libdnf5/*", "/var/lib/dnf/*", "/var/log/dnf5.log*").
			Needs("CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_FOWNER").
			MaxRuntime(30*time.Minute).
			// dnf changes to the SELinux domain rpm_t, which NoNewPrivileges=yes
			// stops: systemd then cannot run /usr/bin/dnf at all.
			Relaxes(behavior.NoNewPrivileges)).
		Describe("Refresh the package index").
		Explain("Gets the index again: with apt-get update on the Debian family, with "+
			"zypper refresh on SUSE, and with dnf makecache --refresh on Fedora and the "+
			"RHEL family. It reports changed: true when the metadata of a repository "+
			"changed: a Release file under /var/lib/apt/lists, or a repomd.xml under "+
			"/var/cache/zypp/raw or /var/cache/libdnf5. It reports changed: false when "+
			"each repository was unchanged. zypper and dnf do not wait for a lock that "+
			"another process holds: the refresh then fails at once, and says that the "+
			"package manager is busy.").
		// A refresh that gets new data is in the provider tests: what the
		// mirrors have is not an example. For the same reason, no example
		// runs on a live host, where a mirror can publish at any time.
		Example("The repositories are unchanged since the last refresh", UpdateInput{}, Result{},
			behavior.OnPlatform(behavior.PlatformDebian),
			behavior.After(UpdateInput{}),
			behavior.Prints("apt-get update", "Hit:1 http://archive.ubuntu.com/ubuntu noble-updates InRelease\n"),
			behavior.NotLive(mirrorPublishes),
		).
		Example("The repositories are unchanged on SUSE", UpdateInput{}, Result{},
			behavior.OnPlatform(behavior.PlatformSUSE),
			behavior.After(UpdateInput{}),
			behavior.Prints("zypper --non-interactive refresh",
				"Repository 'repo-oss' is up to date.\nAll repositories have been refreshed.\n"),
			behavior.NotLive(mirrorPublishes),
		).
		Example("The repositories are unchanged on the RHEL family", UpdateInput{}, Result{},
			behavior.OnPlatform(behavior.PlatformLinux),
			behavior.After(UpdateInput{}),
			behavior.Prints("dnf makecache --refresh", "Metadata cache created.\n"),
			behavior.NotLive(mirrorPublishes),
		).
		Fails("Another process holds the lock of zypper", UpdateInput{}, "zypper is busy",
			behavior.OnPlatform(behavior.PlatformSUSE),
			behavior.Exits("zypper --non-interactive refresh", 7),
			behavior.NotLive("no other process holds the lock on the runner")),
))
