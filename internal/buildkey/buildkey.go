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

// Package buildkey is the key that signs the builds of the fleet: the key of
// a controller in its key directory, the list of the keys of the fleet, and
// the bytes that a signature of a build covers.
package buildkey

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Prefix names the files of the build key in the key directory of the
// controller: build.skey and build.pub.
const Prefix = "build"

// The domain strings that keep the bytes of a signature of a build, and of
// an endorsement of a build key, apart from each other message that a key
// of osapi signs.
const (
	signatureDomain = "osapi-build-v1"
	keyDomain       = "osapi-build-key-v1"
)

// Key is the build key of a controller. Its files are in the key directory
// of the controller, as the files of the controller key are, and the private
// key never leaves it.
type Key struct {
	mu   sync.RWMutex
	fs   avfs.VFS
	dir  string
	opts []pki.Option
	keys *pki.Manager
}

// nextPrefix names the files of a new build key before a make moves them in
// place of the key: build.next.skey and build.next.pub, the prefix of the
// next keys that pki.Manager.ResumeNext reads.
const nextPrefix = Prefix + ".next"

// Load loads the build key of the key directory dir, or makes it when the
// directory has none. It first finishes a make that stopped. opts are the
// options of the pki manager, such as pki.WithMaker, through which the make
// writes the audit entry key.create.
func Load(
	ctx context.Context,
	vfs avfs.VFS,
	dir string,
	opts ...pki.Option,
) (*Key, error) {
	k := &Key{fs: vfs, dir: dir, opts: opts, keys: pki.New(vfs, dir, Prefix, opts...)}
	if err := k.settle(ctx); err != nil {
		return nil, err
	}
	if err := k.keys.LoadOrGenerate(ctx); err != nil {
		return nil, err
	}

	return k, nil
}

// PublicKey is the public key of the build key.
func (k *Key) PublicKey() pki.PublicKey {
	k.mu.RLock()
	defer k.mu.RUnlock()

	return k.keys.PublicKey()
}

// Sign signs data with the build key, through the signer when a different
// process keeps the key.
func (k *Key) Sign(
	ctx context.Context,
	data []byte,
) ([]byte, error) {
	k.mu.RLock()
	defer k.mu.RUnlock()

	return k.keys.SignContext(ctx, data)
}

// Make makes a new build key in place of the key of the files. It writes the
// new key as build.next.skey and build.next.pub, then moves the private key
// and the public key in place of the old ones, as a rotation of the
// controller key does. A make that stops before its moves keeps the old
// key, and the next Load finishes a make that stopped between them. A make
// that fails keeps the key that signs now.
func (k *Key) Make(
	ctx context.Context,
) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.settle(ctx); err != nil {
		return err
	}
	// Not pki.Manager.Next: it has no maker, and a rotation writes key.create.
	next := pki.New(k.fs, k.dir, nextPrefix, k.opts...)
	if err := next.LoadOrGenerate(ctx); err != nil {
		return err
	}

	return k.keys.Promote(ctx, next)
}

// settle finishes the moves of a make that stopped between them, and
// removes the new key of a make that stopped before them, which signed
// nothing.
func (k *Key) settle(
	ctx context.Context,
) error {
	if _, err := k.keys.ResumeNext(ctx); err != nil {
		return err
	}

	return pki.New(k.fs, k.dir, nextPrefix, k.opts...).Drop(ctx)
}

// Enter is list with pub as a key of the controller hostname, made at now,
// when the list does not have pub, and the entry of pub. A new key has the
// number after the largest number of the list.
func Enter(
	list []types.BuildKey,
	pub pki.PublicKey,
	hostname string,
	now time.Time,
) ([]types.BuildKey, types.BuildKey) {
	number := 0
	for _, k := range list {
		if slices.Equal(k.PublicKey, pub) {
			return list, k
		}
		number = max(number, k.Number)
	}
	k := types.BuildKey{
		Number: number + 1, Fingerprint: pki.FingerprintOf(pub), Controller: hostname,
		CreatedAt: now.UTC(), PublicKey: pub,
	}

	return append(list, k), k
}

// Signing is the entry of pub in list, when pub signs: the list has it, and
// it is not revoked.
func Signing(
	list []types.BuildKey,
	pub pki.PublicKey,
) (types.BuildKey, bool) {
	for _, k := range list {
		if slices.Equal(k.PublicKey, pub) && k.RevokedAt.IsZero() {
			return k, true
		}
	}

	return types.BuildKey{}, false
}

// Marked is list by number, with Signs true on the newest key of each
// controller that is not revoked.
func Marked(
	list []types.BuildKey,
) []types.BuildKey {
	out := slices.Clone(list)
	slices.SortFunc(out, func(a, b types.BuildKey) int { return cmp.Compare(a.Number, b.Number) })
	newest := map[string]int{}
	for i, k := range out {
		out[i].Signs = false
		if k.RevokedAt.IsZero() {
			newest[k.Controller] = i
		}
	}
	for _, i := range newest {
		out[i].Signs = true
	}

	return out
}

// SignFunc signs data with a key, through the signer when a different
// process keeps the key: the Sign of a Key, or the SignContext of the
// controller key.
type SignFunc func(ctx context.Context, data []byte) ([]byte, error)

// Sign is s with its extensions by module, signed with sign, the Sign of a
// build key: the signature covers Statement of s.
func Sign(
	ctx context.Context,
	s types.BuildSignature,
	sign SignFunc,
) (types.BuildSignature, error) {
	s.Extensions = slices.Clone(s.Extensions)
	slices.SortFunc(s.Extensions, func(a, b types.BuildModule) int {
		return cmp.Compare(a.Module, b.Module)
	})
	sig, err := sign(ctx, Statement(s))
	if err != nil {
		return types.BuildSignature{}, fmt.Errorf("sign the build: %w", err)
	}
	s.Signature = sig

	return s, nil
}

