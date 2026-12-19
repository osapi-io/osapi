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
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/jwt/v2"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/nats-io/nkeys"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/suite"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/bus/server"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/cryptoreport"
	"github.com/osapi-io/osapi/internal/natsauth"
	"github.com/osapi-io/osapi/internal/natsjwt"
	"github.com/osapi-io/osapi/internal/pki"
)

type ControllerKeyPublicTestSuite struct {
	suite.Suite

	// log is the log of the server of a row that reads it.
	log *lockedBuffer
}

func TestControllerKeyPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ControllerKeyPublicTestSuite))
}

func (s *ControllerKeyPublicTestSuite) SetupSubTest() {
	server.SetFollowInterval(20 * time.Millisecond)
}

func (s *ControllerKeyPublicTestSuite) TearDownSubTest() {
	server.ResetFollowInterval()
	server.ResetRespondFn()
	server.ResetWatchFn()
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
		// late writes the record after the first pass, with a follow
		// interval of an hour, so that only a change of the record wakes a
		// pass.
		late bool
		// noWatch makes the first watch fail, and each later watch stop at
		// once.
		noWatch bool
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
			name: "when the record changes between two ticks, the change wakes a pass",
			before: func(keyDir string) {
				s.Require().NoError(os.WriteFile(
					config.NATSControllerKey(keyDir), keyPEM(current), 0o644))
			},
			late:     true,
			wantNext: true,
		},
		{
			name: "when the watch fails or stops, the pass at each tick follows the record",
			before: func(keyDir string) {
				s.Require().NoError(os.WriteFile(
					config.NATSControllerKey(keyDir), keyPEM(current), 0o644))
			},
			noWatch:  true,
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
			if tc.late {
				server.SetFollowInterval(time.Hour)
			}
			// calls counts the watches that the follower starts.
			var calls atomic.Int32
			if tc.noWatch {
				server.SetWatchFn(func(
					context.Context, *natsclient.Client, string, string,
				) (<-chan jetstream.KeyValueEntry, error) {
					if calls.Add(1) == 1 {
						return nil, errors.New("watch failed")
					}
					stopped := make(chan jetstream.KeyValueEntry)
					close(stopped)

					return stopped, nil
				})
			}
			srv := startServer(s.T(), cfg)
			if !tc.noState && !tc.late {
				s.putRecord(cfg, rec)
			}

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			srv.StartHeartbeat(ctx, "v1.2.3-test", config.ProcessConditions{},
				&cryptoreport.Report{Go: "go1.27.3"})
			if tc.after != nil {
				tc.after(keyDir)
			}
			if tc.late {
				// The first pass runs at the start, with no record.
				time.Sleep(200 * time.Millisecond)
				s.putRecord(cfg, rec)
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
			if tc.noWatch {
				// A tick starts the watch again after it failed, and after
				// it stopped.
				s.Eventually(func() bool { return calls.Load() >= 3 },
					5*time.Second, 20*time.Millisecond)
			}
		})
	}
}

// credential is a credential for one use of a controller key, which the
// scoped signing key of the server in keyDir signs: the user nkey and the
// path of its creds file.
func (s *ControllerKeyPublicTestSuite) credential(
	keyDir string,
) (nkeys.KeyPair, string) {
	signer, err := natsjwt.Load(
		filepath.Join(config.NATSAuthDir(keyDir), natsauth.ControllerKeySigningKeyFile), "")
	s.Require().NoError(err)
	// A scoped key's template sets the permissions.
	creds, err := signer.NewCreds(pki.ControllerKeyUser, bus.Permissions{},
		time.Now().Add(10*time.Minute))
	s.Require().NoError(err)
	file := filepath.Join(s.T().TempDir(), "controller-key.creds")
	s.Require().NoError(os.WriteFile(file, creds, 0o600))
	user, err := jwt.ParseDecoratedUserNKey(creds)
	s.Require().NoError(err)

	return user, file
}

