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
	"github.com/osapi-io/osapi/internal/guide"
	"github.com/osapi-io/osapi/internal/validation/rule"
)

// Checks are the rules that Validate applies, in the order that a behavior is
// usually written. dsl behavior validate --help prints each one, and each problem
// that Validate reports carries the fix of its rule. Thus an author, or an
// agent, can read the rules before it breaks one. Each Rule constant has one
// entry; a test fails on a rule without one.
var Checks = guide.Checks{
	{
		Rule:     RuleName,
		Requires: "The behavior and each method have a name of lowercase letters and digits, starting with a letter: the generators make Go names of it, so a dash does not compile. The name of an extension's behavior is <vendor>.<name>, two such words, and its Go names have no dot. The vendor is not the name of a built-in behavior. No behavior is named all.",
		Fix:      "Rename it, such as sysctl or connectivity. A name that is a Go keyword, such as package, takes osapi dsl behavior create --package for its Go package.",
	},
	{
		Rule:     RulePlacement,
		Requires: "The behavior has a placement.",
		Fix:      "Add behavior.Node to Define.",
	},
	{
		Rule:     RuleDoc,
		Requires: "The behavior and each method have a description. No description or .Explain text has < > { or }: the docs site reads them as markup, and the page fails to build.",
		Fix:      "Give Define a one-line description, and each method .Describe(\"...\"). Name a placeholder with an example, such as osapi-dns-eth0.yaml for eth0, not osapi-dns-<interface>.yaml.",
	},
	{
		Rule:     RuleMethods,
		Requires: "The behavior has one or more methods.",
		Fix:      "Add behavior.Read or behavior.Write to Define.",
	},
	{
		Rule:     RuleDuplicate,
		Requires: "Each method name is used one time. A second behavior with a registered name stops the start, with the two packages.",
		Fix:      "Rename or remove the second one.",
	},
	{
		Rule:     RuleVerb,
		Requires: "A read is named list, get or status. A write is named create, update or delete. An action, declared with Action, is named for what it does with one of the CLI's actions, such as restart, and not with a standard verb.",
		Fix:      "Rename the method to the standard verb that the message names, or declare a write named for what it does with behavior.Action and a name from osapi dsl command spec get.",
	},
	{
		Rule:     RuleRoute,
		Requires: "No two methods have the same route.",
		Fix:      "Give one of them a key with .Key(\"field\").",
	},
	{
		Rule:     RuleKey,
		Requires: "The key of a method is a field of its input, and is required: it is a path segment, which is never empty. Its name in the spec, the TypeName and its title, is not also the name of a row type of the behavior.",
		Fix:      "Give .Key the JSON name of an input field, or add the field to the input, and tag it validate:\"required,...\". When the message names a type, rename the type, such as Part to PartEntry.",
	},
	{
		Rule:     RuleParent,
		Requires: "A child is under a registered behavior. A child declared with Of is under an item of the parent, so the parent's items have a key, such as name for a user. A child declared with Under is under the parent's collection, and its name is not the name of an action of the parent, whose route it would take.",
		Fix:      "Give Of a behavior that has a keyed method, such as user, or use Under for a parent whose items have no key, such as log. Rename a child of Under that has the name of an action of the parent. The child takes the parent's path, command and permissions.",
	},
	{
		Rule:     RuleSchema,
		Requires: "Each input is a struct, and each input and output type has a JSON Schema. A struct that an input or output holds is named in one spec for every behavior, so no two behaviors have a different type of the same name.",
		Fix:      "Use structs of strings, numbers, bools, lists and structs. Declare a custom validate tag with behavior.Validator. Rename a held struct that another behavior's type already names, such as Usage to MemoryUsage, or hold that behavior's type.",
	},
	{
		Rule:     RuleOutputShape,
		Requires: "Each output is a struct or a list of structs, with no field named hostname, status or error. Each field has a json name, no field is an array, and each render tag is one the output knows (osapi dsl command spec get lists them).",
		Fix:      "Put the value in a struct, rename a field that has one of those names, tag each field json:\"name\", use a slice for an array, and use a render value the output knows.",
	},
	{
		Rule:     RuleList,
		Requires: "A list is a read whose output is a slice of items. Its request has match and limit, and its rows have truncated, so its input has no field named match or limit, and its item no field named truncated. .Match is only on a list, and names a string field of the item.",
		Fix:      "Make the list a read that returns a slice, rename the input or output field, or give .Match the JSON name of a string field of the item, such as key.",
	},
	{
		Rule:     RuleChanged,
		Requires: "The output of a write has Changed bool with json:\"changed\".",
		Fix:      "Add Changed bool `json:\"changed\"` to the output, and set it to true only when the call changed the host.",
	},
	{
		Rule:     RuleSpan,
		Requires: "A write records on its span the item that it acts on, so that a trace shows what each call changed.",
		Fix:      "Name the item with .Key(\"field\"). A method without a key, such as a create, tags that field telemetry:\"attr\".",
	},
	{
		Rule:     RuleTemplate,
		Requires: "A field with the rule template=<vars> is a string, and <vars> is the JSON name of an input field of type map[string]string.",
		Fix:      "Give the string field that holds the template the rule validate:\"template=vars\", and add Vars map[string]string `json:\"vars\"` to the input.",
	},
	{
		Rule:     RuleValidate,
		Requires: rule.Requires,
		Fix:      rule.Fix,
	},
	{
		Rule:     RuleOptional,
		Requires: "An optional field of a write's request body, with omitempty in its validate tag, has omitempty in its json tag too, so the client leaves it out when it is empty. The endpoint DSL owns the rule; dsl endpoint validate checks it the same way.",
		Fix:      "Add ,omitempty to the field's json tag, such as json:\"version,omitempty\".",
	},
	{
		Rule:     RuleInput,
		Requires: "Each input field has a json name and a doc, has no default, which the server does not apply, is not an array, and is not named hostname, target or no_wait: every request has the target host as its hostname path segment and its --target flag, and has no_wait as its query field and its --no-wait flag.",
		Fix:      "Tag the field json:\"name\" and doc:\"...\", drop the default tag and make the provider treat the empty value as the default, use a slice for an array, and rename a field called hostname, target or no_wait.",
	},
	{
		Rule:     RuleFails,
		Requires: rule.FailsRequires,
		Fix:      rule.FailsFix,
	},
	{
		Rule:     RuleSecret,
		Requires: "No secret.Value input field is tagged telemetry:\"attr\", is the key of a method that the API serves, or is an input of a read that the API serves: the key goes in the path and a read's input in the query, and a URL goes in logs.",
		Fix:      "Remove telemetry:\"attr\" from the secret field, give the method a key that is not a secret, or make the method a write, which sends its input in the body.",
	},
	{
		Rule:     RuleBefore,
		Requires: "A .Before step is func(context.Context, In) (In, error), on a method that the API serves and that has a secret.Value input field. Each input field tagged before:\"set\" has a step to set it.",
		Fix:      "Give the step the method's input type in and out, serve the behavior, give the plain secret the type secret.Value, and tag only the fields that the step fills before:\"set\".",
	},
	{
		Rule:     RuleRoot,
		Requires: "Each program that the behavior runs as root is declared with behavior.Root, behavior.RootOnPlatform or .Root on a method, with the exact shape of its arguments, and follows the rule of the Root field of osapi dsl behavior spec get. Each probe of the shape passes: the real command line matches, and an extra argument, an option, a separator, a parent path, a longer value and a changed literal do not.",
		Fix:      "Give the exact arguments: a string for a literal, behavior.OneOf for a list of values, behavior.Class(\"[a-z]\", n, m) for a variable part, behavior.Arg to join segments, and behavior.NoArgs for no argument. Run a program of the denylist, or work whose arguments no shape holds, in a privileged step, or mark it RootEquivalent(). Read osapi dsl behavior spec get --json, the Root field.",
	},
	{
		Rule:     RuleReadBack,
		Requires: "Each write example that runs on the live host of the integration test says what a read of the behavior answers after it: behavior.Reads, or behavior.ReadsNone for an item that the example removed. A write whose result no read shows, such as a command's run, says why with behavior.NoReadBack on the example or .ReadsNothing on the method. A read back names a read of the behavior or its parent by its input, wants a value of the read's row type, and names only fields of it.",
		Fix:      "Add behavior.Reads(GetInput{...}, Entry{...}) to the example with the fields that the write set, or name the fields to compare a zero value, such as managed for false.",
	},
	{
		Rule:     RuleTag,
		Requires: "Each struct tag of an input field has a known key (command.KnownTags), and telemetry is \"attr\". A secret is the type secret.Value: the tag secret is not a key.",
		Fix:      "Correct the key or the value: a misspelled telemetry tag leaves the field off the span. Give a secret the type secret.Value of internal/secret in place of the tag secret:\"true\".",
	},
	{
		Rule:     RuleSurface,
		Requires: "A behavior with CLI also has API, and a behavior with API has an Area of the UI. An internal behavior has no API or CLI. Each input field of a CLI behavior has a type a flag holds: string, bool, int, []string, map[string]string, []byte (a file), secret.Value or map[string]secret.Value. The CLI owns the list; its generator builds each.",
		Fix:      "Add behavior.API, add behavior.Area(...) to a served behavior, remove API and CLI from the internal behavior, or give the field a type that a flag can hold.",
	},
	{
		Rule:     RuleExample,
		Requires: "Each method of a CLI behavior has an example. Each example and refusal has a description, and the input and output types of its method. A refusal has error text and no effects.",
		Fix:      "Add .Example(\"...\", In{...}, Out{...}) to the method, and correct the example or refusal that the message names.",
	},
	{
		Rule:     RuleSettings,
		Requires: "Settings are a struct. Each field has a mapstructure name and a doc.",
		Fix:      "Add mapstructure:\"name\" and doc:\"...\" to each settings field.",
	},
	{
		Rule:     RulePlatform,
		Requires: "The behavior has a provider for one or more platforms, each platform one time, and each provider implements the provider type of each method.",
		Fix:      "Add behavior.Platform(behavior.PlatformLinux, newLinux), remove the second declaration, or add the missing method to the provider.",
	},
	{
		Rule:     RuleLinux,
		Requires: "Each method runs on each Linux family that osapi supports: the Debian family, SUSE, Fedora and the RHEL family. A method that does not gives the reason with Limited. A method that runs on each has no reason.",
		Fix:      "Add a provider for the family, such as behavior.Platform(behavior.PlatformLinux, newLinux), remove the method's On, or add .Limited(\"reason\") with the issue that the method waits on. Remove a stale Limited.",
	},
	{
		Rule: RuleRequires,
		Requires: ChainChecks.Requires(
			RuleRequires,
		) + " The chain layer owns this rule: osapi dsl chain validate.",
		Fix: ChainChecks.Fix(RuleRequires),
	},
	{
		Rule: RuleInternal,
		Requires: ChainChecks.Requires(
			RuleInternal,
		) + " The chain layer owns this rule: osapi dsl chain validate.",
		Fix: ChainChecks.Fix(RuleInternal),
	},
	{
		Rule:     RuleWrites,
		Requires: "Each path given to Writes is \"*\" or an absolute path.Match pattern.",
		Fix:      "Use a pattern such as \"/etc/sysctl.d/osapi-*.conf\".",
	},
	{
		Rule:     RulePolicy,
		Requires: "The SELinux domain and the AppArmor profile of the agent can have each read, run and write of each behavior and each gohai collector of the binary, the reads that a gohai extension declares with collector.ContentReads too. Each declared call and each privileged step has an SELinux domain and an AppArmor profile, but a call of a program with an SELinux domain of its own, which keeps that domain. The domain and the profile of each one can have each write, program, service of D-Bus and capability that it declares, and the calls or steps of two behaviors never get one domain.",
		Fix:      "Give a clean absolute path, with no white space, no !, no \\ and no pattern, under a directory that has an SELinux label in osapi, such as /sys or /srv, or a ~/ path below such a directory of a home, such as ~/.config/acme, and a command whose first word is the name of a program. A path with no label needs its label in pathLabels or homePathLabels, and a program that a gohai extension runs needs its type in programLabels, bin_t too, of internal/securitypolicy of osapi. Rename a behavior whose call gets the domain of a call of a different behavior.",
	},
	{
		Rule:     RuleResource,
		Requires: "No endpoint group declares a permission of the resource of a served behavior, its name: a token that may call one cannot call the other.",
		Fix:      "Rename the behavior, or give the group a resource of its own with endpoint.Resource.",
	},
}

