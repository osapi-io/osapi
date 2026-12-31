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

package reconcilers

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// List returns the status of each reconciler.
func List(
	ctx context.Context,
	d Deps,
	_ ListInput,
) (ListResponse, error) {
	if d.Reconcilers == nil {
		return ListResponse{}, endpoint.Internal("failed to read the reconcilers", errNoManager)
	}
	all, err := d.Reconcilers.List(ctx)
	if err != nil {
		return ListResponse{}, endpoint.Internal("failed to read the reconcilers", err)
	}
	items := make([]Reconciler, 0, len(all))
	counts := map[types.ReconcilerState]int{}
	sources := extensions.Sources()
	for _, st := range all {
		r := reconcilerOf(st)
		r.Source = sources[r.Name]
		counts[r.Status]++
		items = append(items, r)
	}

	return ListResponse{TotalItems: len(items), StatusCounts: counts, Items: items}, nil
}

// Get returns one reconciler, and the result of each of its keys.
func Get(
	ctx context.Context,
	d Deps,
	in NameInput,
) (Detail, error) {
	if d.Reconcilers == nil {
		return Detail{}, endpoint.Internal("failed to read the reconciler", errNoManager)
	}
	got, err := d.Reconcilers.Get(ctx, in.Name)
	if err != nil {
		return Detail{}, mapped(err, in.Name, "failed to read the reconciler")
	}
	r := reconcilerOf(got.Status)
	out := Detail{
		Name:        r.Name,
		Description: r.Description,
		Kind:        r.Kind,
		Process:     r.Process,
		Mode:        r.Mode,
		Status:      r.Status,
		Leader:      r.Leader,
		RunsOn:      r.RunsOn,
		Paused:      r.Paused,
		NoPause:     r.NoPause,
		Queue:       r.Queue,
		Keys:        r.Keys,
		Ready:       r.Ready,
		LastRun:     r.LastRun,
		LastError:   r.LastError,
		Source:      extensions.Sources()[r.Name],
		Results:     make([]KeyResult, 0, len(got.Results)),
	}
	for _, h := range got.Status.Hosts {
		hr := reconcilerOf(h)
		out.Hosts = append(out.Hosts, Host{
			Host: h.Host, Queue: hr.Queue, Keys: hr.Keys, Ready: hr.Ready, LastRun: hr.LastRun,
			LastError: hr.LastError,
		})
	}
	for _, res := range got.Results {
		out.Results = append(out.Results, keyResultOf(res))
	}
	named(ctx, d, out.Results)

	return out, nil
}

// timelineLimit is the size of a page of the timeline when the request names
// none.
const timelineLimit = 100

// Timeline returns a page of the timeline of a reconciler, newest first. A page
// does not end between two results with the same time, so it can hold more
// than the limit.
func Timeline(
	ctx context.Context,
	d Deps,
	in TimelineInput,
) (TimelineResponse, error) {
	if d.Reconcilers == nil {
		return TimelineResponse{}, endpoint.Internal("failed to read the timeline", errNoManager)
	}
	all, err := d.Reconcilers.Timeline(ctx, in.Name)
	if err != nil {
		return TimelineResponse{}, mapped(err, in.Name, "failed to read the timeline")
	}
	limit := cmp.Or(in.Limit, timelineLimit)
	after, err := strconv.ParseInt(cmp.Or(in.After, "0"), 10, 64)
	if err != nil {
		return TimelineResponse{}, endpoint.Internal("failed to read the after of the page", err)
	}
	out := TimelineResponse{Items: []KeyResult{}}
	for _, res := range all {
		at := res.Time.UnixNano()
		if after > 0 && at >= after || in.Key != "" && res.Key != in.Key ||
			in.Outcome != "" && string(res.Outcome) != string(in.Outcome) {
			continue
		}
		if n := len(out.Items); n >= limit {
			if last := out.Items[n-1].Time.UnixNano(); at != last {
				out.Next = strconv.FormatInt(last, 10)

				break
			}
		}
		out.Items = append(out.Items, keyResultOf(res))
	}
	named(ctx, d, out.Items)

	return out, nil
}

// Pause pauses a reconciler in each controller.
func Pause(
	ctx context.Context,
	d Deps,
	in NameInput,
) (struct{}, error) {
	if d.Reconcilers == nil {
		return struct{}{}, endpoint.Internal("failed to pause the reconciler", errNoManager)
	}
	if err := d.Reconcilers.Pause(ctx, in.Name, true); err != nil {
		return struct{}{}, mapped(err, in.Name, "failed to pause the reconciler")
	}

	return struct{}{}, nil
}

