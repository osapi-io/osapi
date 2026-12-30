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
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	internal "github.com/osapi-io/osapi/internal/audit/sink"
	"github.com/osapi-io/osapi/internal/wiring"
	"github.com/osapi-io/osapi/pkg/sdk/extension/sink"
)

// relay is the config block of the type of the tests.
type relay struct {
	URL string `mapstructure:"url" doc:"The URL."`
}

type SinkPublicTestSuite struct {
	suite.Suite
}

func TestSinkPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SinkPublicTestSuite))
}

func (s *SinkPublicTestSuite) TearDownSubTest() {
	internal.Unregister("acme.relay")
}

func (s *SinkPublicTestSuite) TestDefine() {
	at := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		// open is the open of the type, which records the batch in got.
		open     func(got *[]sink.Entry) func(relay, sink.Env) (sink.Sender, error)
		check    func(relay) error
		wantErr  string
		wantDest string
		wantProb []string
	}{
		{
			name: "when the type opens a sink it gets the env and each entry of a batch",
			open: func(got *[]sink.Entry) func(relay, sink.Env) (sink.Sender, error) {
				return func(c relay, env sink.Env) (sink.Sender, error) {
					return sink.Sender{
						Destination: c.URL + " " + env.Name + " " + env.Hostname,
						Send: func(_ context.Context, batch []sink.Entry) error {
							*got = batch

							return nil
						},
					}, nil
				}
			},
			check: func(relay) error {
				return errors.Join(errors.New("one"), errors.New("two"))
			},
			wantDest: "https://relay.example.com siem controller-01",
			wantProb: []string{"one", "two"},
		},
		{
			name: "when the open fails it is the error",
			open: func(*[]sink.Entry) func(relay, sink.Env) (sink.Sender, error) {
				return func(relay, sink.Env) (sink.Sender, error) {
					return sink.Sender{}, errors.New("no relay")
				}
			},
			wantErr: "no relay",
		},
		{
			name: "when the open gives no Send it is an error",
			open: func(*[]sink.Entry) func(relay, sink.Env) (sink.Sender, error) {
				return func(relay, sink.Env) (sink.Sender, error) { return sink.Sender{}, nil }
			},
			wantErr: "the type acme.relay opened a sink with no Send",
		},
		{
			name:    "when there is no open it is an error",
			wantErr: "the type acme.relay has no open",
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			var got []sink.Entry
			var open func(relay, sink.Env) (sink.Sender, error)
			if tt.open != nil {
				open = tt.open(&got)
			}
			s.Require().NoError(wiring.Take())
			def := sink.Register(sink.Define("acme.relay", "Relays.", tt.check, open))
			s.Require().NoError(wiring.Take())
			s.Equal("acme.relay", def.Name())
			s.Equal("github.com/osapi-io/osapi/pkg/sdk/extension/sink_test",
				internal.RegisteredBy("acme.relay"))

			t, ok := internal.Lookup("acme.relay")
			s.Require().True(ok)
			cfg, err := t.Decode(map[string]any{"url": "https://relay.example.com"})
			s.Require().NoError(err)
			errs := t.Check(cfg)
			probs := make([]string, 0, len(errs))
			for _, err := range errs {
				probs = append(probs, err.Error())
			}
			s.ElementsMatch(tt.wantProb, probs)
			out, err := t.Open(cfg, internal.Env{Name: "siem", Hostname: "controller-01"})
			if tt.wantErr != "" {
				s.EqualError(err, tt.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tt.wantDest, out.Destination)
			batch := []internal.Entry{{Seq: 7, Time: at, Action: "agent.admit", JSON: []byte(`{}`)}}
			s.Require().NoError(out.Send(context.Background(), batch))
			s.Equal(
				[]sink.Entry{{Seq: 7, Time: at, Action: "agent.admit", JSON: []byte(`{}`)}},
				got,
			)
		})
	}
}
