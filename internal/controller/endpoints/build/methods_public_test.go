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

package build_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/buildkey"
	"github.com/osapi-io/osapi/internal/controller/endpoints/build"
	"github.com/osapi-io/osapi/internal/controller/endpoints/build/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// errBoom is an error of a dependency.
var errBoom = errors.New("boom")

// at is the clock of the tests.
var at = time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

// The public keys of the tests: pub is the key of this controller.
var (
	pub   = pki.PublicKey{1, 9}
	other = pki.PublicKey{1, 8}
)

// The build keys of the tests.
var (
	key1 = types.BuildKey{Number: 1, Controller: "ops-01", PublicKey: other}
	key2 = types.BuildKey{Number: 2, Controller: "ops-01", PublicKey: pub}
)

// module is a module of the builds of the tests.
var module = types.BuildModule{
	Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.4.0", Sum: "h1:backup=",
}

// approval is the entry of the approval list of m in state.
func approval(
	m types.BuildModule,
	state types.ExtensionApprovalState,
) types.ExtensionApproval {
	return types.ExtensionApproval{
		ID: "3f2a9c1d0b7e4a56", State: state, Module: m.Module, ModuleVersion: m.ModuleVersion,
		Sum: m.Sum, DecidedBy: "bob", DecidedAt: at, Reason: "it reads the keys",
	}
}

type MethodsPublicTestSuite struct {
	suite.Suite

	ctrl       *gomock.Controller
	key        *mocks.MockKey
	jobs       *mocks.MockJobs
	controller *mocks.MockSigner
	ctx        context.Context
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.key = mocks.NewMockKey(s.ctrl)
	s.jobs = mocks.NewMockJobs(s.ctrl)
	s.controller = mocks.NewMockSigner(s.ctrl)
	s.ctx = authtoken.WithSubject(context.Background(), "alice")
	build.SetNow(at.In(time.FixedZone("x", 3600)))
	// The build key signs data as "build:" and data, and the controller key
	// as "controller:" and data.
	s.key.EXPECT().Sign(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, data []byte) ([]byte, error) {
			return append([]byte("build:"), data...), nil
		}).
		AnyTimes()
	s.controller.EXPECT().SignContext(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, data []byte) ([]byte, error) {
			return append([]byte("controller:"), data...), nil
		}).
		AnyTimes()
}

func (s *MethodsPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
	build.ResetNow()
}

func (s *MethodsPublicTestSuite) deps() build.Deps {
	return build.Deps{Key: s.key, Jobs: s.jobs, Controller: s.controller, Hostname: "ops-01"}
}

// changed runs the change that ChangeBuildKeys gets on list, and keeps the
// list that it makes in *got.
func (s *MethodsPublicTestSuite) changed(
	list []types.BuildKey,
	got *[]types.BuildKey,
	err error,
) {
	s.jobs.EXPECT().ChangeBuildKeys(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, change func([]types.BuildKey) ([]types.BuildKey, error)) error {
			out, cerr := change(list)
			*got = out
			if cerr != nil {
				return cerr
			}

			return err
		})
}

func (s *MethodsPublicTestSuite) TestListKeys() {
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(got build.KeyList, err error)
	}{
		{
			name: "when the fleet has keys, it is each by number, with the key that signs",
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2, key1}, nil)
			},
			validateFunc: func(got build.KeyList, err error) {
				s.Require().NoError(err)
				signs := key2
				signs.Signs = true
				s.Equal(build.KeyList{Items: []types.BuildKey{key1, signs}, TotalItems: 2}, got)
			},
		},
		{
			name: "when the keys do not read, it is the error",
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ build.KeyList, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			tc.validateFunc(build.ListKeys(s.ctx, s.deps(), build.KeyListInput{}))
		})
	}
}

