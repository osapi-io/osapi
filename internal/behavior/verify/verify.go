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

// Package verify runs the reads and the write examples of a behavior on a
// live host, with the commands of osapi's CLI, as a person runs them. It
// reports each one that failed, or that the agent's policy recorded, with
// the declaration that its evidence points to. osapi dsl behavior verify
// and the integration suite run it, so the two give the same report.
package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/command"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Run runs one command of osapi's CLI: its words after the binary, such as
// client node sysctl get, with stdin as its standard input. It returns the
// standard output, the standard error and the exit code of the command.
type Run func(
	ctx context.Context,
	stdin string,
	args ...string,
) (stdout string, stderr string, code int)

// Binary is the Run of the osapi binary at path, with flags before the
// words of each command, such as the -f of a config file. Each command has
// the span behavior.verify.command, which has the error status when the
// command exits with a code that is not 0. A command that does not start,
// such as a binary that is not there, is exit -1 with the error on its
// standard error.
func Binary(
	path string,
	flags ...string,
) Run {
	return func(ctx context.Context, stdin string, args ...string) (string, string, int) {
		ctx, span := opspan.Tracer(ctx, "osapi-cli").Start(ctx, "behavior.verify.command",
			trace.WithAttributes(
				attribute.String("osapi.command", words(args)),
			),
		)
		defer span.End()
		cmd := exec.CommandContext(ctx, path, append(append([]string{}, flags...), args...)...)
		cmd.Stdin = strings.NewReader(stdin)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		var exitErr *exec.ExitError
		code := 0
		switch {
		case errors.As(err, &exitErr):
			code = exitErr.ExitCode()
		case err != nil:
			code = -1
			stderr.WriteString(err.Error())
		}
		span.SetAttributes(attribute.Int("osapi.exit_code", code))
		_ = opspan.Status(span, err)

		return stdout.String(), stderr.String(), code
	}
}

// words are the words of a command line before its first flag, such as
// client node sysctl update: the flags can carry the values of an input.
func words(
	args []string,
) string {
	for i, a := range args {
		if strings.HasPrefix(a, "-") {
			return strings.Join(args[:i], " ")
		}
	}

	return strings.Join(args, " ")
}

// Call is a command line and what it reads from standard input.
type Call struct {
	Args  []string
	Stdin string
}

// String is the command line.
func (c Call) String() string {
	return strings.Join(c.Args, " ")
}

// CommandLine is the generated command line of m of b, with the flags of
// input, against target, with --json: the command of the docs pages without
// the name of the binary. A secret of input with a value is the flag -, and
// the value is the standard input of the call.
func CommandLine(
	b *behavior.Behavior,
	m *behavior.Method,
	target string,
	input any,
) Call {
	args := append(strings.Fields(b.Command(m))[1:], "--target", target, "--json")

	return Call{Args: append(args, command.Args(input)...), Stdin: command.Stdin(input)}
}

// Runner runs the reads and the write examples of behaviors against one
// target, with the commands of osapi's CLI.
type Runner struct {
	// Run runs each command.
	Run Run
	// Target is the --target of each command: a hostname, a machine ID or
	// _any.
	Target string
	// Platform is the platform of the target, as gohai's family.Detect
	// names it.
	Platform behavior.PlatformName
	// Prefix starts the name of each object that an example stores, and of
	// each host that an example of hostname names. The runs on the targets
	// of one controller share its Object Store, and the controller gives no
	// work to a host that takes the name of another.
	Prefix string
	// Writes is true when the run changes the target: it runs the write
	// examples, and the reads whose example makes its item with a write.
	Writes bool
	// Dir is the directory of the files that an upload of an object reads,
	// or "" for the directory of temporary files.
	Dir string
	// Wait is the most time that a run waits for the result of a job or a
	// read back, or 0 for the time of each.
	Wait time.Duration
}

// wait is r.Wait, or d when r.Wait is 0.
func (r Runner) wait(
	d time.Duration,
) time.Duration {
	if r.Wait > 0 {
		return r.Wait
	}

	return d
}

// cleanupTimeout is the most time that one part of the cleanup of an
// example runs.
const cleanupTimeout = 5 * time.Minute

// cleanup is ctx without its cancel, and with cleanupTimeout: the commands
// that put the target back run also after an interrupt, so that the host
// does not keep what an example made.
func cleanup(
	ctx context.Context,
) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
}

// pause is the time between two reads of a result that can lag.
func (r Runner) pause() {
	time.Sleep(min(time.Second, r.wait(time.Second)))
}

// Reads are the reads of b that name no item and need no input, which
// each host can answer.
func Reads(
	b *behavior.Behavior,
) []*behavior.Method {
	return methods(b, func(m *behavior.Method) bool {
		return m.Verb == types.VerbRead && len(m.PathKeys()) == 0 && !needsInput(m)
	})
}

