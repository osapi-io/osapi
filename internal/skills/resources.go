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

package skills

import (
	"embed"
	"io/fs"
)

// The skill files that this package owns. resources/skills has the skills
// that osapi skill install installs. resources/dev-skills has the skills for a person
// who changes osapi itself, such as build-a-behavior. Each skill keeps all of
// its files in its directory, also its evals/.
//
//go:embed resources/skills resources/dev-skills
var resources embed.FS

// Installed returns the skills that osapi skill install installs, one directory for each
// skill.
func Installed() fs.FS {
	//nolint:errcheck // a valid path of the embed
	sub, _ := fs.Sub(resources, "resources/skills")

	return sub
}

// Dev returns the skills for a person who changes osapi itself. osapi skill install does
// not install them. osapi skill serves them.
func Dev() fs.FS {
	//nolint:errcheck // a valid path of the embed
	sub, _ := fs.Sub(resources, "resources/dev-skills")

	return sub
}
