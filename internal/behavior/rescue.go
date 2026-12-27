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

import "io/fs"

// Rescue is how the rescue of a pending change puts back the config of a
// provider of the behavior, and applies it: the directory of the config,
// the files of osapi in it, and the commands that the rescue runs. The
// rescue takes each one from here, not from the snapshot of the change, so
// a snapshot cannot name a command.
type Rescue struct {
	// ConfigDir is the directory of the config that the change tried. The
	// rescue copies it before it puts the files back.
	ConfigDir string
	// Files is the path.Match pattern of the names in ConfigDir that osapi
	// writes: the only files that the rescue puts back.
	Files string
	// Extension is the suffix of the files of the config that Check copies.
	Extension string
	// Command is the command that applies the config that the rescue put
	// back, with the copy of the tried config in stateDir, or nil.
	Command func(stateDir string) []string
	// Check is the command that validates a tree of the config, rooted at
	// root, or nil.
	Check func(root string) []string
	// Checkpoint is whether the rescue keeps a checkpoint of NetworkManager
	// for the trial, and rolls it back first.
	Checkpoint bool
	// Load is the command that loads a file that the rescue put back or
	// removed, or nil.
	Load func(path string) []string
	// Up is the command that activates a file that the rescue put back when
	// no checkpoint rolled the device back, or nil.
	Up func(path string) []string
	// Key is the key that a file sets, for a rescue that also sets the key
	// back: a file that the rescue removes leaves its value in the kernel.
	// Nil sets no key back.
	Key func(path string) (string, bool)
	// Perm is the most of the mode of a file that the rescue puts back, or 0
	// for 0600, because a file of a config can hold a secret.
	Perm fs.FileMode
}

// Rescues declares the rescue of the provider of the behavior on platform,
// for a write that is a pending change: the agent starts a rescue unit, and
// the rescue puts the config back unless the change is confirmed. A host
// whose platform has no Rescue gets the one of linux.
func Rescues(
	platform PlatformName,
	r Rescue,
) Option {
	return optionFunc(func(b *Behavior) {
		if b.Rescuers == nil {
			b.Rescuers = map[PlatformName]Rescue{}
		}
		b.Rescuers[platform] = r
	})
}