// KeyedReads are the reads of b that name an item, such as a service's
// get, or that need an input: their examples give it.
func KeyedReads(
	b *behavior.Behavior,
) []*behavior.Method {
	return methods(b, func(m *behavior.Method) bool {
		return m.Verb == types.VerbRead && (len(m.PathKeys()) > 0 || needsInput(m))
	})
}

// Writes are the writes of b that do not take the host down, such as a
// reboot does.
func Writes(
	b *behavior.Behavior,
) []*behavior.Method {
	return methods(b, func(m *behavior.Method) bool {
		return m.Verb == types.VerbWrite && !m.Disruptive
	})
}

// methods are the methods of b that keep keeps, when b has commands.
func methods(
	b *behavior.Behavior,
	keep func(m *behavior.Method) bool,
) []*behavior.Method {
	if !b.CLI {
		return nil
	}
	var out []*behavior.Method
	for _, m := range b.Methods {
		if keep(m) {
			out = append(out, m)
		}
	}

	return out
}

// needsInput reports whether a read has a required field, such as the path
// of a file's status: no input names it on every host, and its examples
// give one.
func needsInput(
	m *behavior.Method,
) bool {
	if m.In == nil {
		return false
	}
	for i := range m.In.NumField() {
		if strings.Contains(m.In.Field(i).Tag.Get("validate"), "required") {
			return true
		}
	}

	return false
}

// Behavior runs the reads of b, the examples of its keyed reads and, with
// Writes, its write examples, each method that runs on the platform of the
// target. It is the run of osapi dsl behavior verify. After ctx ends, such
// as for an interrupt, it starts no new read or example.
func (r Runner) Behavior(
	ctx context.Context,
	b *behavior.Behavior,
) []*Finding {
	var out []*Finding
	for _, m := range Reads(b) {
		if ctx.Err() != nil {
			return out
		}
		out = append(out, r.Read(ctx, b, m))
	}
	for _, m := range KeyedReads(b) {
		for _, ex := range r.served(b, m) {
			if ctx.Err() != nil {
				return out
			}
			out = append(out, r.KeyedRead(ctx, b, m, ex))
		}
	}
	if !r.Writes {
		return out
	}
	for _, m := range Writes(b) {
		for _, ex := range r.served(b, m) {
			if ctx.Err() != nil {
				return out
			}
			out = append(out, r.Example(ctx, b, m, ex))
		}
	}

	return out
}

// served is the examples of m when m runs on the platform of the target,
// or none.
func (r Runner) served(
	b *behavior.Behavior,
	m *behavior.Method,
) []behavior.Example {
	if !b.RunsOnHost(m, r.Platform) {
		return nil
	}

	return m.Examples
}

// Read runs a read of b that names no item.
func (r Runner) Read(
	ctx context.Context,
	b *behavior.Behavior,
	m *behavior.Method,
) *Finding {
	f := start(b.Name + " " + m.Name)
	defer f.end()
	r.rows(ctx, f, CommandLine(b, m, r.Target, nil))

	return f
}

// KeyedRead runs ex, an example of a read of b that names an item. An
// example that makes its item with a call of the behavior runs that call
// first, with Writes, and removes the item after.
func (r Runner) KeyedRead(
	ctx context.Context,
	b *behavior.Behavior,
	m *behavior.Method,
	ex behavior.Example,
) *Finding {
	ex = r.ownObjects(ex)
	f := start(b.Name + " " + m.Name + " " + ex.Doc)
	defer f.end()
	if f.Skipped = r.skip(b, ex); f.Skipped != "" {
		return f
	}
	calls := givenCalls(ex)
	for _, g := range calls {
		on, before := MethodFor(b, g.Input)
		if before == nil {
			f.fail("no method of %s takes %T", b.Name, g.Input)

			return f
		}
		if !on.RunsOnHost(before, r.Platform) {
			f.Skipped = fmt.Sprintf("makes its item with %s %s, which does not run on %s: %s",
				on.Name, before.Name, r.Platform, before.LimitReason)

			return f
		}
	}
	if len(calls) > 0 {
		if !r.Writes {
			f.Skipped = "makes its item with a write, and the run has no writes"

			return f
		}
		defer r.restore(ctx, f, b)()
		defer r.remove(ctx, f, MadeBy(b, ex))
		if !r.store(ctx, f, ex.Given) || !r.call(ctx, f, b, calls) {
			return f
		}
	}
	input, err := r.liveInput(ctx, ex)
	if err != nil {
		f.fail("%v", err)

		return f
	}
	r.rows(ctx, f, CommandLine(b, m, r.Target, input))

	return f
}

