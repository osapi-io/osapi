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

// Package skills writes the skills compiled into osapi into a repository, for
// the agent tools that read them.
package skills

import (
	"bytes"
	// embed gives Section its text, from section.md.
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/avfs/avfs"
)

// Tool is an agent tool osapi can install skills for.
type Tool struct {
	// Name is what --tool takes.
	Name string
	// SkillsDir is where the tool reads skills, relative to the repository.
	SkillsDir string
	// Pointer is the file that the tool reads in each session in place of
	// AGENTS.md, which gets a section that imports AGENTS.md, or "" for a
	// tool that reads AGENTS.md.
	Pointer string
}

// Tools are the supported tools, by name.
var Tools = map[string]Tool{
	"claude": {Name: "claude", SkillsDir: ".claude/skills", Pointer: "CLAUDE.md"},
	"codex":  {Name: "codex", SkillsDir: ".agents/skills"},
}

// Instructions is the file of each tool where osapi keeps its section.
const Instructions = "AGENTS.md"

// Status says what Install did to one file, or with check, what it would do.
type Status string

const (
	// Created means the file did not exist.
	Created Status = "created"
	// Updated means the file existed with different content.
	Updated Status = "updated"
	// Unchanged means the file already had this content.
	Unchanged Status = "unchanged"
	// Removed means the file was left over from an older osapi.
	Removed Status = "removed"
)

// Result is one file Install looked at.
type Result struct {
	Path   string `json:"path"   label:"File"`
	Status Status `json:"status"`
}

// The markers around osapi's section of an instructions file. Everything
// between them is osapi's and is rewritten on every install; everything
// outside them is the repository's own and is never touched.
const (
	beginMarker = "<!-- osapi:begin -->"
	endMarker   = "<!-- osapi:end -->"
)

// Section is osapi's section of AGENTS.md, between the markers. It names
// the commands and the skills, and copies no rule, so it changes only when
// they move. just md-fmt formats section.md, so a repository that formats
// its markdown with mdformat does not change it, and a check stays clean.
//
//go:embed section.md
var Section string

// pointer is the section of a Pointer file: an import of AGENTS.md.
const pointer = beginMarker + "\n\n@" + Instructions + "\n\n" + endMarker + "\n"

// Install writes every skill in src, a directory of skills, into root for each
// tool, removes files an older osapi wrote that this one no longer ships,
// writes osapi's section of AGENTS.md, and a section that imports AGENTS.md
// in the Pointer file of each tool that has one. Running it again is how the
// skills are upgraded to match the binary. With check, Install changes no
// file, and gives the status that each file would get: each one that is not
// Unchanged is not current.
func Install(
	vfs avfs.VFS,
	root string,
	tools []Tool,
	src fs.FS,
	check bool,
) ([]Result, error) {
	var results []Result

	for _, tool := range tools {
		r, err := installSkills(vfs, root, tool, src, check)
		if err != nil {
			return results, err
		}
		results = append(results, r...)
	}
	if len(tools) == 0 {
		return results, nil
	}
	status, err := writeSection(vfs, filepath.Join(root, Instructions), Section, check)
	if err != nil {
		return results, err
	}
	results = append(results, Result{Path: Instructions, Status: status})
	for _, tool := range tools {
		if tool.Pointer == "" {
			continue
		}
		status, err := writePointer(vfs, filepath.Join(root, tool.Pointer), check)
		if err != nil {
			return results, err
		}
		results = append(results, Result{Path: tool.Pointer, Status: status})
	}

	return results, nil
}

func installSkills(
	vfs avfs.VFS,
	root string,
	tool Tool,
	src fs.FS,
	check bool,
) ([]Result, error) {
	var results []Result
	shipped := map[string]bool{}
	skillDirs := map[string]bool{}

	err := fs.WalkDir(src, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		skillDirs[strings.SplitN(p, "/", 2)[0]] = true

		data, err := fs.ReadFile(src, p)
		if err != nil {
			return err
		}

		rel := path.Join(tool.SkillsDir, p)
		shipped[rel] = true
		status, err := writeFile(vfs, filepath.Join(root, filepath.FromSlash(rel)), data, check)
		if err != nil {
			return err
		}
		results = append(results, Result{Path: rel, Status: status})

		return nil
	})
	if err != nil {
		return results, fmt.Errorf("install skills for %s: %w", tool.Name, err)
	}

	removed, err := removeStale(vfs, root, tool, skillDirs, shipped, check)

	return append(results, removed...), err
}

