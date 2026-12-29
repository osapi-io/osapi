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

package eval

import (
	// embed gives PromptsFile its text, from prompts.yaml.
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// PromptsFile is prompts.yaml: for each skill, the prompts that must load
// it, and the prompts that must not.
//
//go:embed prompts.yaml
var PromptsFile []byte

// Session is what one claude -p session did.
type Session struct {
	// Skills are the skills that the session loaded, in order.
	Skills []string
	// Cost is the cost that the session reports, in US dollars.
	Cost float64
}

// Parse reads the stream-json output of one claude -p session: each skill
// that it loaded with the Skill tool, and its cost from its result.
func Parse(
	r io.Reader,
) (Session, error) {
	var s Session
	ended := false
	dec := json.NewDecoder(r)
	for {
		var m struct {
			Type    string          `json:"type"`
			Cost    float64         `json:"total_cost_usd"`
			Message json.RawMessage `json:"message"`
		}
		err := dec.Decode(&m)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return s, fmt.Errorf("the output of the session: %w", err)
		}
		switch m.Type {
		case "assistant":
			var msg struct {
				Content []struct {
					Type  string `json:"type"`
					Name  string `json:"name"`
					Input struct {
						Skill string `json:"skill"`
					} `json:"input"`
				} `json:"content"`
			}
			if err := json.Unmarshal(m.Message, &msg); err != nil {
				return s, fmt.Errorf("a message of the session: %w", err)
			}
			for _, c := range msg.Content {
				if c.Type == "tool_use" && c.Name == "Skill" && c.Input.Skill != "" {
					s.Skills = append(s.Skills, c.Input.Skill)
				}
			}
		case "result":
			s.Cost, ended = m.Cost, true
		}
	}
	if !ended {
		return s, errors.New("the output of the session has no result")
	}

	return s, nil
}

// Result is the result of one prompt for one skill.
type Result struct {
	Skill  string
	Prompt string
	// Load is true for a prompt that must load the skill, and false for one
	// that must not.
	Load bool
	Session
	Pass bool
}

// Trigger runs the prompts of promptsFile, the text of prompts.yaml, for
// each skill of src, a directory of skills, through run, and gives the
// result of each prompt. Each skill has a prompt that must load it and one
// that must not. A prompt of two skills runs one time.
func Trigger(
	src fs.FS,
	promptsFile []byte,
	run func(prompt string) (Session, error),
) ([]Result, error) {
	var prompts map[string]struct {
		Load []string `yaml:"load"`
		Skip []string `yaml:"skip"`
	}
	if err := yaml.Unmarshal(promptsFile, &prompts); err != nil {
		return nil, fmt.Errorf("prompts: %w", err)
	}
	dirs, err := fs.ReadDir(src, ".")
	if err != nil {
		return nil, fmt.Errorf("list skills: %w", err)
	}
	var names []string
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		if p := prompts[d.Name()]; len(p.Load) == 0 || len(p.Skip) == 0 {
			return nil, fmt.Errorf("skill %s needs a prompt that loads it and one that does not",
				d.Name())
		}
		names = append(names, d.Name())
	}
	for _, name := range slices.Sorted(maps.Keys(prompts)) {
		if !slices.Contains(names, name) {
			return nil, fmt.Errorf("prompts of %s: no such skill", name)
		}
	}
	ran := map[string]Session{}
	var out []Result
	for _, name := range names {
		for _, kind := range []struct {
			load    bool
			prompts []string
		}{{true, prompts[name].Load}, {false, prompts[name].Skip}} {
			for _, prompt := range kind.prompts {
				s, ok := ran[prompt]
				if !ok {
					if s, err = run(prompt); err != nil {
						return out, fmt.Errorf("skill %s, prompt %q: %w", name, prompt, err)
					}
					ran[prompt] = s
				}
				out = append(out, Result{
					Skill:   name,
					Prompt:  prompt,
					Load:    kind.load,
					Session: s,
					Pass:    slices.Contains(s.Skills, name) == kind.load,
				})
			}
		}
	}

	return out, nil
}

// Report is the lines of the report of results: each prompt with the
// skills that loaded, the pass rate of each skill, and the cost of the
// sessions.
func Report(
	results []Result,
) []string {
	var lines, names []string
	pass, total := map[string]int{}, map[string]int{}
	costs := map[string]float64{}
	for _, r := range results {
		if total[r.Skill] == 0 {
			names = append(names, r.Skill)
		}
		total[r.Skill]++
		word, kind, loaded := "FAIL", "skip", "none"
		if r.Pass {
			word = "PASS"
			pass[r.Skill]++
		}
		if r.Load {
			kind = "load"
		}
		if len(r.Skills) > 0 {
			loaded = strings.Join(r.Skills, ", ")
		}
		lines = append(lines, fmt.Sprintf("%s %s %s: %s (loaded: %s)",
			word, r.Skill, kind, r.Prompt, loaded))
		costs[r.Prompt] = r.Cost
	}
	for _, n := range names {
		lines = append(lines, fmt.Sprintf("%s: %d of %d passed (%d%%)",
			n, pass[n], total[n], 100*pass[n]/total[n]))
	}
	cost := 0.0
	for _, p := range slices.Sorted(maps.Keys(costs)) {
		cost += costs[p]
	}

	return append(lines, fmt.Sprintf("cost: %.2f US dollars", cost))
}