// Example runs ex, a write example of m of b: after the calls and the
// objects that it is Given, it must report the changed of its output, and
// run again it must report changed: false, with no failed step in its job.
// Then each read back of ex must answer its want. The items and the objects
// of ex go again after it, also when it fails or ctx ends, and a behavior
// with no delete gets its item back. Thus the target is as the run found
// it.
func (r Runner) Example(
	ctx context.Context,
	b *behavior.Behavior,
	m *behavior.Method,
	ex behavior.Example,
) *Finding {
	ex = r.ownObjects(ex)
	if b.Name == "hostname" {
		ex = r.ownNames(ex)
	}
	f := start(b.Name + " " + m.Name + " " + ex.Doc)
	defer f.end()
	if f.Skipped = r.skip(b, ex); f.Skipped != "" {
		return f
	}
	defer r.restore(ctx, f, b)()
	r.reset(ctx, f, b, ex.Input)
	f.Made = MadeBy(b, ex)
	defer r.remove(ctx, f, f.Made)
	if !r.store(ctx, f, ex.Given) || !r.call(ctx, f, b, givenCalls(ex)) {
		return f
	}

	want, _ := behavior.Changed(ex.Output)
	ran := false
	defer func() {
		if ran {
			r.readBack(ctx, f, b, ex)
		}
	}()
	c := CommandLine(b, m, r.Target, ex.Input)
	rows, out, ok := r.rows(ctx, f, c)
	if !ok {
		return f
	}
	f.Rows = rows
	r.steps(ctx, f, out)
	for _, row := range rows {
		ran = ran || row["status"] == "ok"
		if row["status"] == "ok" && row["changed"] != want {
			f.fail("%s: changed is %v, and the example gives %v", c, row["changed"], want)
		}
	}
	if m.AlwaysChanges {
		return f
	}
	rows, out, ok = r.rows(ctx, f, c)
	if !ok {
		return f
	}
	r.steps(ctx, f, out)
	for _, row := range rows {
		if row["status"] == "ok" && row["changed"] != false {
			f.fail("%s: run again, changed is %v, not false", c, row["changed"])
		}
	}

	return f
}

// skip is why ex does not run on the target, or "".
func (r Runner) skip(
	b *behavior.Behavior,
	ex behavior.Example,
) string {
	switch {
	case ex.NotLive != "":
		return "runs on the fake host only: " + ex.NotLive
	case !b.ExampleRunsOn(ex, r.Platform):
		// An example of another platform sets up a host that this one is
		// not (osapi-io/osapi#1545).
		return fmt.Sprintf("an example of %v, and the target is %s", ex.Platforms, r.Platform)
	}

	return ""
}

// givenCalls are the calls that ex runs before it, with behavior.After.
func givenCalls(
	ex behavior.Example,
) []behavior.Given {
	var calls []behavior.Given
	for _, g := range ex.Given {
		if g.Kind == behavior.GivenCall {
			calls = append(calls, g)
		}
	}

	return calls
}

// call runs each of calls, a call of b or of its parent, and reports
// whether each ran.
func (r Runner) call(
	ctx context.Context,
	f *Finding,
	b *behavior.Behavior,
	calls []behavior.Given,
) bool {
	for _, g := range calls {
		on, before := MethodFor(b, g.Input)
		if before == nil {
			f.fail("no method of %s takes %T", b.Name, g.Input)

			return false
		}
		if _, _, ok := r.rows(ctx, f, CommandLine(on, before, r.Target, g.Input)); !ok {
			return false
		}
	}

	return true
}

// rows runs c and returns its result rows and its output, and whether it
// ran. A command that fails or prints no JSON fails f, and so does a row
// that is not ok or skipped. The error of such a row is evidence, unless the
// row is not_found: a read that finds nothing names no declaration.
func (r Runner) rows(
	ctx context.Context,
	f *Finding,
	c Call,
) ([]map[string]any, string, bool) {
	stdout, stderr, code := r.Run(ctx, c.Stdin, c.Args...)
	if code != 0 {
		f.fail("%s: exit %d: %s", c, code, strings.TrimSpace(stderr))

		return nil, stdout, false
	}
	var body struct {
		Results []map[string]any `json:"results"`
	}
	if err := parse(stdout, &body); err != nil {
		f.fail("%s: no JSON: %s", c, strings.TrimSpace(stdout))

		return nil, stdout, false
	}
	r.Confirmed(ctx, stdout, body.Results)
	for _, row := range body.Results {
		switch row["status"] {
		case "ok", "skipped":
		case "not_found":
			f.fail("%s: %v", c, row)
		default:
			f.fail("%s: %v", c, row)
			f.Evidence = append(f.Evidence,
				fmt.Sprintf("%v: %v: %v", row["hostname"], row["status"], row["error"]))
		}
	}

	return body.Results, stdout, true
}

// parse decodes the JSON of the output of a command.
func parse(
	raw string,
	v any,
) error {
	return json.Unmarshal([]byte(strings.TrimSpace(raw)), v)
}

