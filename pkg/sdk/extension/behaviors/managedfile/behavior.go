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

// Package managedfile is the managedfile behavior: files osapi writes on a
// host and keeps a record of, so it can tell its own files from the rest,
// leave a file alone when it already holds what was asked, and stop managing
// one. It is internal: other behaviors require it, such as sysctl, and call
// its methods on the same host.
package managedfile

import "github.com/osapi-io/osapi/pkg/sdk/extension/behavior"

// The values that several examples share.
const (
	exampleSHA256  = "b6ac5bc39377e44ee783dff946f6703a994f5eb31a438e69dc0735b40060d2e8"
	exampleKey     = "setting"
	exampleContent = "on\n"
	examplePath    = "etc/app.conf"
)

// notAContentType is a content type that the behavior refuses, for its
// Fails.
const notAContentType = "zip"

// path and token are where the examples write. staged and stagedSHA are a
// staged file of the examples that fail.
const (
	path      = "/etc/osapi/example.conf"
	token     = "/etc/myapp/token"
	staged    = "0123456789abcdef0123456789abcdef"
	stagedSHA = "b6ac5bc39377e44ee783dff946f6703a994f5eb31a438e69dc0735b40060d2e8"
)

// Behavior is the managedfile definition.
var Behavior = behavior.Register(behavior.Define(
	Name, "Files osapi writes on a host and keeps a record of",
	behavior.Title("Managed file"),
	behavior.Node,
	behavior.Internal,
	behavior.Platform(behavior.PlatformDebian, newDebian),
	// The file writes are the same on each Linux family, so certificate can
	// write a CA on RHEL and Fedora too.
	behavior.Platform(behavior.PlatformLinux, newDebian),
	// Root writes the file, through these steps. A behavior that requires
	// managedfile declares its own, held to its own paths, and writes
	// through them with Through. These hold each path, so they are root
	// equivalent.
	behavior.Options(Steps(true, "*")...),
	Copy(true, "*"),
	behavior.Config(defaults),
	// It writes the path its caller names. Each behavior that requires it
	// declares the paths it writes through it.
	behavior.Writes("*"),
	behavior.KeepsState,
	behavior.Read("get", Get).
		Describe("Read the record of a file osapi wrote").
		Example("A file osapi wrote", GetInput{Path: path},
			Record{
				Path:     path,
				SHA256:   exampleSHA256,
				Metadata: map[string]string{exampleKey: "on"},
				Mode:     "0644",
			},
			behavior.After(UpdateInput{Path: path, Content: exampleContent, Metadata: map[string]string{exampleKey: "on"}}),
		).
		Example("A file osapi stopped managing", GetInput{Path: path},
			Record{
				Path:       path,
				SHA256:     exampleSHA256,
				Metadata:   map[string]string{exampleKey: "on"},
				Undeployed: true,
				Mode:       "0644",
			},
			behavior.After(UpdateInput{Path: path, Content: exampleContent, Metadata: map[string]string{exampleKey: "on"}}),
			behavior.After(DeleteInput{Path: path}),
		).
		Fails("A file osapi never wrote", GetInput{Path: path}, "not managed").
		Fails("A relative path", GetInput{Path: examplePath}, "want an absolute path"),
	behavior.Read("status", Status).Key("path").
		Describe("Read the state of a path and the record osapi keeps of it").
		Example("A file osapi wrote", GetInput{Path: path},
			StatusResult{State: StateManaged, Deployed: true, Record: Record{
				Path:     path,
				SHA256:   exampleSHA256,
				Metadata: map[string]string{exampleKey: "on"},
				Mode:     "0644",
			}},
			behavior.After(UpdateInput{Path: path, Content: exampleContent, Metadata: map[string]string{exampleKey: "on"}}),
		).
		Example("A file osapi did not write", GetInput{Path: path},
			StatusResult{State: StateUnmanaged, Record: Record{Path: path}},
			behavior.Exists(path, exampleContent),
		).
		Example("A path with no file and no record", GetInput{Path: path},
			StatusResult{State: StateMissing, Record: Record{Path: path}},
		).
		Example("A file osapi stopped managing", GetInput{Path: path},
			StatusResult{State: StateMissing, Record: Record{
				Path:       path,
				SHA256:     exampleSHA256,
				Metadata:   map[string]string{exampleKey: "on"},
				Undeployed: true,
				Mode:       "0644",
			}},
			behavior.After(UpdateInput{Path: path, Content: exampleContent, Metadata: map[string]string{exampleKey: "on"}}),
			behavior.After(DeleteInput{Path: path}),
		).
		Fails("A relative path", GetInput{Path: examplePath}, "want an absolute path"),
	behavior.Write("update", Update).
		Describe("Write a file and keep a record of it").
		Explain("Leaves a file already holding the content alone and reports changed: false "+
			"when its record has the same metadata and object. A file edited by hand is put "+
			"back. New metadata, or a new object or object checksum, changes only the record. "+
			"A path with no record, or an undeployed one, gets its record before the file, "+
			"so a write that stops between the two is finished by the next write.").
		Example("A new file", UpdateInput{Path: path, Content: exampleContent},
			Result{Path: path, Changed: true},
			behavior.Wrote(path, exampleContent),
		).
		Example("A secret only root reads",
			UpdateInput{
				Path: token, Content: "s3cret\n", Mode: "0600",
				Owner: "root", Group: "root", Secret: true,
			},
			Result{Path: token, Changed: true},
			behavior.OnPlatform(behavior.PlatformDebian, behavior.PlatformLinux),
			behavior.Exists("/etc/passwd", "root:x:0:0:root:/root:/bin/sh\n"),
			behavior.Exists("/etc/group", "root:x:0:\n"),
			behavior.Wrote(token, "s3cret\n"),
		).
		Fails("A mode that is not octal",
			UpdateInput{Path: path, Content: exampleContent, Mode: "rw-------"}, "invalid mode").
		Fails("A content type that is neither raw nor template",
			UpdateInput{Path: path, Content: exampleContent, ContentType: notAContentType}, "enum").
		Fails("An owner that is not a user name",
			UpdateInput{
				Path:    path,
				Content: exampleContent,
				Owner:   "root;reboot",
			}, "invalid owner").
		Fails("A group that is not a group name",
			UpdateInput{
				Path:    path,
				Content: exampleContent,
				Group:   "wheel;reboot",
			}, "invalid owner or group").
		Fails("A relative path",
			UpdateInput{Path: examplePath, Content: exampleContent}, "want an absolute path").
		Fails("No content and no staged file", UpdateInput{Path: path}, "content").
		Fails("A staged file with a short name",
			UpdateInput{Path: path, Staged: "0a", Size: 1, SHA256: stagedSHA}, "staged").
		Fails("Content and a staged file",
			UpdateInput{Path: path, Content: "on\n", Staged: staged, Size: 1, SHA256: stagedSHA},
			"staged").
		Fails("A staged file with no size",
			UpdateInput{Path: path, Staged: staged, SHA256: stagedSHA}, "size").
		Fails("A staged file with a size below one",
			UpdateInput{Path: path, Staged: staged, Size: -1, SHA256: stagedSHA}, "size").
		Fails("A staged file with no SHA-256",
			UpdateInput{Path: path, Staged: staged, Size: 1}, "sha256").
		Fails("A staged file with a SHA-256 that is not hex",
			UpdateInput{Path: path, Staged: staged, Size: 1, SHA256: "x"}, "sha256").
		Example("A file whose mode was changed by hand",
			UpdateInput{Path: path, Content: exampleContent, Mode: "0600"},
			Result{Path: path, Changed: true},
			behavior.Exists(path, exampleContent),
			behavior.Wrote(path, exampleContent),
		).
		Example("A file edited by hand", UpdateInput{Path: path, Content: exampleContent},
			Result{Path: path, Changed: true},
			behavior.After(UpdateInput{Path: path, Content: exampleContent}),
			behavior.Exists(path, "off\n"),
			behavior.Wrote(path, exampleContent),
		),
	behavior.Write("delete", Delete).
		Describe("Remove a file osapi wrote and stop managing it").
		Explain("Leaves a file osapi has no record of alone, so it never removes what "+
			"it did not write.").
		Fails("A relative path", DeleteInput{Path: examplePath}, "want an absolute path").
		Example("A file osapi wrote", DeleteInput{Path: path},
			Result{Path: path, Changed: true},
			behavior.After(UpdateInput{Path: path, Content: exampleContent}),
			behavior.Removed(path),
		).
		Example("A file osapi never wrote", DeleteInput{Path: path},
			Result{Path: path},
			behavior.Exists(path, "theirs\n"),
		),
))
