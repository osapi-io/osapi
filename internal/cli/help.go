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

package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/pattern"
)

// usageTemplate is cobra's default usage template with the headings, command
// names and flag names styled. Without color it prints the same text as
// cobra's, so anything that reads help output keeps working.
const usageTemplate = `{{heading "Usage:"}}{{if runnable .}}
  {{.UseLine}}{{end}}{{if .HasAvailableSubCommands}}
  {{.CommandPath}} [command]{{end}}{{if gt (len .Aliases) 0}}

{{heading "Aliases:"}}
  {{.NameAndAliases}}{{end}}{{if .HasExample}}

{{heading "Examples:"}}
{{.Example}}{{end}}{{if .HasAvailableSubCommands}}{{$cmds := .Commands}}{{if eq (len .Groups) 0}}

{{heading "Available Commands:"}}{{range $cmds}}{{if (or .IsAvailableCommand (eq .Name "help"))}}
  {{sub (rpad .Name .NamePadding) }} {{.Short}}{{end}}{{end}}{{else}}{{range $group := .Groups}}

{{heading .Title}}{{range $cmds}}{{if (and (eq .GroupID $group.ID) (or .IsAvailableCommand (eq .Name "help")))}}
  {{sub (rpad .Name .NamePadding) }} {{.Short}}{{end}}{{end}}{{end}}{{if not .AllChildCommandsHaveGroup}}

{{heading "Additional Commands:"}}{{range $cmds}}{{if (and (eq .GroupID "") (or .IsAvailableCommand (eq .Name "help")))}}
  {{sub (rpad .Name .NamePadding) }} {{.Short}}{{end}}{{end}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}

{{heading "Flags:"}}
{{flags (usages .LocalFlags | trimTrailingWhitespaces)}}{{end}}{{if .HasAvailableInheritedFlags}}

{{heading "Global Flags:"}}
{{flags (usages .InheritedFlags | trimTrailingWhitespaces)}}{{end}}{{if .HasHelpSubCommands}}

{{heading "Additional help topics:"}}{{range .Commands}}{{if .IsAdditionalHelpTopicCommand}}
  {{sub (rpad .CommandPath .CommandPathPadding)}} {{.Short}}{{end}}{{end}}{{end}}{{if .HasAvailableSubCommands}}

{{mute (printf "Use \"%s [command] --help\" for more information about a command." .CommandPath)}}{{end}}
`

// usageError marks an error caused by how the command was invoked, so the
// error output adds a pointer to the help.
type usageError struct {
	err error
}

// Error is the message of the error.
func (e *usageError) Error() string { return e.err.Error() }

// Unwrap is the error that this one wraps.
func (e *usageError) Unwrap() error { return e.err }

// usagePrefixes are cobra's own messages for a bad invocation. Cobra returns
// them as plain errors, so the prefix is the only way to tell them apart.
var usagePrefixes = []string{
	"unknown command",
	"unknown flag",
	"unknown shorthand flag",
	"required flag",
	"accepts ",
	"requires ",
	"invalid argument",
	"flag needs an argument",
	"if any flags in the group",
}

// IsUsageError reports whether err came from how the command was invoked.
func IsUsageError(
	err error,
) bool {
	var ue *usageError
	if errors.As(err, &ue) {
		return true
	}
	// A local command's input that breaks a rule of its field.
	var ce *command.UsageError
	if errors.As(err, &ce) {
		return true
	}

	for _, p := range usagePrefixes {
		if strings.HasPrefix(err.Error(), p) {
			return true
		}
	}

	return false
}