// withFixes sets the fix of each problem from its rule.
func withFixes(
	problems []Problem,
) []Problem {
	for i := range problems {
		problems[i].Fix = Checks.Fix(problems[i].Rule)
	}

	return problems
}

// The checks that behaviortest.Check makes when go test runs a behavior's
// examples on a fake host, by the name in TestChecks.
const (
	TestOutput     = "output"
	TestEffects    = "effects"
	TestIdempotent = "idempotent"
	TestErrors     = "errors"
	TestState      = "state"
	TestRefusal    = "refusal"
	TestTraversal  = "traversal"
	TestNewLine    = "newline"
	TestOption     = "option"
	TestShell      = "shell"
	TestRuns       = "runs"
	TestGohai      = "gohai"
	TestWrites     = "writes"
	TestFileSpan   = "file-span"
	TestKeepsState = "keeps-state"
	TestCall       = "call"
	TestPlatforms  = "platforms"
	TestAbsent     = "absent"
	TestStoreRead  = "store-read"
	TestReads      = "reads"
	TestExec       = "exec"
)

// TestChecks are what the tests of every behavior check, when go test runs
// its examples and refusals on a fake host. dsl behavior validate --help prints
// each one, and the message of each failure ends with its fix.
var TestChecks = guide.Checks{
	{
		Rule:     TestPlatforms,
		Requires: "Each platform that a method serves runs at least one of its examples.",
		Fix:      "Add an example for the platform, or name it in an example's OnPlatform.",
	},
	{
		Rule:     TestOutput,
		Requires: "Each example runs without an error, and returns the output that it declares.",
		Fix:      "Correct the output of the example, or the provider that returns a different one.",
	},
	{
		Rule:     TestEffects,
		Requires: "An example of a write that changes the host declares its effects, and the host has each one after the call.",
		Fix:      "Add Wrote, MadeDir, Removed or Ran to the example, or correct the effect that the provider did not make.",
	},
	{
		Rule:     TestIdempotent,
		Requires: "A second call with the same input reports changed: false.",
		Fix:      "Compare the host with the input before the provider acts, and change nothing when they agree.",
	},
	{
		Rule:     TestAbsent,
		Requires: "An update that has a key, with the key changed to name an item that the host does not have, returns behavior.ErrNotFound and changes no file and no record.",
		Fix:      "Read the item before the update changes it, and return an error that wraps behavior.ErrNotFound when the host does not have it. A create makes an item; an update does not.",
	},
	{
		Rule:     TestErrors,
		Requires: "The provider does not panic when a file, command or store call fails, or when the host has no store.",
		Fix:      "Check each error, and return it. Do not use the zero value of a call that failed. A builder that needs a store returns behavior.ErrUnsupported on a host with no store.",
	},
	{
		Rule:     TestStoreRead,
		Requires: "When a read of the file-state bucket or the object store fails, the method fails, and not with behavior.ErrNotFound or behavior.ErrNotManaged.",
		Fix:      "Return the error of the read. Only the answer of the store that the item is absent, such as jetstream.ErrKeyNotFound, is not found.",
	},
	{
		Rule:     TestState,
		Requires: "The provider does not panic when a record in the file-state bucket is damaged.",
		Fix:      "Check the record before the provider uses it, and return an error when it is not complete.",
	},
	{
		Rule:     TestRefusal,
		Requires: "Each refusal declared with .Fails fails, with an error that contains its text.",
		Fix:      "Refuse the input in the provider or with a validate tag, or correct the error text of the refusal.",
	},
	{
		Rule:     TestTraversal,
		Requires: "No string input writes a file outside the directories that the example writes.",
		Fix:      "Add a validate pattern to the field, or check it in the provider and declare the refusal with .Fails.",
	},
	{
		Rule:     TestNewLine,
		Requires: "No string input adds a line to a file.",
		Fix:      "Refuse \r and \n in the field, with the validate tag no_linebreak.",
	},
	{
		Rule:     TestOption,
		Requires: "No string input reaches a command as an option.",
		Fix:      "Refuse a leading - in the field, or pass -- before it.",
	},
	{
		Rule:     TestShell,
		Requires: "No input reaches a shell script.",
		Fix:      "Run the program with its arguments, not through sh -c.",
	},
	{
		Rule:     TestRuns,
		Requires: "Each program that the provider runs is declared.",
		Fix:      "Add behavior.Runs(\"program\"), or behavior.Root(\"program\", args...) with the exact arguments for a program run as root. A read never runs a program as root: read through gohai, as the agent, or through a read step.",
	},
	{
		Rule:     TestExec,
		Requires: "A behavior runs each program through h.Exec: its package imports neither os/exec nor internal/exec, and calls neither syscall.Exec, syscall.ForkExec, syscall.StartProcess, unix.Exec nor os.StartProcess. The test of internal/behaviors/all checks it.",
		Fix:      "Do the work in Go as the agent, such as the ICMP socket in place of ping. Else run the program through h.Exec and declare it, or declare a call or a privileged step with its Needs.",
	},
	{
		Rule:     TestGohai,
		Requires: "A read runs each command through gohai: it reads the facts of the host with a gohai collector and h.Sources(), not with h.Exec.",
		Fix:      "Read the fact with the gohai collector that has it, such as services.Key.Collect(ctx, h.Sources(), nil). A fact that gohai does not read is a change to gohai first. A read of what is not a fact of the host, such as the updates of the package index, declares why with .NotAFact(\"...\").",
	},
	{
		Rule:     TestWrites,
		Requires: "Each path that the provider writes, removes or changes the mode of is declared, also through a required behavior.",
		Fix:      "Add a pattern that covers the path to behavior.Writes.",
	},
	{
		Rule:     TestReads,
		Requires: "No method reads, as the agent, a file that only root can read: the shadow files, the rules of sudo, a private key of SSH or of TLS, or a path under /root. behavior.RootOnlyReads lists them.",
		Fix:      "Read it in a read step, behavior.Privileged(\"name\", fn).Read(), which runs as root. Read only what the method needs, and give it back in fixed fields that hold no secret.",
	},
	{
		Rule:     TestFileSpan,
		Requires: "Each change to a file goes through the atomicfile package, which writes it atomically and makes its file.write, file.remove or file.chmod span.",
		Fix:      "For a file that osapi manages, require managedfile and call it with behavior.Call. Otherwise use atomicfile.Write, atomicfile.Remove or atomicfile.Chmod with the ctx of the method, not h.FS.",
	},
	{
		Rule:     TestKeepsState,
		Requires: "A behavior that uses the file-state bucket declares it.",
		Fix:      "Add behavior.KeepsState, or require the behavior that keeps the record.",
	},
	{
		Rule:     TestCall,
		Requires: "A provider calls the methods of a required behavior through behavior.Call, so that the trace shows each call as a step.",
		Fix:      "Call it with behavior.Call(ctx, other.Behavior, other.Method, provider, in).",
	},
}

// TestFailure is message, followed by the fix of the test check rule.
func TestFailure(
	rule string,
	message string,
) string {
	return message + ". Fix: " + TestChecks.Fix(rule)
}
