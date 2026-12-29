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

// Package eval measures the skills that osapi skill install writes: what
// each one costs an agent, and whether its description loads it.
package eval

import (
	// embed gives BudgetFile its text, from budget.yaml.
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// BudgetFile is budget.yaml: the budget of each skill, and the path of each
// of its common tasks.
//
//go:embed budget.yaml
var BudgetFile []byte

// budget is the most that one skill can cost an agent.
type budget struct {
	// Skill is the most bytes of SKILL.md.
	Skill int `yaml:"skill"`
	// References is the most bytes of all the references together.
	References int `yaml:"references"`
	// Tasks are the common tasks of the skill.
	Tasks []task `yaml:"tasks"`
}

// task is a common task of a skill, with the path that the skill gives an
// agent for it.
type task struct {
	Name string `yaml:"task"`
	// Steps is the most steps of the path.
	Steps int `yaml:"steps"`
	// Bytes is the most bytes that the path makes an agent read.
	Bytes int    `yaml:"bytes"`
	Path  []step `yaml:"path"`
}

// step is one step of a path. One of its fields is set.
type step struct {
	// Read is a file of the skill that the agent reads.
	Read string `yaml:"read"`
	// Ask is a command that describes the binary, such as help or dsl, which
	// the agent runs and reads the output of.
	Ask string `yaml:"ask"`
	// Run is the command of the task.
	Run string `yaml:"run"`
}

// Binary runs the commands of a path.
type Binary interface {
	// Ask runs args, a command that describes the binary, with no osapi
	// before it, and gives its output.
	Ask(args []string) ([]byte, error)
	// Command gives the path of the command of args, such as osapi client
	// node sysctl get, or an error when the binary has no such command or
	// the command has no such flag.
	Command(args []string) (string, error)
}

// Skill is what one skill costs an agent.
type Skill struct {
	Name string
	// Lines are the numbers of SKILL.md, of the references and of each task,
	// each with its budget.
	Lines []string
	// Over are the lines of the parts that cost more than their budget.
	Over []string
}

// Cost measures each skill of src, a directory of skills, against its
// budget in budgetFile, the text of budget.yaml. The skills are sorted by
// name. It fails a command of a row of the table of common tasks of a
// SKILL.md, or of a path, that the binary does not have.
func Cost(
	src fs.FS,
	budgetFile []byte,
	bin Binary,
) ([]Skill, error) {
	var budgets map[string]budget
	if err := yaml.Unmarshal(budgetFile, &budgets); err != nil {
		return nil, fmt.Errorf("budget: %w", err)
	}
	dirs, err := fs.ReadDir(src, ".")
	if err != nil {
		return nil, fmt.Errorf("list skills: %w", err)
	}
	var out []Skill
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		b, ok := budgets[d.Name()]
		if !ok {
			return nil, fmt.Errorf("skill %s has no budget", d.Name())
		}
		delete(budgets, d.Name())
		sk, err := cost(src, d.Name(), b, bin)
		if err != nil {
			return nil, fmt.Errorf("skill %s: %w", d.Name(), err)
		}
		out = append(out, sk)
	}
	if len(budgets) > 0 {
		return nil, fmt.Errorf("budget of %s: no such skill",
			strings.Join(slices.Sorted(maps.Keys(budgets)), ", "))
	}

	return out, nil
}

