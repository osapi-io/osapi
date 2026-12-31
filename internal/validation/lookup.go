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

package validation

import (
	"context"
	"errors"
	"sync"

	"github.com/go-playground/validator/v10"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// The rules that the controller, or a local command, checks with a lookup,
// each the tag of a field.
const (
	// RuleInstallObject is the rule of the object that install update copies:
	// it is osapi for each host of the target.
	RuleInstallObject = "install_object"
	// RuleIdleComponents is the rule of the components that install delete
	// removes: no host of the target runs NATS or a controller of them now.
	RuleIdleComponents = "idle_components"
	// RuleScheduleCommand is the rule of the object of a schedule: a raw one is
	// one command that systemd can run.
	RuleScheduleCommand = "schedule_command"
	// RuleRetryJob is the rule of the job of a retry: on its ID, the job has
	// operation data; on its target, the rules of its method take its stored
	// input for that target.
	RuleRetryJob = "retry_job"
	// RuleClusterSpec is the rule of the file of a Cluster spec: it is a spec
	// that breaks no rule of the spec.
	RuleClusterSpec = "cluster_spec"
	// RuleClusterServers is the rule of the hosts of a Cluster spec: NATS and
	// the controller stay on their machines.
	RuleClusterServers = "cluster_servers"
	// RuleHasExtension is the rule has_extension=<name> of the target of a
	// method of an extension: each host of the target has the extension at
	// the module version of the controller, which sends the job.
	RuleHasExtension = "has_extension"
	// RuleTemplate is the rule template=<vars> of a field that holds a
	// template: it parses, and it reads only the data that a host gives it
	// and the vars that the field <vars> has.
	RuleTemplate = "template"
	// RuleJetStreamNewKey is the rule of the file of a new JetStream key, which
	// osapi pki key rotate checks on the host of the embedded NATS server: a
	// new key, a store that can take it, and a unit of NATS that runs.
	RuleJetStreamNewKey = "jetstream_new_key"
	// RuleHandLabels is the rule of the labels that a person sets on an
	// agent: none is a key that the stored Cluster spec declares for the host
	// of the agent, which the cluster file owns.
	RuleHandLabels = "hand_labels"
	// RuleSeparateApprover is the rule of the ID of an approval of an
	// extension, with controller.extensions.separate_approver: the subject of
	// the token is not the subject that asked for the signature of the build.
	RuleSeparateApprover = "separate_approver"
)

// ErrUnread is a value that was not checked, because the controller could not
// read what a rule checks it against: the same input can pass later.
var ErrUnread = errors.New("the input was not checked")

// Lookup says why the hosts that target names cannot take the value of fl, or
// nothing when they can. An empty target is a host that the input does not
// name.
type Lookup func(ctx context.Context, target string, fl validator.FieldLevel) (string, error)

// lookups are the lookups that RegisterLookup set, by their tags.
var lookups sync.Map

// unread is the refusal of a value whose lookup failed, by its tag.
var unread = map[string]string{
	tagFreeHostname: "the controller could not read the names of the admitted machines: try again",
	tagOneHost:      "the controller could not count the hosts of the target: try again",
	RuleInstallObject: "the controller could not read the object, or the agents of the target: " +
		"try again",
	RuleIdleComponents: "the controller could not read which components run, or the agents of " +
		"the target: try again",
	RuleScheduleCommand: "the controller could not read the object: try again",
	RuleRetryJob:        "the controller could not read the job: try again",
	RuleClusterSpec:     "the controller could not read the spec: try again",
	RuleTemplate:        "the controller could not read the template: try again",
	RuleHasExtension:    "the controller could not read the agents of the target: try again",
	RuleClusterServers: "the controller could not read the machines of NATS and of the " +
		"controller, or the spec that it has: try again",
	RuleJetStreamNewKey: "osapi could not read the key, the store or the unit of NATS: try again",
	RuleHandLabels:      "the controller could not read the agent or the Cluster spec: try again",
	RuleSeparateApprover: "the controller could not read the approval list of the extensions: " +
		"try again",
	// The check of a job to _any refuses under the tag of its rule.
	tagValidTarget: "the controller could not read the agents: try again",
}

// tagValidTarget is the rule of a target of a job.
const tagValidTarget = "valid_target"

// RegisterLookup sets the lookup of the rule tag. The controller calls it when
// it has what the lookup reads, and a package whose type this package cannot
// import, such as clusterspec, calls it at its start. With nil, as in the
// agent and in a local command, the rule passes.
func RegisterLookup(
	tag string,
	lookup Lookup,
) {
	if lookup == nil {
		lookups.Delete(tag)

		return
	}
	lookups.Store(tag, lookup)
}

// lookedUp checks the field with the lookup of its tag. It passes with none,
// as in the agent.
func lookedUp(
	ctx context.Context,
	fl validator.FieldLevel,
) bool {
	lookup, ok := lookups.Load(fl.GetTag())
	if !ok {
		return true
	}

	return lookUp(ctx, fl, "validate."+fl.GetTag(), lookup.(Lookup))
}

// refusals are the reasons of the refusals of one check, by the tag of each
// rule. The hint of a rule gets only the field, and the reason depends on the
// target too.
type refusals struct {
	reasons map[string]string
	// unread is whether a lookup failed.
	unread bool
}

type refusalKey struct{}

// withRefusals is ctx with a place for the reasons of the refusals.
func withRefusals(
	ctx context.Context,
) (context.Context, *refusals) {
	r := &refusals{reasons: map[string]string{}}

	return context.WithValue(ctx, refusalKey{}, r), r
}

// WithRefusals is ctx with a place for the reasons of the refusals of the
// lookups, which Hint reads. Struct and Check make it. A caller of Instance
// makes it before a check.
func WithRefusals(
	ctx context.Context,
) context.Context {
	ctx, _ = withRefusals(ctx)

	return ctx
}

// refusalHint is the reason that lookUp put in ctx for the rule of fe, or
// nothing.
func refusalHint(
	ctx context.Context,
	fe validator.FieldError,
) string {
	if r, ok := ctx.Value(refusalKey{}).(*refusals); ok {
		return r.reasons[fe.Tag()]
	}

	return ""
}

// lookUp reports whether lookup refuses nothing for the target of the request
// of fl, in the span name. What cannot be read is a refusal, so that no host
// takes a value that was not checked.
func lookUp(
	ctx context.Context,
	fl validator.FieldLevel,
	name string,
	lookup Lookup,
) bool {
	target := targetOf(ctx, fl.Top())
	ctx, span := opspan.Tracer(ctx, tracerName).
		Start(ctx, name, trace.WithAttributes(attribute.String("osapi.target", target)))
	defer span.End()
	refusal, err := lookup(ctx, target, fl)
	failed := opspan.Status(span, err) != nil
	if failed {
		refusal = unread[fl.GetTag()]
	}
	if r, ok := ctx.Value(refusalKey{}).(*refusals); ok {
		// A rule on two fields keeps the reason of the field that it refuses.
		if refusal != "" {
			r.reasons[fl.GetTag()] = refusal
		}
		r.unread = r.unread || failed
	}

	return refusal == ""
}
