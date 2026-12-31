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
	"reflect"
	"strings"

	"github.com/osapi-io/osapi/internal/facts"
	"github.com/osapi-io/osapi/internal/guide"
	"github.com/osapi-io/osapi/internal/validation/rule"
)

// generatedHint tells how to change a file that a definition generates.
const generatedHint = "Change the definition, then generate. A generated test that fails is fixed in the definition or in internal/behavior/gen."

// The kinds of term in Spec, in the order that a behavior is written.
const (
	KindDefinition = "definition"
	KindOption     = "option"
	KindMethod     = "method"
	KindRefine     = "refine"
	KindExample    = "example"
	KindCall       = "call"
	KindHost       = "host"
	KindError      = "error"
	KindCompose    = "compose"
	KindRequired   = "required"
	KindTag        = "tag"
	KindTemplate   = "template"
	KindGenerated  = "generated"
)

// Spec is every term of the behavior DSL. osapi dsl behavior spec get prints it, so
// an author, or an agent, learns the DSL from the binary that it builds. A
// test fails on an exported option, method, refinement or example part of
// this package without an entry, and on a field tag that this package reads
// without one.
var Spec = guide.Spec{
	Kinds: []guide.Kind{
		{Kind: KindDefinition, Title: "Definition"},
		{Kind: KindOption, Title: "Options of Define"},
		{Kind: KindMethod, Title: "Methods"},
		{Kind: KindRefine, Title: "Refinements of a method"},
		{Kind: KindExample, Title: "Hosts and effects of an example"},
		{Kind: KindHost, Title: "The host a provider gets"},
		{Kind: KindCall, Title: "Calls in a provider"},
		{Kind: KindError, Title: "Errors a provider returns"},
		{Kind: KindCompose, Title: "Building on other behaviors"},
		{Kind: KindTag, Title: "Tags on input, output and settings fields"},
		{Kind: KindTemplate, Title: "What a template reads"},
		{Kind: KindGenerated, Title: "Generated, never edited"},
		guide.NotYet,
	},
	Terms: []guide.Term{
		{
			Kind: KindDefinition,
			Name: `Register(Define(name, doc, options...))`,
			Does: "Declares the behavior and adds it to the registry. The agent, the server, the CLI and the generator read the registry. The name is the route, the command, the permission and the docs page: lowercase letters and digits, no dash. The Go package is where the definition lives, which osapi dsl behavior create --package sets when the name is a Go keyword.",
			When: "One time, in behavior.go: var Behavior = behavior.Register(behavior.Define(...)).",
		},

		{
			Kind: KindOption,
			Name: "Node",
			Does: "Runs the methods on a host, through the job system.",
			When: "Always. It is the only placement.",
		},
		{
			Kind: KindOption,
			Name: "API",
			Does: "Serves the methods over REST, with routes, permissions and the OpenAPI spec.",
			When: "When an operator or a program calls the behavior.",
		},
		{
			Kind: KindOption,
			Name: "CLI",
			Does: "Makes osapi client commands and their docs pages. Needs API.",
			When: "When an operator calls the behavior from a shell.",
		},
		{
			Kind: KindOption,
			Name: `Title("Package updates")`,
			Does: "Gives the behavior the title that a person reads: the title of its reference and chain pages, the name of its API tag, and its name on the UI's Behaviors page and on its steps of a plan. Without it, the title is the name with a capital letter, such as Sysctl, and the name of an extension as it is, such as acme.grub.",
			When: "When the name does not read well with a capital letter: an initialism such as DNS, two words such as Package updates or Container image, or a child, which names its parent, such as User SSH key.",
		},
		{
			Kind: KindOption,
			Name: "Of(parent.Behavior)",
			Does: "Puts the behavior's items under an item of another behavior: Of(user.Behavior) puts sshkey at /api/node/{hostname}/user/{name}/sshkey and osapi client node user sshkey. Each input has the parent's key, such as name, which goes in the path before the method's own key. The permissions are the parent's: the keys of a user need user:read and user:write. The parent's provider is not required: a child that needs it declares Requires too.",
			When: "For a resource that exists only inside an item of another, such as the SSH keys of a user. For a child of the whole collection, use Under.",
		},
		{
			Kind: KindOption,
			Name: `Area(types.Area)`,
			Does: "Puts a served behavior in an area, one of area.All: its section of the UI's Behaviors page and of the list of steps of the Plans page, the folder of its SDK page, of its reference page and of its chain's page, and its section of the docs site's SDK and Behaviors menus. Use a constant of types.Area, such as types.AreaConfig or types.AreaHardware. area.All has the label and the order of each area.",
			When: "On each behavior with API. dsl behavior validate refuses a served behavior with none.",
		},
		{
			Kind: KindOption,
			Name: "Under(parent.Behavior)",
			Does: "Puts the behavior under the collection of another behavior, with no key of the parent: Under(log.Behavior) puts source at /api/node/{hostname}/log/source and osapi client node log source. The permissions are the parent's: the sources of the log need log:read. A behavior with neither Of nor Under is directly under node, by its own name.",
			When: "For a resource of a parent whose items have no key, such as the sources of the log, or that is about the whole collection, such as the updates of the packages. Not for a category: a behavior is never nested only to sort it, because the area sorts it.",
		},
		{
			Kind: KindOption,
			Name: "Internal",
			Does: "Gives the behavior no route, command or permission. Only the behaviors that require it can call it.",
			When: "For work that two behaviors share, such as writing a file.",
		},
		{
			Kind: KindOption,
			Name: "Local",
			Does: "Makes the behavior internal, and tells the internal rule that a local command of the binary runs it in its own process, so no behavior needs to require it.",
			When: "For a chain that a command runs on a host before the agent exists, such as install, which osapi install runs.",
		},
		{
			Kind: KindOption,
			Name: "Requires(behaviors...)",
			Does: "Builds the providers of those behaviors first. The builder gets them with behavior.Require.",
			When: "When the behavior uses the methods of another behavior.",
		},
		{
			Kind: KindOption,
			Name: "UsesSteps(behavior, steps...)",
			Does: "Names the write steps of a required behavior that this behavior's provider runs through it, such as UsesSteps(user.Behavior, \"password\"). Enabling this behavior grants its own steps, the read steps of each behavior that it requires, and only these write steps of them. The broker runs no other write step of a required behavior for it. dsl behavior validate refuses a behavior that is not required, and a name that is not a write step of it.",
			When: "When the behavior requires one with write steps, and its provider runs some of them. osapi dsl behavior privileges get prints the UsesSteps line of each such step. A behavior that writes its own paths through managedfile does not use the steps of managedfile. It declares its own with behavior.Options(managedfile.Steps(rootEquivalent, paths...)...), and its builder passes its name to managedfile.Through.",
		},
		{
			Kind: KindOption,
			Name: "UsesCalls(behavior, calls...)",
			Does: "Names the declared calls of a required behavior that this behavior's provider runs, by the names that .Named gives them, such as UsesCalls(netconfig.Behavior, \"generate\", \"apply\"). Enabling this behavior grants its own calls and only these calls of the behaviors that it requires. A call that it does not name runs for no other behavior. dsl behavior validate refuses a behavior that is not required, and a name that no call of it has. IsRootEquivalent counts each granted step and call.",
			When: "When the behavior requires one with declared calls, and its provider runs some of them.",
		},
		{
			Kind: KindOption,
			Name: `Platform(PlatformDebian, build)`,
			Does: "Builds the provider on that platform: a distribution, or linux for each Linux host without its own. On another platform, the methods report skipped. Use a constant: PlatformDebian, PlatformSUSE or PlatformLinux. dsl behavior validate refuses a name outside KnownPlatforms, here and in On, RunsOnPlatform and OnPlatform.",
			When: "One time for each platform that the behavior supports.",
		},
		{
			Kind: KindOption,
			Name: "Root(program, args...)",
			Does: "Declares one program that the providers run as root, and the exact shape of its arguments. The root broker runs the program only with an argument vector that the shape matches, argument by argument, and it takes the shape from its own binary, never from the request. Enabling the behavior with osapi agent privileged enable grants it. privileges get and dsl behavior get print it, and the fake host fails a test whose command line no declared call matches. The rule: name one program and its exact arguments, and internal/rootpath gives its absolute path on each platform. Give each argument a shape: a call without one is refused, with no exception. Write a call with no argument as NoArgs. Write a variable part as Class, a bracket class with a length, or as OneOf. The class never holds a space, a control character or $, and is never negated. systemd expands $ in the command line of a unit. A variable argument never starts with -: its first segment is a literal that does not start with -, or a class that does not hold -. Never declare a shell, an interpreter, an editor or a pager, a container runtime, a package manager, a file tool such as chown, cp or tee, a user or group tool, or a program that starts another, such as env or find: such work is a privileged step, or the call is marked RootEquivalent(). Work whose arguments no shape holds is a privileged step that builds the argument vector from its typed input. Each path that the root program reads as input is in Reads, and the agent does not write it. A read never runs a program as root; only a write, an action or a privileged step does. Each shape is safe when the agent's own checks are skipped. The order of preference, for each operation that needs privilege: work in Go as the agent first, such as the ICMP socket of connectivity in place of ping; then a declared call; then a privileged step; then RootEquivalent(). A program that changes its SELinux domain when it starts, such as dnf or chronyc, needs its domain in transitions of internal/securitypolicy: without it, SELinux refuses the change under NoNewPrivileges. A confined program cannot use the files of the broker: SELinux denied ping its input and output files. Only a host with SELinux shows either fault.",
			When: "For each program that needs root, once for each shape of its arguments, such as Root(\"netplan\", \"apply\"), when the work cannot be done in Go as the agent.",
		},
		{
			Kind: KindOption,
			Name: "Lit(s), OneOf(values...), Class(set, n, m) and Arg(segments...)",
			Does: "The parts of an argument of Root. A string is a literal argument, which matches byte for byte. Lit is a literal segment, OneOf matches one of its values, Class(\"[0-9a-f]\", 8) is 8 characters of the class and Class(set, n, m) from n to m of them, and Arg joins segments into one argument, such as a unit name with a fixed prefix and suffix.",
			When: "For an argument with a variable part.",
		},
		{
			Kind: KindOption,
			Name: "NoArgs",
			Does: "A call with no argument. There is no shape that permits each argument, and no regular expression: a shape is literals, OneOf and classes only, which the probes of validate test.",
			When: "For a program run with no argument. An argument that literals, OneOf and classes cannot hold is a privileged step, whose Arg checks the value as root.",
		},
		{
			Kind: KindRefine,
			Name: ".Named(name), .Reads(paths...), .Writes(paths...), .WritesNothing(), .Needs(caps...), .As(user), .Stdin(), .MaxRuntime(d), .Relaxes(settings...) and .RootEquivalent() on a RootCall",
			Does: "Named names the call, so that a behavior that requires this one can grant it with UsesCalls; two calls of a behavior have different names. Reads names each path that the root program reads as input; validate refuses one that the behavior writes. Writes names each file that the root program writes itself, not through a daemon; the transient unit of the call opens its directory in a host that is read-only else; validate refuses Writes(\"*\") on a call that is not RootEquivalent. WritesNothing declares a program that writes no file itself, such as systemctl, which asks systemd to write. Each call declares Writes, WritesNothing or Relaxes(ProtectSystem); validate refuses a call with none of them, because the SELinux domain and the AppArmor profile of the call let it write only what it declares. A call of Method.Root writes nothing. Needs names the capabilities that the root program needs, the only ones in the bounding set of its unit. As runs the program as a user of the host, not as root, with no capability; validate refuses As(\"root\"). Stdin lets the call read data on its standard input, such as a secret; the broker gives standard input to no other call. MaxRuntime is the longest that the call runs, agent.broker.runtime when it is not set; the unit of the call stops after it. Relaxes turns off settings of the sandbox of the unit of this call only; validate refuses ProtectSystem and NoNewPrivileges on a call that is not RootEquivalent. RootEquivalent marks a call that no shape makes safe: the page of the behavior says so. A RootEquivalent call still has an exact shape, which the probes test.",
			When: "Reads for a program such as update-ca-certificates, which reads hooks and certificates. Writes and Needs for a program such as useradd, which writes /etc/passwd and gives the new home to the user. As in place of Needs for a program that a daemon trusts as its own user, such as chronyc as the user of chrony: a capability such as CAP_DAC_OVERRIDE opens each file of root. RootEquivalent for docker, a package manager, a user tool, or a service that a job names.",
		},
		{
			Kind: KindOption,
			Name: "Runs(programs...)",
			Does: "Lists the programs that the providers run as the agent. The agent warns when one is not installed. Runs(behavior.AnyProgram), \"*\", is each program: the agent and the integration test look for none.",
			When: "For each program that does not need root. AnyProgram only for a behavior that runs the program its caller names, such as command.",
		},
		{
			Kind: KindOption,
			Name: "RunsOnPlatform(platform, programs...)",
			Does: "Lists the programs that the providers run as the agent on one platform only. The agent and the integration test ask for them on that platform only.",
			When: "For a program that only one platform has, such as dpkg-query on debian.",
		},
		{
			Kind: KindOption,
			Name: "Privileged(name, fn)",
			Does: "Declares a privileged step: fn, func(ctx context.Context, h behavior.Host, in In) (Out, error), runs as root on the input after its checks pass. The rule: each field of In has an Arg or a Data, and root makes those checks again, because a taken-over agent skips its own. A value of an Arg never starts with - and never holds .., whatever its pattern. The step writes only the paths of its Writes: its filesystem refuses each other path. The broker runs the step as osapi agent privileged run <behavior> <step> in a transient unit, with the input as JSON on standard input, and writes one record of each request to the journal of the host, with a Secret field as its length. A file that a behavior writes through managedfile goes through the steps of managedfile.Steps, declared by the behavior with its own paths, and managedfile.Through. A file of more than 48 KiB goes through a staged file and the copy step that managedfile.Copy declares. The order of preference: work in Go as the agent first, then a declared call of Root, then a privileged step, then RootEquivalent(). A program that the step runs and that changes its SELinux domain when it starts, such as dnf, needs its domain in transitions of internal/securitypolicy.",
			When: "For work that no shape of Root makes safe, such as a write of a file in a directory that root owns, a signal, or a command line that the step builds from typed input.",
		},
		{
			Kind: KindRefine,
			Name: ".Arg(field, pattern), .Data(field, max), .Secret(), .Refuses(patterns...), .Writes(paths...), .WritesNothing(), .Runs(programs...), .Bus(names...), .Needs(caps...), .Relaxes(settings...), .MaxRuntime(d), .Read() and .RootEquivalent() on a step",
			Does: "Arg is the check of a field by its JSON name: its value as text, or each value of a []string field, matches the whole pattern. Data is a field of data, such as the content of a file, with only a length. Secret keeps the value of the last field out of the record. Refuses names path.Match patterns that no Arg may match. Writes names the paths that the step writes, as absolute path.Match patterns, a pattern that ends in /** for a directory and each path below it, or \"*\", and WritesNothing declares a step that writes no file; a step that is not a read step declares one of them or Relaxes(ProtectSystem). Runs names the programs that it runs as root, Bus the services of D-Bus that its code calls, and Needs the capabilities that it needs, the only ones in the bounding set of its unit. The domain and the profile of the unit of the step let it do only what it declares, unless it is RootEquivalent. Relaxes turns off settings of the sandbox of the unit of this step only, as the option Relaxes does for each unit of the behavior; ProtectSystem needs RootEquivalent. MaxRuntime is the longest that the step runs, agent.broker.runtime when it is not set. Read marks a read step, which writes nothing and returns no secret, and which a read method may run. RootEquivalent marks a step that no check makes safe.",
			When: "On each step: an Arg or a Data for each field, and Writes for each path that it writes, or WritesNothing.",
		},
		{
			Kind: KindOption,
			Name: "Options(opts...)",
			Does: "Gives opts as one Option, such as the steps that managedfile.Steps returns.",
			When: "For a list of options that a package makes for each behavior that uses it.",
		},
		{
			Kind: KindOption,
			Name: "RootOnPlatform(platform, program, args...)",
			Does: "Root for the provider declared for one platform. It holds on each host that this provider serves, so linux does not hold on debian when the behavior declares a debian provider. The agent and the integration test ask for it there only.",
			When: "For a program that each platform's provider runs in its own way, such as update-ca-certificates on debian and update-ca-trust on linux.",
		},
		{
			Kind: KindOption,
			Name: "RunsIfPresent(programs...)",
			Does: "Lists the programs that the providers run only when the host has them. The fake host permits them, and the agent and the integration test do not ask for them.",
			When: "For a program that a provider reads without, when it is missing, such as zfs.",
		},
		{
			Kind: KindOption,
			Name: `Writes("/etc/x.d/osapi-*.conf")`,
			Does: "Lists the paths that the providers write, remove or change the mode of. Each such call is a file span in a trace. \"*\" is the path that the caller names.",
			When: "For each path, also when a required behavior, such as managedfile, does the write.",
		},
		{
			Kind: KindOption,
			Name: "Rescues(platform, behavior.Rescue{ConfigDir, Files, Command, ...})",
			Does: "Declares how the rescue of a pending change puts back the config of the provider of platform, and applies it: the directory, the files of osapi in it, and the commands that the rescue runs. A host whose platform has no Rescue gets the one of linux.",
			When: "For a write that can cut the host off, such as a change of the network or of a kernel parameter: the agent starts a rescue unit, and the rescue puts the config back unless the change is confirmed.",
		},
		{
			Kind: KindOption,
			Name: `ReadsFiles("/etc/sysctl.conf")`,
			Does: "Lists the files and the directories that the code of the providers reads as the agent, past what they write and what gohai reads. The SELinux and the AppArmor policy of the agent let it read them.",
			When: "For a file that a program of the provider reads, such as the other files that sysctl --system reads. A fact of the host goes through gohai, not here.",
		},
		{
			Kind: KindOption,
			Name: "KeepsState",
			Does: "Says that the providers keep a record in the file-state bucket. Each read and write of it is a kv span.",
			When: "When the behavior keeps a record of what it wrote.",
		},
		{
			Kind: KindOption,
			Name: "Relaxes(settings...)",
			Does: "Turns off settings of the sandbox of the transient unit of each call and step of the behavior: ProtectKernelTunables, ProtectHome, ProtectKernelModules, ProtectClock, PrivateDevices, ProtectSystem or NoNewPrivileges. Until ProtectClock is off, a unit has no CAP_SYS_TIME and no CAP_WAKE_ALARM, also when it needs them. A system call that sets a clock fails with EPERM. validate refuses ProtectSystem and NoNewPrivileges on a behavior with no RootEquivalent call or step.",
			When: "When a step or a declared call cannot do its work in the sandbox of its unit, such as sysctl, which writes /proc/sys, or a package manager, which writes each file. The privileges page names the cost of each.",
		},
		{
			Kind: KindOption,
			Name: "Groups(names...)",
			Does: "Adds groups to the agent's unit, as SupplementaryGroups, when the behavior is enabled. A group is a grant that the broker does not see. behavior validate refuses a group that gives root, such as docker: a read that needs one is a read step.",
			When: "When the behavior reads through a group, such as systemd-journal for the logs.",
		},
		{
			Kind: KindOption,
			Name: "Config(defaults)",
			Does: "Declares settings under behaviors.<name>, with a flag and an environment variable for each. A provider reads them with Settings.",
			When: "For standing config of the agent. A value for one call is an input.",
		},
		{
			Kind: KindOption,
			Name: `Validator("tag", check, schema, message)`,
			Does: "Declares a validate tag of the behavior, with the check that the server runs and its schema in the spec, such as rule.Pattern(re).",
			When: "When no standard validate tag checks a value.",
		},
		{
			Kind: KindOption,
			Name: `RequestValidator("tag", check, schema, message)`,
			Does: "Declares a validate tag as Validator does, which holds only a request: a call of the method in the same process, through behavior.Call, passes, as the install writes the paths of osapi through file and directory.",
			When: "When a rule holds what a request may change, such as the write allowlist of file.",
		},

		{
			Kind: KindMethod,
			Name: `Read("name", fn)`,
			Does: "A method that reads the host: GET and <name>:read. Named list, get or status.",
			When: "For each read. fn is func(ctx, p Provider, in In) (Out, error).",
		},
		{
			Kind: KindMethod,
			Name: `Write("name", fn)`,
			Does: "A method that changes the host: POST, PUT or DELETE, and <name>:write. Named create, update or delete. Out has Changed bool.",
			When: "For each change. fn is func(ctx, p Provider, in In) (Out, error).",
		},
		{
			Kind: KindMethod,
			Name: `Action("name", fn)`,
			Does: "A write named for what it does, such as restart: POST on the method's path with the name after it, /service/{name}/restart, and <name>:execute, which the operator role gets and automation does not. Named with one of the CLI's actions. Out has Changed bool.",
			When: "For a change that create, update and delete do not say, such as start, stop, restart, enable, signal or reboot.",
		},

		{
			Kind: KindRefine,
			Name: `.Key("field")`,
			Does: "Puts that input field in the route and the CLI, and records it on the span of each call. The field is validate:\"required\": a path segment is never empty.",
			When: "On each method that acts on one item, such as get, update and delete of a key.",
		},
		{
			Kind: KindRefine,
			Name: `.NotAFact("why")`,
			Does: "Says why a read runs a command outside gohai: what it reads is not a fact of the host, such as the updates of the package index. Without it, the tests of a read fail on each command that does not go through gohai.",
			When: "Only when no gohai collector can have the value, because the host does not own it. A fact that gohai does not read is a change to gohai first.",
		},
		{
			Kind: KindHost,
			Name: "h.Platform behavior.PlatformName, h.Container bool, h.Hostname func() string, h.Name() string, h.MachineID func() string, h.ID() string",
			Does: "The platform of the agent as gohai names it, such as debian or fedora; whether the agent runs in a container; its hostname now; and its machine ID. h.Name() reads the hostname from h.Hostname, and h.ID() reads the machine ID from h.MachineID. A rename changes the hostname and does not restart the agent, thus a provider reads h.Name() in each job, not in its builder. A rename does not change the machine ID, thus a record that must stay with the host, such as the record of a managed file, is keyed by h.ID(). The agent reads its machine ID after it builds the providers, thus a provider reads h.ID() in each job too. The tests build the provider once for each platform that the behavior declares, with behaviortest.Hostname.",
			When: "To choose what a builder returns. A builder that cannot manage the host, such as a writer in a container, returns the reader, or ErrUnsupported so the methods report skipped.",
		},
		{
			Kind: KindHost,
			Name: "h.Escalator behavior.Escalator and behavior.Escalate[Out](ctx, h, behavior, step, in)",
			Does: "Runs a privileged step of the behavior as root, with in as its input, and decodes its output. The agent sends the request to the root broker, which checks it and runs osapi agent privileged run <behavior> <step> in a transient unit, with the input as JSON on standard input. The step makes its checks again as root. An error of the step keeps its kind through the broker: the run exits with the code of the kind, and the method gets an error that wraps behavior.ErrInvalid, ErrNotFound, ErrNotManaged, ErrNotInstalled or ErrUnsupported again, so the API answers it as the same error in the method. The tests run the step on the fake host, with a filesystem that writes only the paths of the step. A read escalates only to a read step.",
			When: "For each change that needs root and that no shape of Root makes safe: a file in a directory that root owns, a signal, a kernel parameter.",
		},
		{
			Kind: KindHost,
			Name: "h.Root behavior.RootRunner",
			Does: "The root broker, which Builder.Build puts behind each RunPrivilegedCmd of h.Exec: RunRoot sends the program and its arguments, with the behavior that declares the call, and the broker runs the call only when a shape of Root matches the whole command line. Inside a privileged step h.Root is nil and h.Exec runs as root. The tests give the fake host, which checks each command line against the shapes.",
			When: "Never directly: a provider runs a program as root through h.Exec.RunPrivilegedCmd.",
		},
		{
			Kind: KindHost,
			Name: "h.Facts func() *types.Facts",
			Does: "The facts that the agent collected last, typed, as a func that returns them, or nil before it collects them. A template that the provider renders with behavior.Render reads them with .Fact \"<key>\". The tests give none, so a template example reads only its vars.",
			When: "Only to render a template that a person uploaded. A value that the provider uses itself comes from a gohai collector.",
		},
		{
			Kind: KindHost,
			Name: "h.FS avfs.VFS",
			Does: "The filesystem of the host. The agent gives the real one. The tests give an in-memory one, so an example says the files before the call with Exists and Links, and the files after it with Wrote, MadeDir and Removed.",
			When: "For each file that the provider reads or writes itself, never the os package. A file that osapi owns goes through managedfile; atomicfile.Write writes one in place.",
		},
		{
			Kind: KindHost,
			Name: "h.Exec behavior.Exec",
			Does: "Runs a program: RunCmd as the agent's user, RunPrivilegedCmd as root through the broker, RunPrivilegedCmdWithStdin for a secret, RunPrivilegedCmdFull for a command whose standard output, standard error and exit code the caller gets, such as docker exec, with a secret on standard input when it has one, RunCmdFull for the same as the agent's user, in a directory and with a timeout, such as command exec. The tests give a generated mock that records each command line and prints what the example says with Prints and PrintsAfter; Ran checks a command after. Each program is declared with Runs or Root.",
			When: "For a write, such as systemctl start or apt-get install, and for a read of what is not a fact of the host, with .NotAFact. A read of a fact goes through h.Sources().",
		},
		{
			Kind: KindHost,
			Name: "h.CommandEnabled func() bool",
			Does: "Whether the enabled list of the root broker names command, read at each call: false refuses each command that a caller names. The tests give true.",
			When: "In a method that runs a command the caller names, such as docker exec: refuse the call when it is false, as the command DSL does.",
		},
		{
			Kind: KindHost,
			Name: "h.RunsCommands() bool",
			Does: "h.CommandEnabled, and false on a host that has none, such as the host of a step.",
			When: "In place of h.CommandEnabled, which a host can leave nil.",
		},
		{
			Kind: KindHost,
			Name: "h.Sources() source.Sources",
			Does: "The sources that a gohai collector reads the host through: h.FS, h.Exec, h.Now and h.Resolver. Thus services.Key.Collect(ctx, h.Sources(), nil) reads the real host on an agent and the fake host in the tests, with the files of Exists and the commands of Prints.",
			When: "For each read of a fact of the host. The gohai test check fails a read that runs a command another way.",
		},
		{
			Kind: KindHost,
			Name: "h.FileState behavior.FileState, h.FileStateBucket string",
			Does: "The KV store where osapi keeps a record of each file that it wrote, and its bucket. nil when the agent has no store. The tests give an in-memory store.",
			When: "Only through managedfile, which declares KeepsState. A provider does not read or write records itself.",
		},
		{
			Kind: KindHost,
			Name: "h.Objects behavior.Objects",
			Does: "Reads an object of the Object Store, such as a file that osapi client file upload stored. nil when the agent has no store. The tests give the objects of Stored.",
			When: "Only through the object behavior, which the behavior requires.",
		},
		{
			Kind: KindHost,
			Name: "h.Builds behavior.Builds",
			Does: "Reads the build keys of the fleet and the signature of a build by its SHA-256, which only the controller writes. nil when the agent has no store of them, as in the tests.",
			When: "Only through the install, which checks the signature of a new binary before it puts the binary on the host.",
		},
		{
			Kind: KindHost,
			Name: "h.Settings any, h.Required map[string]any",
			Does: "The decoded settings of the behavior, which Settings[T](h) reads, and the providers of the behaviors that it requires, which Require reads. The tests give the defaults of Config and the real providers of the required behaviors, on the same fake host.",
			When: "Through Settings[T](h) and Require[P](h, b), not the fields.",
		},
		{
			Kind: KindHost,
			Name: "h.Now func() time.Time, h.Time() time.Time",
			Does: "The clock of the host. Time reads it. The tests give behaviortest.Now, 2026-01-02 03:04:05 UTC.",
			When: "For each time that a provider computes, such as an uptime from a boot time. Never time.Now.",
		},
		{
			Kind: KindHost,
			Name: "h.After func(time.Duration) <-chan time.Time, h.Wait(time.Duration) <-chan time.Time",
			Does: "The timer of the host: a channel that gets the time after the duration. Wait reads it. The tests give a timer that moves the clock of the fake host by the duration at once, so an example that waits takes no time.",
			When: "For each wait of a provider, such as a poll until a service stays up. Never time.After or time.Sleep.",
		},
		{
			Kind: KindHost,
			Name: "h.BuildInfo func(io.ReaderAt) (*debug.BuildInfo, error), h.ReadBuildInfo(io.ReaderAt) (*debug.BuildInfo, error)",
			Does: "The build info of a Go binary: its main package, its system and its CPU. ReadBuildInfo reads it. The tests give the build info of osapi for Linux and for the CPU of the test, for each file.",
			When: "Before a provider installs a binary of osapi.",
		},
		{
			Kind: KindHost,
			Name: "h.Resolver source.Resolver, h.Logger *slog.Logger",
			Does: "The name resolver that gohai uses, such as for the canonical FQDN, and the logger of the agent. The tests give a resolver that answers without the network, and a logger that discards.",
			When: "The resolver goes to gohai through h.Sources(). Log with h.Logger only what a span does not carry.",
		},
		{
			Kind: KindHost,
			Name: "h.ListenICMP func(string) (net.PacketConn, error)",
			Does: "Opens an ICMP datagram socket, udp4 or udp6, as the agent, with no root: Linux gives one to each group in net.ipv4.ping_group_range. The tests give a socket where a loopback address answers each echo request at once, and each other address answers none.",
			When: "To send ICMP echo requests, as connectivity does. Never a raw socket, a root call or the ping program.",
		},
		{
			Kind: KindCall,
			Name: "collector.Key.Collect(ctx, h.Sources(), nil)",
			Does: "Reads the fact of the host that a gohai collector has, typed, such as services.Key.Collect(ctx, h.Sources(), nil), a *services.Info. Sources gives gohai the host's filesystem and commands, so the tests run it on the fake host.",
			When: "For each read of a fact of the host: its packages, services, interfaces, routes, disks. A provider runs h.Exec for writes, and reads with it only what is not a fact, with .NotAFact.",
		},
		{
			Kind: KindRefine,
			Name: ".PermitAs(verb) on an action",
			Does: "Makes the action's permission <name>:<verb> in place of <name>:execute, such as " +
				"docker:exec with types.VerbExec. Thus the action does not share a permission " +
				"with the other actions of its behavior, which the operator role gets. Only the admin " +
				"role gets the verb: types.VerbExec or types.VerbShell. dsl behavior validate refuses " +
				"it on a method that is not an action, and a different verb.",
			When: "For an action that runs a command that the caller gives, such as docker exec, " +
				"when the other actions of its behavior are for the operator role, such as docker start.",
		},
		{
			Kind: KindRefine,
			Name: ".Shell() on an action",
			Does: "Is .PermitAs(types.VerbShell): the action's permission is <name>:shell. Only the admin role gets a shell permission. dsl behavior validate refuses it on a method that is not an action.",
			When: "For an action that runs a shell command line, such as command shell.",
		},
		{
			Kind: KindRefine,
			Name: `.Always()`,
			Does: "Marks a method that changes the host each time it runs: an action such as restart, or an update whose input the host cannot compare with what it has, such as a password that the controller hashes with a new salt. Its output reports changed: true on each run, and the generated test does not run it again to see changed: false. dsl behavior validate refuses it on a create, a delete and a read.",
			When: "On an action that has no state to compare, or an update of a secret that the host keeps only as a hash, so a second run is not unchanged.",
		},
		{
			Kind: KindRefine,
			Name: `.ReadsNothing("why")`,
			Does: "Says why no read of the behavior shows what the method's examples change: its result is its own output, as a command's run or a ping is. dsl behavior validate takes it in place of a Reads on each example.",
			When: "On a write or an action that changes nothing that a read shows.",
		},
		{
			Kind: KindRefine,
			Name: `.Match("field") on a list`,
			Does: "Names the string field of an item, by its JSON name, that the match of the list reads, such as key for sysctl. Each list takes match and limit, and each host keeps the items that match, then the first limit of them. A list whose items have a name field reads name with no Match. A list with neither takes only a limit. dsl behavior validate refuses it on a method that is not a list, and on a field that is not a string of the item.",
			When: "On a list whose items have no name, but have a string that a person looks for, such as the key of a kernel parameter.",
		},
		{
			Kind: KindRefine,
			Name: `.Disrupts("why")`,
			Does: "Marks a method that takes the host down, such as a reboot or a shutdown, and says why. Its examples run on the fake host, but the integration test never runs them on a live host. dsl behavior validate refuses it with no reason.",
			When: "On a method whose run would take down the host that the test runs on.",
		},
		{
			Kind: KindRefine,
			Name: `.Describe("text")`,
			Does: "The one-line description of the method, in the help, the spec and the docs.",
			When: "On each method.",
		},
		{
			Kind: KindRefine,
			Name: `.On(platform...)`,
			Does: "Limits the method to some of the platforms the behavior declares, such as " +
				"behavior.PlatformDebian. Elsewhere it reports skipped, and its examples run only " +
				"with the providers that serve it.",
			When: "When one method cannot run where the others do, and only with Limited: " +
				"osapi runs each method on each Linux family.",
		},
		{
			Kind: KindRefine,
			Name: `.Limited("reason")`,
			Does: "Gives the reason that the method does not run on each Linux family, such as " +
				"the issue that adds the provider for the others. dsl behavior validate refuses a " +
				"method that does not run on each family with no reason, and a reason on a method " +
				"that runs on each. The integration run on a Linux target skips the method with " +
				"the reason, and fails a method with no reason.",
			When: "Only while a provider for a family waits on other work, such as an issue " +
				"that adds the provider for the other families.",
		},
		{
			Kind: KindRefine,
			Name: "`.Root(program, args...)`, `.RootCall(call)` and `.Runs(program...)` on a method",
			Does: "Calls and programs only this method runs, as root or as the agent. A host needs " +
				"them only where the method runs, so the agent's startup check and the integration " +
				"test ask for them there only. .Root takes the shape of behavior.Root; .RootCall " +
				"takes a call made with behavior.Root, for one that needs .RootEquivalent() or " +
				".Reads. A read never runs a program as root.",
			When: "With On, for a program the other platforms do not have, such as hostnamectl " +
				"for a hostname update.",
		},
		{
			Kind: KindRefine,
			Name: ".Before(fn) on a method",
			Does: "Runs fn, func(ctx context.Context, in In) (In, error), on the controller in the method's " +
				"route, in a span of its own, before osapi queues the job. It changes what the caller sent " +
				"into what the agent gets, such as a password into its hash with password.Hash. A " +
				"secret.Value field that it leaves set goes to the job sealed for the target agents.",
			When: "When the agent must not see a secret in plain text. Tag the field that the step fills " +
				"before:\"set\", and clear the secret in the step.",
		},
		{
			Kind: KindRefine,
			Name: ".AdminOnly() on a method",
			Does: "Makes the permission of the method's verb, such as <name>:write, one that only the " +
				"admin role grants. With no mark, admin gets each permission; operator each read and each execute permission, and automation each read and each write permission, that is not admin only; read each read that is not admin only; auditor and observer get their lists. An action's permission is " +
				"<name>:execute. Each method with the same verb must agree. osapi controller role get " +
				"--name automation shows what a role gets.",
			When: "For a write that is a trust decision or reaches root, which automation must not make, such as an account or a schedule. behavior validate requires it on each write and action of a behavior with a declared call or a privileged step, of its own or of a behavior that it uses.",
		},
		{
			Kind: KindRefine,
			Name: ".NotAdminOnly(reason) on a method",
			Does: "Gives the permission of a write that reaches root back to the built-in roles, on each deployment. behavior get and the docs page of the behavior print the reason. Each method of the permission carries the same mark.",
			When: "Only when a person decided that operator or automation keeps the write. Without it, a write that reaches root is .AdminOnly(), and a deployment gives it back with a custom role.",
		},
		{
			Kind: KindRefine,
			Name: `.Explain("text")`,
			Does: "The longer description: what the method touches, and what a second call does.",
			When: "When one line does not say what the method changes.",
		},
		{
			Kind: KindRefine,
			Name: `.Example("doc", in, out, host...)`,
			Does: "A sample call. The docs page shows it, and the provider tests run it on a fake host.",
			When: "On each method. A CLI behavior needs one.",
		},
		{
			Kind: KindRefine,
			Name: `.Fails("doc", in, "error text", host...)`,
			Does: "A call that the method refuses. The docs page lists it, the provider tests check the error, and an input that breaks a validate rule is a generated HTTP test that answers 400. " + rule.FailsRequires,
			When: rule.FailsWhen,
		},

		{
			Kind: KindExample,
			Name: "After(input)",
			Does: "Runs the method of that input before the example.",
			When: "When the example needs state, such as a parameter that is already managed.",
		},
		{
			Kind: KindExample,
			Name: `Prints("command", "output")`,
			Does: "Says what a command prints on the fake host.",
			When: "For each command that the provider reads.",
		},
		{
			Kind: KindExample,
			Name: `PrintsAfter("after", "command", "output")`,
			Does: "Says what a command prints after another command has run.",
			When: "For state that a program keeps, not a file.",
		},
		{
			Kind: KindExample,
			Name: `Exits("command", 1)`,
			Does: "Says the exit code of a command on the fake host, as RunCmdFull returns it. A command with no Exits exits 0.",
			When: "For a method that answers with the exit code of the command it runs, such as command exec.",
		},
		{
			Kind: KindExample,
			Name: `Stored(name, content, contentType)`,
			Does: "Says the object store of the fleet has the object name, with its content and its content type, client.ContentRaw or client.ContentTemplate, as osapi client file upload stores it. A provider reads it with h.Objects.Object.",
			When: "For an example of a behavior that deploys an uploaded file, such as through the object behavior.",
		},
		{
			Kind: KindExample,
			Name: `Exists("path", "content")`,
			Does: "Puts a file on the fake host before the call.",
			When: "When the call reads or changes a file that is there.",
		},
		{
			Kind: KindExample,
			Name: `ExistsAfter("after", "path", "content")`,
			Does: "Says what a file holds on the fake host after a command has run.",
			When: "For a file that a program changes, such as /etc/group after groupadd. Declare its content before with Exists.",
		},
		{
			Kind: KindExample,
			Name: `Reads(GetInput{...}, Entry{...}, "field"...)`,
			Does: "Says what a read of the behavior, or of its parent, answers on the live host after a write example: the read whose input type the first value is answers a row with each named field of the want, or with no names, each field of the want that is not zero. ReadsNone says that no row answers it, or that the read reports not found: the example removed the item. The integration test runs each one after the example, so a write that reports changed but does nothing fails. dsl behavior validate checks that a read takes the input, that the want is its row type, and that each name is a field of it.",
			When: "On each write example that runs on the live host. Name a field to compare its zero value, such as managed for false after a delete. A list matches a list that has each of its values, as an interface's addresses also have its link-local address.",
		},
		{
			Kind: KindExample,
			Name: `NoReadBack("why")`,
			Does: "Says why no read shows what a write example changed. dsl behavior validate takes it in place of a Reads.",
			When: "Only when the item that the example acts on is not on the live host, or no read of the behavior names it.",
		},
		{
			Kind: KindExample,
			Name: `NotLive("why")`,
			Does: "Keeps an example or a refusal off the live host of the integration test, which skips it and says why. The provider tests still run it on the fake host.",
			When: "Only when a real host cannot be given the example's state through the behavior's own methods, such as the process that a signal stops, or when a real host differs from the fake one, such as a group nobody that Fedora has. Test it in the lab by hand, and say how in the definition.",
		},
		{
			Kind: KindExample,
			Name: `Live("field", fact)`,
			Does: "On the live host of the integration test, puts the target's value of fact in the input's field, by its JSON name, in place of the example's value. The provider tests keep the example's value. FactInterface is the target's primary interface, FactAdminGroup root, FactUser root, FactPID 1, FactSSHService ssh on the Debian family or else sshd, and FactSSHUnit that service with .service.",
			When: "For a read example whose item the fake host has but a real host names differently, such as eth0. A unit gate checks that the field exists and is a string or an int.",
		},
		{
			Kind: KindExample,
			Name: `Links("path", "target")`,
			Does: "Puts a symbolic link to target on the fake host before the call.",
			When: "When the call reads a link, such as /etc/localtime for the timezone.",
		},
		{
			Kind: KindExample,
			Name: `Wrote("path", "content")`,
			Does: "Says that the call leaves the file with that content.",
			When: "For each file that the call writes.",
		},
		{
			Kind: KindExample,
			Name: `MadeDir("path", "2750")`,
			Does: "Says that the call leaves a directory at path with the mode, in octal with four digits: its permission bits and its setgid bit.",
			When: "For each directory that the call makes, or whose mode it changes.",
		},
		{
			Kind: KindExample,
			Name: `Removed("path")`,
			Does: "Says that the call removes the file.",
			When: "For each file that the call removes.",
		},
		{
			Kind: KindExample,
			Name: `Ran("program", args...)`,
			Does: "Says that the call runs the command.",
			When: "For each command that the call runs to make a change.",
		},

		{
			Kind: KindCall,
			Name: "atomicfile.Write(ctx, h.FS, path, content, mode)",
			Does: "Writes the file atomically, in a file.write span. atomicfile.Remove and atomicfile.Chmod make file.remove and file.chmod spans.",
			When: "In a required behavior that writes files, such as managedfile. Any other behavior that manages a file requires managedfile instead. A change through h.FS fails the tests.",
		},
		{
			Kind: KindCall,
			Name: "Render(text, TemplateData{Facts, Vars, Hostname})",
			Does: "Renders a template with the facts of the agent, the vars of the request and the hostname. A key that the data does not have is an error.",
			When: "In the provider of a method with a template input. The input is checked at the API already.",
		},
		{
			Kind: KindCall,
			Name: "Settings[T](Behavior)",
			Does: "Returns the settings of the behavior, or the defaults.",
			When: "In a builder or a method that reads a setting.",
		},
		{
			Kind: KindCall,
			Name: rule.RegisterName,
			Does: rule.RegisterDoes,
			When: rule.RegisterWhen,
		},

		{
			Kind: KindCompose,
			Name: "Chains",
			Does: "A behavior that requires others calls them on the same host, in the same job: dns calls netconfig, and netconfig calls managedfile. osapi dsl chain spec get has how to build one, its rules and the behaviors in this binary that others require; osapi dsl chain get shows what each call sends and gets.",
			When: "Before a provider does generic work itself, such as writing a file that osapi manages.",
		},

		{
			Kind: KindError,
			Name: "behavior.ErrNotFound",
			Does: "The item that the request names is not on the host: a service, a package, a key, or an object of a deploy. On one host the API answers 404, on any method; on a broadcast the row of the host is failed with the message. The tests run each update that has a Key again, with the key changed to name an item that the fake host does not have: it must return ErrNotFound and change nothing.",
			When: "Wrap it with what was missing: fmt.Errorf(\"service %q: %w\", name, behavior.ErrNotFound). An update, a delete or an action on an item that osapi does not have is not found; a delete of it is changed: false instead.",
		},
		{
			Kind: KindError,
			Name: "behavior.ErrNotManaged",
			Does: "The item is on the host, but osapi did not deploy it, so osapi does not change it, such as a file with no record in managedfile. The API answers 409.",
			When: "Before a write over an item that something else owns. Ask managedfile, not the path: the agent's own unit is osapi-agent.service.",
		},
		{
			Kind: KindError,
			Name: "behavior.ErrNotInstalled",
			Does: "A program that the method needs is not on the host. The API answers 409.",
			When: "When a method needs a program that the platform does not always have, and Runs or RunsIfPresent does not say it.",
		},
		{
			Kind: KindError,
			Name: "behavior.ErrInvalid",
			Does: "The host refuses the input, which the validate tags cannot see, such as a path that is a directory where the method reads a file. On one host the API answers 400; on a broadcast the row of the host is failed with the message.",
			When: "Wrap it with what is wrong: fmt.Errorf(\"%s: a directory, not a file: %w\", path, behavior.ErrInvalid). Use a validate tag when the input alone tells it.",
		},
		{
			Kind: KindError,
			Name: "behavior.ErrUnsupported",
			Does: "The method does not apply to this host: its platform, or a container. The row of the host is skipped, not failed.",
			When: "From a builder, for a platform or a host that it cannot manage, or from a method that does not apply. Use .On or a reader builder first, so the definition says it.",
		},
		{
			Kind: KindExample,
			Name: "A write example on a live host",
			Does: "CI runs each write example as root on a throwaway Linux runner, with OSAPI_INTEGRATION_WRITE_BEHAVIORS=1, and the lab can run it too. Each example starts with its item deleted, runs the calls of After, then must report its changed, and changed: false when it runs again. The test uploads each object of Stored first, and runs an .Always() method once. Prints, PrintsAfter and Exists only answer the fake host.",
			When: "For each write example: give the state that it starts from with After, which a real host can run, such as After(StartInput{...}) before a stop, and make the content real, such as a unit file whose ExecStart exists. Run it against the lab with go test -tags integration before you push.",
		},
		{
			Kind: KindTag,
			Name: `json:"name"`,
			Does: "The name of the field in the request, the flag, the column and --json. A field with no json name fails the input or output rule, because the CLI and the tables cannot show it. An optional field of a write's body, validate:\"omitempty,...\", is json:\"name,omitempty\" too, or the client sends \"\" for it (the optional rule). No input field is named hostname, target or no_wait: every request has those.",
			When: "On each field.",
		},
		{
			Kind: KindTag,
			Name: rule.TagName,
			Does: rule.TagDoes + " In a behavior, the agent and behavior.Call check the same rules before each method runs, so an internal behavior's rules hold too; the author writes no check.",
			When: rule.TagWhen,
		},
		{
			Kind: KindTag,
			Name: `default:"..."`,
			Does: "Not on a behavior input: the spec and the flag would show the default, but the server does not apply it, so a caller of the API gets the zero value. The input rule fails it.",
			When: "Never on a behavior input. The provider treats the empty value as the default, and the doc says what it is.",
		},
		{
			Kind: KindTag,
			Name: `doc:"..."`,
			Does: "The description in the spec, the flag help and the docs pages. The input rule fails an input field with none.",
			When: "On each field.",
		},
		{
			Kind: KindTag,
			Name: `render:"..."`,
			Does: `How an output column shows: "-" hides it; bytes, age, time, duration, duration=ms, status or short=N. The output rule fails a value the output does not know; the CLI owns the list.`,
			When: "On an output field that a table must show differently.",
		},
		{
			Kind: KindTag,
			Name: `telemetry:"attr"`,
			Does: "Records the input field on the span of the method. The field that .Key names is recorded without it.",
			When: "On the field that names the item, when the method has no key, and on other fields a trace must show.",
		},
		{
			Kind: KindTag,
			Name: `audit:"digest"`,
			Does: "Keeps only the length and the SHA-256 of the input field in the records of the controller: the audit entry of the request and the answer of job get and job list. A field that is not a string has one SHA-256 of its JSON, so a list has one SHA-256 for all of its items. The tag rule fails another value, and a field that is also telemetry:\"attr\".",
			When: "On an input that can hold a secret and that the method must keep whole, such as the arguments of command exec. Use secret.Value for a value that is only a secret.",
		},
		{
			Kind: KindTag,
			Name: `form:"text"`,
			Does: "Marks a string input as text of several lines, such as the content of a file: the form of the UI takes it in a text area, which keeps its line breaks. The tag rule fails another value, and the tag on a field that is not a string.",
			When: "On an input that holds a whole file or a document.",
		},
		{
			Kind: KindTag,
			Name: `validate:"template=vars"`,
			Does: "The rule of a string input that holds a Go template, whose .Vars are in the input field vars, a map[string]string. The rule refuses a template that does not parse, that reads a field other than .Fact, .Vars and .Hostname, reads a .Fact key that is not a fact key of the binary, reads a field that the type of a fact does not have, or reads a var the request does not give, on the field, before a job is queued. When the input has content_type, the rule checks the field only when it is template, as the content of file update. Each such method gets a generated 400 test, from its first example that gives the template. The file upload of the object store has the rule with no vars, since a deploy gives them later.",
			When: "On an input that holds a template, such as the content of a file. Render it with Render.",
		},
		{
			Kind: KindTag,
			Name: "secret.Value",
			Does: "Not a tag: the type of an input field that holds a secret, from internal/secret; map[string]secret.Value is a map of them, such as the env of a container. It is a reference, secret://<vault>/<key>, or the value. Redacted from the audit log by name, but a reference stays; a string of format password, writeOnly and x-osapi-secret in the spec, with a description that says what it takes; never recorded on a span; its reference or [redacted] in a chain record. Its flag takes a reference, or - to read the value from standard input, and refuses a value; an example with a value shows -. The provider reads it with Reveal. The route resolves a reference from its vault, after the limits of use: secret:use, and the targets of the vault. The job client seals the value for the target agents, and the dispatch of the agent opens it. The secret rule refuses one with telemetry:\"attr\", one that is the key, and one in a read, which goes in the query. A chain gives a secret only to a secret.Value of the behavior it calls: the tests of the examples check it.",
			When: "On each input that holds a password, a key or a token. Not a string: a string whose name is on the audit denylist fails TestSecretsAreTyped.",
		},
		{
			Kind: KindTag,
			Name: `before:"set"`,
			Does: "The method's .Before step sets the field. It is not in the request, the command or the UI: the caller does not send it.",
			When: "On the field that the step fills, such as password_hash.",
		},
		{
			Kind: KindTag,
			Name: `mapstructure:"name"`,
			Does: "The config key of a settings field.",
			When: "On each field of the struct given to Config.",
		},

		{
			Kind: KindTemplate,
			Name: ".Vars.<name>",
			Does: "A value from the vars of the request. The API refuses a template that reads a var that the request does not give.",
			When: "For a value that the caller gives with each call.",
		},
		{
			Kind: KindTemplate,
			Name: ".Hostname",
			Does: "The hostname of the agent that renders the template.",
			When: "For a value that names the host.",
		},
		{
			Kind: KindTemplate,
			Name: `.Fact "<key>"`,
			Does: "A fact of the agent that renders the template, by the key of its @fact. reference, with the Go type of the key: .Fact \"cpu.count\" is an int, and range .Fact \"interfaces\" reads each interface with its fields, such as .Name. A key of a gohai extension, such as .Fact \"acme.raid.disks\", has the type of its fact. A template reads a field by its Go name, such as .IPv4, which osapi client agent facts list shows beside its JSON name, ipv4. The API refuses a key that is not a fact key of the binary, and a field that the type does not have. A template reads a list or an object only with .Fact: an @fact.<key> reference takes a key of one value.",
			When: "For a fact that differs from host to host, with the key of osapi client agent facts list.",
		},
		{
			Kind: KindTag,
			Name: "@fact.<key>",
			Does: "A reference in a string input, which the agent resolves to the text of the fact before the job runs. It takes only a scalar key, one value: a string, a number or a bool, such as @fact.interface.primary. The validators that take one are ip_or_fact, interface_name and alphanum_or_fact, for a value that is all a reference, and fact_refs, for text with references in it, such as the arguments and the command line of command. Each refuses a key that is not a fact key, and a list or an object, before a job is queued; in a template, the refusal points to .Fact. In a string with no such validator, the agent refuses one when it resolves it.",
			When: "On a string input whose value differs from host to host, such as an interface or an address: give the field one of these validators.",
		},
		{
			Kind: KindGenerated,
			Name: "internal/behaviors/<name>/gen/",
			Does: "The routes, handlers, commands, spec and tests of the behavior, from go generate ./internal/behaviors/all.",
			When: generatedHint,
		},
		{
			Kind: KindGenerated,
			Name: "internal/behaviors/<name>/mocks/",
			Does: "The double of the provider, from go generate ./internal/behaviors/<name>/mocks.",
			When: "Run it again after provider.go changes.",
		},
		{
			Kind: KindGenerated,
			Name: "docs/docs/sidebar/reference/behaviors/<area>/<name>/",
			Does: "The docs page of the behavior, in the folder of its area, or of internal for an internal behavior: the output of osapi dsl behavior get and osapi dsl behavior method get, as markdown, from just cli-docs-generate (osapi dsl docs generate).",
			When: "Change the definition, then run just cli-docs-generate. A page that shows the wrong thing is fixed in the definition, or in the get command that shows it.",
		},
		{
			Kind: KindGenerated,
			Name: "docs/docs/sidebar/usage/cli/",
			Does: "The CLI pages, from just cli-docs-generate. The help of a behavior command comes from .Describe, .Explain, .Example and .Fails.",
			When: generatedHint,
		},
		{
			Kind: KindGenerated,
			Name: "internal/controller/api/gen/, pkg/sdk/client/*.gen.go, ui/src/sdk/gen/, docs/docs/gen/",
			Does: "The full spec, the SDK, the UI client and the API pages, from just generate.",
			When: generatedHint,
		},
		{
			Kind: guide.KindNotYet,
			Name: "Streaming and uploads",
			Does: "A method that streams its output, or that takes a file in its request. A behavior reads an object that osapi client file upload stored, with the object behavior.",
			When: guide.StopWhen,
		},
		{
			Kind: guide.KindNotYet,
			Name: "Verify and vaults of an extension",
			Does: "osapi dsl behavior verify for a behavior of an extension, and a vault type that an extension adds. An extension builds its behavior in a module of its own, on pkg/sdk/extension, with osapi extension generate and osapi xbuild, and verify runs only the built-in behaviors.",
			When: "Stop, and tell the person what is missing. osapi-io/osapi#1064 has the design.",
		},
	},
}