// cost measures the skill name of src against b.
func cost(
	src fs.FS,
	name string,
	b budget,
	bin Binary,
) (Skill, error) {
	sk := Skill{Name: name}
	files := map[string][]byte{}
	err := fs.WalkDir(src, name, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files[strings.TrimPrefix(p, name+"/")], err = fs.ReadFile(src, p)

		return err
	})
	if err != nil {
		return sk, err
	}
	names := make([]string, 0, len(files))
	refs := 0
	for f, data := range files {
		if f != "SKILL.md" {
			names = append(names, f)
			refs += len(data)
		}
	}
	sort.Strings(names)
	// The table tells the agent to run its command with no help first.
	for _, c := range commonTasks(string(files["SKILL.md"])) {
		if _, err := bin.Command(strings.Fields(c)[1:]); err != nil {
			return sk, fmt.Errorf("common task %s: %w", c, err)
		}
	}
	sk.add(fmt.Sprintf("SKILL.md: %d bytes, budget %d", len(files["SKILL.md"]), b.Skill),
		len(files["SKILL.md"]) > b.Skill)
	sk.add(fmt.Sprintf("references: %d bytes, budget %d", refs, b.References), refs > b.References)
	for _, f := range names {
		sk.add(fmt.Sprintf("  %s: %d bytes", f, len(files[f])), false)
	}
	for _, t := range b.Tasks {
		n, err := walk(t.Path, files, bin)
		if err != nil {
			return sk, fmt.Errorf("task %q: %w", t.Name, err)
		}
		sk.add(fmt.Sprintf("%s: %d steps, budget %d; %d bytes, budget %d",
			t.Name, len(t.Path), t.Steps, n, t.Bytes), len(t.Path) > t.Steps || n > t.Bytes)
	}

	return sk, nil
}

// commonTasks gives the command of each row of the table of common tasks
// of skill, the text of a SKILL.md: the code span of the row that starts
// with osapi.
func commonTasks(
	skill string,
) []string {
	_, table, _ := strings.Cut(skill, "\n## Common tasks\n")
	table, _, _ = strings.Cut(table, "\n## ")
	var out []string
	for _, line := range strings.Split(table, "\n") {
		if _, rest, ok := strings.Cut(line, "| `osapi "); ok {
			c, _, _ := strings.Cut(rest, "`")
			out = append(out, "osapi "+c)
		}
	}

	return out
}

// add adds line to the lines of s, and to its over when over is true.
func (s *Skill) add(
	line string,
	over bool,
) {
	s.Lines = append(s.Lines, line)
	if over {
		s.Over = append(s.Over, strings.TrimSpace(line))
	}
}

// walk follows path through files, the files of a skill, and gives the
// bytes that it makes an agent read. A path starts with SKILL.md, and each
// later step uses only what the agent already has: a file that an earlier
// step links, or a command that an earlier file or output names.
func walk(
	steps []step,
	files map[string][]byte,
	bin Binary,
) (int, error) {
	if len(steps) == 0 || steps[0].Read != "SKILL.md" {
		return 0, errors.New("the path does not start with read: SKILL.md")
	}
	var known strings.Builder
	n := 0
	for i, st := range steps {
		switch {
		case st.Read != "" && st.Ask == "" && st.Run == "":
			data, ok := files[st.Read]
			if !ok {
				return 0, fmt.Errorf("step %d: read %s: no such file in the skill", i+1, st.Read)
			}
			if i > 0 && !strings.Contains(known.String(), path.Base(st.Read)) {
				return 0, fmt.Errorf("step %d: read %s: no earlier step links it", i+1, st.Read)
			}
			known.Write(data)
			n += len(data)
		case st.Ask != "" && st.Run == "" && st.Read == "",
			st.Run != "" && st.Ask == "" && st.Read == "":
			line := st.Ask + st.Run
			words := strings.Fields(line)
			if len(words) < 2 || words[0] != "osapi" {
				return 0, fmt.Errorf("step %d: %q is not a command of osapi", i+1, line)
			}
			c, err := bin.Command(words[1:])
			if err != nil {
				return 0, fmt.Errorf("step %d: %s: %w", i+1, line, err)
			}
			if !strings.Contains(known.String(), c) {
				return 0, fmt.Errorf("step %d: %s: no earlier step names %s", i+1, line, c)
			}
			if st.Ask == "" {
				continue
			}
			out, err := bin.Ask(words[1:])
			if err != nil {
				return 0, fmt.Errorf("step %d: %s: %w", i+1, line, err)
			}
			known.Write(out)
			n += len(out)
		default:
			return 0, fmt.Errorf("step %d: give one of read, ask and run", i+1)
		}
	}

	return n, nil
}
