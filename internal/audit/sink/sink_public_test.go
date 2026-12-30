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

package sink_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/audit/sink"
	"github.com/osapi-io/osapi/internal/guide"
	"github.com/osapi-io/osapi/internal/wiring"
)

// pkg is the package of the tests, which registers each type.
const pkg = "github.com/osapi-io/osapi/internal/audit/sink_test"

// relay is the config block of the type of the tests.
type relay struct {
	URL   string `mapstructure:"url"   doc:"The URL."   validate:"required"`
	Retry int    `mapstructure:"retry" doc:"The tries."`
}

// checkRelay refuses a URL of the test, twice: once for each problem.
func checkRelay(
	c relay,
) error {
	if c.URL == "bad" {
		return errors.Join(errors.New("url is bad"), errors.New("url is short"))
	}
	if c.URL == "odd" {
		return errors.New("url is odd")
	}

	return nil
}

// openRelay is the sender of c, which sends nothing.
func openRelay(
	c relay,
	env sink.Env,
) (sink.Sender, error) {
	if c.URL == "fail" {
		return sink.Sender{}, errors.New("no open")
	}
	if c.URL == "nosend" {
		return sink.Sender{Destination: c.URL}, nil
	}

	return sink.Sender{
		Destination: c.URL + " " + env.Name,
		Send:        func(context.Context, []sink.Entry) error { return nil },
	}, nil
}

type SinkPublicTestSuite struct {
	suite.Suite
}

func TestSinkPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SinkPublicTestSuite))
}

func (s *SinkPublicTestSuite) TearDownSubTest() {
	sink.Unregister("test.relay")
}

func (s *SinkPublicTestSuite) TestRegisterBy() {
	tests := []struct {
		name    string
		twice   bool
		wantErr string
	}{
		{name: "when a name registers one time, the start has no error"},
		{
			name:  "when two types have the name, the first stays and the start stops",
			twice: true,
			wantErr: `sink type "test.relay" is registered by ` + pkg +
				" and again by other: rename one of them",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Require().NoError(wiring.Take())
			sink.RegisterBy(sink.Define("test.relay", "Relays.", checkRelay, openRelay), pkg)
			if tt.twice {
				sink.RegisterBy(sink.Define("test.relay", "Again.", nil, openRelay), "other")
			}

			t, ok := sink.Lookup("test.relay")
			s.Require().True(ok)
			s.Equal("Relays.", t.Doc)
			s.Equal(pkg, sink.RegisteredBy("test.relay"))
			err := wiring.Take()
			if tt.wantErr == "" {
				s.NoError(err)

				return
			}
			s.EqualError(err, tt.wantErr)
		})
	}
}

func (s *SinkPublicTestSuite) TestTypeOf() {
	tests := []struct {
		name    string
		typ     string
		wantErr string
	}{
		{name: "when the type is registered it is the type", typ: "test.relay"},
		{
			name:    "when the type is not registered the error names the types",
			typ:     "kafka",
			wantErr: `"kafka" is not a sink type of this build: the types are `,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			sink.RegisterBy(sink.Define("test.relay", "Relays.", checkRelay, openRelay), pkg)
			sink.RegisterBy(sink.Define("test.other", "Others.", checkRelay, openRelay), pkg)
			defer sink.Unregister("test.other")
			t, err := sink.TypeOf(tt.typ)
			if tt.wantErr != "" {
				s.Require().Error(err)
				s.Contains(err.Error(), tt.wantErr)
				s.Contains(err.Error(), "test.relay")

				return
			}
			s.Require().NoError(err)
			s.Equal(reflect.TypeFor[relay](), t.Config)
			s.Len(sink.Types(), 2)
			s.Equal(t.Name, sink.Types()[1].Name)
		})
	}
}

func (s *SinkPublicTestSuite) TestDecode() {
	tests := []struct {
		name    string
		raw     map[string]any
		want    any
		wantErr string
	}{
		{
			name: "when the block has the keys of the struct it is a value of the struct",
			raw:  map[string]any{"url": "https://relay.example.com", "retry": "3"},
			want: relay{URL: "https://relay.example.com", Retry: 3},
		},
		{name: "when there is no block it is the zero value", want: relay{}},
		{
			name:    "when the block has a key that the struct does not have it names the key",
			raw:     map[string]any{"url": "x", "port": 1, "host": "y"},
			wantErr: "the type test.relay has no setting host, port",
		},
		{
			name:    "when a value does not decode it says so",
			raw:     map[string]any{"retry": "many"},
			wantErr: "retry",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			t := sink.Define("test.relay", "Relays.", checkRelay, openRelay)
			got, err := t.Decode(tt.raw)
			if tt.wantErr != "" {
				s.Require().Error(err)
				s.Contains(err.Error(), tt.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tt.want, got)
		})
	}
}

