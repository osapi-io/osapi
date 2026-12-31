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

package directory

import (
	"strings"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// Settings is the configuration of directory, under behaviors.directory.
type Settings struct {
	// Writes is the write allowlist of directory: a path that a request writes or
	// removes is one of them or below one.
	Writes []string `mapstructure:"writes" doc:"The write allowlist of directory: the trees, as path.Match patterns that end in /**, of each path that a request writes or removes. The steps of directory, the sandbox of their unit and their AppArmor profile hold the default, so a list here can only be shorter." validate:"required,dive,startswith=/"`
}

// defaults are the settings of directory when nothing sets them: the trees where
// an application keeps its config and its data.
var defaults = Settings{Writes: []string{
	"/etc/**", "/opt/**", "/srv/**", "/usr/local/etc/**", "/usr/local/share/**",
	"/var/lib/**", "/var/www/**",
}}

// writes are the paths that directory writes, as the patterns of the steps: the
// default of the write allowlist. The policy of the units of the steps
// comes from them.
var writes = defaults.Writes

// tagWrites is the rule of a path that a request writes: it is in the write
// allowlist.
const tagWrites = "directory_writes"

// allowed reports whether the path p is in the write allowlist of the
// config, or of the defaults before the config is read.
func allowed(
	p string,
) bool {
	list := defaults.Writes
	if b := internalbehavior.Lookup("directory"); b != nil {
		if s, ok := b.CurrentSettings().(Settings); ok {
			list = s.Writes
		}
	}
	for _, w := range list {
		if internalbehavior.MatchWrite(w, p) {
			return true
		}
	}

	return false
}

// allowlist is the option of the rule tagWrites.
func allowlist() behavior.Option {
	return behavior.RequestValidator(tagWrites, allowed,
		func(t behavior.Target) {
			t.Describe(
				"It is in the write allowlist of directory, behaviors.directory.writes, or below " +
					"a path of it: by default " + strings.Join(defaults.Writes, ", ") + ".",
			)
		},
		"is not in behaviors.directory.writes, the write allowlist of directory")
}