// ApplyTheme styles help and errors for root and every command under it.
// The banner is printed above the root's help only. With --json, help is the
// command described as JSON instead, for an agent to read.
func ApplyTheme(
	root *cobra.Command,
	version string,
) {
	out := os.Stdout

	cobra.AddTemplateFunc("heading", func(s string) string { return Heading(out, s) })
	cobra.AddTemplateFunc("sub", func(s string) string { return Sub(out, s) })
	cobra.AddTemplateFunc("mute", func(s string) string { return Mute(out, s) })
	cobra.AddTemplateFunc("flags", func(s string) string { return Flags(out, s) })
	cobra.AddTemplateFunc("usages", Usages)
	cobra.AddTemplateFunc("runnable", runnable)
	cobra.AddTemplateFunc("plain", Plain)
	cobra.AddTemplateFunc("sentence", sentence)

	root.SetUsageTemplate(usageTemplate)
	root.SetHelpTemplate(helpTemplate)
	root.SilenceUsage = true
	root.SilenceErrors = true

	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return &usageError{err: err}
	})

	defaultHelp := root.HelpFunc()
	root.SetHelpFunc(func(c *cobra.Command, args []string) {
		if wantsJSON(c) {
			// The document is plain structs and strings, so it always marshals.
			//nolint:errcheck // the document is plain structs and strings
			out, _ := HelpJSON(c, version)
			_, _ = fmt.Fprintln(c.OutOrStdout(), string(out))

			return
		}

		if c == root {
			w := c.OutOrStdout()
			if banner := Banner(w); banner != "" {
				_, _ = fmt.Fprintln(w)
				_, _ = fmt.Fprint(w, banner)
				_, _ = fmt.Fprintln(w)
			}
		}
		defaultHelp(c, args)
	})
	root.SetHelpCommand(helpCommand(root))
}