// statusFailed is the status of a job, and of a row, that failed.
const statusFailed = "failed"

// Confirmed waits for the confirm of the controller of a write whose rows
// are pending: a netplan change is pending until the controller confirms
// it, in a few seconds. Each pending row then gets the final status of its
// job: ok when the controller confirmed it, and failed when the rescue
// rolled it back, or when the wait or ctx ends first. Thus the next call
// finds the change managed.
func (r Runner) Confirmed(
	ctx context.Context,
	stdout string,
	rows []map[string]any,
) {
	pending := false
	for _, row := range rows {
		pending = pending || row["status"] == "pending"
	}
	var body struct {
		JobID string `json:"job_id"`
	}
	if !pending || parse(stdout, &body) != nil || body.JobID == "" {
		return
	}
	final := statusFailed
	for deadline := time.Now().Add(r.wait(2 * time.Minute)); ; r.pause() {
		out, _, code := r.Run(ctx, "", "client", "job", "get", "--id", body.JobID, "--json")
		var job struct {
			Status string `json:"status"`
		}
		if code == 0 && parse(out, &job) == nil &&
			(job.Status == "completed" || job.Status == statusFailed) {
			if job.Status == "completed" {
				final = "ok"
			}

			break
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			break
		}
	}
	for _, row := range rows {
		if row["status"] == "pending" {
			row["status"] = final
			if final == "ok" {
				delete(row, "error")
			}
		}
	}
}

// steps reads the job of the output of a write, and fails f for each step
// of its chain, at each depth, that has an error. The error is evidence: a
// behavior that only logs the failure of a step still reports ok
// (osapi-io/osapi#1969).
func (r Runner) steps(
	ctx context.Context,
	f *Finding,
	stdout string,
) {
	var body struct {
		JobID string `json:"job_id"`
	}
	if parse(stdout, &body) != nil || body.JobID == "" {
		return
	}
	var job struct {
		Responses []struct {
			Hostname string       `json:"hostname"`
			Steps    []types.Step `json:"steps"`
		} `json:"responses"`
	}
	// The write answered, but the controller can write the response of the
	// agent to the job a moment after.
	for deadline := time.Now().Add(r.wait(15 * time.Second)); ; r.pause() {
		out, stderr, code := r.Run(ctx, "", "client", "job", "get", "--id", body.JobID, "--json")
		if code != 0 {
			f.fail("client job get --id %s: exit %d: %s", body.JobID, code,
				strings.TrimSpace(stderr))

			return
		}
		if err := parse(out, &job); err != nil {
			f.fail("client job get --id %s: no JSON: %s", body.JobID, strings.TrimSpace(out))

			return
		}
		if len(job.Responses) > 0 || time.Now().After(deadline) {
			break
		}
	}
	for _, resp := range job.Responses {
		for _, s := range failedSteps(resp.Hostname, resp.Steps) {
			f.fail("a step failed: %s", s)
			f.Evidence = append(f.Evidence, s)
		}
	}
}

// failedSteps are the steps, at each depth, that have an error, each as
// "web-01: netconfig update: the error".
func failedSteps(
	host string,
	steps []types.Step,
) []string {
	var out []string
	for _, st := range steps {
		if st.Error != "" {
			out = append(out, host+": "+st.Behavior+" "+st.Method+": "+st.Error)
		}
		out = append(out, failedSteps(host, st.Steps)...)
	}

	return out
}

// Agent is an agent as agent list reports it.
type Agent struct {
	Hostname         string `json:"hostname"`
	MachineID        string `json:"machine_id"`
	PrimaryInterface string `json:"primary_interface"`
	OSInfo           struct {
		Family string `json:"family"`
	} `json:"os_info"`
}

// Agents are the agents of the controller, as agent list reports them.
func (r Runner) Agents(
	ctx context.Context,
) ([]Agent, error) {
	out, stderr, code := r.Run(ctx, "", "client", "agent", "list", "--json")
	if code != 0 {
		return nil, fmt.Errorf("client agent list: exit %d: %s", code, strings.TrimSpace(stderr))
	}
	var resp struct {
		Items []Agent `json:"items"`
	}
	if err := parse(out, &resp); err != nil {
		return nil, fmt.Errorf("client agent list: no JSON: %w", err)
	}

	return resp.Items, nil
}

// Agent is the agent whose hostname or machine ID is target, or the first
// agent for _any.
func (r Runner) Agent(
	ctx context.Context,
	target string,
) (Agent, error) {
	agents, err := r.Agents(ctx)
	if err != nil {
		return Agent{}, err
	}
	for _, a := range agents {
		if target == "_any" || a.Hostname == target || a.MachineID == target {
			return a, nil
		}
	}

	return Agent{}, fmt.Errorf("no agent of the controller is %s: client agent list has "+
		"the agents", target)
}