// removeStale deletes files inside osapi's own skill directories that this
// version does not ship. Other skills in the same tool directory are not
// osapi's and are left alone.
func removeStale(
	vfs avfs.VFS,
	root string,
	tool Tool,
	skillDirs map[string]bool,
	shipped map[string]bool,
	check bool,
) ([]Result, error) {
	var results []Result

	names := make([]string, 0, len(skillDirs))
	for n := range skillDirs {
		names = append(names, n)
	}
	sort.Strings(names)

	for _, name := range names {
		dir := filepath.Join(root, filepath.FromSlash(path.Join(tool.SkillsDir, name)))
		_, err := vfs.Stat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			// With check, the directory of a skill that is not installed
			// is not there, and has no file of an older osapi.
			continue
		}
		if err != nil {
			return results, fmt.Errorf("read %s: %w", dir, err)
		}
		err = avfs.WalkDir(vfs, dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			//nolint:errcheck // p is under root, which the walk starts at
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			if shipped[rel] {
				return nil
			}
			if !check {
				if err := vfs.Remove(p); err != nil {
					return err
				}
			}
			results = append(results, Result{Path: rel, Status: Removed})

			return nil
		})
		if err != nil {
			return results, fmt.Errorf("remove stale skill files: %w", err)
		}
	}

	return results, nil
}

// writeFile writes data to p, and tells what changed. With check, it tells
// what would change, and writes nothing.
func writeFile(
	vfs avfs.VFS,
	p string,
	data []byte,
	check bool,
) (Status, error) {
	old, err := vfs.ReadFile(p)
	if err == nil && bytes.Equal(old, data) {
		return Unchanged, nil
	}
	status := Updated
	if err != nil {
		status = Created
	}
	if check {
		return status, nil
	}

	if err := vfs.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", fmt.Errorf("create %s: %w", filepath.Dir(p), err)
	}
	if err := vfs.WriteFile(p, data, 0o644); err != nil {
		return "", fmt.Errorf("write %s: %w", p, err)
	}

	return status, nil
}

// writeSection puts text, a section between the markers, in an
// instructions file: replacing the one between the markers, or appending one
// when there is none. A file with one marker, or with the end before the
// begin, is an error: appending to it would add one more section on each run.
func writeSection(
	vfs avfs.VFS,
	p string,
	text string,
	check bool,
) (Status, error) {
	old, err := vfs.ReadFile(p)
	if err != nil {
		return writeFile(vfs, p, []byte(text), check)
	}

	content := string(old)
	begin := strings.Index(content, beginMarker)
	end := strings.Index(content, endMarker)

	var next string
	switch {
	case (begin >= 0) != (end >= 0) || end < begin:
		return "", fmt.Errorf(
			"the osapi markers in %s are not a pair: fix them or remove them",
			p,
		)
	case begin >= 0:
		after := content[end+len(endMarker):]
		after = strings.TrimPrefix(after, "\n")
		next = content[:begin] + text + after
	default:
		sep := "\n"
		if strings.HasSuffix(content, "\n") || content == "" {
			sep = ""
		}
		if content != "" {
			sep += "\n"
		}
		next = content + sep + text
	}

	return writeFile(vfs, p, []byte(next), check)
}

// writePointer puts the section that imports AGENTS.md in the Pointer file p,
// unless the text of the repository in p already imports it.
func writePointer(
	vfs avfs.VFS,
	p string,
	check bool,
) (Status, error) {
	if old, err := vfs.ReadFile(p); err == nil && importsInstructions(string(old)) {
		return Unchanged, nil
	}

	return writeSection(vfs, p, pointer, check)
}

// importsInstructions tells whether content, outside osapi's section, has a
// line that imports AGENTS.md.
func importsInstructions(
	content string,
) bool {
	begin, end := strings.Index(content, beginMarker), strings.Index(content, endMarker)
	if begin >= 0 && end > begin {
		content = content[:begin] + content[end+len(endMarker):]
	}
	for line := range strings.Lines(content) {
		if strings.TrimSpace(line) == "@"+Instructions {
			return true
		}
	}

	return false
}