// send sends key as the user of the creds file, from the inbox of the
// user, and returns the reply.
func (s *ControllerKeyPublicTestSuite) send(
	cfg config.NATS,
	user nkeys.KeyPair,
	file string,
	key ed25519.PublicKey,
) pki.ControllerKeyReply {
	pub, err := user.PublicKey()
	s.Require().NoError(err)
	opts := []nats.Option{nats.CustomInboxPrefix(pki.ControllerKeyInbox(pub))}
	if file != "" {
		opts = append(opts, nats.UserCredentials(file))
	}
	nc, err := nats.Connect(fmt.Sprintf("nats://%s:%d", cfg.Server.Host, cfg.Server.Port), opts...)
	s.Require().NoError(err)
	defer nc.Close()
	msg, err := nc.Request(bus.ControllerKeySubject(cfg.Server.Namespace),
		s.request(user, file, key), 5*time.Second)
	s.Require().NoError(err)
	var reply pki.ControllerKeyReply
	s.Require().NoError(json.Unmarshal(msg.Data, &reply))

	return reply
}

// request is the request of key by user, with the JWT of the creds file,
// or a JWT that a new account signs when file is "".
func (s *ControllerKeyPublicTestSuite) request(
	user nkeys.KeyPair,
	file string,
	key ed25519.PublicKey,
) []byte {
	req := pki.ControllerKeyRequest{Key: key, MachineID: "m-2"}
	if file != "" {
		data, err := os.ReadFile(file)
		s.Require().NoError(err)
		req.JWT, err = jwt.ParseDecoratedJWT(data)
		s.Require().NoError(err)
	} else {
		account, err := nkeys.CreateAccount()
		s.Require().NoError(err)
		pub, err := user.PublicKey()
		s.Require().NoError(err)
		req.JWT, err = jwt.NewUserClaims(pub).Encode(account)
		s.Require().NoError(err)
	}
	s.Require().NoError(req.Sign(user))
	data, err := json.Marshal(req)
	s.Require().NoError(err)

	return data
}

