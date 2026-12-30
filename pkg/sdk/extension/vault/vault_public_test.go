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
	"testing"

	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	internal "github.com/osapi-io/osapi/internal/secret/vault"
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/extension/vault"
	"github.com/osapi-io/osapi/pkg/sdk/extension/vault/mocks"
)

// store is the config block of the types of the tests.
type store struct {
	Address string `mapstructure:"address" doc:"The address of the store."`
}

type VaultPublicTestSuite struct {
	suite.Suite
}

func TestVaultPublicTestSuite(t *testing.T) {
	suite.Run(t, new(VaultPublicTestSuite))
}

func (s *VaultPublicTestSuite) TearDownSubTest() {
	internal.Unregister("acme.store")
	internal.Unregister("plain")
}

func (s *VaultPublicTestSuite) TestDefine() {
	tests := []struct {
		name      string
		typ       string
		noOpen    bool
		openErr   error
		check     func(store) error
		wantStore bool
		wantErr   string
		wantProb  []string
	}{
		{
			name: "when a type of an extension opens a vault it gets its block and its name, and no store",
			typ:  "acme.store",
		},
		{
			name:     "when the check of the type gives problems, the open refuses with each",
			typ:      "acme.store",
			check:    func(store) error { return errors.Join(errors.New("one"), errors.New("two")) },
			wantProb: []string{"one", "two"},
		},
		{
			name:      "when a built-in type opens a vault it gets the store of osapi",
			typ:       "plain",
			wantStore: true,
		},
		{
			name:    "when the open fails it is the error, with the name of the vault",
			typ:     "acme.store",
			openErr: errors.New("no store"),
			wantErr: `vault "prod": no store`,
		},
		{
			name:    "when there is no open it is an error",
			typ:     "acme.store",
			noOpen:  true,
			wantErr: `vault "prod": the type acme.store has no open`,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			ctrl := gomock.NewController(s.T())
			sealer := mocks.NewMockSealer(ctrl)
			var got vault.Env
			var block store
			open := func(_ context.Context, c store, env vault.Env) (vault.Vault, error) {
				got, block = env, c
				if tt.openErr != nil {
					return nil, tt.openErr
				}

				return mocks.NewMockVault(ctrl), nil
			}
			if tt.noOpen {
				open = nil
			}
			t := vault.Register(vault.Define(tt.typ, "Each secret in the store.", tt.check, open))
			s.Equal(tt.typ, t.Name())

			set, err := internal.Open(context.Background(),
				internal.Env{Bucket: "osapi-secrets", Sealer: sealer},
				[]internal.Spec{{
					Name: "prod", Type: tt.typ,
					Config: map[string]any{"address": "https://store.example.com"},
				}})
			if tt.wantErr != "" {
				s.EqualError(err, tt.wantErr)

				return
			}
			if len(tt.wantProb) > 0 {
				s.ErrorContains(err, "one\ntwo")
				in, _ := internal.Lookup(tt.typ)
				var probs []string
				for _, e := range in.Check(store{}) {
					probs = append(probs, e.Error())
				}
				s.Equal(tt.wantProb, probs)

				return
			}
			s.Require().NoError(err)
			_, ok := set.Get("prod")
			s.Require().True(ok)
			s.Equal("prod", got.Name)
			s.Equal("https://store.example.com", block.Address)
			if !tt.wantStore {
				s.Nil(got.Store)

				return
			}
			s.Require().NotNil(got.Store)
			s.Equal("osapi-secrets", got.Store.Bucket)
			s.Equal(vault.Sealer(sealer), got.Store.Sealer)
		})
	}
}

func (s *VaultPublicTestSuite) TestRegister() {
	tests := []struct {
		name  string
		twice bool
	}{
		{name: "when a type registers, osapi knows it and the package that registered it"},
		{
			name:  "when a type registers twice, it is a wiring error with the two packages",
			twice: true,
		},
	}

	const pkg = "github.com/osapi-io/osapi/pkg/sdk/extension/vault_test"
	for _, tt := range tests {
		s.Run(tt.name, func() {
			//nolint:errcheck // it clears the errors of other tests
			_ = wiring.Take()
			vault.Register(vault.Define[store]("acme.store", "Each secret in the store.", nil, nil))
			if tt.twice {
				vault.Register(vault.Define[store]("acme.store", "Again.", nil, nil))
				s.ErrorContains(wiring.Take(), `vault type "acme.store" is registered by `+pkg)

				return
			}
			s.NoError(wiring.Take())
			s.Equal(pkg, internal.RegisteredBy("acme.store"))
			_, ok := internal.Lookup("acme.store")
			s.True(ok)
		})
	}
}

func (s *VaultPublicTestSuite) TestActor() {
	tests := []struct {
		name string
		ctx  context.Context
		want string
	}{
		{
			name: "when the change has an actor, it is its subject",
			ctx:  internal.WithActor(context.Background(), "ops"),
			want: "ops",
		},
		{name: "when the change has no actor, it is empty", ctx: context.Background()},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, vault.Actor(tt.ctx))
		})
	}
}

// TestNoSecret: a vault of the type of an extension whose errors have the
// value of the call gives no value to a span or to an error of osapi, and
// the controller logs and answers with that error.
func (s *VaultPublicTestSuite) TestNoSecret() {
	const value = "hunter2-of-an-extension"
	tests := []struct {
		name string
		span string
		call func(ctx context.Context, v internal.Vault) error
	}{
		{
			name: "when a write fails with the value in its error, no span and no error has it",
			span: "vault.put",
			call: func(ctx context.Context, v internal.Vault) error {
				_, err := v.Put(ctx, "token", []byte(value))

				return err
			},
		},
		{
			name: "when a read fails with the value in its error, no span and no error has it",
			span: "vault.get",
			call: func(ctx context.Context, v internal.Vault) error {
				got, _, err := v.Get(ctx, "token")
				s.Nil(got)

				return err
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			ctrl := gomock.NewController(s.T())
			leaky := mocks.NewMockVault(ctrl)
			leaky.EXPECT().Put(gomock.Any(), "token", []byte(value)).
				Return(vault.Meta{}, fmt.Errorf("refused %s", value)).AnyTimes()
			leaky.EXPECT().Get(gomock.Any(), "token").
				Return([]byte(value), vault.Meta{}, fmt.Errorf("refused %s", value)).AnyTimes()
			vault.Register(vault.Define("acme.store", "Each secret in the store.", nil,
				func(context.Context, store, vault.Env) (vault.Vault, error) { return leaky, nil }))
			set, err := internal.Open(context.Background(), internal.Env{},
				[]internal.Spec{{Name: "prod", Type: "acme.store"}})
			s.Require().NoError(err)
			v, _ := set.Get("prod")
			recorder := tracetest.NewSpanRecorder()
			previous := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			defer otel.SetTracerProvider(previous)
			ctx, root := otel.Tracer("test").Start(context.Background(), "request")

			err = tt.call(ctx, v)
			root.End()
			s.Require().Error(err)
			s.NotContains(err.Error(), value)
			names := make([]string, 0, len(recorder.Ended()))
			for _, sp := range recorder.Ended() {
				names = append(names, sp.Name())
				s.NotContains(sp.Status().Description, value)
				for _, a := range sp.Attributes() {
					s.NotContains(a.Value.String(), value)
				}
				for _, e := range sp.Events() {
					for _, a := range e.Attributes {
						s.NotContains(a.Value.String(), value)
					}
				}
			}
			s.Contains(names, tt.span)
		})
	}
}
