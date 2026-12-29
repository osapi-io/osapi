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

package extension_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/internal/cli/command"
	"github.com/osapi-io/osapi/internal/controller/endpoints/extension"
	"github.com/osapi-io/osapi/internal/controller/endpoints/extension/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type MethodsPublicTestSuite struct {
	suite.Suite

	ctrl       *gomock.Controller
	jobs       *mocks.MockJobs
	extensions *mocks.MockExtensions
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.jobs = mocks.NewMockJobs(s.ctrl)
	s.extensions = mocks.NewMockExtensions(s.ctrl)
	// The check of each hash says verified for a hash, and devel for none.
	s.extensions.EXPECT().Verify(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, items []types.Extension) []types.Extension {
			out := append([]types.Extension(nil), items...)
			for i := range out {
				out[i].SumStatus = types.SumVerified
				if out[i].Sum == "" {
					out[i].SumStatus = types.SumDevel
				}
			}

			return out
		}).AnyTimes()
}

func (s *MethodsPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
	extension.ResetNow()
}

func (s *MethodsPublicTestSuite) deps() extension.Deps {
	return extension.Deps{Jobs: s.jobs, Extensions: s.extensions}
}

// ext is an extension of the tests at version, with a hash of the version.
func ext(
	name string,
	version string,
) types.Extension {
	return types.Extension{
		Name: name, Kind: types.ExtensionBehavior,
		Module: "github.com/acme/osapi-backup", ModuleVersion: version, Sum: "h1:" + version,
	}
}

var errBoom = errors.New("nats: timeout")

// denied is the entry that disables acme.backup at v0.4.0.
var denied = types.ExtensionDenial{
	Name: "acme.backup", Version: "v0.4.0", Reason: "a bug", By: "alice",
	At: time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC),
}

