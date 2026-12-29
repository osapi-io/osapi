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

package build

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/buildkey"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The errors of the group.
var (
	// ErrNotFound is a build key or a signature that the fleet does not
	// have.
	ErrNotFound = errors.New("not found")
	// ErrHasKey is a controller that has a build key that signs.
	ErrHasKey = errors.New("this controller has a build key that signs")
	// ErrNoKey is a controller with no build key that signs.
	ErrNoKey = errors.New("this controller has no build key that signs")
	// ErrNotSigning is a build key that the controller does not sign with.
	ErrNotSigning = errors.New("the controller does not sign with the build key")
	// ErrRevoked is a signature of a build key that a person revoked.
	ErrRevoked = errors.New("the build key that signed the build is revoked")
	// ErrDenied is a build with the module of an extension that a person
	// disabled in the fleet, or that an admin denied.
	ErrDenied = errors.New("the build has an extension that is disabled in the fleet")
	// ErrPending is a build with a module that no admin approved at its
	// version with its hash.
	ErrPending = errors.New("the build waits for an approval of its extensions")
	// ErrNoSum is a build with a module that has no go.sum hash, which no
	// approval covers.
	ErrNoSum = errors.New("the build has a module with no go.sum hash")
)

// The attributes of the span of a request that the controller does not
// sign: AttrDenied is the module of the disabled or denied extension, with
// its version, and AttrPending each module that waits for an approval.
const (
	AttrDenied  = attribute.Key("osapi.build.denied")
	AttrPending = attribute.Key("osapi.build.pending")
)

// now is time.Now, which a test replaces.
var now = time.Now

// ListKeys is each build key of the fleet, by number, with the key that each
// controller signs with.
func ListKeys(
	ctx context.Context,
	d Deps,
	_ KeyListInput,
) (KeyList, error) {
	list, err := d.Jobs.BuildKeys(ctx)
	if err != nil {
		return KeyList{}, err
	}
	items := buildkey.Marked(list)

	return KeyList{Items: items, TotalItems: len(items)}, nil
}

// CreateKey makes a build key on this controller, when it has no key that
// signs: the controller made none, or a person revoked it. A controller with
// a key that signs is ErrHasKey.
func CreateKey(
	ctx context.Context,
	d Deps,
	_ KeyCreateInput,
) (types.BuildKey, error) {
	list, err := d.Jobs.BuildKeys(ctx)
	if err != nil {
		return types.BuildKey{}, err
	}
	if k, ok := buildkey.Signing(list, d.Key.PublicKey()); ok {
		return types.BuildKey{}, endpoint.Errorf(ErrHasKey,
			"this controller signs with build key %d: osapi client build key rotate makes a "+
				"new one", k.Number)
	}

	return makeKey(ctx, d)
}

// RotateKey makes a new build key on this controller, in place of the key
// of in, which it signs with. The signatures of the old key stay valid until
// a person revokes it. A key that the fleet does not have is ErrNotFound,
// and a key that this controller does not sign with is ErrNotSigning.
func RotateKey(
	ctx context.Context,
	d Deps,
	in KeyRotateInput,
) (types.BuildKey, error) {
	list, err := d.Jobs.BuildKeys(ctx)
	if err != nil {
		return types.BuildKey{}, err
	}
	if !slices.ContainsFunc(list, func(k types.BuildKey) bool { return k.Number == in.Number }) {
		return types.BuildKey{}, endpoint.Errorf(ErrNotFound, "the fleet has no build key %d",
			in.Number)
	}
	if k, ok := buildkey.Signing(list, d.Key.PublicKey()); !ok || k.Number != in.Number {
		return types.BuildKey{}, endpoint.Errorf(ErrNotSigning,
			"this controller does not sign with build key %d: rotate a key on the controller "+
				"that signs with it", in.Number)
	}

	return makeKey(ctx, d)
}

// makeKey makes a new build key on this controller, and gives it the next
// number of the fleet.
func makeKey(
	ctx context.Context,
	d Deps,
) (types.BuildKey, error) {
	if err := d.Key.Make(ctx); err != nil {
		return types.BuildKey{}, err
	}
	var made types.BuildKey
	if err := d.Jobs.ChangeBuildKeys(ctx, func(list []types.BuildKey) ([]types.BuildKey, error) {
		list, made = buildkey.Enter(list, d.Key.PublicKey(), d.Hostname, now())

		return list, nil
	}); err != nil {
		return types.BuildKey{}, err
	}
	made.Signs = true

	return made, nil
}

