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

// Package sshkey is the sshkey behavior: the authorized SSH keys of a user.
//
//nolint:goconst // the example data of the definition
package sshkey

import (
	"slices"
	"strings"

	"github.com/osapi-io/osapi/internal/behaviors/user"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The examples' keys, made with ssh-keygen -t ed25519, and their
// fingerprints as ssh-keygen -l prints them.
const (
	key1 = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJl85dcLw7lIdX+IyXEXT00CTCezv/2E1jvolleleo6Z osapitest@example"
	fp1  = "SHA256:mnpIO1El26FsWnOeLzppADcNXgXRNHh9MPNPLPvSCwk"
	key2 = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGLPeEZQDbhOrSIx6gISjxXIcREV3rwL517pX6m9G5jc other@example"
	fp2  = "SHA256:a5CeY6Lh3ZXkJOqGyuwb24kQeVjgag1gc9ujzv++nhE"
)

// agentWarnings are the warnings of a key that the agent reads through
// gohai, which does not run as root.
var agentWarnings = []string{"the agent does not run as root, so the default " +
	"AuthorizedKeysFile, and only the authorized_keys files that the user can read"}

// authorizedKeys is the file of the examples' user.
const authorizedKeys = "/home/osapitest/.ssh/authorized_keys"

// osapitest is a host that has the user osapitest, and a live host where
// the user behavior adds it first.
var osapitest = []behavior.ExampleOption{
	behavior.Exists("/etc/passwd", "root:x:0:0:root:/root:/bin/bash\n"+
		"osapitest:x:1001:1001::/home/osapitest:/bin/sh\n"),
	behavior.Exists("/etc/group", "root:x:0:\nosapitest:x:1001:\n"),
	behavior.Exists("/etc/shadow", "root:*:19000:0:99999:7:::\nosapitest:!:19000:0:99999:7:::\n"),
}

// outsideHome is a host where the home of osapitest is not in /home, as the
// home of a system user is not, so the agent reads its keys through gohai.
var outsideHome = []behavior.ExampleOption{
	behavior.Exists("/etc/passwd", "root:x:0:0:root:/root:/bin/bash\n"+
		"osapitest:x:999:999::/var/lib/osapitest:/usr/sbin/nologin\n"),
	behavior.Exists("/etc/group", "root:x:0:\nosapitest:x:999:\n"),
	behavior.Exists("/etc/shadow", "root:*:19000:0:99999:7:::\nosapitest:!:19000:0:99999:7:::\n"),
}

// outsideKeys is the file of osapitest on the host outsideHome.
const outsideKeys = "/var/lib/osapitest/.ssh/authorized_keys"

// with is the host of osapitest and more, for a write: the user behavior
// adds osapitest first, as a live host needs. This host has it already.
func with(
	more ...behavior.ExampleOption,
) []behavior.ExampleOption {
	return append(
		append(slices.Clone(osapitest), behavior.After(user.CreateInput{Name: "osapitest"})),
		more...)
}

// Behavior is the authorized SSH keys of a user.
var Behavior = behavior.Register(behavior.Define(
	Name, "The authorized SSH keys of a user",
	behavior.Title("User SSH key"),
	behavior.Node,
	behavior.API,
	behavior.Area(types.AreaSecurity),
	behavior.CLI,
	behavior.Of(user.Behavior),
	behavior.Requires(user.Behavior),
	behavior.Platform(behavior.PlatformLinux, newLinux),
	// gohai reads the key files from sshd -T, and the users from getent
	// passwd. It falls back to ~/.ssh/authorized_keys and
	// /etc/passwd when a host does not have them.
	behavior.RunsIfPresent("getent", "sshd"),
	behavior.Writes("/home/*/.ssh/authorized_keys"),
	// The keys are in the home of each user, which the sandbox of the agent
	// hides.
	behavior.Relaxes(behavior.ProtectHome),
	// Root reads and writes the file of the user, through these steps.
	behavior.Options(steps()...),
	behavior.Read("list", List).
		Describe("List the authorized SSH keys of a user").
		Explain("Reads ~/.ssh/authorized_keys of the user, and gives the type, the SHA256 "+
			"fingerprint, the comment and the options of each key, with the value of a "+
			"command= or an environment= option removed. Root reads "+
			"the file of a user whose home is in /home, such as /home/osapitest, in the "+
			"privileged step keys, "+
			"which gives only the public keys, so a file that only the user can read has "+
			"its keys here. The step refuses root and each user with uid 0. For each "+
			"other user, the agent reads the file through gohai, not as "+
			"root, so a file that only the user can read has no keys there, and each key "+
			"it reads carries a warning that says so. A user with "+
			"no file has no keys. A user that the host does not have is not found.").
		Example("A user with keys", ListInput{Name: "osapitest"},
			[]Key{
				{Type: "ssh-ed25519", Fingerprint: fp1, Comment: "osapitest@example"},
				{
					Type:        "ssh-ed25519",
					Fingerprint: fp2,
					Comment:     "other@example",
					Options:     `from="192.0.2.0/24"`,
				},
			},
			append(slices.Clone(osapitest),
				behavior.Exists(
					authorizedKeys,
					key1+"\n# a comment\n"+`from="192.0.2.0/24" `+key2+"\n",
				), behavior.Live("name", behavior.FactUser))...).
		Example("A user outside /home with keys, read as the agent", ListInput{Name: "osapitest"},
			[]Key{{
				Type: "ssh-ed25519", Fingerprint: fp1, Comment: "osapitest@example",
				Warnings: agentWarnings,
			}},
			append(slices.Clone(outsideHome),
				behavior.Exists(outsideKeys, key1+"\n"),
				behavior.Live("name", behavior.FactUser))...).
		Example("A user with no keys", ListInput{Name: "osapitest"}, []Key{},
			append(slices.Clone(osapitest), behavior.Live("name", behavior.FactUser))...).
		Fails("A user that the host does not have", ListInput{Name: "nobody"}, "not found",
			osapitest...).
		Example("A host key that gohai cannot read", ListInput{Name: "osapitest"},
			[]Key{{
				Type: "ssh-ed25519", Fingerprint: fp1, Comment: "osapitest@example",
				Warnings: agentWarnings,
			}},
			append(slices.Clone(outsideHome),
				behavior.Exists("/etc/ssh/ssh_host_ed25519_key.pub", "ssh-ed25519"),
				behavior.Exists(outsideKeys, key1+"\n"),
				behavior.Live("name", behavior.FactUser))...).
		Fails("A name that is not a user name", ListInput{Name: "Bad;name"}, "name").
		Fails("A name over 32 characters", ListInput{Name: strings.Repeat("a", 33)}, "max"),
	behavior.Write("create", Create).
		AdminOnly().
		Describe("Add an authorized SSH key to a user").
		Explain("Root adds the key line to the end of ~/.ssh/authorized_keys of the user, in "+
			"the privileged step add, and makes "+
			"the directory and the file if they are missing, with modes 700 and 600, owned by "+
			"the user. A key that the file has already, by its fingerprint, does not change "+
			"it. A line with no public key is refused. A user that the host does not have is "+
			"not found.").
		Example("Add a key", CreateInput{Name: "osapitest", Key: key1},
			Result{Fingerprint: fp1, Changed: true},
			with(
				behavior.Wrote(authorizedKeys, key1+"\n"),
				behavior.Reads(ListInput{Name: "osapitest"}, Key{Fingerprint: "SHA256:mnpIO1El26FsWnOeLzppADcNXgXRNHh9MPNPLPvSCwk", Comment: "osapitest@example"}),
			)...,
		).
		Example("Add a second key", CreateInput{Name: "osapitest", Key: key2},
			Result{Fingerprint: fp2, Changed: true},
			with(
				behavior.After(CreateInput{Name: "osapitest", Key: key1}),
				behavior.Wrote(authorizedKeys, key1+"\n"+key2+"\n"),
				behavior.Reads(ListInput{Name: "osapitest"}, Key{Fingerprint: "SHA256:a5CeY6Lh3ZXkJOqGyuwb24kQeVjgag1gc9ujzv++nhE", Comment: "other@example"}),
			)...,
		).
		Example("A key after a last line with no line break", CreateInput{Name: "osapitest", Key: key2},
			Result{Fingerprint: fp2, Changed: true},
			with(
				behavior.Exists(authorizedKeys, key1),
				behavior.Wrote(authorizedKeys, key1+"\n"+key2+"\n"),
				behavior.Reads(ListInput{Name: "osapitest"}, Key{Fingerprint: "SHA256:a5CeY6Lh3ZXkJOqGyuwb24kQeVjgag1gc9ujzv++nhE"}),
			)...,
		).
		Example("A key the user has", CreateInput{Name: "osapitest", Key: key1},
			Result{Fingerprint: fp1},
			with(
				behavior.After(CreateInput{Name: "osapitest", Key: key1}),
				behavior.Reads(ListInput{Name: "osapitest"}, Key{Fingerprint: "SHA256:mnpIO1El26FsWnOeLzppADcNXgXRNHh9MPNPLPvSCwk"}),
			)...,
		).
		Fails("A line with no public key", CreateInput{Name: "osapitest", Key: "not a key"},
			"not an SSH public key", with()...).
		Fails("A key that is not base64", CreateInput{Name: "osapitest", Key: "ssh-ed25519 !!!"},
			"not an SSH public key", with()...).
		Fails("A user that the host does not have", CreateInput{Name: "nobody", Key: key1},
			"not found", with()...).
		Fails("A name that is not a user name", CreateInput{Name: "Bad;name", Key: key1}, "name").
		Fails("A name over 32 characters", CreateInput{Name: strings.Repeat("a", 33), Key: key1}, "max").
		Fails("A key with a line break", CreateInput{Name: "osapitest", Key: key1 + "\n" + key2},
			"no_linebreak"),
	behavior.Write("delete", Delete).
		AdminOnly().
		Describe("Remove an authorized SSH key of a user").
		Explain("Root removes each line of the key with the fingerprint, in the privileged "+
			"step remove, from ~/.ssh/authorized_keys "+
			"of the user, and keeps the other lines as they are. A key that the file does not "+
			"have, a user with no file, or a user that the host does not have, changes "+
			"nothing. The step writes only the file of a user in /home: a user outside it, "+
			"such as a system user, with no such key changes nothing, and one with the key "+
			"is an error. The file that it writes is owned by the user again, so that sshd "+
			"reads it.").
		Example("Remove a key", DeleteInput{Name: "osapitest", Fingerprint: fp1},
			Result{Fingerprint: fp1, Changed: true},
			with(
				behavior.After(CreateInput{Name: "osapitest", Key: key1}),
				behavior.After(CreateInput{Name: "osapitest", Key: key2}),
				behavior.Wrote(authorizedKeys, key2+"\n"),
				behavior.ReadsNone(ListInput{Name: "osapitest"}, Key{Fingerprint: "SHA256:mnpIO1El26FsWnOeLzppADcNXgXRNHh9MPNPLPvSCwk"}, "fingerprint"),
			)...,
		).
		Example("A key the user does not have", DeleteInput{Name: "osapitest", Fingerprint: fp2},
			Result{Fingerprint: fp2},
			with(
				behavior.After(CreateInput{Name: "osapitest", Key: key1}),
				behavior.ReadsNone(ListInput{Name: "osapitest"}, Key{Fingerprint: "SHA256:a5CeY6Lh3ZXkJOqGyuwb24kQeVjgag1gc9ujzv++nhE"}, "fingerprint"),
			)...,
		).
		Example("A user that the host does not have", DeleteInput{Name: "nobody", Fingerprint: fp1},
			Result{Fingerprint: fp1}, with(
				behavior.NoReadBack("the user nobody has no keys of osapi, and the read of a user that has no home fails"),
			)...,
		).
		Fails("A fingerprint that is not SHA256", DeleteInput{Name: "osapitest", Fingerprint: "MD5:aa"},
			"fingerprint").
		Fails("A fingerprint with a line break",
			DeleteInput{Name: "osapitest", Fingerprint: fp1 + "\n" + fp2}, "no_linebreak").
		Fails("A name that is not a user name", DeleteInput{Name: "Bad;name", Fingerprint: fp1}, "name").
		Fails("A name over 32 characters",
			DeleteInput{Name: strings.Repeat("a", 33), Fingerprint: fp1}, "max"),
))
