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

package admission

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/controller/admission"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// List returns the admission records, in the state that in names when it
// names one, each with whether its node is online and when it last
// reported. A scoped token gets only the records of its hosts.
func List(
	ctx context.Context,
	d Deps,
	in ListInput,
) (ListAdmissionResponse, error) {
	records, err := d.Store.List(ctx)
	if err != nil {
		return ListAdmissionResponse{}, endpoint.Internal("failed to list admission records", err)
	}
	seen := lastSeen(ctx, d)

	items := make([]Admission, 0, len(records))
	counts := map[types.AdmissionState]int{}
	for _, r := range records {
		r, err := scoped(ctx, r)
		if err != nil {
			continue
		}
		counts[r.State]++
		if in.State != "" && r.State != in.State {
			continue
		}
		items = append(items, admissionOf(r, seen))
	}

	return ListAdmissionResponse{TotalItems: len(items), StateCounts: counts, Items: items}, nil
}

// Get returns one machine's admission record.
func Get(
	ctx context.Context,
	d Deps,
	in MachineInput,
) (Admission, error) {
	r, err := d.Store.Get(ctx, in.MachineID)
	if err == nil {
		r, err = scoped(ctx, r)
	}
	if errors.Is(err, admission.ErrNotFound) {
		return Admission{}, endpoint.Errorf(
			ErrNotFound,
			"no admission record for machine %s",
			in.MachineID,
		)
	}
	if err != nil {
		return Admission{}, endpoint.Internal("failed to get the admission record", err)
	}

	return admissionOf(r, lastSeen(ctx, d)), nil
}

// scoped is r, the record of a machine, as the token of ctx sees it: from
// only the records of the machine whose host is in its target scope. With no
// such record it is admission.ErrNotFound.
func scoped(
	ctx context.Context,
	r admission.Record,
) (admission.Record, error) {
	if len(authtoken.TargetsFrom(ctx)) == 0 {
		return r, nil
	}
	seen := make([]admission.Record, 0, len(r.Records))
	for _, one := range r.Records {
		if authtoken.Sees(ctx, one.Hostname) {
			seen = append(seen, one)
		}
	}
	if len(seen) == 0 {
		return admission.Record{}, admission.ErrNotFound
	}

	return admission.Merge(seen), nil
}

// inScope is nil when the token of ctx may make a decision that changes the
// records of the machine in states, or each of its records with no states. A
// token with a target scope must see each one, because a machine can ask
// again with a different hostname. When it does not, or there is none, the
// error is hidden, which a machine with no record for the decision gets.
func inScope(
	ctx context.Context,
	d Deps,
	machineID string,
	hidden error,
	states ...types.AdmissionState,
) error {
	if len(authtoken.TargetsFrom(ctx)) == 0 {
		return nil
	}
	r, err := d.Store.Get(ctx, machineID)
	if errors.Is(err, admission.ErrNotFound) {
		return hidden
	}
	if err != nil {
		return err
	}
	seen := false
	for _, one := range r.Records {
		if len(states) > 0 && !slices.Contains(states, one.State) {
			continue
		}
		if !authtoken.Sees(ctx, one.Hostname) {
			return hidden
		}
		seen = true
	}
	if !seen {
		return hidden
	}

	return nil
}

// Admit admits a pending machine when the fingerprint is the one of its
// request.
func Admit(
	ctx context.Context,
	d Deps,
	in AdmitInput,
) (struct{}, error) {
	err := inScope(ctx, d, in.MachineID, admission.ErrNoPendingAgent)
	if err == nil {
		err = d.Store.Admit(ctx, in.MachineID, in.Body.Fingerprint)
	}
	switch {
	case err == nil:
		return struct{}{}, nil
	case errors.Is(err, admission.ErrNoPendingAgent):
		return struct{}{}, endpoint.Errorf(
			ErrNotFound,
			"no pending request from machine %s",
			in.MachineID,
		)
	case errors.Is(err, admission.ErrFingerprintMismatch):
		return struct{}{}, endpoint.Errorf(
			ErrMismatch,
			"fingerprint %s is not the one of machine %s's request; run osapi pki key get --name agent on the machine",
			in.Body.Fingerprint,
			in.MachineID,
		)
	case errors.Is(err, job.ErrHostnameHeld):
		return struct{}{}, err
	default:
		return struct{}{}, endpoint.Internal("failed to admit the machine", err)
	}
}

