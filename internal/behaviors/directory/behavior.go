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

// Package directory is the directory behavior: it makes a directory with
// its owner, its group and its mode, such as the state directories that
// osapi install makes, reads one, and removes one.
//
//nolint:goconst // the example data of the definition
package directory

import (
	"strings"

	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The directory of the examples. The integration test runs the write
// examples as root on CI's runner; nothing there has this path.
const (
	dir   = "/var/lib/osapi-directory-example"
	inner = dir + "/a.conf"
)

// The accounts of the examples, as gohai reads them.
const (
	etcPasswd = "root:x:0:0:root:/root:/bin/bash\n"
	etcGroup  = "root:x:0:\n"
)

var (
	made     = UpdateInput{Path: dir, Mode: "2750", Owner: "root", Group: "root"}
	madeRead = Entry{Path: dir, Exists: true, Mode: "2750", Owner: "root", Group: "root"}
	passwd   = behavior.Exists("/etc/passwd", etcPasswd)
	group    = behavior.Exists("/etc/group", etcGroup)
)

// Behavior is the directory definition.
var Behavior = behavior.Register(behavior.Define(
	"directory", "Directories, with their owner, group and mode",
	behavior.Node,
	behavior.API,
	behavior.Area(types.AreaConfig),
	behavior.CLI,
	behavior.Platform(behavior.PlatformLinux, newLinux),
	// It writes the path its caller names, in its write allowlist.
	behavior.Config(defaults),
	behavior.Writes(writes...),
	allowlist(),
	// Root makes, reads and removes the directory, through these steps.
	behavior.Options(steps()...),
	behavior.Validator("not_system_dir", notSystemDir,
		func(t behavior.Target) {
			t.Describe(
				"It is not a directory of the system, such as /etc or /run, or one above a " +
					"path of osapi, such as /usr/local/bin. A directory below one, such as /etc/app, is " +
					"valid.",
			)
		},
		"is a directory of the system, or is above a path of osapi"),
	behavior.Validator("not_system_tree", notSystemTree,
		func(t behavior.Target) {
			t.Describe("It is not one of these trees of the system, or below one: " +
				strings.Join(SystemTrees, ", ") + ".")
		},
		"is in a tree of the system, which no application keeps its state in"),
	behavior.Read("get", Get).
		Describe("Show a directory, with its mode, owner and group").
		Explain("Reads the directory at the path as root: whether it is there, its mode in "+
			"octal with the setgid bit, and its owner and group by name. A path that is "+
			"there and is not a directory is refused.").
		Example("A directory", GetInput{Path: dir}, madeRead,
			passwd, group,
			behavior.After(made),
		).
		Example("A path with no directory", GetInput{Path: dir}, Entry{Path: dir}).
		Fails("A relative path", GetInput{Path: "var/lib/x"}, "clean_path"),
	behavior.Write("update", Update).AdminOnly().
		Describe("Make a directory, or give it its mode, owner and group").
		Explain("Makes the directory, with the parents that are not there, or keeps the one "+
			"that is there. Then it gives it the owner, the group and the mode of the input. "+
			"The mode can have the setgid bit, such as 2770: each new file in the directory "+
			"then gets its group. A setuid or sticky bit is refused. A directory that has the "+
			"mode and the owner already does not change and reports changed: false. A path "+
			"that is there and is not a directory, and a link, are refused. A path of osapi, "+
			"such as /etc/osapi, a directory of the system, such as /run, and a directory above "+
			"a path of osapi, such as /usr/local/bin, are refused too: a new mode or owner there "+
			"can stop osapi or the host. A directory below one, such as /etc/app, is valid. A "+
			"path outside the write allowlist, behaviors.directory.writes, is refused: by "+
			"default /etc, /opt, /srv, /usr/local/etc, /usr/local/share, /var/lib and /var/www.").
		Example("Make a directory with the setgid bit", made,
			Result{Path: dir, Changed: true},
			passwd, group,
			behavior.MadeDir(dir, "2750"),
			behavior.Reads(GetInput{Path: dir}, madeRead),
		).
		Example("A directory that has its mode and owner", made,
			Result{Path: dir},
			passwd, group,
			behavior.After(made),
			behavior.Reads(GetInput{Path: dir}, madeRead),
		).
		Example("A new mode", UpdateInput{Path: dir, Mode: "0700"},
			Result{Path: dir, Changed: true},
			passwd, group,
			behavior.After(made),
			behavior.MadeDir(dir, "0700"),
			behavior.Reads(GetInput{Path: dir}, Entry{Path: dir, Exists: true, Mode: "0700"}),
		).
		Fails("A relative path", UpdateInput{Path: "var/lib/x", Mode: "0755"}, "clean_path").
		Fails("A path of osapi", UpdateInput{Path: "/var/lib/osapi", Mode: "0755"}, "not_osapi_path").
		Fails("A directory of the system", UpdateInput{Path: "/srv", Mode: "0700"}, "not_system_dir").
		Fails("A path outside the write allowlist", UpdateInput{Path: "/mnt/example", Mode: "0755"},
			tagWrites).
		Fails("A mode that is not octal", UpdateInput{Path: dir, Mode: "rwx"}, "file_mode").
		Fails("A setuid bit", UpdateInput{Path: dir, Mode: "4755"}, "dir_mode").
		Fails("A sticky bit", UpdateInput{Path: dir, Mode: "1777"}, "dir_mode").
		Fails("A path that is not clean", UpdateInput{Path: "/var/lib/../x", Mode: "0755"},
			"clean_path").
		Fails("An owner that is not a user name",
			UpdateInput{Path: dir, Mode: "0755", Owner: "-x"}, "account_name").
		Fails("A group that is not a group name",
			UpdateInput{Path: dir, Mode: "0755", Group: "-x"}, "account_name"),
	behavior.Write("delete", Delete).AdminOnly().
		Describe("Remove a directory").
		Explain("Removes the directory at the path. Without recursive, a directory that holds "+
			"something is refused. With recursive, it removes each entry first, by its own "+
			"path: a link in the directory is removed, not the file that it names. A path "+
			"with no directory reports changed: false. A path of osapi, such as /etc/osapi, "+
			"and a directory of the system, such as /etc or /var/lib, are refused. Each "+
			"directory under "+strings.Join(SystemTrees, ", ")+" is refused too. With "+
			"recursive, a tree that has a different mount in it, such as a bind mount, is "+
			"refused before anything is removed.").
		Example("Remove an empty directory", DeleteInput{Path: dir},
			Result{Path: dir, Changed: true},
			passwd, group,
			behavior.After(made),
			behavior.Removed(dir),
			behavior.ReadsNone(GetInput{Path: dir}, Entry{Path: dir, Exists: true}, "exists"),
		).
		Example("Remove a directory and what it holds", DeleteInput{Path: dir, Recursive: true},
			Result{Path: dir, Changed: true},
			passwd, group,
			behavior.After(made),
			behavior.Exists(inner, "x\n"),
			behavior.Removed(dir),
			behavior.ReadsNone(GetInput{Path: dir}, Entry{Path: dir, Exists: true}, "exists"),
		).
		Example("A path with no directory", DeleteInput{Path: dir}, Result{Path: dir},
			behavior.ReadsNone(GetInput{Path: dir}, Entry{Path: dir, Exists: true}, "exists"),
		).
		Fails("A relative path", DeleteInput{Path: "var/lib/x"}, "clean_path").
		Fails("A path of osapi", DeleteInput{Path: "/etc/osapi"}, "not_osapi_path").
		Fails("A path outside the write allowlist", DeleteInput{Path: "/mnt/example"}, tagWrites).
		Fails("A directory of the system", DeleteInput{Path: "/etc"}, "not_system_dir").
		Fails("A directory in a tree of the system", DeleteInput{Path: "/etc/netplan"},
			"not_system_tree"),
))
