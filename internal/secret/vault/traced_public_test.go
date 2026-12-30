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

package vault_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/secret/vault/mocks"
)

// secretValue is the value of the tests, which no span and no error has.
const secretValue = "hunter2-do-not-trace"

type TracedPublicTestSuite struct {
	suite.Suite

	ctrl *gomock.Controller
	// inner is the vault that the type of the tests opens, by name.
	inner map[string]*mocks.MockVault
}

func TestTracedPublicTestSuite(t *testing.T) {
	suite.Run(t, new(TracedPublicTestSuite))
}

func (s *TracedPublicTestSuite) SetupTest() {
	s.ctrl = gomock.NewController(s.T())
	s.inner = map[string]*mocks.MockVault{}
	vault.Register(vault.Define[struct{}]("traced", "A store of the tests of the spans", nil,
		func(_ context.Context, _ vault.Env, spec vault.Spec, _ struct{}) (vault.Vault, error) {
			return s.inner[spec.Name], nil
		},
	))
	s.T().Cleanup(func() { vault.Unregister("traced") })
}

// open is the set of the vaults names, each of the type traced, with a new
// mock inside each.
func (s *TracedPublicTestSuite) open(
	names ...string,
) *vault.Set {
	specs := make([]vault.Spec, 0, len(names))
	for _, n := range names {
		s.inner[n] = mocks.NewMockVault(s.ctrl)
		specs = append(specs, vault.Spec{Name: n, Type: "traced"})
	}
	set, err := vault.Open(context.Background(), vault.Env{}, specs)
	s.Require().NoError(err)

	return set
}

// TestSpans: each call of a vault that osapi opened is a span with the
// name of the vault, its type and the key, and no value. An error that has
// the value of the call becomes an error with no value.
func (s *TracedPublicTestSuite) TestSpans() {
	leak := fmt.Errorf("the store refused %s", secretValue)
	tests := []struct {
		name     string
		span     string
		key      string
		call     func(ctx context.Context, v vault.Vault) error
		expect   func(m *mocks.MockVault)
		wantErr  string
		wantKind error
	}{
		{
			name: "when a value is read, the span names the key",
			span: "vault.get",
			key:  "token",
			expect: func(m *mocks.MockVault) {
				m.EXPECT().Get(gomock.Any(), "token").
					Return([]byte(secretValue), vault.Meta{Key: "token"}, nil)
			},
			call: func(ctx context.Context, v vault.Vault) error {
				value, _, err := v.Get(ctx, "token")
				s.Equal([]byte(secretValue), value)

				return err
			},
		},
		{
			name: "when a read fails with the value in its error, the error has no value",
			span: "vault.get",
			key:  "token",
			expect: func(m *mocks.MockVault) {
				m.EXPECT().Get(gomock.Any(), "token").
					Return([]byte(secretValue), vault.Meta{}, leak)
			},
			call: func(ctx context.Context, v vault.Vault) error {
				value, _, err := v.Get(ctx, "token")
				s.Nil(value)

				return err
			},
			wantErr: "get prod/token: the type traced gave an error that has the value",
		},
		{
			name: "when a write fails with the value in its error, the error has no value",
			span: "vault.put",
			key:  "token",
			expect: func(m *mocks.MockVault) {
				m.EXPECT().Put(gomock.Any(), "token", []byte(secretValue)).
					Return(vault.Meta{}, fmt.Errorf("%w: %s", vault.ErrNotFound, secretValue))
			},
			call: func(ctx context.Context, v vault.Vault) error {
				_, err := v.Put(ctx, "token", []byte(secretValue))

				return err
			},
			wantErr:  "put prod/token: the type traced gave an error that has the value",
			wantKind: vault.ErrNotFound,
		},
		{
			name: "when a write fails with no value in its error, it is the error",
			span: "vault.put",
			key:  "token",
			expect: func(m *mocks.MockVault) {
				m.EXPECT().Put(gomock.Any(), "token", []byte(secretValue)).
					Return(vault.Meta{}, errors.New("the store is down"))
			},
			call: func(ctx context.Context, v vault.Vault) error {
				_, err := v.Put(ctx, "token", []byte(secretValue))

				return err
			},
			wantErr: "the store is down",
		},
		{
			name: "when the metadata is read, the span names the key",
			span: "vault.meta",
			key:  "token",
			expect: func(m *mocks.MockVault) {
				m.EXPECT().Meta(gomock.Any(), "token").Return(vault.Meta{}, vault.ErrNotFound)
			},
			call: func(ctx context.Context, v vault.Vault) error {
				_, err := v.Meta(ctx, "token")

				return err
			},
			wantErr:  "secret not found",
			wantKind: vault.ErrNotFound,
		},
		{
			name: "when a key is deleted, the span names the key",
			span: "vault.delete",
			key:  "token",
			expect: func(m *mocks.MockVault) {
				m.EXPECT().Delete(gomock.Any(), "token").Return(nil)
			},
			call: func(ctx context.Context, v vault.Vault) error {
				return v.Delete(ctx, "token")
			},
		},
		{
			name: "when the keys are listed, the span names no key",
			span: "vault.list",
			expect: func(m *mocks.MockVault) {
				m.EXPECT().List(gomock.Any()).Return([]vault.Meta{{Key: "token"}}, nil)
			},
			call: func(ctx context.Context, v vault.Vault) error {
				list, err := v.List(ctx)
				s.Len(list, 1)

				return err
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			recorder := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			defer otel.SetTracerProvider(previous)
			set := s.open("prod")
			tc.expect(s.inner["prod"])
			v, ok := set.Get("prod")
			s.Require().True(ok)

			// A span opens under the request's, as in the controller.
			ctx, root := otel.Tracer("test").Start(context.Background(), "request")
			defer root.End()
			err := tc.call(ctx, v)
			if tc.wantErr == "" {
				s.NoError(err)
			} else {
				s.ErrorContains(err, tc.wantErr)
				s.NotContains(err.Error(), secretValue)
			}
			if tc.wantKind != nil {
				s.ErrorIs(err, tc.wantKind)
			}
			ended := recorder.Ended()
			s.Require().Len(ended, 1)
			s.Equal(tc.span, ended[0].Name())
			attrs := map[string]string{}
			for _, a := range ended[0].Attributes() {
				attrs[string(a.Key)] = a.Value.String()
				s.NotContains(a.Value.String(), secretValue)
			}
			s.NotContains(ended[0].Status().Description, secretValue)
			s.Equal("prod", attrs["osapi.vault.name"])
			s.Equal("traced", attrs["osapi.vault.type"])
			if tc.key != "" {
				s.Equal(tc.key, attrs["osapi.secret.key"])
			}
		})
	}
}