func (s *MethodsPublicTestSuite) TestCreateKey() {
	var written []types.BuildKey
	revoked := key2
	revoked.RevokedAt = at
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(got types.BuildKey, err error)
	}{
		{
			name: "when the key of the controller is revoked, it makes a key with the next number",
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key1, revoked}, nil)
				gomock.InOrder(
					s.key.EXPECT().PublicKey().Return(pub),
					s.key.EXPECT().Make(gomock.Any()).Return(nil),
					s.key.EXPECT().PublicKey().Return(pki.PublicKey{1, 7}),
				)
				s.changed([]types.BuildKey{key1, revoked}, &written, nil)
			},
			validateFunc: func(got types.BuildKey, err error) {
				s.Require().NoError(err)
				want := types.BuildKey{
					Number: 3, Fingerprint: pki.FingerprintOf(pki.PublicKey{1, 7}),
					Controller: "ops-01", Signs: true, CreatedAt: at,
					PublicKey: pki.PublicKey{1, 7},
				}
				s.Equal(want, got)
				want.Signs = false
				s.Equal([]types.BuildKey{key1, revoked, want}, written)
			},
		},
		{
			name: "when the controller has a key that signs, it is ErrHasKey with its number",
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key1, key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
			},
			validateFunc: func(_ types.BuildKey, err error) {
				s.ErrorIs(err, build.ErrHasKey)
				s.EqualError(err, "this controller signs with build key 2: osapi client build "+
					"key rotate makes a new one")
			},
		},
		{
			name: "when the keys do not read, it makes no key",
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ types.BuildKey, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the key is not made, it writes no key",
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return(nil, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.key.EXPECT().Make(gomock.Any()).Return(errBoom)
			},
			validateFunc: func(_ types.BuildKey, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the key does not write, it is the error",
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return(nil, nil)
				s.key.EXPECT().PublicKey().Return(pub).Times(2)
				s.key.EXPECT().Make(gomock.Any()).Return(nil)
				s.changed(nil, &written, errBoom)
			},
			validateFunc: func(got types.BuildKey, err error) {
				s.ErrorIs(err, errBoom)
				s.Zero(got)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			written = nil
			tc.setup()

			tc.validateFunc(build.CreateKey(s.ctx, s.deps(), build.KeyCreateInput{}))
		})
	}
}

func (s *MethodsPublicTestSuite) TestRotateKey() {
	var written []types.BuildKey
	tests := []struct {
		name         string
		number       int
		setup        func()
		validateFunc func(got types.BuildKey, err error)
	}{
		{
			name:   "when the controller signs with the key, it makes a key with the next number",
			number: 2,
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key1, key2}, nil)
				gomock.InOrder(
					s.key.EXPECT().PublicKey().Return(pub),
					s.key.EXPECT().Make(gomock.Any()).Return(nil),
					s.key.EXPECT().PublicKey().Return(pki.PublicKey{1, 7}),
				)
				s.changed([]types.BuildKey{key1, key2}, &written, nil)
			},
			validateFunc: func(got types.BuildKey, err error) {
				s.Require().NoError(err)
				s.Equal(3, got.Number)
				s.True(got.Signs)
				s.Len(written, 3)
				s.Equal(key2, written[1])
			},
		},
		{
			name:   "when the fleet has no such key, it is ErrNotFound",
			number: 9,
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key1, key2}, nil)
			},
			validateFunc: func(_ types.BuildKey, err error) {
				s.ErrorIs(err, build.ErrNotFound)
				s.EqualError(err, "the fleet has no build key 9")
			},
		},
		{
			name:   "when the controller signs with a different key, it is ErrNotSigning",
			number: 1,
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key1, key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
			},
			validateFunc: func(_ types.BuildKey, err error) {
				s.ErrorIs(err, build.ErrNotSigning)
				s.EqualError(err, "this controller does not sign with build key 1: rotate a "+
					"key on the controller that signs with it")
			},
		},
		{
			name:   "when the controller signs with no key, it is ErrNotSigning",
			number: 1,
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key1}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
			},
			validateFunc: func(_ types.BuildKey, err error) {
				s.ErrorIs(err, build.ErrNotSigning)
			},
		},
		{
			name:   "when the keys do not read, it makes no key",
			number: 2,
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ types.BuildKey, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			written = nil
			tc.setup()

			tc.validateFunc(
				build.RotateKey(s.ctx, s.deps(), build.KeyRotateInput{Number: tc.number}),
			)
		})
	}
}

