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

package sink

import "github.com/osapi-io/osapi/internal/guide"

// The kinds of term in Spec, in the order that a sink type is written.
const (
	KindDefinition = "definition"
	KindConfig     = "config"
	KindOpen       = "open"
	KindSend       = "send"
	KindRun        = "run"
	KindCheck      = "check"
)

// Spec is every term of the sink DSL. osapi dsl sink spec get prints it, so
// an author, or an agent, learns the DSL from the binary. A test fails on an
// exported function of the kit, pkg/sdk/extension/sink, without a term.
var Spec = guide.Spec{
	Kinds: []guide.Kind{
		{Kind: KindDefinition, Title: "Definition"},
		{Kind: KindConfig, Title: "The config block"},
		{Kind: KindOpen, Title: "The check and the open of a sink"},
		{Kind: KindSend, Title: "The send of a batch"},
		{Kind: KindRun, Title: "How the controller runs it"},
		{Kind: KindCheck, Title: "What holds a sink type to its spec"},
		guide.NotYet,
	},
	Terms: []guide.Term{
		{
			Kind: KindDefinition,
			Name: "Register(Define[Config](name, does, check, open))",
			Does: "Declares a sink type of the audit log: a receiver that the controller pushes each audit entry to. The name is what the type of a sink names. does is one sentence. Config is the struct of the config block, check gives each problem of a block, and open makes the sender of one sink. Two types with one name stop the start of osapi, with the two packages.",
			When: "One time, in the package of the type: var Sink = sink.Register(sink.Define(...)) of pkg/sdk/extension/sink. A built-in type has a name with no dot. The type of an extension is <vendor>.<name>, and osapi extension create --kind sink writes its module.",
		},
		{
			Kind: KindConfig,
			Name: "Config struct",
			Does: "Is the config block of a sink of the type, under controller.audit.sinks[].config. Each exported field has a mapstructure name, a doc tag and its validate rules. A key that the struct does not have is an error. osapi config validate and osapi cluster validate check a block with the rules, and osapi dsl sink get shows each key.",
			When: "For each setting of the receiver, such as its URL, its address or its TLS. A key that the block does not set is the zero value of its field.",
		},
		{
			Kind: KindConfig,
			Name: "secret://<vault>/<key>",
			Does: "Is the reference of a secret in a vault. A field of the config struct that holds a secret holds its reference, not its value, so the config file has no secret. Env.Secret reads the value.",
			When: "For a key, a token or a password of the receiver, such as the key of a signature or the value of a header.",
		},
		{
			Kind: KindOpen,
			Name: "check(cfg Config) error",
			Does: "Gives each problem of a config block that the struct rules cannot give, joined with errors.Join, such as a URL with a user. osapi config validate reports each one with the key of the sink. nil gives Define no check.",
			When: "For a rule across two keys, or a rule that no validate tag has.",
		},
		{
			Kind: KindOpen,
			Name: "open(cfg Config, env Env) (Sender, error)",
			Does: "Makes the sender of one sink from its config block. It does not connect: Send does. The controller calls it one time for each sink when it starts. An error stops the start, with the name of the sink.",
			When: "For each type. Parse the block here, and keep what Send needs.",
		},
		{
			Kind: KindOpen,
			Name: "Env{Name, Hostname}",
			Does: "Is what the controller gives a type when it opens a sink: Name, the name of the sink in controller.audit.sinks, and Hostname, the host of the controller.",
			When: "For a field of the receiver that names the source, such as the host of a syslog message.",
		},
		{
			Kind: KindOpen,
			Name: "Env.Secret(ctx, ref)",
			Does: "Reads the value of a reference, secret://<vault>/<key>, through the signer. It reads only a reference that the config block of the sink names, at any depth, and refuses each other reference. Thus a type cannot read the other secrets of the controller.",
			When: "In Send, for each batch, so a new value takes effect at the next batch. Put the value in no error and no log.",
		},
		{
			Kind: KindSend,
			Name: "Sender{Destination, Send}",
			Does: "Is one open sink. Destination is where the sink sends, for a person: a URL with no user and no query, or an address. It has no secret. osapi client audit sink list shows it.",
			When: "As the result of open.",
		},
		{
			Kind: KindSend,
			Name: "Send(ctx, batch []Entry) error",
			Does: "Sends one batch, oldest first, before ctx ends. nil is a batch that the receiver took. An error is a batch that the receiver did not take: the controller tries the batch again, after controller.audit.retry_min and then two times as long each time, up to controller.audit.retry_max. The entries that come after the batch join it. The status of the sink and its reconciler show the error, so it has no secret.",
			When: "For each batch. Return an error when the receiver did not take the batch.",
		},
		{
			Kind: KindSend,
			Name: "Entry{Seq, Time, Action, JSON}",
			Does: "Is one audit entry as a sink gets it: Seq, its sequence in the audit stream; Time; Action, its action or the operation ID of a request; and JSON, the entry as the stream keeps it, with seq. A receiver drops an entry that it got again by the id in JSON. A gap in Seq is an entry that the stream removed, or that the filter of the sink left out.",
			When: "In Send: send JSON as it is, so the receiver gets the whole entry.",
		},
		{
			Kind: KindRun,
			Name: "controller.audit.sinks",
			Does: "Is the list of the sinks of the controller. Each sink has a name, a type, a start, the prefixes of its actions and the config block of its type. osapi gives each sink a durable consumer of the audit stream, the retries, the backlog, a reconciler audit-sink-<name>, the spans and the metrics: a type only sends a batch. A delivery writes no audit entry.",
			When: "osapi client audit sink list shows each sink, and osapi client reconciler get --name audit-sink-<name> shows its loop.",
		},
		{
			Kind: KindCheck,
			Name: "osapi dsl sink validate",
			Does: "Checks each registered type against Checks. Its test runs it on each built-in type, and osapi extension validate runs it on the type of an extension.",
			When: "After each change to a type.",
		},
		{
			Kind: guide.KindNotYet,
			Name: "Deps of a sink type",
			Does: "A sink type that needs more than its config block and Env, such as the job client, a store, or a secret that its block does not name. The controller gives a type only Env.",
			When: guide.StopWhen,
		},
	},
}