// Resume resumes a reconciler in each controller.
func Resume(
	ctx context.Context,
	d Deps,
	in NameInput,
) (struct{}, error) {
	if d.Reconcilers == nil {
		return struct{}{}, endpoint.Internal("failed to resume the reconciler", errNoManager)
	}
	if err := d.Reconcilers.Pause(ctx, in.Name, false); err != nil {
		return struct{}{}, mapped(err, in.Name, "failed to resume the reconciler")
	}

	return struct{}{}, nil
}

// Run puts one key, or each key, of a reconciler in its queue now.
func Run(
	ctx context.Context,
	d Deps,
	in RunInput,
) (struct{}, error) {
	if d.Reconcilers == nil {
		return struct{}{}, endpoint.Internal("failed to run the reconciler", errNoManager)
	}
	if err := d.Reconcilers.Run(ctx, in.Name, in.Body.Key); err != nil {
		return struct{}{}, mapped(err, in.Name, "failed to run the reconciler")
	}

	return struct{}{}, nil
}

// errNoManager is a controller that runs no reconcilers, such as one in a
// test.
var errNoManager = errors.New("the controller has no reconciler manager")

// mapped is err as the answer of the route: a 404 for a name that no
// reconciler has, a 400 for a control that the reconciler does not have, and a
// 500 with msg for any other error.
func mapped(
	err error,
	name string,
	msg string,
) error {
	if errors.Is(err, reconciler.ErrNoReconciler) {
		return endpoint.Errorf(ErrNotFound, "no reconciler %s", name)
	}
	if errors.Is(err, reconciler.ErrOtherProcess) || errors.Is(err, reconciler.ErrNoPause) {
		return endpoint.Errorf(ErrNoControl, "%s", err)
	}

	return endpoint.Internal(msg, err)
}

// keyResultOf is the answer of the result of one reconcile.
func keyResultOf(
	res reconciler.KeyResult,
) KeyResult {
	return KeyResult{
		Key: res.Key, Host: res.Host, Outcome: string(res.Outcome),
		Note: res.Note, Revision: int(res.Revision), Error: res.Error, Retries: res.Retries,
		Time: res.Time,
	}
}

// named gives each result its key name: the key with the hostname in place
// of the machine ID after its last dot, slash or colon, such as agents.web-01
// for agents.<machine ID>.
func named(
	ctx context.Context,
	d Deps,
	results []KeyResult,
) {
	if d.Hostnames == nil || len(results) == 0 {
		return
	}
	names := d.Hostnames(ctx)
	for i, r := range results {
		head := r.Key[:strings.LastIndexAny(r.Key, "./:")+1]
		if name, ok := names[r.Key[len(head):]]; ok {
			results[i].KeyName = head + name
		}
	}
}

// reconcilerOf is the answer of a reconciler's status.
func reconcilerOf(
	st reconciler.Status,
) Reconciler {
	out := Reconciler{
		Name:        st.Name,
		Description: st.Does,
		Kind:        st.Kind,
		Process:     string(st.Process),
		Mode:        string(st.Mode),
		Leader:      st.Leader,
		RunsOn:      runsOn(st),
		NoPause:     st.NoPause,
		Paused:      st.Paused,
		Queue:       st.Queue,
		Keys:        st.Keys,
		Ready:       st.Ready,
		LastError:   st.LastErr,
	}
	if st.Mode == reconciler.ModeEach {
		out.Leader = string(reconciler.ModeEach)
	}
	switch {
	case st.Paused:
		out.Status = types.ReconcilerPaused
	case st.LastErr != "":
		out.Status = types.ReconcilerFailing
	default:
		out.Status = types.ReconcilerHealthy
	}
	if !st.LastRun.IsZero() {
		t := st.LastRun
		out.LastRun = &t
	}

	return out
}

// processes are the words of each process that runs a reconciler.
var processes = map[reconciler.Process]string{
	reconciler.ProcessController: "controller",
	reconciler.ProcessAgent:      "agent",
	reconciler.ProcessNATS:       "NATS server",
}

// shownHosts is how many hosts runsOn names before it counts the others.
const shownHosts = 3

// runsOn is where st runs, in words: the controller that holds its lease,
// or each controller, agent or NATS server, with the first hosts by name,
// such as each agent: web-01, web-02, web-03 and 2 more.
func runsOn(
	st reconciler.Status,
) string {
	what := processes[st.Process]
	if st.Mode != reconciler.ModeEach {
		return "the " + what + " that holds the lease: " + cmp.Or(st.Leader, "none")
	}
	hosts := make([]string, 0, len(st.Hosts))
	for _, h := range st.Hosts {
		hosts = append(hosts, h.Host)
	}
	if len(hosts) == 0 {
		return "each " + what + ": none yet"
	}
	out := "each " + what + ": " + strings.Join(hosts[:min(len(hosts), shownHosts)], ", ")
	if len(hosts) > shownHosts {
		out += fmt.Sprintf(" and %d more", len(hosts)-shownHosts)
	}

	return out
}