// Statement is the bytes that a signature of a build covers: the number of
// the key, the SHA-256 of the binary, its release, who asked for the
// signature and when, and each module in its order with its version and its
// hash, after a domain string. Each text is quoted, so no text can end a
// line.
func Statement(
	s types.BuildSignature,
) []byte {
	lines := make([]string, 0, 6+len(s.Extensions))
	lines = append(lines,
		signatureDomain,
		"key="+strconv.Itoa(s.Key),
		"sha256="+strconv.Quote(s.SHA256),
		"release="+strconv.Quote(s.Release),
		"signed_by="+strconv.Quote(s.SignedBy),
		"signed_at="+s.SignedAt.UTC().Format(time.RFC3339Nano),
	)
	for _, m := range s.Extensions {
		lines = append(lines, "module="+strconv.Quote(m.Module)+" "+
			strconv.Quote(m.ModuleVersion)+" "+strconv.Quote(m.Sum))
	}

	return []byte(strings.Join(lines, "\n"))
}

// Endorse is s with the public key of k, and the endorsement of k by sign,
// the Sign of the controller key: a host that trusts the controller key
// trusts k with it.
func Endorse(
	ctx context.Context,
	s types.BuildSignature,
	k types.BuildKey,
	sign SignFunc,
) (types.BuildSignature, error) {
	endorsement, err := sign(ctx, KeyStatement(k.Number, k.PublicKey))
	if err != nil {
		return types.BuildSignature{}, fmt.Errorf("endorse build key %d: %w", k.Number, err)
	}
	s.PublicKey = k.PublicKey
	s.Endorsement = endorsement

	return s, nil
}

// KeyStatement is the bytes that an endorsement of a build key covers: its
// number and its public key, after a domain string.
func KeyStatement(
	number int,
	pub pki.PublicKey,
) []byte {
	return []byte(keyDomain + "\nnumber=" + strconv.Itoa(number) +
		"\nkey=" + pki.FingerprintOf(pub))
}

// Check is nil when s is a valid signature of the fleet of a binary with the
// SHA-256 sum and the modules that osapi xbuild built in: keys, the build
// keys of the fleet, have its key, the key is not revoked, s names sum and
// the modules, and the key signed the statement of s.
func Check(
	s types.BuildSignature,
	keys []types.BuildKey,
	sum string,
	modules []types.BuildModule,
) error {
	i := slices.IndexFunc(keys, func(k types.BuildKey) bool { return k.Number == s.Key })
	switch {
	case i < 0:
		return fmt.Errorf("the fleet has no build key %d, which signed the build", s.Key)
	case !keys[i].RevokedAt.IsZero():
		return fmt.Errorf("build key %d, which signed the build, is revoked", s.Key)
	case s.SHA256 != sum:
		return fmt.Errorf("the signature is of the SHA-256 %s, not of %s", s.SHA256, sum)
	case !slices.Equal(s.Extensions, modules):
		return errors.New("the signature names other extensions than the binary has")
	case !pki.Verified(keys[i].PublicKey, Statement(s), s.Signature):
		return fmt.Errorf("build key %d did not sign the build", s.Key)
	}

	return nil
}

// Endorsed reports whether one of the controller keys by endorsed the build
// key of s: the public key and the endorsement that s has.
func Endorsed(
	s types.BuildSignature,
	by ...pki.PublicKey,
) bool {
	return slices.ContainsFunc(by, func(pub pki.PublicKey) bool {
		return pki.Verified(pub, KeyStatement(s.Key, s.PublicKey), s.Endorsement)
	})
}

// Signatures read the signatures and the build keys of the fleet: the job
// client.
type Signatures interface {
	BuildSignature(ctx context.Context, sha256 string) (types.BuildSignature, error)
	BuildKeys(ctx context.Context) ([]types.BuildKey, error)
}

// Of is who built the binary whose SHA-256 is sha256, as Words say it, or
// not signed when the fleet has no signature of it. It is "" when sha256 is
// "", or when s cannot be read: the API gives the words beside a version,
// so a store that does not read leaves them out.
func Of(
	ctx context.Context,
	s Signatures,
	sha256 string,
) string {
	if sha256 == "" {
		return ""
	}
	sig, err := s.BuildSignature(ctx, sha256)
	switch {
	case errors.Is(err, job.ErrNotFound):
		return "not signed"
	case err != nil:
		return ""
	}
	keys, err := s.BuildKeys(ctx)
	if err != nil {
		return ""
	}

	return Words(sig, keys)
}

// Words say who built the binary of s for a person, from s and keys, the
// build keys of the fleet: release vX for a release whose attestation the
// signer checked, built by this fleet, key N for a build of the fleet, and
// the key when the fleet does not have it or a person revoked it.
func Words(
	s types.BuildSignature,
	keys []types.BuildKey,
) string {
	i := slices.IndexFunc(keys, func(k types.BuildKey) bool { return k.Number == s.Key })
	switch {
	case i < 0:
		return fmt.Sprintf("signed by key %d, which the fleet does not have", s.Key)
	case !keys[i].RevokedAt.IsZero():
		return fmt.Sprintf("signed by key %d, which is revoked", s.Key)
	case s.Release != "":
		return "release " + s.Release
	}

	return fmt.Sprintf("built by this fleet, key %d", s.Key)
}