// CurrentSpec is Spec, with each fact key of the binary added to the term
// of .Fact. Thus the list agrees with the binary.
func CurrentSpec() guide.Spec {
	spec := guide.Spec{
		Kinds: append([]guide.Kind(nil), Spec.Kinds...),
		Terms: append([]guide.Term(nil), Spec.Terms...),
	}
	for i, t := range spec.Terms {
		if t.Name == `.Fact "<key>"` {
			spec.Terms[i].Does += " " + extensionKeysText()
		}
	}

	return spec
}

// extensionKeysFn is facts.ExtensionKeys, which a test replaces.
var extensionKeysFn = facts.ExtensionKeys

// extensionKeysText is each fact key of the binary with its type and its
// description: the built-in keys, then each key of the gohai extensions, as
// sentences of the spec.
func extensionKeysText() string {
	builtIn := facts.BuiltInKeys()
	parts := make([]string, 0, len(builtIn))
	for _, k := range builtIn {
		parts = append(parts, k.Key+" ("+k.Type.String()+"): "+k.Description+"."+fieldsText(k.Type))
	}
	text := "The built-in keys: " + strings.Join(parts, " ")
	keys, err := extensionKeysFn()
	if err != nil {
		return text + " The keys of the gohai extensions failed: " + err.Error() + "."
	}
	if len(keys) == 0 {
		return text + " This binary has no gohai extension."
	}
	parts = make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k.Key+" ("+k.Type.String()+"): "+k.Description+fieldsText(k.Type))
	}

	return text + " The keys of the gohai extensions: " + strings.Join(parts, " ")
}

// fieldsText is the fields of a list or an object fact of type t, each by
// its JSON name with the name that a template reads, as a sentence of the
// spec, or "" for a fact of one value.
func fieldsText(
	t reflect.Type,
) string {
	fields := facts.Fields(t)
	if len(fields) == 0 {
		return ""
	}
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		parts = append(parts, f.Name+" ."+f.Template)
	}

	return " Its fields in a template: " + strings.Join(parts, ", ") + "."
}
