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

package conditions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/osapi-io/osapi/internal/controller/notify"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/job/client"
	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// recordPrefix is the prefix of the key of each record in the reconcile
// bucket.
const recordPrefix = "conditions."

// staleAfter is how long the record of a component whose heartbeat expired
// is kept. A component that comes back after it gets no "heartbeat
// resumed" notification. Thus a fleet that rebuilds its machines with new
// IDs does not keep a record of each one for ever.
const staleAfter = 24 * time.Hour

// nowFn is time.Now. Tests replace it.
var nowFn = time.Now

// Reconcile compares the registration of the component at the registry key
// with what the reconciler sent for it, sends each difference, and records
// what it sent. A notification that fails is not recorded, so the next
// reconcile sends it again. The key Tick reconciles the registry key of each
// record.
func Reconcile(
	ctx context.Context,
	d Deps,
	r reconciler.Request,
) (reconciler.Result, error) {
	if d.Notifier == nil {
		return reconciler.Result{}, nil
	}
	if r.Key == reconciler.Tick {
		return reconciler.Result{}, d.sweep(ctx)
	}

	return d.reconcile(ctx, r.Key)
}

// sweep reconciles the registry key of each record. A registry key whose
// TTL ended leaves no key and no delete marker, so the watch of a new term
// does not give it: a heartbeat that expired while no controller led is
// found here, and the record of a component that is gone is removed.
func (d Deps) sweep(
	ctx context.Context,
) error {
	keys, err := d.Store.KVKeys(ctx, d.Records, recordPrefix+">")
	if errors.Is(err, jetstream.ErrNoKeysFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("list the records: %w", err)
	}
	var errs []error
	for _, key := range keys {
		if _, err := d.reconcile(ctx, strings.TrimPrefix(key, recordPrefix)); err != nil {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

// reconcile reconciles the component at the registry key.
func (d Deps) reconcile(
	ctx context.Context,
	key string,
) (reconciler.Result, error) {
	componentType, identifier, ok := parseRegistryKey(key)
	if !ok {
		return reconciler.Result{}, nil
	}
	rec, found, err := d.read(ctx, key)
	if err != nil {
		return reconciler.Result{}, err
	}
	rep, err := d.report(ctx, key, componentType, identifier)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		if !found {
			return reconciler.Result{}, nil
		}

		return d.expired(ctx, key, componentType, rec)
	}
	if errors.Is(err, errNotSigned) {
		return reconciler.Result{}, nil
	}
	if err != nil {
		return reconciler.Result{}, fmt.Errorf("read the registration %s: %w", key, err)
	}

	return reconciler.Result{}, d.reported(ctx, key, componentType, rep, rec)
}

// errNotSigned is a registration of an agent that the admitted key of its
// machine did not sign: of a machine that is not admitted, or a record that
// the job client ignored. It sends nothing.
var errNotSigned = errors.New("the registration is not signed by the admitted key")

// report is the registration at key of the component: the name of the
// component and its conditions. The job client reads the registration of an
// agent and checks its record.
func (d Deps) report(
	ctx context.Context,
	key string,
	componentType string,
	identifier string,
) (report, error) {
	if componentType == componentAgent {
		reg, signed, err := d.Agents.AgentRegistration(ctx, key)
		if errors.Is(err, client.ErrRecordIgnored) || err == nil && !signed {
			return report{}, errNotSigned
		}
		if err != nil {
			return report{}, err
		}
		name := identifier
		if reg.Hostname != "" {
			name = reg.Hostname
		}

		return report{name: name, conditions: reg.Conditions}, nil
	}
	entry, err := d.Store.KVGet(ctx, d.Registry, key)
	if err != nil {
		return report{}, err
	}
	// A controller or a NATS server.
	var reg job.ComponentRegistration
	if err := json.Unmarshal(entry.Value(), &reg); err != nil {
		return report{name: identifier, err: err}, nil
	}

	return report{name: identifier, conditions: reg.Conditions}, nil
}

// expired sends that the heartbeat of the component at key expired, one
// time, and removes the record staleAfter later.
func (d Deps) expired(
	ctx context.Context,
	key string,
	componentType string,
	rec record,
) (reconciler.Result, error) {
	now := nowFn()
	if rec.Unreachable {
		if age := now.Sub(rec.Expired); age < staleAfter {
			return reconciler.Result{RequeueAfter: staleAfter - age}, nil
		}
		if err := d.Store.KVDelete(ctx, d.Records, recordPrefix+key); err != nil {
			return reconciler.Result{}, fmt.Errorf("remove the record of %s: %w", key, err)
		}

		return reconciler.Result{}, nil
	}
	if err := d.Notifier.Notify(ctx, notify.ConditionEvent{
		ComponentType: componentType,
		Hostname:      rec.Name,
		Condition:     notify.ConditionComponentUnreachable,
		Active:        true,
		Reason:        "heartbeat expired",
		Timestamp:     now,
	}); err != nil {
		return reconciler.Result{}, fmt.Errorf("send that %s is unreachable: %w", rec.Name, err)
	}
	if err := d.write(
		ctx,
		key,
		record{Name: rec.Name, Unreachable: true, Expired: now},
	); err != nil {
		return reconciler.Result{}, err
	}

	return reconciler.Result{RequeueAfter: staleAfter}, nil
}

// reported sends what changed in rep, the registration of the component at
// key, since rec, and records what it sent.
func (d Deps) reported(
	ctx context.Context,
	key string,
	componentType string,
	rep report,
	rec record,
) error {
	now := nowFn()
	name := rep.name
	next := record{Name: name, Unreachable: rec.Unreachable, Expired: rec.Expired, Sent: rec.Sent}
	var errs []error
	if rec.Unreachable {
		if err := d.Notifier.Notify(ctx, notify.ConditionEvent{
			ComponentType: componentType,
			Hostname:      name,
			Condition:     notify.ConditionComponentUnreachable,
			Active:        false,
			Reason:        "heartbeat resumed",
			Timestamp:     now,
		}); err != nil {
			errs = append(errs, fmt.Errorf("send that %s is reachable: %w", name, err))
		} else {
			next.Unreachable, next.Expired = false, time.Time{}
		}
	}
	if rep.err != nil {
		errs = append(
			errs,
			fmt.Errorf("%w: the registration %s: %w", reconciler.ErrEnded, key, rep.err),
		)
	} else {
		var sendErrs []error
		next.Sent, sendErrs = d.transitions(ctx, componentType, name, rep.conditions, rec.Sent, now)
		errs = append(errs, sendErrs...)
	}
	if !equal(rec, next) {
		if err := d.write(ctx, key, next); err != nil {
			return err
		}
	}

	return errors.Join(errs...)
}

// transitions sends each condition of conditions that is new, each that is
// due to be sent again, and each of sent that ended. It returns when each
// active condition was last sent.
func (d Deps) transitions(
	ctx context.Context,
	componentType string,
	name string,
	conditions []job.Condition,
	sent map[types.ConditionType]time.Time,
	now time.Time,
) (map[types.ConditionType]time.Time, []error) {
	current := map[types.ConditionType]bool{}
	for _, c := range conditions {
		if c.Status {
			current[c.Type] = true
		}
	}
	event := func(t types.ConditionType, active bool) notify.ConditionEvent {
		return notify.ConditionEvent{
			ComponentType: componentType,
			Hostname:      name,
			Condition:     t,
			Active:        active,
			Timestamp:     now,
		}
	}
	next := map[types.ConditionType]time.Time{}
	var errs []error
	for _, t := range slices.Sorted(maps.Keys(current)) {
		at, was := sent[t]
		if was && (d.Renotify <= 0 || now.Sub(at) < d.Renotify) {
			next[t] = at

			continue
		}
		if err := d.Notifier.Notify(ctx, event(t, true)); err != nil {
			errs = append(errs, fmt.Errorf("send %s of %s: %w", t, name, err))
			if was {
				next[t] = at
			}

			continue
		}
		next[t] = now
	}
	for _, t := range slices.Sorted(maps.Keys(sent)) {
		if current[t] {
			continue
		}
		if err := d.Notifier.Notify(ctx, event(t, false)); err != nil {
			errs = append(errs, fmt.Errorf("send the end of %s of %s: %w", t, name, err))
			next[t] = sent[t]
		}
	}
	if len(next) == 0 {
		return nil, errs
	}

	return next, errs
}

// read is the record of the component at key, and whether it has one.
func (d Deps) read(
	ctx context.Context,
	key string,
) (record, bool, error) {
	entry, err := d.Store.KVGet(ctx, d.Records, recordPrefix+key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return record{}, false, nil
	}
	if err != nil {
		return record{}, false, fmt.Errorf("read the record of %s: %w", key, err)
	}
	var rec record
	if err := json.Unmarshal(entry.Value(), &rec); err != nil {
		return record{}, false, fmt.Errorf(
			"%w: the record of %s: %w",
			reconciler.ErrEnded,
			key,
			err,
		)
	}

	return rec, true, nil
}

// write records rec for the component at key.
func (d Deps) write(
	ctx context.Context,
	key string,
	rec record,
) error {
	// A record of strings, a bool and times always marshals.
	data, _ := json.Marshal(rec)
	if _, err := d.Store.KVPut(ctx, d.Records, recordPrefix+key, data); err != nil {
		return fmt.Errorf("write the record of %s: %w", key, err)
	}

	return nil
}

// equal tells whether two records are the same.
func equal(
	a record,
	b record,
) bool {
	return a.Name == b.Name && a.Unreachable == b.Unreachable &&
		a.Expired.Equal(b.Expired) &&
		maps.EqualFunc(a.Sent, b.Sent, time.Time.Equal)
}

// componentAgent is the component type of an agent, which its
// registration names by its machine ID.
const componentAgent = "agent"

// parseRegistryKey splits a registry key like "agents.web-01" into its
// component type and hostname. Returns ok=false for unrecognized prefixes.
func parseRegistryKey(
	key string,
) (componentType string, identifier string, ok bool) {
	parts := strings.SplitN(key, ".", 2)
	if len(parts) != 2 {
		return "", "", false
	}

	prefix := parts[0]
	identifier = parts[1]

	switch prefix {
	case "agents":
		// For agents, the identifier is the machine ID (not hostname).
		// The hostname is extracted from the registration value by the caller.
		return componentAgent, identifier, true
	case "controller":
		return "controller", identifier, true
	case "nats":
		return "nats", identifier, true
	default:
		return "", "", false
	}
}