// RevokeKey revokes the build key of in, with the subject of the token and
// the time: a signature of the key is not valid after it. A key that is
// revoked keeps its first revocation. A key that the fleet does not have is
// ErrNotFound.
func RevokeKey(
	ctx context.Context,
	d Deps,
	in KeyRevokeInput,
) (types.BuildKey, error) {
	var got types.BuildKey
	err := d.Jobs.ChangeBuildKeys(ctx, func(list []types.BuildKey) ([]types.BuildKey, error) {
		i := slices.IndexFunc(list, func(k types.BuildKey) bool { return k.Number == in.Number })
		if i < 0 {
			return nil, endpoint.Errorf(ErrNotFound, "the fleet has no build key %d", in.Number)
		}
		if list[i].RevokedAt.IsZero() {
			list[i].RevokedAt, list[i].RevokedBy = now().UTC(), authtoken.SubjectFrom(ctx)
		}
		got = list[i]

		return list, nil
	})

	return got, err
}

// Sign signs the build of in with the build key of this controller, keeps
// the signature in the place of a signature of the same build, and gives it
// with the public key of the build key and its endorsement by the
// controller key. A controller with no key that signs is ErrNoKey, a build
// with the module of a disabled or denied extension is ErrDenied, and a
// build with a module that no admin approved is ErrPending.
func Sign(
	ctx context.Context,
	d Deps,
	in SignatureCreateInput,
) (types.BuildSignature, error) {
	list, err := d.Jobs.BuildKeys(ctx)
	if err != nil {
		return types.BuildSignature{}, err
	}
	k, ok := buildkey.Signing(list, d.Key.PublicKey())
	if !ok {
		return types.BuildSignature{}, endpoint.Errorf(ErrNoKey,
			"%s: osapi client build key create makes one", ErrNoKey)
	}
	if err := refuse(ctx, d, in.Body); err != nil {
		return types.BuildSignature{}, err
	}
	if err := approved(ctx, d, in.Body); err != nil {
		return types.BuildSignature{}, err
	}
	s, err := buildkey.Sign(ctx, types.BuildSignature{
		Key: k.Number, SHA256: in.Body.SHA256, Release: in.Body.Release,
		Extensions: append([]types.BuildModule{}, in.Body.Extensions...),
		SignedBy:   authtoken.SubjectFrom(ctx), SignedAt: now().UTC(),
	}, d.Key.Sign)
	if err != nil {
		return types.BuildSignature{}, err
	}
	if err := d.Jobs.PutBuildSignature(ctx, s); err != nil {
		return types.BuildSignature{}, err
	}

	return buildkey.Endorse(ctx, s, k, d.Controller.SignContext)
}

// refuse is ErrDenied when a module of the build of in is the module of an
// extension that the deny list of the fleet disables at the version of the
// module, with who disabled it and why. The span of the request gets
// AttrDenied. The controller knows the module of an extension from the
// parts of the request, and from the extensions that the agents and the
// controllers report. Thus an entry of an extension that neither has
// refuses no build.
func refuse(
	ctx context.Context,
	d Deps,
	in SignatureRequest,
) error {
	denials, err := d.Jobs.ExtensionDenials(ctx)
	if err != nil {
		return endpoint.Internal("the deny list of the extensions does not read", err)
	}
	if len(denials) == 0 {
		return nil
	}
	agents, err := d.Jobs.ListAgents(ctx)
	if err != nil {
		return err
	}
	components, err := d.Jobs.ListComponents(ctx)
	if err != nil {
		return err
	}
	var reported []types.Extension
	for _, p := range in.Parts {
		reported = append(reported, types.Extension{Name: p.Name, Module: p.Module})
	}
	for _, a := range agents {
		reported = append(reported, a.Extensions...)
	}
	for _, c := range components {
		reported = append(reported, c.Extensions...)
	}
	for _, m := range in.Extensions {
		for _, e := range reported {
			if e.Module != m.Module {
				continue
			}
			if why := extensions.Refusal(denials, e.Name, m.ModuleVersion); why != "" {
				trace.SpanFromContext(ctx).SetAttributes(
					AttrDenied.String(m.Module + "@" + m.ModuleVersion),
				)

				return endpoint.Errorf(ErrDenied, "the build has the module %s@%s: %s",
					m.Module, m.ModuleVersion, why)
			}
		}
	}

	return nil
}