func (s *MethodsPublicTestSuite) TestRevokeKey() {
	var written []types.BuildKey
	earlier := key1
	earlier.RevokedAt, earlier.RevokedBy = at.Add(-time.Hour), "bob"
	tests := []struct {
		name         string
		list         []types.BuildKey
		number       int
		err          error
		validateFunc func(got types.BuildKey, err error)
	}{
		{
			name:   "when the fleet has the key, it is revoked by the subject at the time",
			list:   []types.BuildKey{key1, key2},
			number: 2,
			validateFunc: func(got types.BuildKey, err error) {
				s.Require().NoError(err)
				want := key2
				want.RevokedAt, want.RevokedBy = at, "alice"
				s.Equal(want, got)
				s.Equal([]types.BuildKey{key1, want}, written)
			},
		},
		{
			name:   "when the key is revoked, it keeps its first revocation",
			list:   []types.BuildKey{earlier},
			number: 1,
			validateFunc: func(got types.BuildKey, err error) {
				s.Require().NoError(err)
				s.Equal(earlier, got)
			},
		},
		{
			name:   "when the fleet has no such key, it is ErrNotFound, and it writes nothing",
			list:   []types.BuildKey{key1},
			number: 9,
			validateFunc: func(_ types.BuildKey, err error) {
				s.ErrorIs(err, build.ErrNotFound)
				s.EqualError(err, "the fleet has no build key 9")
				s.Nil(written)
			},
		},
		{
			name:   "when the keys do not write, it is the error",
			list:   []types.BuildKey{key1},
			number: 1,
			err:    errBoom,
			validateFunc: func(_ types.BuildKey, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			written = nil
			s.changed(tc.list, &written, tc.err)

			tc.validateFunc(
				build.RevokeKey(s.ctx, s.deps(), build.KeyRevokeInput{Number: tc.number}),
			)
		})
	}
}