func (s *ControllerKeyPublicTestSuite) TestServeControllerKey() {
	key, _, err := ed25519.GenerateKey(rand.Reader)
	s.Require().NoError(err)

	tests := []struct {
		name string
		// operator is whether the server runs in operator mode.
		operator bool
		// ended starts the heartbeat with a context that ended.
		ended bool
		// respond, when set, is the error of the reply of the server.
		respond      error
		validateFunc func(cfg config.NATS, keyDir string)
	}{
		{
			name:     "when the reply does not go, NATS logs it",
			operator: true,
			respond:  errors.New("connection closed"),
			validateFunc: func(cfg config.NATS, keyDir string) {
				user, file := s.credential(keyDir)
				pub, err := user.PublicKey()
				s.Require().NoError(err)
				nc, err := nats.Connect(
					fmt.Sprintf("nats://%s:%d", cfg.Server.Host, cfg.Server.Port),
					nats.CustomInboxPrefix(pki.ControllerKeyInbox(pub)), nats.UserCredentials(file))
				s.Require().NoError(err)
				defer nc.Close()
				_, err = nc.Request(bus.ControllerKeySubject(cfg.Server.Namespace),
					s.request(user, file, key), 500*time.Millisecond)
				s.ErrorIs(err, nats.ErrTimeout)
				s.Contains(s.log.String(),
					"failed to reply with the keys of a controller")
				s.Contains(s.log.String(), "connection closed")
			},
		},
		{
			name:     "when the credential of a controller key sends it, NATS keeps it, one time",
			operator: true,
			validateFunc: func(cfg config.NATS, keyDir string) {
				user, file := s.credential(keyDir)
				reply := s.send(cfg, user, file, key)
				s.Empty(reply.Error)
				s.Equal(pki.FingerprintOf(key), reply.Fingerprint)
				data, err := os.ReadFile(config.NATSControllerNextKey(keyDir))
				s.Require().NoError(err)
				s.Equal(keyPEM(key), data)
				s.Equal("the credential sent a key already", s.send(cfg, user, file, key).Error)
			},
		},
		{
			name:     "when the credential reads another inbox, NATS refuses the connection's subscribe",
			operator: true,
			validateFunc: func(cfg config.NATS, keyDir string) {
				_, file := s.credential(keyDir)
				errs := make(chan error, 1)
				nc, err := nats.Connect(
					fmt.Sprintf("nats://%s:%d", cfg.Server.Host, cfg.Server.Port),
					nats.UserCredentials(file),
					nats.ErrorHandler(func(_ *nats.Conn, _ *nats.Subscription, err error) {
						errs <- err
					}),
				)
				s.Require().NoError(err)
				defer nc.Close()
				_, err = nc.SubscribeSync("_INBOX.>")
				s.Require().NoError(err)
				s.Require().NoError(nc.Flush())
				select {
				case err := <-errs:
					s.ErrorContains(err, "Permissions Violation")
				case <-time.After(5 * time.Second):
					s.Fail("the server took the subscribe")
				}
			},
		},
		{
			name: "when a key comes with no reply subject, NATS answers nothing and takes nothing",
			validateFunc: func(cfg config.NATS, keyDir string) {
				nc, err := nats.Connect(
					fmt.Sprintf("nats://%s:%d", cfg.Server.Host, cfg.Server.Port))
				s.Require().NoError(err)
				defer nc.Close()
				s.Require().
					NoError(nc.Publish(bus.ControllerKeySubject(cfg.Server.Namespace), []byte("{}")))
				s.Require().NoError(nc.Flush())
				s.Never(func() bool {
					_, err := os.Stat(config.NATSControllerNextKey(keyDir))
					return err == nil
				}, 300*time.Millisecond, 20*time.Millisecond)
			},
		},
		{
			name:  "when the heartbeat starts with a context that ended, NATS takes no key",
			ended: true,
			validateFunc: func(cfg config.NATS, _ string) {
				nc, err := nats.Connect(
					fmt.Sprintf("nats://%s:%d", cfg.Server.Host, cfg.Server.Port))
				s.Require().NoError(err)
				defer nc.Close()
				_, err = nc.Request(bus.ControllerKeySubject(cfg.Server.Namespace), []byte("{}"),
					time.Second)
				s.ErrorIs(err, nats.ErrNoResponders)
			},
		},
		{
			name: "when the reply subject is not the inbox of the credential, NATS publishes nothing there",
			validateFunc: func(cfg config.NATS, keyDir string) {
				user, err := nkeys.CreateUser()
				s.Require().NoError(err)
				nc, err := nats.Connect(
					fmt.Sprintf("nats://%s:%d", cfg.Server.Host, cfg.Server.Port))
				s.Require().NoError(err)
				defer nc.Close()
				foreign := "$KV.test-agent-state.pki.controller"
				sub, err := nc.SubscribeSync(foreign)
				s.Require().NoError(err)
				s.Require().
					NoError(nc.PublishRequest(bus.ControllerKeySubject(cfg.Server.Namespace),
						foreign, s.request(user, "", key)))
				s.Require().NoError(nc.Flush())
				_, err = sub.NextMsg(300 * time.Millisecond)
				s.ErrorIs(err, nats.ErrTimeout)
				s.NoFileExists(config.NATSControllerNextKey(keyDir))
			},
		},
		{
			name: "when NATS is not in operator mode, it refuses",
			validateFunc: func(cfg config.NATS, keyDir string) {
				user, err := nkeys.CreateUser()
				s.Require().NoError(err)
				s.Equal("the server takes a controller key only in operator mode",
					s.send(cfg, user, "", key).Error)
				s.NoFileExists(config.NATSControllerNextKey(keyDir))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			keyDir := s.T().TempDir()
			cfg := serverNATS(s.T())
			if tc.operator {
				cfg = operatorNATS(s.T(), keyDir)
			}
			cfg.Server.KeyDir = keyDir
			s.log = &lockedBuffer{}
			if tc.respond != nil {
				server.SetRespondFn(
					func(context.Context, *natsclient.Client, *nats.Msg, []byte) error {
						return tc.respond
					},
				)
			}
			srv, err := server.New(context.Background(),
				slog.New(slog.NewTextHandler(s.log, nil)), cfg, sdkmetric.NewMeterProvider())
			s.Require().NoError(err)
			// The server stops before TearDownSubTest puts back the
			// interval that its heartbeat reads.
			defer srv.Stop(context.Background())
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.ended {
				cancel()
			}
			srv.StartHeartbeat(ctx, "v1.2.3-test", config.ProcessConditions{},
				&cryptoreport.Report{Go: "go1.27.3"})
			tc.validateFunc(cfg, keyDir)
		})
	}
}
