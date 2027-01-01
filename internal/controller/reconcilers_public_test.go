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

package controller_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/controller"
	"github.com/osapi-io/osapi/internal/reconciler"
	"github.com/osapi-io/osapi/internal/reconcilers/cluster"
	clustermocks "github.com/osapi-io/osapi/internal/reconcilers/cluster/mocks"
	"github.com/osapi-io/osapi/internal/reconcilers/conditions"
	"github.com/osapi-io/osapi/internal/reconcilers/controllerkey"
	controllerkeymocks "github.com/osapi-io/osapi/internal/reconcilers/controllerkey/mocks"
	"github.com/osapi-io/osapi/internal/reconcilers/hostname"
	hostnamemocks "github.com/osapi-io/osapi/internal/reconcilers/hostname/mocks"
	"github.com/osapi-io/osapi/internal/reconcilers/joinrequests"
	"github.com/osapi-io/osapi/internal/reconcilers/keycache"
	keycachemocks "github.com/osapi-io/osapi/internal/reconcilers/keycache/mocks"
	"github.com/osapi-io/osapi/internal/reconcilers/natscert"
	natscertmocks "github.com/osapi-io/osapi/internal/reconcilers/natscert/mocks"
	"github.com/osapi-io/osapi/internal/reconcilers/pendingconfirm"
	pendingconfirmmocks "github.com/osapi-io/osapi/internal/reconcilers/pendingconfirm/mocks"
	"github.com/osapi-io/osapi/internal/reconcilers/renewrequests"
	"github.com/osapi-io/osapi/internal/reconcilers/revocation"
	revocationmocks "github.com/osapi-io/osapi/internal/reconcilers/revocation/mocks"
	"github.com/osapi-io/osapi/internal/reconcilers/stalemachine"
	stalemachinemocks "github.com/osapi-io/osapi/internal/reconcilers/stalemachine/mocks"
)

type ReconcilersPublicTestSuite struct {
	suite.Suite
}

func TestReconcilersPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ReconcilersPublicTestSuite))
}

// TestProvide holds each closure in provide: a reconciler that got empty
// deps, or the deps of another reconciler, fails its row.
func (s *ReconcilersPublicTestSuite) TestProvide() {
	ctrl := gomock.NewController(s.T())
	host := hostname.Deps{Jobs: hostnamemocks.NewMockFollower(ctrl)}
	revoke := revocation.Deps{Revoker: revocationmocks.NewMockSender(ctrl)}
	stale := stalemachine.Deps{
		Admission: stalemachinemocks.NewMockDeleter(ctrl), After: time.Hour,
		Names: stalemachinemocks.NewMockFreer(ctrl), Grace: 5 * time.Minute,
	}
	key := controllerkey.Deps{Rotation: controllerkeymocks.NewMockStepper(ctrl)}
	cert := natscert.Deps{Rotation: natscertmocks.NewMockStepper(ctrl)}
	cond := conditions.Deps{Registry: "agent-registry", Renotify: time.Minute}
	pending := pendingconfirm.Deps{Jobs: pendingconfirmmocks.NewMockSettler(ctrl)}
	keys := keycache.Deps{Keys: keycachemocks.NewMockForgetter(ctrl)}
	spec := cluster.Deps{Spec: clustermocks.NewMockSpec(ctrl), Install: cluster.Install{}}

	errJoin, errRenew := errors.New("join"), errors.New("renew")

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "each reconciler gets the deps that the controller gives it",
			validateFunc: func() {
				s.Equal(host, reconciler.Lookup(hostname.Reconciler.Name()).Provided())
				s.Equal(revoke, reconciler.Lookup(revocation.Reconciler.Name()).Provided())
				s.Equal(stale, reconciler.Lookup(stalemachine.Reconciler.Name()).Provided())
				s.Equal(key, reconciler.Lookup(controllerkey.Reconciler.Name()).Provided())
				s.Equal(cert, reconciler.Lookup(natscert.Reconciler.Name()).Provided())
				s.Equal(cond, reconciler.Lookup(conditions.Reconciler.Name()).Provided())
				s.Equal(pending, reconciler.Lookup(pendingconfirm.Reconciler.Name()).Provided())
				s.Equal(keys, reconciler.Lookup(keycache.Reconciler.Name()).Provided())
				s.Equal(spec, reconciler.Lookup(cluster.Reconciler.Name()).Provided())
				for d, want := range map[*reconciler.Definition]error{
					reconciler.Lookup(joinrequests.Reconciler.Name()): errJoin, reconciler.Lookup(renewrequests.Reconciler.Name()): errRenew,
				} {
					step, ok := d.Provided().(reconciler.Step)
					s.Require().True(ok)
					s.Equal(want, step(context.Background()))
				}
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Require().NoError(
				controller.ExportProvide(controller.ExportProvided{
					Hostname:      host,
					Revocation:    revoke,
					StaleMachine:  stale,
					ControllerKey: key,
					NATSCert:      cert,
					Conditions:    cond,
					Pending:       pending,
					KeyCache:      keys,
					Cluster:       spec,
					Steps: map[*reconciler.Definition]reconciler.Step{
						reconciler.Lookup(joinrequests.Reconciler.Name()):  func(context.Context) error { return errJoin },
						reconciler.Lookup(renewrequests.Reconciler.Name()): func(context.Context) error { return errRenew },
					},
				}))

			tc.validateFunc()
		})
	}
}
