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
	// disabled in the fleet.
	ErrDenied = errors.New("the build has an extension that is disabled in the fleet")
)

// AttrDenied is the attribute of the span of a request that the controller
// does not sign: the module of the disabled extension, with its version.
const AttrDenied = attribute.Key("osapi.build.denied")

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
// controller key. A controller with no key that signs is ErrNoKey, and a
// build with the module of a disabled extension is ErrDenied.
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
	if err := refuse(ctx, d, in.Body.Extensions); err != nil {
		return types.BuildSignature{}, err
	}
	s := buildkey.Sign(types.BuildSignature{
		Key: k.Number, SHA256: in.Body.SHA256, Release: in.Body.Release,
		Extensions: append([]types.BuildModule{}, in.Body.Extensions...),
		SignedBy:   authtoken.SubjectFrom(ctx), SignedAt: now().UTC(),
	}, d.Key.Sign)
	if err := d.Jobs.PutBuildSignature(ctx, s); err != nil {
		return types.BuildSignature{}, err
	}

	return buildkey.Endorse(s, k, d.Controller.Sign), nil
}

// refuse is ErrDenied when a module of a build is the module of an
// extension that the deny list of the fleet disables at the version of the
// module, with who disabled it and why. The span of the request gets
// AttrDenied. The controller knows the module of an extension from the
// extensions that the agents and the controllers report. Thus an entry of an
// extension that no host reports refuses no build.
func refuse(
	ctx context.Context,
	d Deps,
	modules []types.BuildModule,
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
	for _, a := range agents {
		reported = append(reported, a.Extensions...)
	}
	for _, c := range components {
		reported = append(reported, c.Extensions...)
	}
	for _, m := range modules {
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

	return buildkey.Endorse(s, list[i], d.Controller.Sign), nil
}