// helpCommand is cobra's help command, but a topic that names no command is
// a usage error, as an unknown command is: with --json the error document,
// and exit 2. Cobra's prints the usage of root as text, and exits 0.
func helpCommand(
	root *cobra.Command,
) *cobra.Command {
	return &cobra.Command{
		Use:   "help [command]",
		Short: "Help about any command",
		Long: "Help provides help for any command in the application.\nSimply type " +
			root.Name() + " help [path to command] for full details.",
		ValidArgsFunction: func(
			c *cobra.Command,
			args []string,
			toComplete string,
		) ([]cobra.Completion, cobra.ShellCompDirective) {
			var out []cobra.Completion
			t, _, err := c.Root().Find(args)
			if err != nil {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			for _, sub := range t.Commands() {
				if sub.IsAvailableCommand() && strings.HasPrefix(sub.Name(), toComplete) {
					out = append(out, cobra.CompletionWithDesc(sub.Name(), sub.Short))
				}
			}

			return out, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(c *cobra.Command, args []string) error {
			t, rest, err := c.Root().Find(args)
			if err != nil || len(rest) > 0 {
				return &usageError{
					err: fmt.Errorf("unknown help topic %q for %q",
						strings.Join(args, " "), c.Root().CommandPath()),
				}
			}
			// Cobra adds these flags when a command runs, so its page shows them.
			t.InitDefaultHelpFlag()
			t.InitDefaultVersionFlag()

			return t.Help()
		},
	}
}

// helpTemplate is cobra's default help template, but it prints Short and then
// Long, because Long continues Short. Both pass through Plain, so the docs
// site and a terminal read the same text.
const helpTemplate = `{{with .Short}}{{. | sentence}}

{{end}}{{with .Long}}{{. | plain | trimTrailingWhitespaces}}

{{end}}{{if or .Runnable .HasSubCommands}}{{.UsageString}}{{end}}`

// mdLink is a markdown link, [text](target).
var mdLink = pattern.New(`\[([^\]]+)\]\([^)]+\)`)

// helpWidth is the width that Plain wraps a paragraph to.
const helpWidth = 78

// Plain makes a description from the docs site fit a terminal. A link becomes
// its text, the marks of code and bold go, and each paragraph wraps again to
// helpWidth.
func Plain(
	s string,
) string {
	s = mdLink.ReplaceAllString(s, "$1")
	s = strings.NewReplacer("**", "", "`", "").Replace(s)
	s = strings.TrimSpace(s)

	paragraphs := strings.Split(s, "\n\n")
	for i, p := range paragraphs {
		if strings.HasPrefix(p, "- ") {
			paragraphs[i] = wrapList(p)

			continue
		}
		paragraphs[i] = wrap(strings.Fields(p), helpWidth)
	}

	return strings.Join(paragraphs, "\n\n")
}

// wrapList wraps a paragraph that is a list, each item starting with "- " on
// a new line. Each item wraps on its own, with the lines after the first
// indented under its text.
func wrapList(
	p string,
) string {
	var items []string
	for _, line := range strings.Split(p, "\n") {
		if strings.HasPrefix(line, "- ") || len(items) == 0 {
			items = append(items, strings.TrimPrefix(line, "- "))

			continue
		}
		items[len(items)-1] += " " + line
	}
	for i, item := range items {
		items[i] = "- " + strings.ReplaceAll(
			wrap(strings.Fields(item), helpWidth-2), "\n", "\n  ")
	}

	return strings.Join(items, "\n")
}

// sentence is a Short as one sentence: plain, with one period at its end.
func sentence(
	s string,
) string {
	return strings.TrimSuffix(Plain(s), ".") + "."
}

// wrap joins words into lines no longer than width, except a word that is
// longer by itself.
func wrap(
	words []string,
	width int,
) string {
	var b strings.Builder
	line := 0
	for _, w := range words {
		if line > 0 && line+1+len(w) > width {
			b.WriteString("\n")
			line = 0
		}
		if line > 0 {
			b.WriteString(" ")
			line++
		}
		b.WriteString(w)
		line += len(w)
	}

	return b.String()
}

// groupAnnotation marks a command GuardGroups gave a run function only to
// reject unknown words. It is still a group: help and help --json say so.
const groupAnnotation = "osapi.group"

// runnable is whether c does something of its own, rather than only group
// others.
func runnable(
	c *cobra.Command,
) bool {
	return c.Runnable() && c.Annotations[groupAnnotation] == ""
}

// GuardGroups makes every command that only groups others reject a word it
// does not know. Cobra checks for an unknown subcommand only at the root;
// below it, a group given one prints its help and exits 0, so a typo such as
// `osapi config lst` looks like success. A group run bare still prints its
// help. Call it once every command is added.
func GuardGroups(
	root *cobra.Command,
) {
	for _, c := range root.Commands() {
		GuardGroups(c)
	}
	if root.Runnable() || !root.HasSubCommands() || !root.HasParent() {
		return
	}

	if root.Annotations == nil {
		root.Annotations = map[string]string{}
	}
	root.Annotations[groupAnnotation] = "true"
	root.Args = cobra.ArbitraryArgs
	root.RunE = func(c *cobra.Command, args []string) error {
		if len(args) > 0 {
			return &usageError{
				err: fmt.Errorf("unknown command %q for %q", args[0], c.CommandPath()),
			}
		}

		return c.Help()
	}
}

// PrintError writes err for a person: a red cross and the message, then a
// pointer to the command's help when the invocation itself was wrong. With
// jsonOutput it writes the JSON error document instead.
func PrintError(
	w io.Writer,
	cmd *cobra.Command,
	err error,
	jsonOutput bool,
) {
	FlushKV()
	if jsonOutput {
		reason := ReasonError
		if IsUsageError(err) {
			reason = ReasonUsage
		}
		WriteErrorJSON(w, ErrorDocument{Error: err.Error(), Reason: reason})

		return
	}

	_, _ = fmt.Fprintln(w, Failure(w, err.Error()))

	// A usage error is followed by the command's usage, as cobra prints it,
	// in the theme: what was wrong, then how to call it.
	if IsUsageError(err) && cmd != nil {
		_, _ = fmt.Fprintln(w)
		_, _ = fmt.Fprint(w, cmd.UsageString())
	}
}

// Usages is the help of each flag in fs, with each required flag marked
// (required). Thus a flag says that it is required in one place, the
// MarkFlagRequired of its command, and not in its own words.
func Usages(
	fs *pflag.FlagSet,
) string {
	fs.VisitAll(func(f *pflag.Flag) {
		if _, ok := f.Annotations[cobra.BashCompOneRequiredFlag]; ok &&
			!strings.Contains(f.Usage, "(required)") {
			f.Usage += " (required)"
		}
	})

	return fs.FlagUsages()
}