func (s *TracedPublicTestSuite) TestSilent() {
	tests := []struct {
		name string
		// meta is what the read of the probe of each vault gives.
		meta map[string]error
		// hang is a vault whose read waits for the end of its context.
		hang string
		want []string
	}{
		{
			name: "when each vault answers, with a value or ErrNotFound, none is silent",
			meta: map[string]error{"prod": nil, "dev": vault.ErrNotFound},
		},
		{
			name: "when a vault fails, it is silent",
			meta: map[string]error{"prod": nil, "dev": errors.New("connection refused")},
			want: []string{"dev"},
		},
		{
			name: "when a vault does not answer in the time, it is silent, and the others are not",
			meta: map[string]error{"prod": nil},
			hang: "dev",
			want: []string{"dev"},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			set := s.open("prod", "dev")
			for name, err := range tc.meta {
				s.inner[name].EXPECT().Meta(gomock.Any(), vault.ProbeKey).Return(vault.Meta{}, err)
			}
			if tc.hang != "" {
				s.inner[tc.hang].EXPECT().Meta(gomock.Any(), vault.ProbeKey).DoAndReturn(
					func(ctx context.Context, _ string) (vault.Meta, error) {
						<-ctx.Done()

						return vault.Meta{}, ctx.Err()
					})
			}

			start := time.Now()
			got := set.Silent(context.Background(), 50*time.Millisecond)
			s.Equal(tc.want, got)
			s.Less(time.Since(start), 5*time.Second)
		})
	}
}

func (s *TracedPublicTestSuite) TestAnswers() {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "when the probe has metadata, the vault answers", want: true},
		{
			name: "when the probe is not there, the vault answers",
			err:  vault.ErrNotFound,
			want: true,
		},
		{name: "when the read fails, the vault does not answer", err: errors.New("timeout")},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			m := mocks.NewMockVault(s.ctrl)
			m.EXPECT().Meta(gomock.Any(), vault.ProbeKey).Return(vault.Meta{}, tc.err)
			s.Equal(tc.want, vault.Answers(context.Background(), m))
			s.False(strings.Contains(vault.ProbeKey, "."))
		})
	}
}
