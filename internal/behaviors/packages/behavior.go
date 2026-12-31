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

// Package packages is the package behavior: the packages installed on the
// host.
package packages

import (
	"strings"
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

const (
	exCurl    = "curl"
	exRpm     = "rpm"
	exTree    = "tree"
	exOption  = "-oAPT::Get=x"
	exVersion = "2.2.1-1.fc42"
)

// The queries gohai runs for the installed packages, as the fake host sees
// each command line.
const (
	dpkg = `dpkg-query -W -f=${Package}\t${Version}\t${Architecture}\t${db:Status-Status}\t${binary:Summary}\t${Installed-Size}\n`
	rpm  = `rpm -qa --qf %{NAME}\t%|EPOCH?{%{EPOCH}:}:{}|%{VERSION}-%{RELEASE}\t%{ARCH}\t%{SUMMARY}\t%{SIZE}\n`
)

// curl is the package of the examples.
var curl = Installed{
	Name: exCurl, Version: "8.5.0-2ubuntu10", Architecture: "amd64", Manager: "dpkg",
	Description: "command line tool for transferring data with URL syntax", Size: 512000,
}

// tree is dpkg-query's line for tree, the package the write examples
// install and remove.
const tree = "tree\t2.1.1-2\tamd64\tinstalled\tdisplays an indented directory tree\t100\n"

// treeRPM is rpm's line for tree, on Fedora and SUSE.
const treeRPM = "tree\t2.2.1-1.fc42\taarch64\tFile system tree viewer\t100\n"

// installed is dpkg-query's line for curl.
const installed = "curl\t8.5.0-2ubuntu10\tamd64\tinstalled\tcommand line tool for transferring data with URL syntax\t500\n"

// packageCaps are the capabilities that the package manager and the
// scripts of a package need as root: to set the owner, the mode and the
// file capabilities of each file that it installs, to stop a process, and
// to change to another user, such as _apt, which downloads each package
// for apt-get, or the user that the script of a package makes.
var packageCaps = []string{
	"CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_FOWNER", "CAP_FSETID", "CAP_SETFCAP", "CAP_KILL",
	"CAP_SETUID", "CAP_SETGID",
}

// packageArg is the package argument of the package manager: a name,
// name=version for apt-get and zypper, or name-version for dnf, as
// validation.PackageNamePattern and PackageVersionPattern take them. Its
// first character is never -, so it is never an option, also for dnf,
// which takes no --.
var packageArg = behavior.Arg(
	behavior.Class("[a-zA-Z0-9]", 1),
	behavior.Class("[a-zA-Z0-9.+_:~=-]", 0, 510),
)

// aptGet is the call of apt-get with the command, install or remove, and
// its options, for one package: apt-get waits for the lock of dpkg, and
// never asks. It runs at most 30 minutes, for a slow mirror and the scripts
// of a package.
func aptGet(
	command string,
	opts ...any,
) *behavior.RootCall {
	args := append([]any{command, "-y", "-o", "DPkg::Lock::Timeout=300"}, opts...)

	return behavior.RootOnPlatform(behavior.PlatformDebian, "apt-get",
		append(args, "--", packageArg)...).
		RootEquivalent().Needs(packageCaps...).MaxRuntime(30 * time.Minute)
}

// zypper is the call of zypper with the command, install or remove, and its
// options, for one package on SUSE. It never asks.
func zypper(
	command string,
	opts ...any,
) *behavior.RootCall {
	args := append([]any{zypperNoAsk, command}, opts...)

	return behavior.RootOnPlatform(behavior.PlatformSUSE, "zypper",
		append(args, "--", packageArg)...).
		RootEquivalent().Needs(packageCaps...).MaxRuntime(30 * time.Minute).
		// zypper runs rpm, which changes to the SELinux domain rpm_t.
		Relaxes(behavior.NoNewPrivileges)
}

// dnfCall is the call of dnf with the command, install or remove, for one
// package on Fedora and the RHEL family. It never asks with -y.
func dnfCall(
	command string,
) *behavior.RootCall {
	return behavior.RootOnPlatform(behavior.PlatformLinux, "dnf", "-y", command, packageArg).
		RootEquivalent().Needs(packageCaps...).MaxRuntime(30 * time.Minute).
		// dnf changes to the SELinux domain rpm_t, which NoNewPrivileges=yes
		// stops: systemd then cannot run /usr/bin/dnf at all.
		Relaxes(behavior.NoNewPrivileges)
}

// Behavior is the packages installed on the host. gohai reads them on every
// platform. apt-get installs and removes them on the Debian family, zypper on
// SUSE, and dnf on Fedora and the RHEL family.
var Behavior = behavior.Register(behavior.Define(
	"package", "The packages installed on the host",
	behavior.Node,
	behavior.API,
	behavior.Area(types.AreaSoftware),
	behavior.CLI,
	behavior.Platform(behavior.PlatformDebian, newDebian),
	behavior.Platform(behavior.PlatformSUSE, newZypper),
	behavior.Platform(behavior.PlatformLinux, newDNF),
	// The package manager and the scripts of a package write each file of
	// the host.
	behavior.Relaxes(behavior.ProtectSystem),
	behavior.RunsOnPlatform(behavior.PlatformDebian, "dpkg-query"),
	behavior.RunsIfPresent(exRpm),
	behavior.Validator("removable_package", removable,
		func(t behavior.Target) {
			t.Describe("osapi does not remove a package that the host needs for its services or " +
				"its network: " + strings.Join(kept, ", ") + ".")
		},
		"is a package that the host needs for its services or its network, "+
			"so osapi does not remove it"),
	behavior.Read("list", List).
		Describe("List the packages installed on the host").
		Explain("Lists each installed package with its version: dpkg on the Debian "+
			"family, and rpm on the other Linux families. A read in part keeps each "+
			"package that it read and gives each the parts that failed as warnings; a "+
			"read with no package fails.").
		Example("A Debian host", ListInput{}, []Installed{curl},
			behavior.OnPlatform(behavior.PlatformDebian),
			behavior.Prints(dpkg, installed+"tree\t2.1.1-2\tamd64\tdeinstall\tdisplays an indented directory tree\t100\n"),
		).
		Example("A Fedora host", ListInput{}, []Installed{{
			Name: exCurl, Version: "8.6.0-7.fc40", Architecture: archX86, Manager: exRpm,
			Description: "A utility for getting files from remote servers", Size: 790000,
		}},
			behavior.OnPlatform(behavior.PlatformLinux),
			behavior.Prints(rpm, "curl\t8.6.0-7.fc40\tx86_64\tA utility for getting files from remote servers\t790000\n"),
		).
		Example("A SUSE host", ListInput{}, []Installed{{
			Name: exCurl, Version: "8.14.1-160000.9.1", Architecture: archARM, Manager: exRpm,
			Description: "A Tool for Transferring Data from URLs", Size: 450000,
		}},
			behavior.OnPlatform(behavior.PlatformSUSE),
			behavior.Prints(rpm, "curl\t8.14.1-160000.9.1\taarch64\tA Tool for Transferring Data from URLs\t450000\n"),
		),
	behavior.Read("get", Get).Key("name").
		Describe("Get one installed package").
		Explain("Reads one package from the same list. A package that is not "+
			"installed is not found.").
		Example("An installed package", GetInput{Name: exCurl}, curl,
			behavior.OnPlatform(behavior.PlatformDebian),
			behavior.Prints(dpkg, installed),
		).
		Example("An installed RPM", GetInput{Name: exCurl},
			Installed{
				Name:         exCurl,
				Version:      "8.6.0-7.fc40",
				Architecture: archX86,
				Manager:      exRpm,
			},
			behavior.OnPlatform(behavior.PlatformLinux),
			behavior.Prints(rpm, "curl\t8.6.0-7.fc40\tx86_64\n"),
		).
		Example("An installed RPM on SUSE", GetInput{Name: exCurl},
			Installed{
				Name:         exCurl,
				Version:      "8.14.1-160000.9.1",
				Architecture: archARM,
				Manager:      exRpm,
			},
			behavior.OnPlatform(behavior.PlatformSUSE),
			behavior.Prints(rpm, "curl\t8.14.1-160000.9.1\taarch64\n"),
		).
		Fails("A package that is not installed", GetInput{Name: exTree}, "not found",
			behavior.NotLive("the suite installs tree on a live host, for the package examples")).
		Fails("A name that is an option", GetInput{Name: exOption}, "not a valid package name").
		Fails("A name longer than 255 characters",
			GetInput{Name: strings.Repeat("a", 256)}, "not a valid package name"),
	behavior.Write("create", Create).AdminOnly().
		RootCall(aptGet(cmdInstall, "--allow-downgrades")).
		RootCall(zypper(cmdInstall, "--oldpackage", "--name")).
		RootCall(dnfCall(cmdInstall)).
		Describe("Install a package").
		Explain("Installs the package, at the version when one is given: with apt-get "+
			"install on the Debian family, zypper install on SUSE, and dnf install on "+
			"Fedora and the RHEL family. The version is the one that list gives, such as "+
			"2.2.1-1.fc42, and a version below the installed one installs too. A package that is installed, at that version when one is "+
			"given, does not change and reports changed: false. The package that installs "+
			"has the name that the call gives: zypper takes it as a name with --name, and "+
			"an install that leaves no package of that name, such as an install of a name "+
			"that a package of another name provides, fails and names both. zypper and "+
			"dnf do not wait for a lock that another process holds: the install then "+
			"fails at once, and says that the package manager is busy. packages is each package "+
			"that the install changed, its dependencies too: its name, its architecture, and its "+
			"version before and after, from a read of the package database before and after the "+
			"install.").
		// The integration test runs these on CI's runner as root, each from its
		// package removed first: tree is small, and nothing on the runner
		// needs it.
		Example("Install a package", CreateInput{Name: exTree},
			Result{Name: exTree, Changed: true, Packages: []Change{{
				Name: exTree, Architecture: archAMD64, NewVersion: "2.1.1-2",
			}}},
			behavior.OnPlatform(behavior.PlatformDebian),
			behavior.PrintsAfter("apt-get install -y -o DPkg::Lock::Timeout=300 --allow-downgrades -- tree", dpkg, tree),
			behavior.Ran("apt-get", "install", "-y", "-o", "DPkg::Lock::Timeout=300",
				"--allow-downgrades", "--", exTree),
			behavior.Reads(GetInput{Name: exTree}, Installed{Name: exTree}),
		).
		Example("Install a package on SUSE", CreateInput{Name: exTree},
			Result{Name: exTree, Changed: true, Packages: []Change{{
				Name: exTree, Architecture: archARM, NewVersion: exVersion,
			}}},
			behavior.OnPlatform(behavior.PlatformSUSE),
			behavior.PrintsAfter("zypper --non-interactive install --oldpackage --name -- tree", rpm, treeRPM),
			behavior.Ran("zypper", "--non-interactive", "install", "--oldpackage", "--name", "--",
				exTree),
			behavior.Reads(GetInput{Name: exTree}, Installed{Name: exTree}),
		).
		Example("Install a package on the RHEL family", CreateInput{Name: exTree},
			Result{Name: exTree, Changed: true, Packages: []Change{{
				Name: exTree, Architecture: archARM, NewVersion: exVersion,
			}}},
			behavior.OnPlatform(behavior.PlatformLinux),
			behavior.PrintsAfter("dnf -y install tree", rpm, treeRPM),
			behavior.Ran("dnf", "-y", "install", exTree),
			behavior.Reads(GetInput{Name: exTree}, Installed{Name: exTree}),
		).
		Fails("A name that is an option", CreateInput{Name: exOption}, "not a valid package name").
		Fails("A name longer than 255 characters",
			CreateInput{Name: strings.Repeat("a", 256)}, "not a valid package name").
		Fails("A name that only a package of another name provides", CreateInput{Name: "awk"},
			`apt-get installed mawk, not the package "awk"`,
			behavior.OnPlatform(behavior.PlatformDebian),
			behavior.PrintsAfter("apt-get install -y -o DPkg::Lock::Timeout=300 --allow-downgrades -- awk",
				dpkg, "mawk\t1.3.4-2\tamd64\tinstalled\tpattern scanning and text processing language\t100\n"),
			behavior.NotLive("it installs a package on the runner")).
		Fails("Another process holds the lock of zypper", CreateInput{Name: exTree}, "zypper is busy",
			behavior.OnPlatform(behavior.PlatformSUSE),
			behavior.Exits("zypper --non-interactive install --oldpackage --name -- tree", 7),
			behavior.NotLive("no other process holds the lock on the runner")).
		Fails("A version that is an option", CreateInput{Name: exTree, Version: "-x"},
			"not a valid package version").
		Fails("A version longer than 255 characters",
			CreateInput{
				Name:    exTree,
				Version: strings.Repeat("1", 256),
			}, "not a valid package version"),
	behavior.Write("delete", Delete).AdminOnly().Key("name").
		RootCall(aptGet(cmdRemove)).
		RootCall(zypper(cmdRemove)).
		RootCall(dnfCall(cmdRemove)).
		Describe("Remove a package").
		Explain("Removes the package: with apt-get remove on the Debian family, zypper "+
			"remove on SUSE, and dnf remove on Fedora and the RHEL family. A package that "+
			"is not installed does not change and reports changed: false. A package that "+
			"the host needs for its services or its network is refused: "+
			strings.Join(kept, ", ")+". packages is each package that the removal changed, "+
			"its dependencies too, as for an install.").
		Example("Remove a package", DeleteInput{Name: exTree},
			Result{Name: exTree, Changed: true, Packages: []Change{{
				Name: exTree, Architecture: archAMD64, OldVersion: "2.1.1-2",
			}}},
			behavior.OnPlatform(behavior.PlatformDebian),
			behavior.PrintsAfter("apt-get install -y -o DPkg::Lock::Timeout=300 --allow-downgrades -- tree", dpkg, tree),
			behavior.PrintsAfter("apt-get remove -y -o DPkg::Lock::Timeout=300 -- tree", dpkg, ""),
			behavior.After(CreateInput{Name: exTree}),
			behavior.Ran("apt-get", "remove", "-y", "-o", "DPkg::Lock::Timeout=300", "--", exTree),
			behavior.ReadsNone(GetInput{Name: exTree}, Installed{Name: exTree}, "name"),
		).
		Example("Remove a package on SUSE", DeleteInput{Name: exTree},
			Result{Name: exTree, Changed: true, Packages: []Change{{
				Name: exTree, Architecture: archARM, OldVersion: exVersion,
			}}},
			behavior.OnPlatform(behavior.PlatformSUSE),
			behavior.PrintsAfter("zypper --non-interactive install --oldpackage --name -- tree", rpm, treeRPM),
			behavior.PrintsAfter("zypper --non-interactive remove -- tree", rpm, ""),
			behavior.After(CreateInput{Name: exTree}),
			behavior.Ran("zypper", "--non-interactive", "remove", "--", exTree),
			behavior.ReadsNone(GetInput{Name: exTree}, Installed{Name: exTree}, "name"),
		).
		Example("Remove a package on the RHEL family", DeleteInput{Name: exTree},
			Result{Name: exTree, Changed: true, Packages: []Change{{
				Name: exTree, Architecture: archARM, OldVersion: exVersion,
			}}},
			behavior.OnPlatform(behavior.PlatformLinux),
			behavior.PrintsAfter("dnf -y install tree", rpm, treeRPM),
			behavior.PrintsAfter("dnf -y remove tree", rpm, ""),
			behavior.After(CreateInput{Name: exTree}),
			behavior.Ran("dnf", "-y", "remove", exTree),
			behavior.ReadsNone(GetInput{Name: exTree}, Installed{Name: exTree}, "name"),
		).
		Example("A package that is not installed", DeleteInput{Name: exTree},
			Result{Name: exTree},
			behavior.ReadsNone(GetInput{Name: exTree}, Installed{Name: exTree}, "name"),
		).
		Fails("The network config of Ubuntu", DeleteInput{Name: "netplan.io"},
			"(rule removable_package)").
		Fails("NetworkManager on Fedora and SUSE, with its architecture",
			DeleteInput{Name: "NetworkManager.x86_64"}, "(rule removable_package)").
		Fails("NetworkManager on the Debian family, with its architecture",
			DeleteInput{Name: "network-manager:arm64"}, "(rule removable_package)").
		Fails("The service manager", DeleteInput{Name: "systemd"}, "(rule removable_package)").
		Fails("A name that is an option", DeleteInput{Name: exOption}, "not a valid package name").
		Fails("A name longer than 255 characters",
			DeleteInput{Name: strings.Repeat("a", 256)}, "not a valid package name"),
))