func (s *MethodsPublicTestSuite) TestList() {
	fleet := func() {
		s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
			{
				Hostname: "web-02",
				Extensions: []types.Extension{
					ext("acme.backup", "v0.10.0"),
					ext("acme.zip", "v1.0.0"),
				},
			},
			{Hostname: "web-01", Extensions: []types.Extension{ext("acme.backup", "v0.4.0")}},
			{Hostname: "web-03", Extensions: []types.Extension{ext("acme.backup", "v0.10.0")}},
		}, nil)
		s.jobs.EXPECT().ListComponents(gomock.Any()).Return([]job.ComponentRegistration{
			{
				Type: "controller", Hostname: "controller-1",
				Extensions: []types.Extension{ext("acme.backup", "v0.10.0")},
			},
			{
				Type:       "nats",
				Hostname:   "nats-1",
				Extensions: []types.Extension{ext("acme.nats", "v1")},
			},
		}, nil)
		s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return([]types.ExtensionDenial{denied}, nil)
	}
	tests := []struct {
		name         string
		scope        []string
		setup        func()
		validateFunc func(extension.ListResponse, error)
	}{
		{
			name: "when the fleet has extensions, each version is an item with its hosts, " +
				"by name and then by version",
			setup: fleet,
			validateFunc: func(got extension.ListResponse, err error) {
				s.Require().NoError(err)
				s.Equal(3, got.TotalItems)
				s.Equal(extension.Item{
					Name: "acme.backup", Kind: types.ExtensionBehavior, Vendor: "acme",
					Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.4.0",
					Sum: "h1:v0.4.0", SumStatus: types.SumVerified, Hosts: []string{"web-01"},
					Disabled: &denied,
				}, got.Items[0])
				s.Equal(extension.Item{
					Name: "acme.backup", Kind: types.ExtensionBehavior, Vendor: "acme",
					Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.10.0",
					Sum: "h1:v0.10.0", SumStatus: types.SumVerified,
					Hosts: []string{"web-02", "web-03"}, Controllers: []string{"controller-1"},
				}, got.Items[1])
				s.Equal("acme.zip", got.Items[2].Name)
				s.Equal([]string{"web-02"}, got.Items[2].Hosts)
			},
		},
		{
			name:  "when the token has a scope, only the agents of its hosts count, and no controller",
			scope: []string{"web-02"},
			setup: fleet,
			validateFunc: func(got extension.ListResponse, err error) {
				s.Require().NoError(err)
				s.Equal(2, got.TotalItems)
				s.Equal([]string{"web-02"}, got.Items[0].Hosts)
				s.Empty(got.Items[0].Controllers)
			},
		},
		{
			name: "when a version has two hashes, as two builds of one checkout, each is an item",
			setup: func() {
				devel := ext("acme.backup", "(devel)")
				other := devel
				other.Sum = "h1:other="
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return([]job.AgentInfo{
					{Hostname: "web-01", Extensions: []types.Extension{devel}},
					{Hostname: "web-02", Extensions: []types.Extension{other}},
				}, nil)
				s.jobs.EXPECT().ListComponents(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, nil)
			},
			validateFunc: func(got extension.ListResponse, err error) {
				s.Require().NoError(err)
				s.Equal(2, got.TotalItems)
			},
		},
		{
			name: "when no host has an extension, the list is empty, not null",
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ListComponents(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, nil)
			},
			validateFunc: func(got extension.ListResponse, err error) {
				s.Require().NoError(err)
				s.NotNil(got.Items)
				s.Zero(got.TotalItems)
			},
		},
		{
			name: "when the agents cannot be read, it is the error",
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ extension.ListResponse, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the deny list cannot be read, it is the error",
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ListComponents(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ExtensionDenials(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ extension.ListResponse, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the controllers cannot be read, it is the error",
			setup: func() {
				s.jobs.EXPECT().ListAgents(gomock.Any()).Return(nil, nil)
				s.jobs.EXPECT().ListComponents(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ extension.ListResponse, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			ctx := authtoken.WithTargets(context.Background(), tc.scope)
			tc.validateFunc(extension.List(ctx, s.deps(), extension.ListInput{}))
		})
	}
}

func (s *MethodsPublicTestSuite) TestDisable() {
	tests := []struct {
		name         string
		in           extension.DisableInput
		err          error
		validateFunc func(got types.ExtensionDenial, err error)
	}{
		{
			name: "when a person disables a version, the entry has who, when in UTC and why",
			in: extension.DisableInput{
				Name: "acme.backup",
				Body: extension.DisableRequest{Version: "v0.4.0", Reason: "a bug"},
			},
			validateFunc: func(got types.ExtensionDenial, err error) {
				s.Require().NoError(err)
				s.Equal(types.ExtensionDenial{
					Name: "acme.backup", Version: "v0.4.0", Reason: "a bug", By: "alice",
					At: time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC),
				}, got)
			},
		},
		{
			name: "when the deny list cannot be written, it is the error",
			in: extension.DisableInput{
				Name: "acme.backup", Body: extension.DisableRequest{Reason: "a bug"},
			},
			err: errBoom,
			validateFunc: func(_ types.ExtensionDenial, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			extension.SetNow(time.Date(2026, 12, 27, 10, 0, 0, 0, time.FixedZone("x", 3600)))
			var got types.ExtensionDenial
			s.jobs.EXPECT().DisableExtension(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, d types.ExtensionDenial) error {
					got = d

					return tc.err
				})
			ctx := authtoken.WithSubject(context.Background(), "alice")

			_, err := extension.Disable(ctx, s.deps(), tc.in)

			tc.validateFunc(got, err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestEnable() {
	tests := []struct {
		name         string
		err          error
		validateFunc func(err error)
	}{
		{
			name: "when the deny list has the entry, it takes it off",
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when the deny list has no entry, it is ErrNotFound with the words of the list",
			err: fmt.Errorf(
				"%w: the deny list has no entry of acme.backup@v0.4.0",
				job.ErrNotFound,
			),
			validateFunc: func(err error) {
				s.ErrorIs(err, extension.ErrNotFound)
				s.ErrorContains(err, "no entry of acme.backup@v0.4.0")
			},
		},
		{
			name: "when the deny list cannot be written, it is the error",
			err:  errBoom,
			validateFunc: func(err error) {
				s.ErrorIs(err, errBoom)
				s.NotErrorIs(err, extension.ErrNotFound)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.jobs.EXPECT().EnableExtension(gomock.Any(), "acme.backup", "v0.4.0").Return(tc.err)

			_, err := extension.Enable(context.Background(), s.deps(), extension.EnableInput{
				Name: "acme.backup", Body: extension.EnableRequest{Version: "v0.4.0"},
			})

			tc.validateFunc(err)
		})
	}
}

// The entries of the approval list of the tests.
var (
	pendingBackup = types.ExtensionApproval{
		ID: "cb9d237c8a48b7f7", State: types.ExtensionPending,
		Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.5.0", Sum: "h1:backup=",
		Parts: []types.ExtensionPart{{
			Name: "acme.backup", Kind: types.ExtensionBehavior,
			Powers: types.ExtensionPowers{RunsAsRoot: []string{"mount"}},
		}},
	}
	pendingAudit = types.ExtensionApproval{
		ID: "11aa", State: types.ExtensionPending,
		Module: "github.com/acme/osapi-audit", ModuleVersion: "v1.0.0",
		Parts: []types.ExtensionPart{{Name: "acme.audit"}},
	}
	approvedBackup = types.ExtensionApproval{
		ID: "22bb", State: types.ExtensionApproved,
		Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.4.0",
		Parts: []types.ExtensionPart{{Name: "acme.backup"}},
	}
	disabledRaid = types.ExtensionApproval{
		ID: "33cc", State: types.ExtensionDenied, Parts: []types.ExtensionPart{{Name: "acme.raid"}},
	}
	disabledDisk = types.ExtensionApproval{
		ID: "44dd", State: types.ExtensionDenied, Parts: []types.ExtensionPart{{Name: "acme.disk"}},
	}
)

func (s *MethodsPublicTestSuite) TestListApprovals() {
	all := []types.ExtensionApproval{
		disabledRaid, approvedBackup, pendingBackup, disabledDisk, pendingAudit,
	}
	tests := []struct {
		name         string
		in           extension.ApprovalListInput
		err          error
		validateFunc func(got extension.ApprovalList, err error)
	}{
		{
			name: "when the list has entries, they are pending, then approved, then denied, " +
				"each by module and name, with the count of each state",
			validateFunc: func(got extension.ApprovalList, err error) {
				s.Require().NoError(err)
				s.Equal(extension.ApprovalList{
					TotalItems: 5,
					StateCounts: map[types.ExtensionApprovalState]int{
						types.ExtensionPending: 2, types.ExtensionApproved: 1,
						types.ExtensionDenied: 2,
					},
					Items: []types.ExtensionApproval{
						pendingAudit, pendingBackup, approvedBackup, disabledDisk, disabledRaid,
					},
				}, got)
			},
		},
		{
			name: "when the CLI prints the list, its heading is the approvals",
			validateFunc: func(got extension.ApprovalList, err error) {
				s.Require().NoError(err)
				m := &cli.Markdown{}
				s.Require().NoError(command.Render(m, "extension", got))
				s.Contains(m.String(), "Approvals (5)")
			},
		},
		{
			name: "when a state filters the list, the counts are of each state",
			in:   extension.ApprovalListInput{State: types.ExtensionPending},
			validateFunc: func(got extension.ApprovalList, err error) {
				s.Require().NoError(err)
				s.Equal(2, got.TotalItems)
				s.Equal([]types.ExtensionApproval{pendingAudit, pendingBackup}, got.Items)
				s.Equal(2, got.StateCounts[types.ExtensionDenied])
			},
		},
		{
			name: "when the list does not read, it is the error",
			err:  errBoom,
			validateFunc: func(_ extension.ApprovalList, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.jobs.EXPECT().ExtensionApprovals(gomock.Any()).Return(all, tc.err)

			tc.validateFunc(extension.ListApprovals(context.Background(), s.deps(), tc.in))
		})
	}
}

func (s *MethodsPublicTestSuite) TestGetApproval() {
	tests := []struct {
		name         string
		id           string
		err          error
		validateFunc func(got types.ExtensionApproval, err error)
	}{
		{
			name: "when the list has the ID, it is the entry with the powers of its parts",
			id:   "cb9d237c8a48b7f7",
			validateFunc: func(got types.ExtensionApproval, err error) {
				s.Require().NoError(err)
				s.Equal(pendingBackup, got)
			},
		},
		{
			name: "when the list has no entry of the ID, it is ErrNoApproval",
			id:   "0000",
			validateFunc: func(_ types.ExtensionApproval, err error) {
				s.ErrorIs(err, extension.ErrNoApproval)
				s.EqualError(err, "the approval list has no entry 0000: osapi client extension "+
					"approval list has each one")
			},
		},
		{
			name: "when the list does not read, it is the error",
			err:  errBoom,
			validateFunc: func(_ types.ExtensionApproval, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.jobs.EXPECT().ExtensionApprovals(gomock.Any()).
				Return([]types.ExtensionApproval{approvedBackup, pendingBackup}, tc.err)

			tc.validateFunc(extension.GetApproval(context.Background(), s.deps(),
				extension.ApprovalInput{ID: tc.id}))
		})
	}
}

func (s *MethodsPublicTestSuite) TestApprove() {
	tests := []struct {
		name         string
		err          error
		validateFunc func(got types.ExtensionApproval, err error)
	}{
		{
			name: "when the entry is pending, it is approved by the subject at the time, in UTC",
			validateFunc: func(got types.ExtensionApproval, err error) {
				s.Require().NoError(err)
				s.Equal(types.ExtensionApproval{
					ID: "cb9d237c8a48b7f7", State: types.ExtensionApproved, DecidedBy: "bob",
					DecidedAt: time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC),
				}, got)
			},
		},
		{
			name: "when the list has no pending entry of the ID, it is ErrNotPending with the " +
				"words of the list and the command that lists them",
			err: fmt.Errorf("%w: the approval list has no pending entry cb9d237c8a48b7f7",
				job.ErrNotFound),
			validateFunc: func(_ types.ExtensionApproval, err error) {
				s.ErrorIs(err, extension.ErrNotPending)
				s.EqualError(err, "not found: the approval list has no pending entry "+
					"cb9d237c8a48b7f7: osapi client extension approval list --state pending has "+
					"each one")
			},
		},
		{
			name: "when the list cannot be written, it is the error",
			err:  errBoom,
			validateFunc: func(_ types.ExtensionApproval, err error) {
				s.ErrorIs(err, errBoom)
				s.NotErrorIs(err, extension.ErrNotPending)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			extension.SetNow(time.Date(2026, 12, 27, 10, 0, 0, 0, time.FixedZone("x", 3600)))
			var got types.ExtensionApproval
			s.jobs.EXPECT().DecideExtensionApproval(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, d types.ExtensionApproval) (types.ExtensionApproval, error) {
					got = d

					return d, tc.err
				})
			ctx := authtoken.WithSubject(context.Background(), "bob")

			_, err := extension.Approve(ctx, s.deps(),
				extension.ApproveInput{ID: "cb9d237c8a48b7f7"})

			tc.validateFunc(got, err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestRefuseRequester() {
	list := []types.ExtensionApproval{
		{ID: "cb9d237c8a48b7f7", State: types.ExtensionPending, RequestedBy: "alice"},
		{ID: "0a1b2c3d4e5f6a7b", State: types.ExtensionPending},
	}
	tests := []struct {
		name    string
		subject string
		id      string
		err     error
		// status is the status of the span of the check.
		status       codes.Code
		validateFunc func(error)
	}{
		{
			name:    "when the requester approves, it is refused, with the requester and the setting",
			subject: "alice",
			id:      "cb9d237c8a48b7f7",
			status:  codes.Unset,
			validateFunc: func(err error) {
				s.ErrorContains(err, "alice asked for the signature of the build, and "+
					"controller.extensions.separate_approver needs another admin to approve it "+
					"(rule separate_approver)")
			},
		},
		{
			name:         "when another admin approves, it passes",
			subject:      "bob",
			id:           "cb9d237c8a48b7f7",
			status:       codes.Unset,
			validateFunc: func(err error) { s.NoError(err) },
		},
		{
			name:         "when the entry has no requester, it passes",
			subject:      "alice",
			id:           "0a1b2c3d4e5f6a7b",
			status:       codes.Unset,
			validateFunc: func(err error) { s.NoError(err) },
		},
		{
			name:         "when the list has no entry of the ID, it passes, and the handler answers 404",
			subject:      "alice",
			id:           "ffffffffffffffff",
			status:       codes.Unset,
			validateFunc: func(err error) { s.NoError(err) },
		},
		{
			name:    "when the list cannot be read, it is refused",
			subject: "alice",
			id:      "cb9d237c8a48b7f7",
			err:     errBoom,
			status:  codes.Error,
			validateFunc: func(err error) {
				s.ErrorContains(err, "the controller could not read the approval list of the "+
					"extensions: try again")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.jobs.EXPECT().ExtensionApprovals(gomock.Any()).Return(list, tc.err)
			validation.RegisterLookup(validation.RuleSeparateApprover,
				extension.RefuseRequester(s.deps()))
			defer validation.RegisterLookup(validation.RuleSeparateApprover, nil)
			previous, recorder := otel.GetTracerProvider(), tracetest.NewSpanRecorder()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			defer otel.SetTracerProvider(previous)
			// The check is a child span of the request.
			request, _ := otel.Tracer("test").Start(
				authtoken.WithSubject(context.Background(), tc.subject), "request")

			err := validation.Check(request, extension.ApproveInput{ID: tc.id})

			tc.validateFunc(err)
			s.Require().Len(recorder.Ended(), 1)
			s.Equal("validate.separate_approver", recorder.Ended()[0].Name())
			s.Equal(tc.status, recorder.Ended()[0].Status().Code)
		})
	}
}

func (s *MethodsPublicTestSuite) TestDeny() {
	tests := []struct {
		name         string
		err          error
		validateFunc func(got types.ExtensionApproval, err error)
	}{
		{
			name: "when the entry is pending, it is denied by the subject at the time, with " +
				"the reason",
			validateFunc: func(got types.ExtensionApproval, err error) {
				s.Require().NoError(err)
				s.Equal(types.ExtensionApproval{
					ID: "cb9d237c8a48b7f7", State: types.ExtensionDenied, DecidedBy: "bob",
					DecidedAt: time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC),
					Reason:    "it reads the keys of the agent",
				}, got)
			},
		},
		{
			name: "when the list has no pending entry of the ID, it is ErrNotPending",
			err:  fmt.Errorf("%w: no pending entry", job.ErrNotFound),
			validateFunc: func(_ types.ExtensionApproval, err error) {
				s.ErrorIs(err, extension.ErrNotPending)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			extension.SetNow(time.Date(2026, 12, 27, 10, 0, 0, 0, time.FixedZone("x", 3600)))
			var got types.ExtensionApproval
			s.jobs.EXPECT().DecideExtensionApproval(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, d types.ExtensionApproval) (types.ExtensionApproval, error) {
					got = d

					return d, tc.err
				})
			ctx := authtoken.WithSubject(context.Background(), "bob")

			_, err := extension.Deny(ctx, s.deps(), extension.DenyInput{
				ID:   "cb9d237c8a48b7f7",
				Body: extension.DenyRequest{Reason: "it reads the keys of the agent"},
			})

			tc.validateFunc(got, err)
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) { suite.Run(t, new(MethodsPublicTestSuite)) }
