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

// Package reference writes the CLI reference pages of the docs site from the
// cobra command tree. Each command has one page: a group page that lists its
// subcommands, or a leaf page with its usage, examples and flags.
package reference

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/osfs"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/guide"
)

// hostFS is the filesystem that the generator reads and writes, which a
// test replaces.
var hostFS avfs.VFS = osfs.NewWithNoIdm()

// The keys of the annotations of a command that its page shows. --help does
// not show them, so a page has detail that a terminal does not need.
const (
	// Result tells what the command reports: when it returns changed: true
	// or false, and when it fails.
	Result = "osapi.docs.result"
	// Permission is the permission that the command needs, for example
	// node:write.
	Permission = "osapi.docs.permission"
	// Notes is more detail for the docs site. Use it rarely.
	Notes = "osapi.docs.notes"
)

// Keep names the pages in the directory that a person writes. Write does not
// delete them.
var Keep = []string{"output.md"}

// acronyms are the words that a title writes in capitals.
var acronyms = map[string]bool{
	"api": true, "cli": true, "dns": true, "id": true, "jwt": true,
	"nats": true, "ntp": true, "os": true, "pki": true, "ssh": true,
	"ui": true, "url": true,
}

// Write writes the page of each command under root into dir, and removes each
// page in dir that no command has, except the pages in Keep. It is the count
// of the pages it wrote.
func Write(
	ctx context.Context,
	root *cobra.Command,
	dir string,
) (int, error) {
	written := map[string]bool{}
	if err := writeTree(ctx, root, nil, dir, written); err != nil {
		return 0, err
	}

	return len(written), removeStale(dir, written)
}

// documented tells whether a command has a page. Hidden commands, help and
// completion have none.
func documented(
	c *cobra.Command,
) bool {
	return !c.Hidden && c.Name() != "help" && c.Name() != "completion"
}

func writeTree(
	ctx context.Context,
	c *cobra.Command,
	path []string,
	dir string,
	written map[string]bool,
) error {
	var subs []*cobra.Command
	for _, sub := range c.Commands() {
		if documented(sub) {
			subs = append(subs, sub)
		}
	}

	file := pageFile(path, len(subs) > 0)
	if err := writePage(ctx, filepath.Join(dir, file), Page(c, path, subs)); err != nil {
		return err
	}
	written[file] = true

	for _, sub := range subs {
		if err := writeTree(
			ctx,
			sub,
			append(append([]string{}, path...), sub.Name()),
			dir,
			written,
		); err != nil {
			return err
		}
	}

	return nil
}

// pageFile is the file of the page of the command at path, relative to the
// directory of the reference. A group page is named as its directory.
func pageFile(
	path []string,
	group bool,
) string {
	switch {
	case len(path) == 0:
		return "cli.mdx"
	case group:
		return filepath.Join(append(path, path[len(path)-1]+".mdx")...)
	default:
		return filepath.Join(path...) + ".md"
	}
}

func writePage(
	ctx context.Context,
	file string,
	content string,
) error {
	if err := hostFS.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return fmt.Errorf("make directory for %s: %w", file, err)
	}
	if err := atomicfile.Write(
		ctx,
		hostFS,
		file,
		[]byte(content),
		0o644,
	); err != nil {
		return fmt.Errorf("write %s: %w", file, err)
	}

	return nil
}

func removeStale(
	dir string,
	written map[string]bool,
) error {
	keep := map[string]bool{}
	for _, k := range Keep {
		keep[k] = true
	}

	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		ext := filepath.Ext(p)
		if ext != ".md" && ext != ".mdx" {
			return nil
		}
		//nolint:errcheck // the walk gives a path under dir
		rel, _ := filepath.Rel(dir, p)
		if written[rel] || keep[rel] {
			return nil
		}
		if err := hostFS.Remove(p); err != nil {
			return fmt.Errorf("remove stale page %s: %w", rel, err)
		}

		return nil
	})
}

// rootTable is each command directly under the root, with its help: the
// purpose that command.RootGroups gives each word.
func rootTable(
	subs []*cobra.Command,
) string {
	var b strings.Builder
	b.WriteString("| Command | Purpose |\n| --- | --- |\n")
	for _, c := range subs {
		fmt.Fprintf(&b, "| `osapi %s` | %s |\n", c.Name(), guide.MDX(c.Short))
	}
	b.WriteString("\n")

	return b.String()
}

// Title is the title of the page of a command: its name, with each word
// capitalized and each acronym in capitals.
func Title(
	name string,
) string {
	words := strings.Split(name, "-")
	for i, w := range words {
		if acronyms[w] {
			words[i] = strings.ToUpper(w)
			continue
		}
		words[i] = Capitalize(w)
	}

	return strings.Join(words, " ")
}

// DisplayName is name as a title or a heading shows it: a built-in name
// with its first letter in capitals, such as Sysctl for sysctl, and the
// name of an extension, <vendor>.<name>, as the extension gives it, such
// as acme.grub. The catalog gives a behavior this title, and the CLI heads
// a list with it, so the UI and the CLI show one name.
func DisplayName(
	name string,
) string {
	if strings.Contains(name, ".") {
		return name
	}

	return Capitalize(name)
}

// Capitalize is w with its first letter in capitals, such as Node for node
// or Été for été. An empty w is empty.
func Capitalize(
	w string,
) string {
	r, size := utf8.DecodeRuneInString(w)
	if size == 0 {
		return w
	}

	return string(unicode.ToUpper(r)) + w[size:]
}