func (s *MethodsPublicTestSuite) TestSign() {
	raid := types.BuildModule{
		Module: "github.com/acme/gohai-raid", ModuleVersion: "v1.2.0", Sum: "h1:raid=",
	}
	// part is the extension of module, with its declared powers.
	part := types.ExtensionPart{
		Name: "acme.backup", Kind: types.ExtensionBehavior, Module: module.Module,
		Powers: types.ExtensionPowers{ReadsFiles: []string{"/etc/backup.conf"}},
	}
	raidPart := types.ExtensionPart{
		Name: "acme.raid", Kind: types.ExtensionCollector, Module: raid.Module,
	}
	var kept types.BuildSignature
	var attrs []attribute.KeyValue
	tests := []struct {
		name         string
		in           build.SignatureRequest
		setup        func()
		validateFunc func(got types.BuildSignature, err error)
	}{
		{
			name: "when the controller has a key that signs, it signs the build and keeps it, " +
				"and the answer has the key and its endorsement",
			in: build.SignatureRequest{
				SHA256: "9b74", Release: "v1.4.0", Extensions: []types.BuildModule{module, raid},
			},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key1, key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ExtensionApprovals(gomock.Any()).Return([]types.ExtensionApproval{
					approval(raid, types.ExtensionApproved),
					approval(module, types.ExtensionApproved),
				}, nil)
				s.jobs.EXPECT().PutBuildSignature(gomock.Any(), gomock.Any()).
					DoAndReturn(func(_ context.Context, sig types.BuildSignature) error {
						kept = sig

						return nil
					})
			},
			validateFunc: func(got types.BuildSignature, err error) {
				s.Require().NoError(err)
				s.Empty(attrs)
				want := types.BuildSignature{
					Key: 2, SHA256: "9b74", Release: "v1.4.0",
					Extensions: []types.BuildModule{raid, module},
					SignedBy:   "alice", SignedAt: at,
				}
				want.Signature = append([]byte("build:"), buildkey.Statement(want)...)
				s.Equal(want, kept)
				want.PublicKey = pub
				want.Endorsement = append([]byte("controller:"), buildkey.KeyStatement(2, pub)...)
				s.Equal(want, got)
			},
		},
		{
			name: "when the signer does not sign with the build key, it is the error, and " +
				"no signature is kept",
			in: build.SignatureRequest{SHA256: "9b74"},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key = mocks.NewMockKey(s.ctrl)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, nil)
				s.key.EXPECT().Sign(gomock.Any(), gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, errBoom)
				s.Empty(kept)
			},
		},
		{
			name: "when the signer does not endorse with the controller key, it is the error",
			in:   build.SignatureRequest{SHA256: "9b74"},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().PutBuildSignature(gomock.Any(), gomock.Any()).Return(nil)
				s.controller = mocks.NewMockSigner(s.ctrl)
				s.controller.EXPECT().SignContext(gomock.Any(), gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(got types.BuildSignature, err error) {
				s.ErrorIs(err, errBoom)
				s.Empty(got.Endorsement)
			},
		},
		{
			name: "when the build has no extension, the list is empty, not absent",
			in:   build.SignatureRequest{SHA256: "9b74"},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().PutBuildSignature(gomock.Any(), gomock.Any()).Return(nil)
			},
			validateFunc: func(got types.BuildSignature, err error) {
				s.Require().NoError(err)
				s.NotNil(got.Extensions)
				s.Empty(got.Extensions)
			},
		},
		{
			name: "when the controller has no key that signs, it is ErrNoKey, and it keeps nothing",
			in:   build.SignatureRequest{SHA256: "9b74"},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key1}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, build.ErrNoKey)
				s.EqualError(err, "this controller has no build key that signs: osapi client "+
					"build key create makes one")
			},
		},
		{
			name: "when the keys do not read, it signs nothing",
			in:   build.SignatureRequest{SHA256: "9b74"},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the signature does not write, it is the error",
			in:   build.SignatureRequest{SHA256: "9b74"},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().PutBuildSignature(gomock.Any(), gomock.Any()).Return(errBoom)
			},
			validateFunc: func(got types.BuildSignature, err error) {
				s.ErrorIs(err, errBoom)
				s.Zero(got)
			},
		},
		{
			name: "when the deny list disables the extension of a module at its version, it is " +
				"ErrDenied with the module and the reason, it keeps nothing, and the span has " +
				"the module and no key",
			in: build.SignatureRequest{
				SHA256:     "9b74",
				Extensions: []types.BuildModule{raid, module},
			},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).
					Return([]types.ExtensionDenial{denial("v0.4.0")}, nil)
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
					{Hostname: "web-01", Extensions: []types.Extension{reported("v0.3.0")}},
				}, nil)
				s.jobs.EXPECT().ListComponents(gomock.Any()).Return(nil, nil)
			},
			validateFunc: func(got types.BuildSignature, err error) {
				s.ErrorIs(err, build.ErrDenied)
				s.EqualError(err, "the build has the module github.com/acme/osapi-backup@v0.4.0: "+
					"the extension acme.backup@v0.4.0 is disabled in the fleet, by bob at "+
					"2026-12-27T10:00:00Z: it deletes the wrong backups; osapi client extension "+
					"enable --name acme.backup --version v0.4.0 turns it on")
				s.Zero(got)
				s.Zero(kept)
				s.Equal([]attribute.KeyValue{
					build.AttrDenied.String("github.com/acme/osapi-backup@v0.4.0"),
				}, attrs)
			},
		},
		{
			name: "when the deny list disables a different version of the module, it signs",
			in:   build.SignatureRequest{SHA256: "9b74", Extensions: []types.BuildModule{module}},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).
					Return([]types.ExtensionDenial{denial("v0.3.0")}, nil)
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
					{Hostname: "web-01", Extensions: []types.Extension{reported("v0.3.0")}},
				}, nil)
				s.jobs.EXPECT().ListComponents(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ExtensionApprovals(gomock.Any()).Return([]types.ExtensionApproval{
					approval(module, types.ExtensionApproved),
				}, nil)
				s.jobs.EXPECT().PutBuildSignature(gomock.Any(), gomock.Any()).Return(nil)
			},
			validateFunc: func(got types.BuildSignature, err error) {
				s.Require().NoError(err)
				s.Equal([]types.BuildModule{module}, got.Extensions)
				s.Empty(attrs)
			},
		},
		{
			name: "when an entry with no version disables the extension that a controller " +
				"reports, it refuses each version of its module",
			in: build.SignatureRequest{SHA256: "9b74", Extensions: []types.BuildModule{module}},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).
					Return([]types.ExtensionDenial{denial("")}, nil)
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ListComponents(gomock.Any()).Return([]job.ComponentRegistration{
					{Hostname: "ops-01", Extensions: []types.Extension{reported("v0.3.0")}},
				}, nil)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, build.ErrDenied)
				s.EqualError(err, "the build has the module github.com/acme/osapi-backup@v0.4.0: "+
					"the extension acme.backup is disabled in the fleet, by bob at "+
					"2026-12-27T10:00:00Z: it deletes the wrong backups; osapi client extension "+
					"enable --name acme.backup turns it on")
			},
		},
		{
			name: "when no host reports the extension of the entry in the module of the build, " +
				"it signs",
			in: build.SignatureRequest{SHA256: "9b74", Extensions: []types.BuildModule{module}},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).
					Return([]types.ExtensionDenial{denial("")}, nil)
				other := reported("v0.4.0")
				other.Module = "github.com/acme/osapi-other"
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
					{Hostname: "web-01", Extensions: []types.Extension{other}},
				}, nil)
				s.jobs.EXPECT().ListComponents(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ExtensionApprovals(gomock.Any()).Return([]types.ExtensionApproval{
					approval(module, types.ExtensionApproved),
				}, nil)
				s.jobs.EXPECT().PutBuildSignature(gomock.Any(), gomock.Any()).Return(nil)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.Require().NoError(err)
				s.Empty(attrs)
			},
		},
		{
			name: "when a part of the request is the extension of an entry, it refuses its " +
				"module that no host reports",
			in: build.SignatureRequest{
				SHA256: "9b74", Extensions: []types.BuildModule{module},
				Parts: []types.ExtensionPart{part},
			},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).
					Return([]types.ExtensionDenial{denial("")}, nil)
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ListComponents(gomock.Any()).Return(nil, nil)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, build.ErrDenied)
			},
		},
		{
			name: "when the approval list has no entry of a module, it asks for one with the " +
				"parts of the module, the subject and the time, and is ErrPending with the ID " +
				"and the command, and the span has the module",
			in: build.SignatureRequest{
				SHA256: "9b74", Extensions: []types.BuildModule{raid, module},
				Parts: []types.ExtensionPart{part, raidPart},
			},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ExtensionApprovals(gomock.Any()).Return([]types.ExtensionApproval{
					approval(raid, types.ExtensionApproved),
				}, nil)
				s.jobs.EXPECT().RequestExtensionApprovals(gomock.Any(), []types.ExtensionApproval{{
					Module: module.Module, ModuleVersion: "v0.4.0", Sum: "h1:backup=",
					Parts:       []types.ExtensionPart{part},
					RequestedBy: "alice", RequestedAt: at,
				}}).Return([]types.ExtensionApproval{{
					ID: "cb9d237c8a48b7f7", State: types.ExtensionPending, Module: module.Module,
					ModuleVersion: "v0.4.0", Sum: "h1:backup=",
				}}, nil)
			},
			validateFunc: func(got types.BuildSignature, err error) {
				s.ErrorIs(err, build.ErrPending)
				s.EqualError(err, "the build waits for an approval of "+
					"github.com/acme/osapi-backup@v0.4.0 (request cb9d237c8a48b7f7): an admin "+
					"approves each with osapi client extension approval approve --id <request>, "+
					"then signs the build again")
				s.Zero(got)
				s.Zero(kept)
				s.Equal([]attribute.KeyValue{
					build.AttrPending.StringSlice([]string{"github.com/acme/osapi-backup@v0.4.0"}),
				}, attrs)
			},
		},
		{
			name: "when an admin approved the module with a different hash, it asks for an " +
				"approval of this hash",
			in: build.SignatureRequest{SHA256: "9b74", Extensions: []types.BuildModule{module}},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, nil)
				other := module
				other.Sum = "h1:other="
				s.jobs.EXPECT().ExtensionApprovals(gomock.Any()).Return([]types.ExtensionApproval{
					approval(other, types.ExtensionApproved),
				}, nil)
				s.jobs.EXPECT().RequestExtensionApprovals(gomock.Any(), gomock.Len(1)).
					Return([]types.ExtensionApproval{approval(module, types.ExtensionPending)}, nil)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, build.ErrPending)
			},
		},
		{
			name: "when the entry of a module is pending, it asks for nothing more, and is " +
				"ErrPending",
			in: build.SignatureRequest{SHA256: "9b74", Extensions: []types.BuildModule{module}},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ExtensionApprovals(gomock.Any()).Return([]types.ExtensionApproval{
					approval(module, types.ExtensionPending),
				}, nil)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, build.ErrPending)
				s.ErrorContains(err, "(request 3f2a9c1d0b7e4a56)")
			},
		},
		{
			name: "when an admin denied the module at its version with its hash, it is " +
				"ErrDenied with who, when and why, and the span has the module",
			in: build.SignatureRequest{SHA256: "9b74", Extensions: []types.BuildModule{module}},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ExtensionApprovals(gomock.Any()).Return([]types.ExtensionApproval{
					approval(module, types.ExtensionDenied),
				}, nil)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, build.ErrDenied)
				s.EqualError(err, "the build has the module github.com/acme/osapi-backup@v0.4.0, "+
					"which bob denied at 2026-12-27T10:00:00Z: it reads the keys")
				s.Equal([]attribute.KeyValue{
					build.AttrDenied.String("github.com/acme/osapi-backup@v0.4.0"),
				}, attrs)
			},
		},
		{
			name: "when a module has no go.sum hash, it is ErrNoSum, and it reads no approval",
			in: build.SignatureRequest{SHA256: "9b74", Extensions: []types.BuildModule{{
				Module: module.Module, ModuleVersion: "(devel)",
			}}},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, nil)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, build.ErrNoSum)
				s.EqualError(err, "the module github.com/acme/osapi-backup@(devel) has no go.sum "+
					"hash, and an approval covers a module at a version with its hash: build it at "+
					"a version, or install the build with --allow-unsigned")
			},
		},
		{
			name: "when the approval list does not read, it signs nothing",
			in:   build.SignatureRequest{SHA256: "9b74", Extensions: []types.BuildModule{module}},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ExtensionApprovals(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, errBoom)
				s.EqualError(err, "the approval list of the extensions does not read")
			},
		},
		{
			name: "when the request for an approval does not write, it signs nothing",
			in:   build.SignatureRequest{SHA256: "9b74", Extensions: []types.BuildModule{module}},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ExtensionApprovals(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().RequestExtensionApprovals(gomock.Any(), gomock.Any()).
					Return(nil, errBoom)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, errBoom)
				s.Zero(kept)
			},
		},
		{
			name: "when the deny list does not read, it signs nothing",
			in:   build.SignatureRequest{SHA256: "9b74", Extensions: []types.BuildModule{module}},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, errBoom)
				s.EqualError(err, "the deny list of the extensions does not read")
			},
		},
		{
			name: "when the agents do not read, it signs nothing",
			in:   build.SignatureRequest{SHA256: "9b74", Extensions: []types.BuildModule{module}},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).
					Return([]types.ExtensionDenial{denial("")}, nil)
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the controllers do not read, it signs nothing",
			in:   build.SignatureRequest{SHA256: "9b74", Extensions: []types.BuildModule{module}},
			setup: func() {
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.key.EXPECT().PublicKey().Return(pub)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).
					Return([]types.ExtensionDenial{denial("")}, nil)
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ListComponents(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			kept = types.BuildSignature{}
			tc.setup()
			// The span of the request: refuse puts AttrDenied on it.
			recorder := tracetest.NewSpanRecorder()
			ctx, span := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)).
				Tracer("test").Start(s.ctx, "request")
			got, err := build.Sign(ctx, s.deps(), build.SignatureCreateInput{Body: tc.in})
			span.End()
			attrs = recorder.Ended()[0].Attributes()

			tc.validateFunc(got, err)
		})
	}
}

