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

// Package group is the group behavior: the groups of the host. It reads them
// through gohai, and adds, changes and removes them, on each Linux family.
package group

import (
	"strings"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

const (
	exDevelopers = "developers"
	exAlice      = "alice"
	exNobody     = "nobody"
	exOsapitest  = "osapitest"
)

// etcGroup is the /etc/group of the examples: a host with the group
// developers, whose members are alice and bob.
const etcGroup = "root:x:0:\ndevelopers:x:1500:alice,bob\n"

// ran is the run of the privileged step of group named step, as the broker
// runs it.
func ran(
	step string,
) behavior.ExampleOption {
	return behavior.Ran("osapi", behavior.PrivilegedArgs(Name, step)...)
}

// unreadable are the warnings of a read whose /etc/passwd the agent
// cannot read.
var unreadable = []string{"read /etc/passwd: read /etc/passwd: is a directory"}

var developers = Account{Name: exDevelopers, GID: 1500, Members: []string{exAlice, "bob"}}

// added is /etc/group once groupadd has added osapitest.
var added = behavior.ExistsAfter(
	"groupadd -- osapitest",
	"/etc/group",
	etcGroup+"osapitest:x:1501:\n",
)

// Behavior is the group behavior: the groups of the host. The integration test
// runs the write examples as root on CI's runner, each from its group removed
// first. osapitest is a name nothing on the runner has.
var Behavior = behavior.Register(behavior.Define(
	"group", "The groups of the host",
	behavior.Node,
	behavior.API,
	behavior.Area(types.AreaSecurity),
	behavior.CLI,
	behavior.Platform(behavior.PlatformLinux, newLinux),
	behavior.RunsIfPresent("id"),
	// Root adds, changes and removes the groups, through these steps. To
	// change the groups of the host is root equivalent.
	behavior.Options(steps()...),
	behavior.Validator("not_root_group",
		func(name string) bool { return !behavior.RootGroup(name) },
		func(t behavior.Target) {
			t.Describe("It is not a group that gives root to its members: " +
				strings.Join(RootGroups, ", ") + ".")
		},
		"gives root to its members"),
	behavior.Read("list", List).
		Describe("List the groups of the host").
		Explain("Lists each group with its ID and its members, by name, from /etc/group "+
			"through gohai, on every platform. The members are the users that /etc/group "+
			"names; a user whose primary group it is is not listed again. A read in part, "+
			"such as of a file that the agent cannot read, keeps each group that it read "+
			"and gives each the parts that failed as warnings; a read with no group fails.").
		Example("A host with a group", ListInput{},
			[]Account{developers, {Name: "root", GID: 0}},
			behavior.Exists("/etc/group", etcGroup),
		).
		Example("A host whose users the agent cannot read", ListInput{},
			[]Account{
				{
					Name: exDevelopers, GID: 1500, Members: []string{exAlice, "bob"},
					Warnings: unreadable,
				},
				{Name: "root", GID: 0, Warnings: unreadable},
			},
			behavior.Exists("/etc/group", etcGroup),
			behavior.Exists("/etc/passwd/unreadable", ""),
		).
		Fails("A host whose groups the agent cannot read", ListInput{}, "/etc/group",
			behavior.Exists("/etc/group/unreadable", "")),
	behavior.Read("get", Get).Key("name").
		Describe("Get one group").
		Explain("Reads one group from the same list. A group that the host does not "+
			"have is not found.").
		Example("A group", GetInput{Name: exDevelopers}, developers,
			behavior.Exists("/etc/group", etcGroup),
			behavior.Live("name", behavior.FactAdminGroup),
		).
		Fails("A group that the host does not have", GetInput{Name: exNobody}, "not found",
			behavior.NotLive("a real host can have a group nobody, as Fedora does")).
		Fails("A name that is an option", GetInput{Name: "-r"}, "account_name").
		Fails("A name longer than 32 characters",
			GetInput{Name: strings.Repeat("a", 33)}, "max"),
	behavior.Write("create", Create).AdminOnly().
		Describe("Add a group").
		Explain("Adds the group with groupadd, with the ID when one is given, in a "+
			"privileged step that runs as root. A group that gives root to its members, such "+
			"as sudo, wheel or docker, is refused, and the step refuses the ID 0 and the ID of "+
			"such a group. A group "+
			"that the host has already does not change and reports changed: false, "+
			"whatever its ID.").
		Example("Add a group", CreateInput{Name: exOsapitest},
			Result{Name: exOsapitest, Changed: true},
			behavior.Exists("/etc/group", etcGroup),
			added,
			ran("add"),
			behavior.Ran("groupadd", "--", exOsapitest),
			behavior.Reads(GetInput{Name: exOsapitest}, Account{Name: exOsapitest}),
		).
		Example("Add a system group with its ID", CreateInput{Name: exOsapitest, GID: 1999, System: true},
			Result{Name: exOsapitest, Changed: true},
			behavior.Exists("/etc/group", etcGroup),
			behavior.ExistsAfter("groupadd -g 1999 -r -- osapitest", "/etc/group",
				etcGroup+"osapitest:x:1999:\n"),
			ran("add"),
			behavior.Ran("groupadd", "-g", "1999", "-r", "--", exOsapitest),
			behavior.Reads(GetInput{Name: exOsapitest}, Account{Name: exOsapitest, GID: 1999}),
		).
		Example("A group that the host has", CreateInput{Name: exOsapitest},
			Result{Name: exOsapitest},
			behavior.Exists("/etc/group", etcGroup),
			added,
			behavior.After(CreateInput{Name: exOsapitest}),
			behavior.Reads(GetInput{Name: exOsapitest}, Account{Name: exOsapitest}),
		).
		Fails("A name that is an option", CreateInput{Name: "-r"}, "account_name").
		Fails("A name longer than 32 characters",
			CreateInput{Name: strings.Repeat("a", 33)}, "max").
		Fails("A negative ID", CreateInput{Name: exOsapitest, GID: -1}, "min").
		Fails("A group that gives root to its members", CreateInput{Name: "docker"},
			"not_root_group").
		Fails("The ID of a group that gives root to its members",
			CreateInput{Name: exOsapitest, GID: 27}, "refuses",
			behavior.Exists("/etc/group", etcGroup+"sudo:x:27:\n")),
	behavior.Write("update", Update).AdminOnly().Key("name").
		Describe("Set the members of a group").
		Explain("Sets the members with gpasswd -M, in place of the members that the group "+
			"has, in a privileged step that runs as root. A group that gives root to its "+
			"members is refused, and the step refuses a group with the ID 0 and a member with "+
			"the name of a group that gives root. The same members, in any order, do not change "+
			"it and report changed: "+
			"false. A group that the host does not have is not found.").
		Example("Set the members", UpdateInput{Name: exOsapitest, Members: []string{exNobody}},
			Result{Name: exOsapitest, Changed: true},
			behavior.Exists("/etc/group", etcGroup),
			added,
			behavior.ExistsAfter("gpasswd -M nobody -- osapitest", "/etc/group",
				etcGroup+"osapitest:x:1501:nobody\n"),
			behavior.After(CreateInput{Name: exOsapitest}),
			ran("members"),
			behavior.Ran("gpasswd", "-M", exNobody, "--", exOsapitest),
			behavior.Reads(GetInput{Name: exOsapitest}, Account{Name: exOsapitest, Members: []string{exNobody}}),
		).
		Example("The members it has", UpdateInput{Name: exOsapitest, Members: []string{exNobody}},
			Result{Name: exOsapitest},
			behavior.Exists("/etc/group", etcGroup),
			added,
			behavior.ExistsAfter("gpasswd -M nobody -- osapitest", "/etc/group",
				etcGroup+"osapitest:x:1501:nobody\n"),
			behavior.After(CreateInput{Name: exOsapitest}),
			behavior.After(UpdateInput{Name: exOsapitest, Members: []string{exNobody}}),
			behavior.Reads(GetInput{Name: exOsapitest}, Account{Name: exOsapitest, Members: []string{exNobody}}),
		).
		Fails("A group that the host does not have", UpdateInput{Name: exNobody}, "not found").
		Fails("A name that is an option", UpdateInput{Name: "-r"}, "account_name").
		Fails("A name longer than 32 characters",
			UpdateInput{Name: strings.Repeat("a", 33)}, "max").
		Fails("A member that is an option",
			UpdateInput{Name: exDevelopers, Members: []string{"-r"}}, "account_name").
		Fails("A member longer than 32 characters",
			UpdateInput{Name: exDevelopers, Members: []string{strings.Repeat("a", 33)}}, "max").
		Fails("A group that gives root to its members",
			UpdateInput{Name: "sudo", Members: []string{exAlice}}, "not_root_group").
		Fails("The group wheel, which gives root on the RHEL family and SUSE",
			UpdateInput{Name: "wheel", Members: []string{exAlice}}, "not_root_group").
		Fails("A group with the ID 0",
			UpdateInput{Name: "toor", Members: []string{exAlice}}, "refuses",
			behavior.Exists("/etc/group", etcGroup+"toor:x:0:\n")).
		Fails("A member with the name of a group that gives root",
			UpdateInput{Name: exDevelopers, Members: []string{"docker"}}, "refuses",
			behavior.Exists("/etc/group", etcGroup)),
	behavior.Write("delete", Delete).AdminOnly().Key("name").
		Describe("Remove a group").
		Explain("Removes the group with groupdel, in a privileged step that runs as root. "+
			"A group that gives root to its members is refused, and the step refuses a group with "+
			"the ID 0. A group that the host does not have "+
			"does not change and reports changed: false.").
		Example("Remove a group", DeleteInput{Name: exOsapitest},
			Result{Name: exOsapitest, Changed: true},
			behavior.Exists("/etc/group", etcGroup),
			added,
			behavior.ExistsAfter("groupdel -- osapitest", "/etc/group", etcGroup),
			behavior.After(CreateInput{Name: exOsapitest}),
			ran("remove"),
			behavior.Ran("groupdel", "--", exOsapitest),
			behavior.ReadsNone(GetInput{Name: exOsapitest}, Account{Name: exOsapitest}, "name"),
		).
		Example("A group that the host does not have", DeleteInput{Name: exOsapitest},
			Result{Name: exOsapitest},
			behavior.Exists("/etc/group", etcGroup),
			behavior.ReadsNone(GetInput{Name: exOsapitest}, Account{Name: exOsapitest}, "name"),
		).
		Fails("A name that is an option", DeleteInput{Name: "-r"}, "account_name").
		Fails("A name longer than 32 characters",
			DeleteInput{Name: strings.Repeat("a", 33)}, "max").
		Fails("A group that gives root to its members", DeleteInput{Name: "sudo"},
			"not_root_group").
		Fails("The group wheel, which gives root on the RHEL family and SUSE",
			DeleteInput{Name: "wheel"}, "not_root_group").
		Fails("A group with the ID 0", DeleteInput{Name: "toor"}, "refuses",
			behavior.Exists("/etc/group", etcGroup+"toor:x:0:\n")),
))
