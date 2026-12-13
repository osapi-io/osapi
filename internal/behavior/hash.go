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

package behavior

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

// declaration is what the hash of a behavior covers: each call, each step
// with its checks, and the settings that its units relax.
type declaration struct {
	Name    string
	Calls   []*RootCall
	Steps   []stepDeclaration
	Relaxed []Relax
	Groups  []string
	Uses    []Use
}

// stepDeclaration is what the hash of a step covers.
type stepDeclaration struct {
	Name    string
	Args    []*PrivilegedArg
	Refused []string
	Writes  []string
	Runs    []string
	Caps    []string
	Relaxed []Relax
	RootEq  bool
	Read    bool
	Runtime time.Duration
}

// DeclarationsHash is the SHA-256 of what each registered behavior runs as
// root, in hex. The agent sends it with each request, and the broker
// refuses a request whose hash is not its own: after an upgrade, the broker
// has the new binary at once, and an agent that did not restart has the
// old one.
func DeclarationsHash() string {
	behaviors := All()
	all := make([]declaration, 0, len(behaviors))
	for _, b := range behaviors {
		d := declaration{
			Name: b.Name, Calls: b.EachRootCall(), Relaxed: b.Relaxed,
			Groups: b.GroupNames, Uses: b.Uses,
		}
		for _, s := range b.Steps {
			d.Steps = append(d.Steps, stepDeclaration{
				Name:    s.Name,
				Args:    s.Args,
				Refused: s.Refused,
				Writes:  s.WritePaths,
				Runs:    s.RunsPrograms,
				Caps:    s.Caps,
				Relaxed: s.Relaxed,
				RootEq:  s.RootEq,
				Read:    s.ReadOnly,
				Runtime: s.Runtime,
			})
		}
		all = append(all, d)
	}
	//nolint:errcheck // the declarations are strings, lists and flags, which marshal
	data, _ := json.Marshal(all)
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}