// Reject rejects a pending machine.
func Reject(
	ctx context.Context,
	d Deps,
	in RejectInput,
) (struct{}, error) {
	err := inScope(ctx, d, in.MachineID, admission.ErrNoPendingAgent)
	if err == nil {
		err = d.Store.Reject(ctx, in.MachineID, in.Body.Reason)
	}
	switch {
	case err == nil:
		return struct{}{}, nil
	case errors.Is(err, admission.ErrNoPendingAgent):
		return struct{}{}, endpoint.Errorf(
			ErrNotFound,
			"no pending request from machine %s",
			in.MachineID,
		)
	default:
		return struct{}{}, endpoint.Internal("failed to reject the machine", err)
	}
}

// Revoke removes an admitted machine's key.
func Revoke(
	ctx context.Context,
	d Deps,
	in MachineInput,
) (struct{}, error) {
	err := inScope(ctx, d, in.MachineID, admission.ErrNoAcceptedAgent, types.AdmissionAdmitted)
	if err == nil {
		err = d.Store.Revoke(ctx, in.MachineID)
	}
	switch {
	case err == nil:
		return struct{}{}, nil
	case errors.Is(err, admission.ErrNoAcceptedAgent):
		return struct{}{}, endpoint.Errorf(ErrNotFound, "no admitted machine %s", in.MachineID)
	default:
		return struct{}{}, endpoint.Internal("failed to revoke the machine", err)
	}
}

// seenNow is when each node last reported, and whether it is online now.
type seenNow struct {
	online map[string]time.Time
	stored map[string]time.Time
}

// lastSeen reads which nodes are online, from the registry, and when each
// last reported. A registry or a store that cannot be read leaves the
// records without it: the record itself is what the operator decides on.
func lastSeen(
	ctx context.Context,
	d Deps,
) seenNow {
	s := seenNow{online: map[string]time.Time{}, stored: map[string]time.Time{}}
	if d.Jobs == nil {
		return s
	}
	if agents, err := d.Jobs.ListAgents(ctx); err == nil {
		for _, a := range agents {
			s.online[a.MachineID] = a.RegisteredAt
		}
	}
	if stored, err := d.Jobs.AgentsLastSeen(ctx); err == nil {
		s.stored = stored
	}

	return s
}

// admissionOf is a record as the API answers it.
func admissionOf(
	r admission.Record,
	seen seenNow,
) Admission {
	a := Admission{
		MachineID:           r.MachineID,
		Hostname:            r.Hostname,
		Fingerprint:         r.Fingerprint,
		EncryptionKey:       r.EncryptionKey,
		State:               r.State,
		RequestedAt:         timeOf(r.RequestedAt),
		AdmittedAt:          timeOf(r.AdmittedAt),
		DecidedAt:           timeOf(r.DecidedAt),
		Reason:              r.Reason,
		Previous:            r.Previous,
		PreviousFingerprint: r.PreviousFingerprint,
		JoinToken:           r.JoinToken,
	}
	if t, ok := seen.online[r.MachineID]; ok {
		a.Online = true
		a.LastSeen = timeOf(t)
	} else {
		a.LastSeen = timeOf(seen.stored[r.MachineID])
	}

	return a
}

// timeOf is t, or nil for the zero time, so an unset time is absent from
// the answer.
func timeOf(
	t time.Time,
) *time.Time {
	if t.IsZero() {
		return nil
	}

	return &t
}

// Delete removes a machine's key and each record of it.
func Delete(
	ctx context.Context,
	d Deps,
	in MachineInput,
) (struct{}, error) {
	err := inScope(ctx, d, in.MachineID, admission.ErrNotFound)
	if err == nil {
		err = d.Store.Delete(ctx, in.MachineID)
	}
	switch {
	case err == nil:
		return struct{}{}, nil
	case errors.Is(err, admission.ErrNotFound):
		return struct{}{}, endpoint.Errorf(ErrNotFound, "no record of machine %s", in.MachineID)
	default:
		return struct{}{}, endpoint.Internal("failed to delete the machine", err)
	}
}