func (s *SinkPublicTestSuite) TestCheck() {
	tests := []struct {
		name  string
		check func(relay) error
		cfg   relay
		want  []string
	}{
		{name: "when the type has no check there is no problem", cfg: relay{URL: "bad"}},
		{
			name:  "when the check passes there is no problem",
			check: checkRelay,
			cfg:   relay{URL: "x"},
		},
		{
			name: "when the check joins two errors each is a problem", check: checkRelay,
			cfg: relay{URL: "bad"}, want: []string{"url is bad", "url is short"},
		},
		{
			name: "when the check gives one error it is the problem", check: checkRelay,
			cfg: relay{URL: "odd"}, want: []string{"url is odd"},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			t := sink.Define("test.relay", "Relays.", tt.check, openRelay)
			var got []string
			for _, err := range t.Check(tt.cfg) {
				got = append(got, err.Error())
			}
			s.Equal(tt.want, got)
		})
	}
}

func (s *SinkPublicTestSuite) TestOpen() {
	tests := []struct {
		name     string
		open     func(relay, sink.Env) (sink.Sender, error)
		cfg      relay
		wantDest string
		wantErr  string
	}{
		{
			name: "when the type opens the sink it is the sender, with the env",
			open: openRelay, cfg: relay{URL: "https://relay.example.com"},
			wantDest: "https://relay.example.com relay",
		},
		{name: "when the type has no open it says so", wantErr: "the type test.relay has no open"},
		{
			name: "when the open fails it is the error", open: openRelay,
			cfg: relay{URL: "fail"}, wantErr: "no open",
		},
		{
			name: "when the open gives no Send it says so", open: openRelay,
			cfg: relay{URL: "nosend"}, wantErr: "the type test.relay opened a sink with no Send",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			t := sink.Define("test.relay", "Relays.", nil, tt.open)
			got, err := t.Open(tt.cfg, sink.Env{Name: "relay"})
			if tt.wantErr != "" {
				s.EqualError(err, tt.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tt.wantDest, got.Destination)
			s.NoError(got.Send(context.Background(), nil))
		})
	}
}

func (s *SinkPublicTestSuite) TestValidate() {
	type untagged struct {
		URL string `mapstructure:"url"`
		_   int
	}
	tests := []struct {
		name string
		typ  sink.Type
		want []string
	}{
		{
			name: "when the type keeps each rule there is no problem",
			typ:  sink.Define("test.relay", "Relays.", checkRelay, openRelay),
		},
		{
			name: "when the type has a bad name, no doc and no open each is a problem",
			typ:  sink.Define[relay]("Test_Relay", " ", nil, nil),
			want: []string{sink.RuleName, sink.RuleDoc, sink.RuleOpen},
		},
		{
			name: "when the config is not a struct it is a problem",
			typ: sink.Define("test.relay", "Relays.", nil,
				func(string, sink.Env) (sink.Sender, error) { return sink.Sender{}, nil }),
			want: []string{sink.RuleConfig},
		},
		{
			name: "when a field has no doc tag it is a problem",
			typ: sink.Define("test.relay", "Relays.", nil,
				func(untagged, sink.Env) (sink.Sender, error) { return sink.Sender{}, nil }),
			want: []string{sink.RuleConfig},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			var got []string
			for _, p := range sink.Validate(tt.typ) {
				s.Equal(tt.typ.Name, p.Type)
				s.NotEmpty(p.Message)
				s.Equal(sink.Checks.Fix(p.Rule), p.Fix)
				got = append(got, p.Rule)
			}
			s.Equal(tt.want, got)
		})
	}
}

// TestChecks: each rule has one check, with what it requires and its fix.
func (s *SinkPublicTestSuite) TestChecks() {
	tests := []struct {
		name         string
		validateFunc func(guide.Checks)
	}{
		{
			name: "when the checks are read, each rule has one",
			validateFunc: func(checks guide.Checks) {
				got := make([]string, 0, len(checks))
				for _, c := range checks {
					got = append(got, c.Rule)
					s.NotEmpty(c.Requires)
					s.NotEmpty(c.Fix)
				}
				s.ElementsMatch(
					[]string{sink.RuleName, sink.RuleDoc, sink.RuleOpen, sink.RuleConfig},
					got,
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(sink.Checks)
		})
	}
}
