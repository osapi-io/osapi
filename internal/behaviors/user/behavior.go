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

// Package user is the user behavior: the accounts of the host. It reads them
// through gohai, and adds, changes and removes them, on each Linux family. A
// password is hashed on the controller, so the job data and
// NATS have only its hash. The password behavior, under the user, sets the
// password of a user that exists.
//
//nolint:goconst // the example data of the definition
package user

import (
	"strings"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The files of the examples: a host with root and alice, and alice a member
// of developers.
const (
	etcPasswd = "root:x:0:0:root:/root:/bin/bash\n" +
		"alice:x:1000:1000:Alice:/home/alice:/bin/bash\n"
	etcGroup  = "root:x:0:\nusers:x:100:\nalice:x:1000:\ndevelopers:x:1500:alice\n"
	etcShadow = "root:*:19000:0:99999:7:::\nalice:$6$s$h:19000:0:99999:7:::\n"
)

// ran is the run of the privileged step of user named step, as the broker
// runs it.
func ran(
	step string,
) behavior.ExampleOption {
	return behavior.Ran("osapi", behavior.PrivilegedArgs(Name, step)...)
}

// rootHost is a host with root and alice, and with the group sudo and the
// user and the group toor, whose IDs are 0, which the steps refuse.
func rootHost() []behavior.ExampleOption {
	return []behavior.ExampleOption{
		behavior.Exists("/etc/passwd", etcPasswd+"toor:x:0:0::/root:/bin/sh\n"),
		behavior.Exists("/etc/group", etcGroup+"sudo:x:27:\ntoor:x:0:\n"),
		behavior.Exists("/etc/shadow", etcShadow),
	}
}

// unreadable are the warnings of a read whose /etc/group the agent cannot
// read.
// lockedUnset is the warning of a user whose locked state the agent, which
// does not run as root, could not read.
const lockedUnset = "the agent does not run as root, so locked is unset for each account on Linux"

var unreadable = []string{"read /etc/group: read /etc/group: is a directory"}

var alice = Account{
	Name: "alice", UID: 1000, GID: 1000, Home: "/home/alice", Shell: "/bin/bash",
	Groups: []string{"developers"},
}

// testHash is a sha512-crypt hash of the examples' password, as the
// controller's step makes it. An example is the input that the agent gets,
// so it has the hash; its password is what the caller sends on a live host.
const testHash = "$6$osapitest$ixskR1vdsZl2JBlRPn/2rqKZK4DltHGVEnTxDn.wN68cQnKpsMNWzH5Hxu6jZgEHWjcnzvFneyk/KHl6bEYtj1"

// newUser is /etc/passwd once useradd has added osapitest, with the shell
// /bin/sh that useradd of the Debian family gives.
var newUser = behavior.ExistsAfter(
	"useradd --create-home -- osapitest",
	"/etc/passwd",
	etcPasswd+"osapitest:x:1001:1001::/home/osapitest:/bin/sh\n",
)

// The shadow lines of osapitest: with no password, as useradd leaves it,
// with the examples' password, and with that password locked.
const (
	shadowNone   = "osapitest:!:19000:0:99999:7:::\n"
	shadowSet    = "osapitest:" + testHash + ":19000:0:99999:7:::\n"
	shadowLocked = "osapitest:!" + testHash + ":19000:0:99999:7:::\n"
)

// withPassword is a host where osapitest has the examples' password: the
// files after useradd and chpasswd, and the call that makes them.
func withPassword() []behavior.ExampleOption {
	return []behavior.ExampleOption{
		newUser,
		behavior.ExistsAfter(
			"useradd --create-home -- osapitest",
			"/etc/shadow",
			etcShadow+shadowNone,
		),
		behavior.ExistsAfter("chpasswd -e", "/etc/shadow", etcShadow+shadowSet),
		behavior.After(
			CreateInput{Name: "osapitest", Password: "osapi-test-password", PasswordHash: testHash},
		),
	}
}

// etcFiles are the files of a host with root and alice.
var etcFiles = []behavior.ExampleOption{
	behavior.Exists("/etc/passwd", etcPasswd),
	behavior.Exists("/etc/group", etcGroup),
	behavior.Exists("/etc/shadow", etcShadow),
}

func withHost(
	opts ...behavior.ExampleOption,
) []behavior.ExampleOption {
	return append(append([]behavior.ExampleOption{}, etcFiles...), opts...)
}

// homeFiles are the files that useradd, usermod and userdel write: the
// account files, the home of the user and its mail spool.
var homeFiles = append([]string{
	"/home/*", "/var/mail/*", "/var/spool/mail/*",
}, behavior.AccountFiles()...)

// Behavior is the user behavior: the users of the host. The integration test
// runs the write examples as root on CI's runner, each from its user removed
// first. osapitest is a name nothing on the runner has.
var Behavior = behavior.Register(behavior.Define(
	"user", "The users of the host",
	behavior.Node,
	behavior.API,
	behavior.Area(types.AreaSecurity),
	behavior.CLI,
	behavior.Platform(behavior.PlatformLinux, newLinux),
	// useradd --create-home makes a home, which the sandbox of the agent
	// hides.
	behavior.Relaxes(behavior.ProtectHome),
	behavior.RunsIfPresent("id"),
	// Root adds, changes and removes the users, and reads whether each is
	// locked, through these steps. To change the users of the host is root
	// equivalent.
	behavior.Options(steps()...),
	behavior.Read("list", List).
		Describe("List the users of the host").
		Explain("Lists each user with its IDs, home, shell, groups and whether it is "+
			"locked, through gohai: from /etc/passwd, /etc/group and /etc/shadow. The "+
			"agent cannot read /etc/shadow, so a read step reads whether each user is locked as "+
			"root, and returns only that. A user whose locked state is still unknown gets "+
			"a warning that says so. The groups are "+
			"those that list the user as a member, besides its primary group. A read in "+
			"part, such as of a file that the agent cannot read, keeps each user that it "+
			"read and gives each the parts that failed as warnings; a read with no user "+
			"fails.").
		Example("A host with users", ListInput{},
			[]Account{alice, {Name: "root", Home: "/root", Shell: "/bin/bash", Locked: true}},
			withHost()...,
		).
		Example("A host whose groups the agent cannot read", ListInput{},
			[]Account{
				{
					Name: "alice", UID: 1000, GID: 1000, Home: "/home/alice", Shell: "/bin/bash",
					Warnings: unreadable,
				},
				{
					Name: "root", Home: "/root", Shell: "/bin/bash", Locked: true,
					Warnings: unreadable,
				},
			},
			behavior.Exists("/etc/passwd", etcPasswd),
			behavior.Exists("/etc/shadow", etcShadow),
			behavior.Exists("/etc/group/unreadable", ""),
		).
		Example("A user that /etc/shadow does not list", ListInput{},
			[]Account{
				{
					Name: "alice", UID: 1000, GID: 1000, Home: "/home/alice", Shell: "/bin/bash",
					Groups:   []string{"developers"},
					Warnings: []string{lockedUnset},
				},
				{Name: "root", Home: "/root", Shell: "/bin/bash", Locked: true},
			},
			behavior.Exists("/etc/passwd", etcPasswd),
			behavior.Exists("/etc/group", etcGroup),
			behavior.Exists("/etc/shadow", "root:*:19000:0:99999:7:::\n"),
		).
		Fails("A host whose users the agent cannot read", ListInput{}, "/etc/passwd",
			behavior.Exists("/etc/passwd/unreadable", "")),
	behavior.Read("get", Get).Key("name").
		Describe("Get one user").
		Explain("Reads one user from the same list. A user that the host does not have "+
			"is not found.").
		Example("A user", GetInput{Name: "alice"}, alice,
			append(withHost(), behavior.Live("name", behavior.FactUser))...).
		Fails("A user that the host does not have", GetInput{Name: "nobody"}, "not found",
			behavior.NotLive("each real host has nobody")).
		Fails("A name that is an option", GetInput{Name: "-r"}, "account_name").
		Fails("A name longer than 32 characters",
			GetInput{Name: strings.Repeat("a", 33)}, "max"),
	behavior.Write("create", Create).
		AdminOnly().
		Before(hashCreate).
		Describe("Add a user").
		Explain("Adds the user with useradd, with its home directory unless no_home is "+
			"set, and sets its "+
			"password with chpasswd when one is given, in a privileged step that runs as "+
			"root. A group that gives root to its members, such as sudo, wheel or docker, is "+
			"refused, and the step refuses the user root, the ID 0, the ID of such a group and a "+
			"home outside /home. The controller hashes the "+
			"password, so the job and NATS have only the hash. A user that the host "+
			"has already does not change and reports changed: false. When chpasswd "+
			"fails, the user is removed again with userdel, so a second run adds it "+
			"with its password. Its home directory goes with it only when useradd "+
			"made it, so a home that was there before stays.").
		Example("Add a user", CreateInput{Name: "osapitest"},
			Result{Name: "osapitest", Changed: true},
			withHost(
				newUser,
				ran("add"),
				behavior.Ran("useradd", "--create-home", "--", "osapitest"),
				behavior.Reads(GetInput{Name: "osapitest"}, Account{Name: "osapitest"}),
			)...,
		).
		Example("Add a user on the RHEL family or SUSE, whose useradd gives bash and a mail spool",
			CreateInput{Name: "osapitest"},
			Result{Name: "osapitest", Changed: true},
			withHost(
				behavior.OnPlatform(behavior.PlatformLinux, behavior.PlatformSUSE),
				// One provider serves each family, so the live run cannot
				// tell the families apart: it runs "Add a user" on each.
				behavior.NotLive("the default shell of useradd differs by family, "+
					"and one provider serves each family"),
				behavior.ExistsAfter("useradd --create-home -- osapitest", "/etc/passwd",
					etcPasswd+"osapitest:x:1001:1001::/home/osapitest:/bin/bash\n"),
				behavior.ExistsAfter("useradd --create-home -- osapitest",
					"/var/spool/mail/osapitest", ""),
				ran("add"),
				behavior.Ran("useradd", "--create-home", "--", "osapitest"),
				behavior.Reads(GetInput{Name: "osapitest"},
					Account{Name: "osapitest", Shell: "/bin/bash"}),
			)...,
		).
		Example("Add a user with a shell, groups and a password",
			CreateInput{
				Name: "osapitest", Shell: "/bin/sh", Groups: []string{"users"},
				Password: "osapi-test-password", PasswordHash: testHash,
			},
			Result{Name: "osapitest", Changed: true},
			withHost(
				behavior.ExistsAfter(
					"useradd --create-home -s /bin/sh -G users -- osapitest", "/etc/passwd",
					etcPasswd+"osapitest:x:1001:1001::/home/osapitest:/bin/sh\n"),
				ran("add"),
				behavior.Ran("useradd", "--create-home", "-s", "/bin/sh", "-G", "users", "--", "osapitest"),
				behavior.Ran("chpasswd", "-e"),
				behavior.Reads(GetInput{Name: "osapitest"}, Account{Name: "osapitest", Shell: "/bin/sh"}),
			)...,
		).
		Example("Add a system user with its IDs and its home",
			CreateInput{
				Name:   "osapitest",
				UID:    1999,
				GID:    100,
				Home:   "/home/osapitest",
				System: true,
			},
			Result{Name: "osapitest", Changed: true},
			withHost(
				behavior.ExistsAfter(
					"useradd --create-home -u 1999 -g 100 -d /home/osapitest -r -- osapitest",
					"/etc/passwd", etcPasswd+"osapitest:x:1999:100::/home/osapitest:/bin/sh\n"),
				ran("add"),
				behavior.Ran("useradd", "--create-home", "-u", "1999", "-g", "100",
					"-d", "/home/osapitest", "-r", "--", "osapitest"),
				behavior.Reads(GetInput{Name: "osapitest"}, Account{Name: "osapitest", UID: 1999, GID: 100, Home: "/home/osapitest"}),
			)...,
		).
		Example("Add the user of a service, with no home and no login shell",
			CreateInput{
				Name: "osapitest", Shell: "/usr/sbin/nologin", System: true, NoHome: true,
			},
			Result{Name: "osapitest", Changed: true},
			withHost(
				behavior.ExistsAfter(
					"useradd --no-create-home -s /usr/sbin/nologin -r -- osapitest", "/etc/passwd",
					etcPasswd+"osapitest:x:999:999::/home/osapitest:/usr/sbin/nologin\n"),
				ran("add"),
				behavior.Ran("useradd", "--no-create-home", "-s", "/usr/sbin/nologin", "-r", "--",
					"osapitest"),
				behavior.Reads(GetInput{Name: "osapitest"},
					Account{Name: "osapitest", Shell: "/usr/sbin/nologin"}),
			)...,
		).
		Example("A user that the host has", CreateInput{Name: "osapitest"},
			Result{Name: "osapitest"},
			withHost(newUser, behavior.After(CreateInput{Name: "osapitest"}),
				behavior.Reads(GetInput{Name: "osapitest"}, Account{Name: "osapitest"}),
			)...,
		).
		Fails("A name that is an option", CreateInput{Name: "-r"}, "account_name").
		Fails("A name longer than 32 characters",
			CreateInput{Name: strings.Repeat("a", 33)}, "max").
		Fails("A negative user ID", CreateInput{Name: "osapitest", UID: -1}, "min").
		Fails("A negative group ID", CreateInput{Name: "osapitest", GID: -1}, "min").
		Fails("A home that is not absolute", CreateInput{Name: "osapitest", Home: "home"}, "startswith").
		Fails("A home with a line break", CreateInput{Name: "osapitest", Home: "/home/a\nb"}, "no_linebreak").
		Fails("A shell that is not absolute", CreateInput{Name: "osapitest", Shell: "bash"}, "startswith").
		Fails("A shell with a line break", CreateInput{Name: "osapitest", Shell: "/bin/a\nb"}, "no_linebreak").
		Fails("A group that is an option",
			CreateInput{Name: "osapitest", Groups: []string{"-r"}}, "account_name").
		Fails("A group longer than 32 characters",
			CreateInput{Name: "osapitest", Groups: []string{strings.Repeat("a", 33)}}, "max").
		Fails("A password with a line break",
			CreateInput{Name: "osapitest", Password: "a\nb"}, "no_linebreak").
		Fails("A hash that is not a crypt hash",
			CreateInput{Name: "osapitest", PasswordHash: "plain"}, "crypt hash",
			withHost()...).
		Fails("A name of a group that gives root", CreateInput{Name: "docker"}, "refuses",
			rootHost()...).
		Fails("A group that gives root to its members",
			CreateInput{Name: "osapitest", Groups: []string{"sudo"}}, "not_root_group").
		Fails("A group whose ID is 0",
			CreateInput{Name: "osapitest", Groups: []string{"toor"}}, "refuses", rootHost()...).
		Fails("The ID of a group that gives root to its members",
			CreateInput{Name: "osapitest", GID: 27}, "refuses", rootHost()...).
		Fails("A home outside /home",
			CreateInput{Name: "osapitest", Home: "/srv/osapitest"}, "does not match",
			rootHost()...),
	behavior.Write("update", Update).Key("name").
		AdminOnly().
		Describe("Change a user").
		Explain("Changes what the input gives and the user does not have already, with "+
			"usermod: its shell, its home, which usermod moves the files to, its groups, "+
			"which replace the groups it has, and whether it is locked. A privileged step "+
			"runs usermod as root, and refuses the user root, each user and group whose ID is 0 "+
			"and a home outside /home. A group that gives root to its members is refused. The "+
			"same values "+
			"report changed: false. A user that the host does not have is not found.").
		Example("Set the shell", UpdateInput{Name: "osapitest", Shell: "/usr/sbin/nologin"},
			Result{Name: "osapitest", Changed: true},
			withHost(
				newUser,
				behavior.ExistsAfter("usermod -s /usr/sbin/nologin -- osapitest", "/etc/passwd",
					etcPasswd+"osapitest:x:1001:1001::/home/osapitest:/usr/sbin/nologin\n"),
				behavior.After(CreateInput{Name: "osapitest"}),
				ran("change"),
				behavior.Ran("usermod", "-s", "/usr/sbin/nologin", "--", "osapitest"),
				behavior.Reads(GetInput{Name: "osapitest"}, Account{Name: "osapitest", Shell: "/usr/sbin/nologin"}),
			)...,
		).
		Example("The shell it has", UpdateInput{Name: "osapitest", Shell: "/bin/bash"},
			Result{Name: "osapitest"},
			withHost(
				newUser,
				behavior.ExistsAfter("usermod -s /bin/bash -- osapitest", "/etc/passwd",
					etcPasswd+"osapitest:x:1001:1001::/home/osapitest:/bin/bash\n"),
				behavior.After(CreateInput{Name: "osapitest"}),
				behavior.After(UpdateInput{Name: "osapitest", Shell: "/bin/bash"}),
				behavior.Reads(GetInput{Name: "osapitest"}, Account{Name: "osapitest", Shell: "/bin/bash"}),
			)...,
		).
		Example("Move the home, set the groups and lock it",
			UpdateInput{
				Name:   "osapitest",
				Home:   "/home/osapitest2",
				Groups: []string{"users"},
				Lock:   "locked",
			},
			Result{Name: "osapitest", Changed: true},
			withHost(append(
				withPassword(),
				behavior.ExistsAfter("usermod -d /home/osapitest2 -m -G users -L -- osapitest", "/etc/passwd",
					etcPasswd+"osapitest:x:1001:1001::/home/osapitest2:/bin/sh\n"),
				behavior.ExistsAfter("usermod -d /home/osapitest2 -m -G users -L -- osapitest", "/etc/group",
					"root:x:0:\nusers:x:100:osapitest\nalice:x:1000:\ndevelopers:x:1500:alice\n"),
				behavior.ExistsAfter("usermod -d /home/osapitest2 -m -G users -L -- osapitest", "/etc/shadow",
					etcShadow+shadowLocked),
				ran("change"),
				behavior.Ran("usermod", "-d", "/home/osapitest2", "-m", "-G", "users", "-L", "--", "osapitest"),
				behavior.Reads(GetInput{Name: "osapitest"}, Account{Name: "osapitest", Home: "/home/osapitest2", Locked: true}),
			)...)...,
		).
		Example("Unlock it", UpdateInput{Name: "osapitest", Lock: "unlocked"},
			Result{Name: "osapitest", Changed: true},
			withHost(append(
				withPassword(),
				behavior.ExistsAfter("usermod -L -- osapitest", "/etc/shadow", etcShadow+shadowLocked),
				behavior.ExistsAfter("usermod -U -- osapitest", "/etc/shadow", etcShadow+shadowSet),
				behavior.After(UpdateInput{Name: "osapitest", Lock: "locked"}),
				ran("change"),
				behavior.Ran("usermod", "-U", "--", "osapitest"),
				behavior.Reads(GetInput{Name: "osapitest"}, Account{Name: "osapitest"}, "name", "locked"),
			)...)...,
		).
		Fails("A user that the host does not have", UpdateInput{Name: "nobody"}, "not found",
			withHost()...).
		Fails("A name that is an option", UpdateInput{Name: "-r"}, "account_name").
		Fails("A name longer than 32 characters",
			UpdateInput{Name: strings.Repeat("a", 33)}, "max").
		Fails("A shell that is not absolute", UpdateInput{Name: "alice", Shell: "bash"}, "startswith").
		Fails("A shell with a line break", UpdateInput{Name: "alice", Shell: "/bin/a\nb"}, "no_linebreak").
		Fails("A home that is not absolute", UpdateInput{Name: "alice", Home: "home"}, "startswith").
		Fails("A home with a line break", UpdateInput{Name: "alice", Home: "/home/a\nb"}, "no_linebreak").
		Fails("A group that is an option",
			UpdateInput{Name: "alice", Groups: []string{"-r"}}, "account_name").
		Fails("A group longer than 32 characters",
			UpdateInput{Name: "alice", Groups: []string{strings.Repeat("a", 33)}}, "max").
		Fails("A lock that is not locked or unlocked",
			UpdateInput{Name: "alice", Lock: "maybe"}, "enum").
		Fails("The user root", UpdateInput{Name: "root", Shell: "/bin/sh"}, "refuses",
			rootHost()...).
		Fails("A user whose ID is 0", UpdateInput{Name: "toor", Shell: "/bin/bash"}, "refuses",
			rootHost()...).
		Fails("A group that gives root to its members",
			UpdateInput{Name: "alice", Groups: []string{"docker"}}, "not_root_group").
		Fails("A home outside /home", UpdateInput{Name: "alice", Home: "/srv/alice"},
			"does not match", rootHost()...),
	behavior.Write("delete", Delete).Key("name").
		AdminOnly().
		Describe("Remove a user").
		Explain("Removes the user and its home directory with userdel -r, in a privileged "+
			"step that runs as root. The step refuses the user root and each user whose ID "+
			"is 0. A user that "+
			"the host does not have does not change and reports changed: false.").
		Example("Remove a user", DeleteInput{Name: "osapitest"},
			Result{Name: "osapitest", Changed: true},
			withHost(newUser,
				behavior.ExistsAfter("userdel -r -- osapitest", "/etc/passwd", etcPasswd),
				behavior.After(CreateInput{Name: "osapitest"}),
				ran("remove"),
				behavior.Ran("userdel", "-r", "--", "osapitest"),
				behavior.ReadsNone(GetInput{Name: "osapitest"}, Account{Name: "osapitest"}, "name"),
			)...,
		).
		Example("A user that the host does not have", DeleteInput{Name: "osapitest"},
			Result{Name: "osapitest"},
			withHost(
				behavior.ReadsNone(GetInput{Name: "osapitest"}, Account{Name: "osapitest"}, "name"),
			)...,
		).
		Fails("A name that is an option", DeleteInput{Name: "-r"}, "account_name").
		Fails("A name longer than 32 characters",
			DeleteInput{Name: strings.Repeat("a", 33)}, "max").
		Fails("The user root", DeleteInput{Name: "root"}, "refuses", rootHost()...).
		Fails("A user whose ID is 0", DeleteInput{Name: "toor"}, "refuses", rootHost()...),
))