// denial is the entry of the tests that disables acme.backup at version, or
// at each version when version is empty.
func denial(
	version string,
) types.ExtensionDenial {
	return types.ExtensionDenial{
		Name: "acme.backup", Version: version, By: "bob", At: at,
		Reason: "it deletes the wrong backups",
	}
}

// reported is acme.backup, of the module of the tests, at version, as a host
// reports it.
func reported(
	version string,
) types.Extension {
	return types.Extension{Name: "acme.backup", Module: module.Module, ModuleVersion: version}
}

func (s *MethodsPublicTestSuite) TestGetSignature() {
	stored := types.BuildSignature{Key: 2, SHA256: "9b74", Signature: []byte{5}}
	revoked := key2
	revoked.RevokedAt = at
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(got types.BuildSignature, err error)
	}{
		{
			name: "when the build has a signature of a key that is not revoked, it is the " +
				"signature with the key and its endorsement",
			setup: func() {
				s.jobs.EXPECT().BuildSignature(gomock.Any(), "9b74").Return(stored, nil)
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key1, key2}, nil)
			},
			validateFunc: func(got types.BuildSignature, err error) {
				s.Require().NoError(err)
				want := stored
				want.PublicKey = pub
				want.Endorsement = append([]byte("controller:"), buildkey.KeyStatement(2, pub)...)
				s.Equal(want, got)
			},
		},
		{
			name: "when the signer does not endorse with the controller key, it is the error",
			setup: func() {
				s.jobs.EXPECT().BuildSignature(gomock.Any(), "9b74").Return(stored, nil)
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key2}, nil)
				s.controller = mocks.NewMockSigner(s.ctrl)
				s.controller.EXPECT().SignContext(gomock.Any(), gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the build has no signature, it is ErrNotFound with the words of the store",
			setup: func() {
				s.jobs.EXPECT().BuildSignature(gomock.Any(), "9b74").
					Return(types.BuildSignature{}, errors.Join(job.ErrNotFound, errors.New("none")))
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, build.ErrNotFound)
				s.ErrorContains(err, "none")
			},
		},
		{
			name: "when the signature does not read, it is the error",
			setup: func() {
				s.jobs.EXPECT().BuildSignature(gomock.Any(), "9b74").
					Return(types.BuildSignature{}, errBoom)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, errBoom)
				s.NotErrorIs(err, build.ErrNotFound)
			},
		},
		{
			name: "when the keys do not read, it is the error",
			setup: func() {
				s.jobs.EXPECT().BuildSignature(gomock.Any(), "9b74").Return(stored, nil)
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the fleet does not have the key, it is ErrNotFound",
			setup: func() {
				s.jobs.EXPECT().BuildSignature(gomock.Any(), "9b74").Return(stored, nil)
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{key1}, nil)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, build.ErrNotFound)
				s.EqualError(err, "the fleet has no build key 2, which signed the build")
			},
		},
		{
			name: "when the key is revoked, it is ErrRevoked",
			setup: func() {
				s.jobs.EXPECT().BuildSignature(gomock.Any(), "9b74").Return(stored, nil)
				s.jobs.EXPECT().BuildKeys(gomock.Any()).Return([]types.BuildKey{revoked}, nil)
			},
			validateFunc: func(_ types.BuildSignature, err error) {
				s.ErrorIs(err, build.ErrRevoked)
				s.EqualError(err, "build key 2, which signed the build, is revoked: sign the "+
					"build again")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()

			tc.validateFunc(build.GetSignature(s.ctx, s.deps(),
				build.SignatureGetInput{SHA256: "9b74"}))
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) { suite.Run(t, new(MethodsPublicTestSuite)) }