// Page returns the markdown of the page of c. subs are its documented
// subcommands: a command that has some gets a group page.
func Page(
	c *cobra.Command,
	path []string,
	subs []*cobra.Command,
) string {
	var b strings.Builder

	title := "CLI"
	if len(path) > 0 {
		title = Title(c.Name())
	}
	fmt.Fprintf(&b, "# %s\n\n", title)
	if c.Short != "" {
		fmt.Fprintf(&b, "%s.\n\n", guide.MDX(strings.TrimSuffix(c.Short, ".")))
	}
	if c.Long != "" {
		fmt.Fprintf(&b, "%s\n\n", guide.MDX(strings.TrimSpace(c.Long)))
	}

	if len(subs) > 0 || len(path) == 0 {
		if c.Example != "" {
			fmt.Fprintf(&b, "```bash\n%s\n```\n\n", strings.TrimRight(dedent(c.Example), "\n"))
		}
		if len(path) == 0 {
			b.WriteString(rootTable(subs))
		}
		b.WriteString("import DocCardList from '@theme/DocCardList';\n\n<DocCardList />\n")
		if p := c.Annotations[Permission]; p != "" {
			fmt.Fprintf(
				&b,
				"\n## Permission\n\nEach command needs the `%s` permission. `osapi controller role get --name <role>` shows what a role grants.\n",
				p,
			)
		}
		if n := c.Annotations[Notes]; n != "" {
			fmt.Fprintf(&b, "\n## Notes\n\n%s\n", guide.MDX(n))
		}
		if t := flagTable(c.LocalNonPersistentFlags(), c.PersistentFlags()); t != "" {
			fmt.Fprintf(&b, "\n## Flags\n\n%s", t)
		}

		return b.String()
	}

	fmt.Fprintf(&b, "```bash\n%s\n```\n", c.UseLine())

	if c.Example != "" {
		fmt.Fprintf(
			&b,
			"\n## Examples\n\n```bash\n%s\n```\n",
			strings.TrimRight(dedent(c.Example), "\n"),
		)
	}
	if r := c.Annotations[Result]; r != "" {
		fmt.Fprintf(&b, "\n## Result\n\n%s\n", guide.MDX(r))
	}
	if p := c.Annotations[Permission]; p != "" {
		fmt.Fprintf(
			&b,
			"\n## Permission\n\nIt needs the `%s` permission. `osapi controller role get --name <role>` shows what a role grants.\n",
			p,
		)
	}
	if n := c.Annotations[Notes]; n != "" {
		fmt.Fprintf(&b, "\n## Notes\n\n%s\n", guide.MDX(n))
	}
	if t := flagTable(c.LocalFlags()); t != "" {
		fmt.Fprintf(&b, "\n## Flags\n\n%s", t)
	}
	if t := flagTable(c.InheritedFlags()); t != "" {
		fmt.Fprintf(&b, "\n## Global flags\n\n%s", t)
	}

	fmt.Fprintf(
		&b,
		"\n[Output](%s) tells how the result is printed, and what `--json` gives.\n",
		strings.Repeat("../", len(path)-1)+"output.md",
	)

	return b.String()
}

// flagTable is a markdown table of the flags in sets, sorted by name. It is
// empty if there are none.
func flagTable(
	sets ...*pflag.FlagSet,
) string {
	seen := map[string]bool{}
	var flags []*pflag.Flag
	for _, set := range sets {
		set.VisitAll(func(f *pflag.Flag) {
			if f.Hidden || f.Name == "help" || seen[f.Name] {
				return
			}
			seen[f.Name] = true
			flags = append(flags, f)
		})
	}
	if len(flags) == 0 {
		return ""
	}
	sort.Slice(flags, func(i, j int) bool { return flags[i].Name < flags[j].Name })

	var b strings.Builder
	b.WriteString("| Flag | Description | Default |\n| --- | --- | --- |\n")
	for _, f := range flags {
		name := "`--" + f.Name + "`"
		if f.Shorthand != "" {
			name = "`-" + f.Shorthand + ", --" + f.Name + "`"
		}
		usage := guide.MDX(strings.ReplaceAll(f.Usage, "|", `\|`))
		if _, ok := f.Annotations[cobra.BashCompOneRequiredFlag]; ok &&
			!strings.Contains(strings.ToLower(usage), "required") {
			usage += " (required)"
		}
		fmt.Fprintf(&b, "| %s | %s | %s |\n", name, usage, defaultValue(f))
	}

	return b.String()
}

// defaultValue is the default of f in code format, or empty for a zero value.
func defaultValue(
	f *pflag.Flag,
) string {
	switch f.DefValue {
	case "", "false", "0", "[]", "0s":
		return ""
	}

	return "`" + f.DefValue + "`"
}

// dedent removes the indent that the lines of s have in common.
func dedent(
	s string,
) string {
	lines := strings.Split(strings.Trim(s, "\n"), "\n")
	indent := -1
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		n := len(l) - len(strings.TrimLeft(l, " \t"))
		if indent < 0 || n < indent {
			indent = n
		}
	}
	for i, l := range lines {
		if len(l) >= indent {
			lines[i] = l[indent:]
		}
	}

	return strings.Join(lines, "\n")
}
