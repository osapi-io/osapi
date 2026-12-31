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

// Package file is the file behavior: it deploys the objects of the object
// store to a host, through the object and managedfile behaviors, and
// reads how a deployed file is against what osapi wrote. The controller's
// file endpoints upload, list and delete the objects.
//
//nolint:goconst // the example data of the definition
package file

import (
	"strings"

	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/object"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// notAContentType is a content type that the behavior refuses, for its
// Fails.
const notAContentType = "zip"

// plainMode is the mode of a file: three octal digits, with no setuid, setgid
// or sticky bit, so the first of four is 0.
const plainMode = `^0?[0-7]{3}$`

// The objects and the path of the examples. The integration test runs the
// write examples as root on CI's runner; nothing there has this path.
const (
	path     = "/etc/osapi-file-example.conf"
	raw      = "listen 8080\n"
	tmpl     = "host {{ .Hostname }} port {{ .Vars.port }}\n"
	rendered = "host test-host port 8080\n"
	rawSHA   = "0083dacc561dfd01081d8554269e201f4b60fe597ab9892977bfde81da46ef60"
	tmplSHA  = "28ef41e1ff26302a25da25eaa7b2762f2d55d0fdc0631a4f6a8c380d2b8640d4"
)

var (
	stored   = behavior.Stored("example.conf", raw, types.ContentRaw)
	template = behavior.Stored("example.conf.tmpl", tmpl, types.ContentTemplate)
	deployed = UpdateInput{ObjectName: "example.conf", Path: path}
)

// Behavior is the file definition.
var Behavior = behavior.Register(behavior.Define(
	"file",
	"Files of the object store, deployed to the host",
	behavior.Node,
	behavior.API,
	behavior.Area(types.AreaConfig),
	behavior.CLI,
	behavior.Requires(object.Behavior),
	behavior.Requires(managedfile.Behavior),
	behavior.Platform(behavior.PlatformLinux, newLinux),
	// It writes the path its caller names, in its write allowlist.
	behavior.Config(defaults),
	behavior.Writes(writes...),
	allowlist(),
	// Root writes the file, through these steps. A file at each path is
	// root.
	behavior.Options(managedfile.Steps(true, writes...)...),
	sumStep(),
	behavior.Validator(
		"plain_mode",
		pattern.New(plainMode).MatchString,
		func(t behavior.Target) { t.Pattern(plainMode) },
		"has a setuid, setgid or sticky bit, which file never sets",
	),
	behavior.Read("get", GetStatus).
		Describe("Show whether a deployed file holds what osapi wrote").
		Explain("Compares the file on the host with the record that osapi keeps of what it "+
			"deployed: in-sync when they agree, drifted when something changed the file, "+
			"missing when no file is at the path, and unmanaged when a file is there that "+
			"osapi did not deploy or undeployed. A deployed path that is a directory is refused.").
		Example("A deployed file", StatusInput{Path: path},
			Status{Path: path, State: InSync, SHA256: rawSHA},
			stored,
			behavior.After(deployed),
		).
		Example("A file that osapi did not deploy", StatusInput{Path: path},
			Status{Path: path, State: Unmanaged},
			behavior.Exists(path, "by hand\n"),
		).
		Example("A path with no file", StatusInput{Path: path},
			Status{Path: path, State: Missing},
		).
		Example("A file that osapi undeployed", StatusInput{Path: path},
			Status{Path: path, State: Missing},
			stored,
			behavior.After(deployed),
			behavior.After(DeleteInput{Path: path}),
		).
		Fails("A relative path", StatusInput{Path: "etc/example.conf"}, "clean_path"),
	behavior.Write("update", Update).AdminOnly().
		Describe("Deploy an object of the object store, or content, to a path").
		Explain("Writes the object, or the content of the input, at the path with its mode "+
			"and ownership, and keeps a record of it. Content reads no object, so a host "+
			"with no object store deploys it. A template object, or content_type template, "+
			"is rendered first with "+
			".Fact, .Vars and .Hostname. The record keeps the SHA-256 of the object as it "+
			"was read. A path of osapi is refused: its binary, its units of systemd, and each "+
			"path under /etc/osapi, /var/lib/osapi and /run/osapi, which osapi install writes. "+
			"A path outside the write allowlist, behaviors.file.writes, is refused too: by "+
			"default /etc, /opt, /srv, /usr/local/etc, /usr/local/share, /var/lib and /var/www. "+
			"A mode with a setuid, setgid or sticky bit is refused. "+
			"A file that holds the content, mode and owner already, from the same "+
			"object, does not change and reports changed: false. osapi client file stale "+
			"list compares the object now with that SHA-256, so it shows the deployments "+
			"whose object changed since.").
		Example("Deploy a file", deployed,
			UpdateResult{Path: path, SHA256: rawSHA, Changed: true},
			stored,
			behavior.Wrote(path, raw),
			behavior.Reads(StatusInput{Path: "/etc/osapi-file-example.conf"}, Status{Path: "/etc/osapi-file-example.conf", State: "in-sync", SHA256: "0083dacc561dfd01081d8554269e201f4b60fe597ab9892977bfde81da46ef60"}),
		).
		Example("Render a template",
			UpdateInput{
				ObjectName: "example.conf.tmpl",
				Path:       path,
				Vars:       map[string]string{"port": "8080"},
			},
			UpdateResult{Path: path, SHA256: tmplSHA, Changed: true},
			template,
			behavior.Wrote(path, rendered),
			behavior.Reads(StatusInput{Path: "/etc/osapi-file-example.conf"}, Status{Path: "/etc/osapi-file-example.conf", State: "in-sync"}),
		).
		Example("A file that holds the object", deployed,
			UpdateResult{Path: path, SHA256: rawSHA},
			stored,
			behavior.After(deployed),
			behavior.Reads(StatusInput{Path: "/etc/osapi-file-example.conf"}, Status{Path: "/etc/osapi-file-example.conf", State: "in-sync", SHA256: "0083dacc561dfd01081d8554269e201f4b60fe597ab9892977bfde81da46ef60"}),
		).
		Example("Deploy content with no object",
			UpdateInput{Content: raw, Path: path, Mode: "0600"},
			UpdateResult{Path: path, SHA256: rawSHA, Changed: true},
			behavior.Wrote(path, raw),
			behavior.Reads(StatusInput{Path: "/etc/osapi-file-example.conf"}, Status{Path: "/etc/osapi-file-example.conf", State: "in-sync", SHA256: "0083dacc561dfd01081d8554269e201f4b60fe597ab9892977bfde81da46ef60"}),
		).
		Fails("A relative path", UpdateInput{ObjectName: "example.conf", Path: "etc/x"}, "clean_path").
		Fails("A path that is not clean",
			UpdateInput{ObjectName: "example.conf", Path: "/etc/../example.conf"}, "clean_path").
		Fails("A path of osapi",
			UpdateInput{
				ObjectName: "example.conf",
				Path:       "/etc/osapi/osapi.yaml",
			}, "not_osapi_path").
		Fails("A path outside the write allowlist",
			UpdateInput{ObjectName: "example.conf", Path: "/usr/bin/example"}, tagWrites).
		Fails("No object and no content", UpdateInput{Path: path}, "required_without").
		Fails("An object and content",
			UpdateInput{ObjectName: "example.conf", Content: raw, Path: path}, "excluded_with").
		Fails("Content over 1 MiB",
			UpdateInput{Content: strings.Repeat("a", 1048577), Path: path}, "max").
		Fails("A template that reads the facts as a whole",
			UpdateInput{
				Content:     "{{ .Facts.architecture }}",
				ContentType: types.ContentTemplate,
				Path:        path,
			}, "template").
		Fails("A template that reads a key that is not a fact key",
			UpdateInput{
				Content:     `{{ .Fact "custom.gateway" }}`,
				ContentType: types.ContentTemplate,
				Path:        path,
			}, "template").
		Fails("A template that reads a field that a fact does not have",
			UpdateInput{
				Content:     `{{ range .Fact "interfaces" }}{{ .Nmae }}{{ end }}`,
				ContentType: types.ContentTemplate,
				Path:        path,
			}, "template").
		Fails("A mode that is not octal",
			UpdateInput{ObjectName: "example.conf", Path: path, Mode: "rw-r--r--"}, "file_mode").
		Fails("A mode with a setuid bit",
			UpdateInput{ObjectName: "example.conf", Path: path, Mode: "4755"}, "plain_mode").
		Fails("An object name longer than 255 characters",
			UpdateInput{ObjectName: strings.Repeat("a", 256), Path: path}, "max").
		Fails("A group that is an option",
			UpdateInput{ObjectName: "example.conf", Path: path, Group: "-r"}, "account_name").
		Fails("An owner that is an option",
			UpdateInput{ObjectName: "example.conf", Path: path, Owner: "-r"}, "account_name").
		Fails("A content type that is neither",
			UpdateInput{
				ObjectName:  "example.conf",
				Path:        path,
				ContentType: notAContentType,
			}, "enum").
		Fails("A var with a line break, which would add a line to the file",
			UpdateInput{
				ObjectName: "example.conf.tmpl",
				Path:       path,
				Vars:       map[string]string{"port": "8080\nlisten = 0.0.0.0"},
			},
			"line breaks").
		Fails("A var name with a line break, which would add a line to the file",
			UpdateInput{
				ObjectName: "example.conf.tmpl",
				Path:       path,
				Vars:       map[string]string{"port\nlisten = 0.0.0.0": "8080"},
			},
			"line breaks"),
	behavior.Write("delete", Delete).AdminOnly().
		Describe("Remove a file that osapi deployed").
		Explain("Removes the file and keeps its record, marked undeployed, so status reports "+
			"missing. A path that osapi did not deploy, or deleted already, does not "+
			"change and reports changed: false. A path of osapi, and a path outside the write "+
			"allowlist, are refused, as update refuses them. The object stays in the object "+
			"store.").
		Example("Remove a deployed file", DeleteInput{Path: path},
			DeleteResult{Path: path, Changed: true},
			stored,
			behavior.After(deployed),
			behavior.Removed(path),
			behavior.Reads(StatusInput{Path: "/etc/osapi-file-example.conf"}, Status{Path: "/etc/osapi-file-example.conf", State: "missing"}, "path", "state"),
		).
		Example("A path that osapi did not deploy", DeleteInput{Path: path},
			DeleteResult{Path: path},
			behavior.ReadsNone(StatusInput{Path: "/etc/osapi-file-example.conf"}, Status{Path: "/etc/osapi-file-example.conf", State: "in-sync"}, "path", "state"),
		).
		Fails("A relative path", DeleteInput{Path: "etc/x"}, "clean_path").
		Fails("A path of osapi", DeleteInput{Path: "/etc/osapi/osapi.yaml"}, "not_osapi_path").
		Fails("A path outside the write allowlist", DeleteInput{Path: "/usr/bin/example"},
			tagWrites),
))