// approved is nil when an admin approved each module of the build of in at
// its version with its hash. A module that the approval list does not have
// gets a pending entry, with the parts of the request that it has and the
// subject of the token, and the build is ErrPending with the ID of each
// entry that waits and the command that approves it. A module that an admin
// denied is ErrDenied, and a module with no hash is ErrNoSum. The span of
// the request gets AttrPending or AttrDenied.
func approved(
	ctx context.Context,
	d Deps,
	in SignatureRequest,
) error {
	if len(in.Extensions) == 0 {
		return nil
	}
	for _, m := range in.Extensions {
		if m.Sum == "" {
			return endpoint.Errorf(ErrNoSum, "the module %s@%s has no go.sum hash, and an "+
				"approval covers a module at a version with its hash: build it at a version, "+
				"or install the build with --allow-unsigned", m.Module, m.ModuleVersion)
		}
	}
	list, err := d.Jobs.ExtensionApprovals(ctx)
	if err != nil {
		return endpoint.Internal("the approval list of the extensions does not read", err)
	}
	var entries, missing []types.ExtensionApproval
	for _, m := range in.Extensions {
		i := slices.IndexFunc(list, func(a types.ExtensionApproval) bool {
			return a.Module == m.Module && a.ModuleVersion == m.ModuleVersion && a.Sum == m.Sum
		})
		if i >= 0 {
			entries = append(entries, list[i])

			continue
		}
		r := types.ExtensionApproval{
			Module: m.Module, ModuleVersion: m.ModuleVersion, Sum: m.Sum,
			Parts:       []types.ExtensionPart{},
			RequestedBy: authtoken.SubjectFrom(ctx), RequestedAt: now().UTC(),
		}
		for _, p := range in.Parts {
			if p.Module == m.Module {
				r.Parts = append(r.Parts, p)
			}
		}
		missing = append(missing, r)
	}
	if len(missing) > 0 {
		made, err := d.Jobs.RequestExtensionApprovals(ctx, missing)
		if err != nil {
			return err
		}
		entries = append(entries, made...)
	}
	var waiting, ids []string
	for _, e := range entries {
		at := e.Module + "@" + e.ModuleVersion
		switch e.State {
		case types.ExtensionApproved:
		case types.ExtensionDenied:
			trace.SpanFromContext(ctx).SetAttributes(AttrDenied.String(at))

			return endpoint.Errorf(ErrDenied, "the build has the module %s, which %s denied at "+
				"%s: %s", at, e.DecidedBy, e.DecidedAt.Format(time.RFC3339), e.Reason)
		default:
			waiting = append(waiting, at)
			ids = append(ids, at+" (request "+e.ID+")")
		}
	}
	if len(waiting) == 0 {
		return nil
	}
	trace.SpanFromContext(ctx).SetAttributes(AttrPending.StringSlice(waiting))

	return endpoint.Errorf(ErrPending, "the build waits for an approval of %s: an admin "+
		"approves each with osapi client extension approval approve --id <request>, then "+
		"signs the build again", strings.Join(ids, ", "))
}

// GetSignature is the signature of the build of in, with the public key of
// the build key and its endorsement by the controller key. A build with no
// signature is ErrNotFound, and a signature of a revoked key is ErrRevoked.
func GetSignature(
	ctx context.Context,
	d Deps,
	in SignatureGetInput,
) (types.BuildSignature, error) {
	s, err := d.Jobs.BuildSignature(ctx, in.SHA256)
	if errors.Is(err, job.ErrNotFound) {
		return types.BuildSignature{}, endpoint.Errorf(ErrNotFound, "%s", err.Error())
	}
	if err != nil {
		return types.BuildSignature{}, err
	}
	list, err := d.Jobs.BuildKeys(ctx)
	if err != nil {
		return types.BuildSignature{}, err
	}
	i := slices.IndexFunc(list, func(k types.BuildKey) bool { return k.Number == s.Key })
	switch {
	case i < 0:
		return types.BuildSignature{}, endpoint.Errorf(ErrNotFound,
			"the fleet has no build key %d, which signed the build", s.Key)
	case !list[i].RevokedAt.IsZero():
		return types.BuildSignature{}, endpoint.Errorf(ErrRevoked,
			"build key %d, which signed the build, is revoked: sign the build again", s.Key)
	}

	return buildkey.Endorse(ctx, s, list[i], d.Controller.SignContext)
}
