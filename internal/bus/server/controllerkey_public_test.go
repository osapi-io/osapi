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

package server_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/bus/server"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/pki"
)

type ControllerKeyPublicTestSuite struct {
	suite.Suite
}

func TestControllerKeyPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ControllerKeyPublicTestSuite))
}

func (s *ControllerKeyPublicTestSuite) SetupSubTest() {
	server.SetFollowInterval(20 * time.Millisecond)
}

func (s *ControllerKeyPublicTestSuite) TearDownSubTest() {
	server.ResetFollowInterval()
}

// keyPEM is the PEM file of key.
func keyPEM(
	key ed25519.PublicKey,
) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "ED25519 PUBLIC KEY", Bytes: key})
}

// putRecord writes rec to the state bucket of cfg, as the controller does.
func (s *ControllerKeyPublicTestSuite) putRecord(
	cfg config.NATS,
	rec pki.ControllerKeyRecord,
) {
	nc, err := bus.Dial(context.Background(), slog.Default(), &natsclient.Options{
		URLs: []string{fmt.Sprintf("nats://%s:%d", cfg.Server.Host, cfg.Server.Port)},
		Auth: natsclient.AuthOptions{AuthType: natsclient.NoAuth},
		Name: "test",
	})
	s.Require().NoError(err)
	defer nc.Close()
	data, err := json.Marshal(rec)
	s.Require().NoError(err)
	_, err = nc.KVPut(context.Background(),
		bus.StateKV(cfg.Server.Namespace, cfg.State).Bucket, pki.ControllerKeyStateKey, data)
	s.Require().NoError(err)
}

func (s *ControllerKeyPublicTestSuite) TestKeyFollower() {
	current, priv, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	next, _, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)
	rec := pki.ControllerKeyRecord{Serial: 1, Current: current, Next: next}
	rec.Sign(priv)

	tests := []struct {
		name string
		// before writes the files of the key directory before the start,
		// and after writes them after it.
		before func(keyDir string)
		after  func(keyDir string)
		// noState is a config with no state bucket.
		noState bool
		// wantNext is whether the server keeps the next key.
		wantNext bool
	}{
		{
			name: "when the record starts a rotation, the server keeps the next key",
			before: func(keyDir string) {
				s.Require().NoError(os.WriteFile(
					config.NATSControllerKey(keyDir), keyPEM(current), 0o644))
			},
			wantNext: true,
		},
		{
			name: "when the install copies the key after the start, the next pass follows",
			after: func(keyDir string) {
				s.Require().NoError(os.WriteFile(
					config.NATSControllerKey(keyDir), keyPEM(current), 0o644))
			},
			wantNext: true,
		},
		{
			name: "when the server has no key of the controller, it keeps no key",
		},
		{
			name: "when the key of the controller does not parse, it keeps no key",
			before: func(keyDir string) {
				s.Require().NoError(os.WriteFile(
					config.NATSControllerKey(keyDir), []byte("x"), 0o644))
			},
		},
		{
			name: "when the config names no state bucket, it follows nothing",
			before: func(keyDir string) {
				s.Require().NoError(os.WriteFile(
					config.NATSControllerKey(keyDir), keyPEM(current), 0o644))
			},
			noState: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			cfg := serverNATS(s.T())
			keyDir := s.T().TempDir()
			cfg.Server.KeyDir = keyDir
			if tc.noState {
				cfg.State.Bucket = ""
			}
			if tc.before != nil {
				tc.before(keyDir)
			}
			srv := startServer(s.T(), cfg)
			if !tc.noState {
				s.putRecord(cfg, rec)
			}

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			srv.StartHeartbeat(ctx, "v1.2.3-test", config.ProcessConditions{},
				&cryptoreport.Report{Go: "go1.27.3"})
			if tc.after != nil {
				tc.after(keyDir)
			}

			nextFile := config.NATSControllerNextKey(keyDir)
			if !tc.wantNext {
				s.Never(func() bool {
					_, err := os.Stat(nextFile)
					return err == nil
				}, 300*time.Millisecond, 20*time.Millisecond)

				return
			}
			s.Eventually(func() bool {
				data, err := os.ReadFile(nextFile)
				return err == nil && string(data) == string(keyPEM(next))
			}, 5*time.Second, 20*time.Millisecond)
		})
	}
}
