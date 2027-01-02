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

package command

import (
	"github.com/osapi-io/osapi/internal/guide"
	"github.com/osapi-io/osapi/internal/validation/rule"
)

// The kinds of term in Spec, in the order that a group is written.
const (
	KindDefinition = "definition"
	KindOption     = "option"
	KindMethod     = "method"
	KindRefine     = "refine"
	KindTag        = "tag"
	KindOutput     = "output"
	KindWiring     = "wiring"
	KindDeps       = "deps"
	KindCheck      = "check"
	KindGenerated  = "generated"
)

// Spec is every term of the command DSL. osapi dsl command spec get prints it,
// so an author, or an agent, learns the DSL from the binary that it builds.
// A test fails on an exported option, method or refinement of this package
// without an entry.
var Spec = guide.Spec{
	Kinds: []guide.Kind{
		{Kind: KindDefinition, Title: "Definition"},
		{Kind: KindOption, Title: "Options of Define"},
		{Kind: KindMethod, Title: "Methods"},
		{Kind: KindRefine, Title: "Refinements of a method"},
		{Kind: KindTag, Title: "Tags on input fields"},
		{Kind: KindOutput, Title: "Output, from the output type"},
		{Kind: KindDeps, Title: "What a Deps takes"},
		{Kind: KindWiring, Title: "Wiring"},
		{Kind: KindCheck, Title: "What holds a group to its rules"},
		{Kind: KindGenerated, Title: "Generated, never edited"},
		guide.NotYet,
	},
	Terms: []guide.Term{
		{
			Kind: KindDefinition,
			Name: `Register(Define(name, doc, options...))`,
			Does: "Declares a group of local commands and adds it to the registry. A local command runs in the CLI process and calls no API, such as osapi controller token generate. Its command is osapi <name>, and doc is its help.",
			When: "One time, in <group>.go under internal/cli/commands/<group>: var Group = command.Register(command.Define(...)). Add its import to internal/cli/commands/all. A command that calls the API is an endpoint or a behavior, not a local command.",
		},

		{
			Kind: KindOption,
			Name: "Uses[Deps]()",
			Does: "Names the struct of what the group's methods use, such as the config, the file system or the signing of tokens. The CLI gives one with Provide when a command runs, and a test gives one with fakes.",
			When: "In each group. Keep it to interfaces, so a test can fake each one. An empty struct needs no wiring.",
		},
		{
			Kind: KindOption,
			Name: `Long("text")`,
			Does: "Is the rest of the help of the group's command, after its one line. A method's .Long is the help of its own command.",
			When: "When the group's command needs more than its one line, such as what each of its commands reads.",
		},
		{
			Kind: KindOption,
			Name: `Fail()`,
			Does: "Is the error a handler returns with its output when the output says what failed, such as the problems of a config: return out, command.Fail(). The output prints as it does on success, then the command exits 1 with no message of its own.",
			When: "For a check whose answer is the report, such as config validate, so a script or CI fails on it. For any other failure, return the error itself.",
		},
		{
			Kind: KindOption,
			Name: `Config("prefix", T{...})`,
			Does: "Declares that the group owns the section prefix of osapi's config, such as controller, with a value of the section's type whose fields are the defaults of its keys. Each field becomes a key of osapi config list, with its environment variable and its default from here, as a behavior's settings come from behavior.Config.",
			When: "For a process group, such as controller start, which owns the section that its process reads. A default lives here, never in a central file; a key with no default is a choice of the operator and says why with a choice tag.",
		},
		{
			Kind: KindOption,
			Name: `Flat()`,
			Does: "Makes the group add no word of its own: each method is a command under the group's parent, the root or the words of Under. A command directly under the root is a leaf of command.RootGroups, such as version; any other has a verb or an action. The group's name stays its identity, for dsl command get --name and its package.",
			When: "For a command that stands alone, such as osapi version, or that goes under a parent that holds other things, such as osapi controller start. Not for a family of commands under one noun, such as token.",
		},
		{
			Kind: KindOption,
			Name: `SubDoc("segment", "short")`,
			Does: "Is the one line of help of the command that a Sub segment makes, such as roles in osapi controller role list. validate fails a Sub segment that makes a command and has none.",
			When: "For each Sub segment of the group whose word is not the method's.",
		},
		{
			Kind: KindOption,
			Name: `Under(Parent, ...)`,
			Does: "Puts the group's command under the command of the words, such as ParentController for osapi dsl endpoint. Use a Parent constant: validate refuses a word outside KnownParents, because Attach makes a word that has no command, so a misspelled word was a new command with no error. Attach uses a hand-written command that cmd/commands.go names.",
			When: "When the commands belong to a command that is there already, such as controller. Without it, the group is under the root.",
		},

		{
			Kind: KindMethod,
			Name: `Process("name")`,
			Does: "A command, osapi <group> <name>, that runs a process until the command's context ends, such as osapi nats start. It has no input and no output type; .Setup sets what it runs, and .Logs gives its page the lines that it writes when it starts. The context is the one the root makes and cancels on SIGINT or SIGTERM.",
			When: "For a command that starts a component and runs until a signal. Its name is an action, such as start.",
		},
		{
			Kind: KindMethod,
			Name: `.Setup(fn)`,
			Does: "Is func(ctx context.Context, d D) (command.Running, error): it makes the process's components with ctx, the command's context, so a signal stops a setup that waits. Running is the components, each with Start() error and Stop(ctx), and a Cleanup. command.Serve starts them, waits until ctx ends, stops them together, then runs Cleanup; the stop and the cleanup get context.WithoutCancel(ctx), which keeps its values, with command.ShutdownTimeout, 10 seconds. When a Start fails, Serve stops the components that started before it, and runs Cleanup, at once. An error of the setup or of a Start is the command's error, and it exits 1.",
			When: "On each Process, in place of .Handle. Make each component in Setup and start nothing: Serve starts them.",
		},
		{
			Kind: KindMethod,
			Name: `Then(running, fn)`,
			Does: "Is running with fn after its Cleanup, such as the stop of a tracer, which flushes what the components recorded as they stopped.",
			When: "In a Setup that stops a part of its own after its components, such as osapi controller start, which stops its tracer.",
		},
		{
			Kind: KindMethod,
			Name: `.Flag("key", ...)`,
			Does: "Adds a flag to a process for each config key, such as agent.max_jobs: --agent-max-jobs, the key with its dots and underscores as dashes, as OSAPI_AGENT_MAX_JOBS is its environment variable. The flag has the key's type, default and doc, from the config, and sets the key over the environment and the file.",
			When: "On a Process, for each key a person sets when they start it. A Method's flags are its input, so it has no Flag.",
		},
		{
			Kind: KindMethod,
			Name: `Method[In, Out]("name")`,
			Does: "A command, osapi <group> <name>, that takes In and prints Out. Each field of In is a flag. Out prints as JSON with --json, and from its type without it, by the output style of the CLI.",
			When: "For each command of the group. Its name is the command's last word: a verb (list, get, create, update, delete) or an action in command.Actions, never a noun.",
		},

		{
			Kind: KindRefine,
			Name: ".Handle(fn)",
			Does: "Sets the function that runs the command: func(ctx context.Context, d Deps, in In) (Out, error). The generated command reads the flags into In, checks it against its validate tags, and calls it. An error from it prints, and the command exits 1.",
			When: "On each method. Validate checks the signature.",
		},
		{
			Kind: KindRefine,
			Name: `.Short("text")`,
			Does: "Sets the command's one line of help. It starts with a capital letter and has no period at the end; a test of every command holds this.",
			When: "On each method.",
		},
		{
			Kind: KindRefine,
			Name: `.Long("text")`,
			Does: "Sets the rest of the command's help, in sentences.",
			When: "When a person needs more than the one line, such as what the command reads.",
		},
		{
			Kind: KindRefine,
			Name: `.Deprecated("removed in v0.6.0; use osapi ...")`,
			Does: "Marks the command as a form of a release that the next minor release removes. Cobra prints the message as the warning of each run and hides the command in the help. The facts of the release read the release that the message names.",
			When: "When a change removes or renames a command that a release has: the old form keeps working for one minor release.",
		},
		{
			Kind: KindRefine,
			Name: `.Example("--flag value", "doc")`,
			Does: "Adds an example of the command: the flags after osapi <group> <method>, and, when given, what it shows, as a # line above it. The help and the CLI page show each one.",
			When: "At least one for each method with input: the call a person makes most.",
		},
		{
			Kind: KindRefine,
			Name: `.Prints(sample)`,
			Does: "Gives the last Example its output: a value of the method's output type, which the CLI page shows as the CLI prints it, and as JSON for --json. The page of a method with no output shows its one line for each example, from the example's flags, with no Prints.",
			When: "After the Example that it shows, on each method that prints a body and is not a process: validate fails one with no Prints. Put the sample in samples.go of the group, with each time in UTC.",
		},
		{
			Kind: KindRefine,
			Name: `.Check("words", "flags", path, want, ...)`,
			Does: "Gives the last Example a read that shows its result: the command words after the binary, its flags, and pairs of a path in its --json output and the value that the path must have. A path is JSON names joined with a dot, and a segment [name=value] selects an element of a list. command.Absent is a field that must not be there, and command.OneOf a field that may have any of its values. {out.<path>} is a field of the example's own --json output. The integration suite runs the read after the example, again for up to 30 seconds until it matches.",
			When: "After each Example of a write: the integration gate fails a write example with no Check, CheckFails or NoCheck.",
		},
		{
			Kind: KindRefine,
			Name: `.CheckFails("words", "flags", "text")`,
			Does: "Gives the last Example a read that must fail with text in its error, such as not found: the example removed the thing that the read names.",
			When: "After each Example of a delete or a revoke.",
		},
		{
			Kind: KindRefine,
			Name: `.NoCheck("why")`,
			Does: "Says why no read shows the result of the method's examples. The integration gate takes it in place of a Check, and requires a reason of 40 characters or more.",
			When: "Only on a write whose result no osapi command reads back, such as the streams that nats setup makes.",
		},
		{
			Kind: KindRefine,
			Name: `.Audits("action", ...)`,
			Does: "Names the actions that the method writes to the audit log of the controller with audit.RecordLocal, such as token.generate. Run fails a handler that records an action that the method does not declare, and the method when its Deps gives no Audit recorder. TestAuditsTested in internal/cli/commands/all requires, for each action, a test in the group's package that runs the handler with a mockgen audit Writer (internal/audit/mocks) and expects it: w.EXPECT().Write(gomock.Any(), audittest.Action(\"token.generate\")), with d.Audit = w.Write.",
			When: "On each method that changes a state of osapi, such as a token, a key or a credential. The group's Deps has Audit, which cmd/commands.go gives as localAudit.",
		},
		{
			Kind: KindRefine,
			Name: `.NoAudit("why")`,
			Does: "Says why a method that changes something writes no audit entry. Validate requires Audits or NoAudit of each method that is not a read (command.ReadVerbs) or a process.",
			When: "Only on a change that is not a state of osapi, such as a file of a checkout, or a change on a host that keeps no audit log.",
		},
		{
			Kind: KindRefine,
			Name: `.Logs(lines...)`,
			Does: "Gives the last Example of a process the lines that it writes when it starts, each a command.LogLine: a level, a message and its attributes. The CLI page shows them as the log handler of the CLI writes them in a terminal, in color, and as JSON for --json.",
			When: "After the Example of each process: validate fails a process with no Logs, and Logs on a method. Put the lines in samples.go of the group, copied from a real start at the info level.",
		},
		{
			Kind: KindRefine,
			Name: `.Sub("segment")`,
			Does: "Puts the command under a command of its own in the group: osapi <group> <segment> <method>, such as controller role list. The method's identity is its segment and its name, so a group can have get and spec get.",
			When: "When the command is about a noun of the group: the noun is the Sub, and the method is the verb.",
		},
		{
			Kind: KindRefine,
			Name: `.Says("state")`,
			Does: "Sets what the one line of a method with no output says, after the key of the input: a state, such as draining. Without it, the line says the past tense of the method, such as admitted for admit. An endpoint method has the same refinement.",
			When: "On a method with no output whose result is a state, not the past tense of its name. validate fails a method with no output, no past tense and no Says.",
		},
		{
			Kind: KindRefine,
			Name: `.Fails("doc", in)`,
			Does: "Declares an input that the command refuses with a usage error, exit code 2: the method's input, with the other fields valid and one rule broken. TestRefusals in internal/cli/commands/all runs each one.",
			When: "For each rule of each input field, required included, as validate requires.",
		},

		{
			Kind: KindTag,
			Name: `json:"name"`,
			Does: "Names the field, its flag (with _ as -) and its key in the JSON of the output.",
			When: "On each field.",
		},
		{
			Kind: KindTag,
			Name: "secret.Value",
			Does: "Not a tag: the type of an input field that holds a secret, from internal/secret; map[string]secret.Value is a map of them. Its flag takes a reference, secret://<vault>/<key>, or - to read the value from standard input; a map flag takes NAME=secret://<vault>/<key>. The command refuses a literal value, which the shell history keeps. Its String, Format, MarshalJSON and LogValue give the reference or [redacted]; Reveal gives the value. Run refuses a reference until the config has a vault. The secret rule refuses one with telemetry:\"attr\".",
			When: "On each input that holds a password, a key or a token. Not a string: a string whose name is on the audit denylist fails TestSecretsAreTyped.",
		},
		{
			Kind: KindTag,
			Name: `doc:"..."`,
			Does: "Is the help of the field's flag. A rule of oneof adds its values in brackets.",
			When: "On each input field: a capital letter first and no period at the end.",
		},
		{
			Kind: KindTag,
			Name: `short:"r"`,
			Does: "Gives the field's flag a one-letter shorthand, such as -r.",
			When: "When the CLI uses that shorthand for the flag elsewhere.",
		},
		{
			Kind: KindTag,
			Name: `default:"value"`,
			Does: "Gives the field's flag its value when the caller gives none. A field with a default is never a required flag.",
			When: "For an option with a value that most calls use.",
		},
		{
			Kind: KindTag,
			Name: rule.TagName,
			Does: "The rules of the value, which Run checks before the handler runs: a value that breaks one is a usage error that names the flag, and the command exits 2. required makes the flag required. The rules are those of internal/validation, which endpoints and behaviors use; dive applies the rules after it to each value of a []string. A custom rule, such as permission, is declared with rule.Declare.",
			When: rule.TagWhen,
		},
		{
			Kind: KindTag,
			Name: "the type of a field",
			Does: "Is the kind of its flag: a string, a bool, an int, a []string (a flag given once for each value, or with commas), a map[string]string (key=value pairs), a map[string]any (key=value pairs, each value as YAML) or a []byte (the path of a local file, whose content the field gets).",
			When: "Pick the type of the value a person types.",
		},

		{
			Kind: KindOutput,
			Name: "Render(p, group, out)",
			Does: "Prints the output of a method through a Printer, as the CLI prints it. The terminal and the pages of the docs site both use it, so a page written from a command's output shows what the command shows.",
			When: "To write an output somewhere other than the terminal, such as a page of the reference.",
		},
		{
			Kind: KindOutput,
			Name: "a list: Items []T, with TotalItems or not, or []T",
			Does: "Prints a heading with the count, such as Files (6):, then a table with one column for each field of T. A list with fewer items than TotalItems counts as (3 of 120). An empty list prints its heading with (0), then None. and the hint of its empty tag.",
			When: "For each method that returns a list. Name the fields Items and TotalItems, and add no other field.",
		},
		{
			Kind: KindOutput,
			Name: "one object",
			Does: "Prints a heading, then an aligned key-value block, one pair for each field. An object in it is a section under the block, with its label as the heading. A list in it is a table under the block, with its count. An object with one field that is an object or a list is an envelope: the value of the field prints, and the envelope does not.",
			When: "For each method that returns one thing.",
		},
		{
			Kind: KindOutput,
			Name: "no output",
			Does: "A method whose output type has no field, such as struct{}, or whose answer has no body (204), prints one line: the key of the input and what occurred, such as m-1 admitted. With --json, it prints nothing.",
			When: "For a write with nothing to return. The text is the past tense of the method, or what .Says gives.",
		},
		{
			Kind: KindOutput,
			Name: "the rules with no options",
			Does: "The columns and the keys have the order of the fields. A field with omitempty or omitzero and no value is not shown, nor the zero that JSON leaves out of it. The false or 0 of a pointer is a value, and shows. A bool is yes or no. A float32 or float64 has two decimals, such as 0.00. A []string is its values, joined with commas. A time.Time is in the one time format of the CLI. A label is the json name in sentence case, with an initialism such as ID in capitals: machine_id is Machine ID. A column header is the label in capitals. A table leaves out a column that has no value in any row. In a table cell, an object is its values, with a space between them, such as Ubuntu 24.04. A list of objects is the first field of each, with commas, such as HighLoad, DiskPressure. The heading is the name of the group in sentence case, with s for a list. The name of an extension, such as acme.greet, is the heading as the extension gives it, with no capital and no s.",
			When: "To change the order of the output, change the order of the fields.",
		},
		{
			Kind: KindOutput,
			Name: `render:"-|bytes|age|time|duration|duration=ms|status|short=N|body"`,
			Does: "Changes how a field prints: - leaves it out (--json has it), bytes is a size such as 3.4 GB, age is the time since a time or a number of seconds, time is a time as text in the one time format, duration is a Go duration, duration=ms is a number of milliseconds as a duration, with its fraction, status is a status word in its color, short=N is the first N columns of the value with ... after them, where a wide character such as 日 counts two and a cut never splits a character, in a table only: a key-value block shows all of the value, and body makes the field the whole output, as it is, such as the text of a document; the other fields are only in --json.",
			When: "On an output field whose raw value a person cannot read at a glance. validate fails a value that is not one of these.",
		},
		{
			Kind: KindOutput,
			Name: `label:"..."`,
			Does: "Gives the field a different label, and the column the same text in capitals.",
			When: "When the json name does not say what the value is to a person, such as Last seen for registered_at.",
		},
		{
			Kind: KindOutput,
			Name: `none:"..."`,
			Does: "Is the text of a field with no value: absent, null, empty or a zero time. A field with omitempty and a none tag is shown, with the text. A table keeps a column with a none tag, because no cell of it is empty.",
			When: "When no value means something, such as never for a time or (deleted) for a hash.",
		},
		{
			Kind: KindOutput,
			Name: `empty:"..."`,
			Does: "On a list field: the hint that an empty list prints after None., such as Upload one with osapi client file upload.",
			When: "On each list that a person can add to, to tell what to do next.",
		},
		{
			Kind: KindOutput,
			Name: `prefix:"..."`,
			Does: "Is text in front of each value of the field, such as -- in front of a flag.",
			When: "When a person types the value with the prefix.",
		},
		{
			Kind: KindOutput,
			Name: `table:"-"`,
			Does: "Leaves the field out of a table. The key-value block of a get shows it.",
			When: "On a field that a list does not need and a get does, such as a reason or a time of each change.",
		},
		{
			Kind: KindOutput,
			Name: `title:"..."`,
			Does: "On the field _ struct{} of the output type: a different heading. The blank field is not in the JSON or the spec.",
			When: "When the name of the group is not what the output is, such as Stale deployments in the file group.",
		},

		{
			Kind: KindDeps,
			Name: "avfs.VFS",
			Does: "The filesystem, for a command that reads or writes files on the machine where it runs, such as a key or the config. cmd/commands.go gives the real one. A test gives memfs.New(), an in-memory filesystem, and reads what the command wrote from it.",
			When: "For each file that a command reads or writes. Never the os package, which a test cannot replace.",
		},
		{
			Kind: KindDeps,
			Name: "fs.FS",
			Does: "A read-only tree of files, such as the skills and templates that the binary embeds. A test gives fstest.MapFS with the files that it needs.",
			When: "For files that the binary carries, not files on the host.",
		},
		{
			Kind: KindDeps,
			Name: "config.Config, string",
			Does: "The config that osapi read, and plain values such as the path of the config file, a directory or the version. A test gives the value.",
			When: "For what the command reads and does not change. A value is not a service, so it needs no interface.",
		},
		{
			Kind: KindDeps,
			Name: "*slog.Logger",
			Does: "The logger of the process. A test gives slog.New(slog.DiscardHandler).",
			When: "For a process, such as osapi agent start, that logs while it runs. A command that prints its result returns it as its output instead.",
		},
		{
			Kind: KindDeps,
			Name: "*slog.LevelVar",
			Does: "The level of the logger of the process, which the process can change while it runs. The root gives the one that its logger logs at; a test gives new(slog.LevelVar), or nil.",
			When: "For a process whose level can change at run time, such as osapi agent start, which takes the log level of the controller's config of the agent.",
		},
		{
			Kind: KindDeps,
			Name: "func(...)",
			Does: "A function that the CLI gives, such as Behaviors, Validate or NewAgent: it reads the registry of this binary, or makes a part of the process. A test gives a function that returns what the case needs.",
			When: "For one call, or a constructor. When a test must check the calls that a part gets, make the part an interface, as Agent is, and return it from the function.",
		},
		{
			Kind: KindDeps,
			Name: "an interface of the group, in deps.go",
			Does: "A service with methods, such as Tokens, or a part that a constructor returns, such as Agent, Controller and Server. The tests give the mockgen mock from the group's mocks/, from go generate ./internal/cli/commands/<group>/mocks.",
			When: "For a service whose calls a test asserts. Never write a fake by hand: a fake does not fail on a call that the test did not expect.",
		},
		{
			Kind: KindDeps,
			Name: "*cobra.Command",
			Does: "The root command of the CLI, for a group that reads the tree of commands, such as docs and dsl command.",
			When: "Only to read the commands of this binary.",
		},
		{
			Kind: KindWiring,
			Name: "Provide[Deps](Group, fn)",
			Does: "Gives the group's methods their Deps: fn makes them when a command runs, after osapi read its config. A command of a group whose Deps has a field, and that has no Provide, fails.",
			When: "In cmd/commands.go, one time for each group whose Deps has a field, with the real config, file system or client.",
		},

		{
			Kind: KindCheck,
			Name: "Root(word) and RootGroups",
			Does: "Where a command goes. The words under osapi are a closed list, each with its purpose: controller, agent or nats for the process or the files of that component on this host, config for the config that each component reads, dsl for the definitions of osapi, skill for the skills in the binary, sdk for the Go SDK in the binary, snapshot for a copy of the stores of osapi in NATS, and client for a call to the API. Only install, uninstall, version and xbuild are commands of the root. A local group calls no API, so it is never under client. Under client, the words follow the API path. dsl command validate refuses a group whose first word is not one of them, under the rule root, and TestCommandShape fails on any other word under osapi.",
			When: "Before you name a group: put it Under the component whose process or files it works on, or Under dsl for a command for authors. A new word under osapi is a decision of the owner.",
		},
		{
			Kind: KindWiring,
			Name: "DescribeRoot(root)",
			Does: "Gives each command under the root the purpose of its word in RootGroups as its help. Thus osapi --help and the CLI page of the docs site list each word with its purpose from one list.",
			When: "Once, in cmd/root.go, after each group is attached. Write a purpose in RootGroups, not in a Short of a root command.",
		},
		{
			Kind: KindCheck,
			Name: "Flaggable(type)",
			Does: "Whether a flag holds a value of the type: string, bool, int, []string, map[string]string, []byte, a file, secret.Value, map[string]secret.Value, or a named string type of a closed set, such as Parent, which the command converts from its string flag. A struct whose fields each have one of those types, such as types.Limits, is a flag for each field, named for the field and the struct, such as --limits-memory (Flattened). The command generator builds a flag of each, and dsl behavior validate asks it of each CLI behavior's input, so the two agree.",
			When: "Give an input field one of those types.",
		},
		{
			Kind: KindCheck,
			Name: "Flattened(type)",
			Does: "Whether the type is a struct whose fields are a flag each, such as types.Limits: a field of the type is a flag for each of its fields, such as --limits-memory, and the command builds the struct from them. A struct in it, or a field that no flag holds, is not.",
			When: "Give an input a group of values that belong together, such as the limits of a workload, as one struct field.",
		},
		{
			Kind: KindCheck,
			Name: "NamedString(type)",
			Does: "Whether the type is a named type of a closed set: a type of its own whose kind is string, such as Parent, and not secret.Value. A flag of it is a string flag, and the command generator converts the flag's value to the type.",
			When: "Give an input field the named type of a closed set, and keep its oneof rule, which checks the value.",
		},
		{
			Kind: KindCheck,
			Name: "TagProblems(type)",
			Does: "Each output tag, such as render, that the output does not know, in the type and the types it holds: the check that dsl command validate makes of a registered command. dsl behavior validate asks it of each behavior's output, so its author sees the problem in the validator they run.",
			When: "Use a render value that dsl command spec get lists.",
		},
		{
			Kind: KindCheck,
			Name: "osapi dsl command validate",
			Does: "Checks every local group against the rules of a definition, and the output of every group: each output tag is one the output knows, and each method with no output says what occurred. Each problem names the rule and ends with its fix. validate --help lists each rule. go generate fails on a local group that breaks one.",
			When: "After each change to a group.",
		},
		{
			Kind: KindCheck,
			Name: "TestRefusals",
			Does: "Runs each input that a method's Fails declares through Run, as the generated command does, and expects a usage error.",
			When: "It is in internal/cli/commands/all, and covers each group with no change.",
		},
		{
			Kind: KindCheck,
			Name: "TestCommandShape",
			Does: "Holds each command under osapi client, and each command of a local group, to <resource> <verb>, with the verbs and actions of command.Verbs and command.Actions.",
			When: "It is in cmd/root_test.go. A new action goes in command.Actions; a noun does not.",
		},
		{
			Kind: KindCheck,
			Name: "go generate ./internal/cli/commands/all",
			Does: "Writes, for each local group, the cobra commands in gen/cli.go, and internal/cli/commands/all/gen, which registers every group's commands. cmd attaches them under the root.",
			When: "After each change to a group. go-generate-check fails when a gen/ file is stale. Never edit a gen/ file.",
		},
		{
			Kind: KindCheck,
			Name: "osapi dsl command create --name <group> --description \"...\" --under <word>",
			Does: "Writes a new group under internal/cli/commands/<group>, Under the word of the root that --under names (agent, controller, dsl or nats): a list and a get, an empty Deps, its types and the tests of its methods, and adds its import to internal/cli/commands/all. It builds, validates and passes its tests; command-scaffold-check in just test holds it to that.",
			When: "To start a new group of the process or the files of a component. Then run go generate ./internal/cli/commands/all and just cli-docs-generate, and change it. Name a group that is not under dsl in a reference of the osapi-operations or osapi skill. TestSkillsTeachEachGroup in cmd checks this. For an operation on a host, use osapi dsl behavior create.",
		},
		{
			Kind: KindCheck,
			Name: "osapi dsl command get --name <group>",
			Does: "Describes a group, local, endpoint or behavior: each command and its one line of help. A local group's commands also have their flags and the inputs they refuse.",
			When: "To see a group's commands, and the flags and refusals of a local group.",
		},
		{
			Kind: KindCheck,
			Name: "osapi dsl command list",
			Does: "Lists each command of the binary, and the layer that made it: command, endpoint, behavior, or hand-written.",
			When: "To see what a definition makes, and what is still written by hand in cmd/.",
		},

		{
			Kind: KindGenerated,
			Name: "internal/cli/commands/<group>/gen/",
			Does: "The cobra commands of the group, from go generate ./internal/cli/commands/all.",
			When: "Change the definition, then generate. A generated file that is wrong is fixed in the definition or in internal/cli/command/gen.",
		},
		{
			Kind: KindGenerated,
			Name: "internal/cli/commands/<group>/mocks/",
			Does: "The doubles of the group's Deps, from go generate ./internal/cli/commands/<group>/mocks.",
			When: "Run it again after deps.go changes.",
		},
		{
			Kind: KindGenerated,
			Name: "internal/cli/commands/all/gen/",
			Does: "The import of each group's gen package, so the CLI registers its commands, from go generate ./internal/cli/commands/all.",
			When: "Change the definition, then generate.",
		},
		{
			Kind: KindGenerated,
			Name: "docs/docs/sidebar/usage/cli/",
			Does: "The CLI pages, from just cli-docs-generate. The page of a local command comes from .Short, .Long, .Example, .Prints, .Logs and each input field's doc.",
			When: "Change the definition, then generate. Do not write a CLI page by hand.",
		},
		{
			Kind: guide.KindNotYet,
			Name: "Extensions",
			Does: "A local group in a module other than osapi. An extension has behaviors, endpoint groups and reconcilers, and no local group. Build each local group in an osapi checkout, whose go.mod is the module github.com/osapi-io/osapi.",
			When: guide.StopWhen,
		},
	},
}
