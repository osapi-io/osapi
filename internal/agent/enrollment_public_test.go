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

package agent_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/nats-io/nats.go"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/agent"
	agentMocks "github.com/osapi-io/osapi/internal/agent/mocks"
	"github.com/osapi-io/osapi/internal/config"
	jobMocks "github.com/osapi-io/osapi/internal/job/mocks"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type EnrollmentPublicTestSuite struct {
	suite.Suite
}

func (suite *EnrollmentPublicTestSuite) TestHandlePKIEnrollment() {
	tests := []struct {
		name         string
		setupFS      func() avfs.VFS
		wantErr      bool
		wantContains string
		validateFunc func(a *agent.Agent)
	}{
		{
			name: "when no existing keys generates keypair and enters pending state",
			setupFS: func() avfs.VFS {
				return memfs.New()
			},
			validateFunc: func(a *agent.Agent) {
				m := agent.GetAgentPKIManager(a)
				require.NotNil(suite.T(), m)
				assert.Len(suite.T(), m.PublicKey(), ed25519.PublicKeySize)
				assert.Len(suite.T(), m.PrivateKey(), ed25519.PrivateKeySize)
				assert.True(suite.T(), pki.ValidEncryptionKey(m.EncryptionPublicKey()))
				assert.Equal(
					suite.T(),
					pki.FingerprintOfKeys(m.PublicKey(), m.EncryptionPublicKey()),
					m.Fingerprint(),
					"the fingerprint covers the signing and the encryption key",
				)
				// No controller key: not enrolled.
				assert.Nil(suite.T(), m.ControllerPublicKey())
			},
		},
		{
			name: "when controller public key exists loads and marks enrolled",
			setupFS: func() avfs.VFS {
				fs := memfs.New()
				suite.Require().NoError(fs.MkdirAll("/keys", 0o700))

				// Pre-generate agent keys.
				pub, priv, err := ed25519.GenerateKey(rand.Reader)
				suite.Require().NoError(err)
				privPEM := pem.EncodeToMemory(&pem.Block{
					Type:  "ED25519 PRIVATE KEY",
					Bytes: priv.Seed(),
				})
				pubPEM := pem.EncodeToMemory(&pem.Block{
					Type:  "ED25519 PUBLIC KEY",
					Bytes: pub,
				})
				suite.Require().NoError(fs.WriteFile("/keys/agent.key", privPEM, 0o600))
				suite.Require().NoError(fs.WriteFile("/keys/agent.pub", pubPEM, 0o644))

				// Write controller public key.
				ctrlPub, _, err := ed25519.GenerateKey(rand.Reader)
				suite.Require().NoError(err)
				ctrlPEM := pem.EncodeToMemory(&pem.Block{
					Type:  "ED25519 PUBLIC KEY",
					Bytes: ctrlPub,
				})
				suite.Require().
					NoError(fs.WriteFile("/keys/enrolled-controller.pub", ctrlPEM, 0o644))

				return fs
			},
			validateFunc: func(a *agent.Agent) {
				m := agent.GetAgentPKIManager(a)
				require.NotNil(suite.T(), m)
				assert.Len(suite.T(), m.PublicKey(), ed25519.PublicKeySize)
				assert.Len(suite.T(), m.ControllerPublicKey(), ed25519.PublicKeySize)
			},
		},
		{
			name: "when the agent saved the controller's key under its own name, it is enrolled",
			setupFS: func() avfs.VFS {
				fs := memfs.New()
				suite.Require().NoError(fs.MkdirAll("/keys", 0o700))
				ctrlPub, _, err := ed25519.GenerateKey(rand.Reader)
				suite.Require().NoError(err)
				suite.Require().NoError(fs.WriteFile(
					"/keys/"+agent.EnrolledControllerKey,
					pem.EncodeToMemory(&pem.Block{
						Type:  "ED25519 PUBLIC KEY",
						Bytes: ctrlPub,
					}),
					0o644,
				))

				return fs
			},
			validateFunc: func(a *agent.Agent) {
				m := agent.GetAgentPKIManager(a)
				require.NotNil(suite.T(), m)
				assert.Len(suite.T(), m.ControllerPublicKey(), ed25519.PublicKeySize)
			},
		},
		{
			name: "when the key_dir is the controller's own, its controller.pub is not an enrollment",
			setupFS: func() avfs.VFS {
				fs := memfs.New()
				suite.Require().NoError(fs.MkdirAll("/keys", 0o700))
				ctrlPub, ctrlPriv, err := ed25519.GenerateKey(rand.Reader)
				suite.Require().NoError(err)
				suite.Require().
					NoError(fs.WriteFile("/keys/controller.pub", pem.EncodeToMemory(&pem.Block{
						Type:  "ED25519 PUBLIC KEY",
						Bytes: ctrlPub,
					}), 0o644))
				suite.Require().
					NoError(fs.WriteFile("/keys/controller.key", pem.EncodeToMemory(&pem.Block{
						Type:  "ED25519 PRIVATE KEY",
						Bytes: ctrlPriv.Seed(),
					}), 0o600))

				return fs
			},
			validateFunc: func(a *agent.Agent) {
				m := agent.GetAgentPKIManager(a)
				require.NotNil(suite.T(), m)
				assert.Nil(suite.T(), m.ControllerPublicKey(), "it asks to be admitted")
			},
		},
		{
			name: "when controller public key PEM is corrupted returns error",
			setupFS: func() avfs.VFS {
				fs := memfs.New()
				suite.Require().NoError(fs.MkdirAll("/keys", 0o700))

				// Pre-generate agent keys.
				pub, priv, err := ed25519.GenerateKey(rand.Reader)
				suite.Require().NoError(err)
				privPEM := pem.EncodeToMemory(&pem.Block{
					Type:  "ED25519 PRIVATE KEY",
					Bytes: priv.Seed(),
				})
				pubPEM := pem.EncodeToMemory(&pem.Block{
					Type:  "ED25519 PUBLIC KEY",
					Bytes: pub,
				})
				suite.Require().NoError(fs.WriteFile("/keys/agent.key", privPEM, 0o600))
				suite.Require().NoError(fs.WriteFile("/keys/agent.pub", pubPEM, 0o644))

				// Write corrupted controller public key.
				suite.Require().
					NoError(fs.WriteFile("/keys/enrolled-controller.pub", []byte("not valid pem"), 0o644))

				return fs
			},
			wantErr:      true,
			wantContains: "failed to parse controller public key",
		},
		{
			name: "when controller public key PEM has wrong block type returns error",
			setupFS: func() avfs.VFS {
				fs := memfs.New()
				suite.Require().NoError(fs.MkdirAll("/keys", 0o700))

				// Pre-generate agent keys.
				pub, priv, err := ed25519.GenerateKey(rand.Reader)
				suite.Require().NoError(err)
				privPEM := pem.EncodeToMemory(&pem.Block{
					Type:  "ED25519 PRIVATE KEY",
					Bytes: priv.Seed(),
				})
				pubPEM := pem.EncodeToMemory(&pem.Block{
					Type:  "ED25519 PUBLIC KEY",
					Bytes: pub,
				})
				suite.Require().NoError(fs.WriteFile("/keys/agent.key", privPEM, 0o600))
				suite.Require().NoError(fs.WriteFile("/keys/agent.pub", pubPEM, 0o644))

				// Write controller key with wrong block type.
				ctrlPub, _, err := ed25519.GenerateKey(rand.Reader)
				suite.Require().NoError(err)
				ctrlPEM := pem.EncodeToMemory(&pem.Block{
					Type:  "RSA PUBLIC KEY",
					Bytes: ctrlPub,
				})
				suite.Require().
					NoError(fs.WriteFile("/keys/enrolled-controller.pub", ctrlPEM, 0o644))

				return fs
			},
			wantErr:      true,
			wantContains: "failed to parse controller public key",
		},
		{
			name: "when keypair generation fails returns error",
			setupFS: func() avfs.VFS {
				vfs := failfs.New(memfs.New())
				//nolint:errcheck // SetFailFunc always returns nil
				_ = vfs.SetFailFunc(func(
					_ avfs.VFSBase,
					fn avfs.FnVFS,
					_ *failfs.FailParam,
				) error {
					if fn == avfs.FnMkdirAll {
						return errors.New("permission denied")
					}
					return nil
				})

				return vfs
			},
			wantErr:      true,
			wantContains: "create key directory",
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			fs := tc.setupFS()

			logger := slog.Default()
			cfg := config.Config{
				Agent: config.AgentConfig{
					PKI: config.AgentPKI{
						KeyDir: "/keys",
					},
				},
			}

			a := agent.New(
				fs,
				cfg,
				logger,
				nil, // jobClient
				"",  // streamName
				nil, // hostProvider
				nil, // diskProvider
				nil, // memProvider
				nil, // loadProvider
				nil, // processProvider
				nil, // registry
				"",  // registryBucket
				"",  // factsBucket
				nil, // execManager
				nil, // natsClient
			)

			err := agent.ExportHandlePKIEnrollment(context.Background(), a)

			if tc.wantErr {
				require.Error(suite.T(), err)
				assert.Contains(suite.T(), err.Error(), tc.wantContains)
			} else {
				require.NoError(suite.T(), err)
				if tc.validateFunc != nil {
					tc.validateFunc(a)
				}
			}
		})
	}
}

func (suite *EnrollmentPublicTestSuite) TestPublishEnrollmentRequest() {
	tests := []struct {
		name         string
		setupAgent   func() *agent.Agent
		validateFunc func(error)
	}{
		{
			name: "when natsClient is nil returns error",
			setupAgent: func() *agent.Agent {
				fs := memfs.New()
				logger := slog.Default()
				cfg := config.Config{
					Agent: config.AgentConfig{
						PKI: config.AgentPKI{
							KeyDir: "/keys",
						},
					},
				}

				a := agent.New(
					fs, cfg, logger,
					nil, "", nil, nil, nil, nil, nil, nil, "", "", nil, nil,
				)

				// Set up a PKI manager so PublicKey/Fingerprint don't panic.
				m := pki.New(fs, "/keys", "agent")
				require.NoError(suite.T(), m.LoadOrGenerate(context.Background()))
				agent.SetAgentPKIManager(a, m)

				return a
			},
			validateFunc: func(err error) {
				require.Error(suite.T(), err)
				assert.Contains(suite.T(), err.Error(), "NATS client not available")
			},
		},
		{
			name: "when publish succeeds without namespace, in the caller's ctx",
			setupAgent: func() *agent.Agent {
				ctrl := gomock.NewController(suite.T())
				mockNATS := agentMocks.NewMockNATSClient(ctrl)
				var published []byte
				mockNATS.EXPECT().
					PublishCore(gomock.Cond(func(ctx context.Context) bool {
						return ctx.Value(callerKey{}) == "caller"
					}), "enroll.request", gomock.Any()).
					DoAndReturn(func(_ context.Context, _ string, data []byte) error {
						published = data
						return nil
					})
				suite.T().Cleanup(func() {
					var req pki.EnrollmentRequest
					require.NoError(suite.T(), json.Unmarshal(published, &req))
					assert.True(suite.T(), pki.ValidEncryptionKey(req.EncryptionKey))
					assert.Equal(
						suite.T(),
						pki.FingerprintOfKeys(req.PublicKey, req.EncryptionKey),
						req.Fingerprint,
						"the request sends both public keys and the fingerprint over both",
					)
				})

				fs := memfs.New()
				logger := slog.Default()
				cfg := config.Config{
					Agent: config.AgentConfig{
						PKI: config.AgentPKI{
							KeyDir: "/keys",
						},
					},
				}

				a := agent.New(
					fs, cfg, logger,
					nil, "", nil, nil, nil, nil, nil, nil, "", "", nil, mockNATS,
				)

				m := pki.New(fs, "/keys", "agent", pki.WithEncryptionKey())
				require.NoError(suite.T(), m.LoadOrGenerate(context.Background()))
				agent.SetAgentPKIManager(a, m)

				return a
			},
			validateFunc: func(err error) {
				require.NoError(suite.T(), err)
			},
		},
		{
			name: "when publish succeeds with namespace",
			setupAgent: func() *agent.Agent {
				ctrl := gomock.NewController(suite.T())
				mockNATS := agentMocks.NewMockNATSClient(ctrl)
				mockNATS.EXPECT().
					PublishCore(gomock.Any(), "osapi.enroll.request", gomock.Any()).
					Return(nil)

				fs := memfs.New()
				logger := slog.Default()
				cfg := config.Config{
					Agent: config.AgentConfig{
						NATS: config.NATSConnection{
							Namespace: "osapi",
						},
						PKI: config.AgentPKI{
							KeyDir: "/keys",
						},
					},
				}

				a := agent.New(
					fs, cfg, logger,
					nil, "", nil, nil, nil, nil, nil, nil, "", "", nil, mockNATS,
				)

				m := pki.New(fs, "/keys", "agent")
				require.NoError(suite.T(), m.LoadOrGenerate(context.Background()))
				agent.SetAgentPKIManager(a, m)

				return a
			},
			validateFunc: func(err error) {
				require.NoError(suite.T(), err)
			},
		},
		{
			name: "when publish fails returns error",
			setupAgent: func() *agent.Agent {
				ctrl := gomock.NewController(suite.T())
				mockNATS := agentMocks.NewMockNATSClient(ctrl)
				mockNATS.EXPECT().
					PublishCore(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(fmt.Errorf("connection refused"))

				fs := memfs.New()
				logger := slog.Default()
				cfg := config.Config{
					Agent: config.AgentConfig{
						PKI: config.AgentPKI{
							KeyDir: "/keys",
						},
					},
				}

				a := agent.New(
					fs, cfg, logger,
					nil, "", nil, nil, nil, nil, nil, nil, "", "", nil, mockNATS,
				)

				m := pki.New(fs, "/keys", "agent")
				require.NoError(suite.T(), m.LoadOrGenerate(context.Background()))
				agent.SetAgentPKIManager(a, m)

				return a
			},
			validateFunc: func(err error) {
				require.Error(suite.T(), err)
				assert.Contains(suite.T(), err.Error(), "publish enrollment request")
			},
		},
		{
			name: "when marshal fails returns error",
			setupAgent: func() *agent.Agent {
				agent.SetMarshalJSONEnrollment(func(_ interface{}) ([]byte, error) {
					return nil, fmt.Errorf("marshal boom")
				})
				suite.T().Cleanup(func() {
					agent.ResetMarshalJSONEnrollment()
				})

				ctrl := gomock.NewController(suite.T())
				mockNATS := agentMocks.NewMockNATSClient(ctrl)

				fs := memfs.New()
				logger := slog.Default()
				cfg := config.Config{
					Agent: config.AgentConfig{
						PKI: config.AgentPKI{
							KeyDir: "/keys",
						},
					},
				}

				a := agent.New(
					fs, cfg, logger,
					nil, "", nil, nil, nil, nil, nil, nil, "", "", nil, mockNATS,
				)

				m := pki.New(fs, "/keys", "agent")
				require.NoError(suite.T(), m.LoadOrGenerate(context.Background()))
				agent.SetAgentPKIManager(a, m)

				return a
			},
			validateFunc: func(err error) {
				require.Error(suite.T(), err)
				assert.Contains(suite.T(), err.Error(), "marshal enrollment request")
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			a := tc.setupAgent()

			ctx := context.WithValue(context.Background(), callerKey{}, "caller")
			tc.validateFunc(agent.ExportPublishEnrollmentRequest(ctx, a))
		})
	}
}

func (suite *EnrollmentPublicTestSuite) TestStartEnrollmentListener() {
	tests := []struct {
		name         string
		setupAgent   func() (*agent.Agent, context.Context, context.CancelFunc)
		validateFunc func(a *agent.Agent, cancel context.CancelFunc)
	}{
		{
			name: "when natsClient is nil returns without subscribing",
			setupAgent: func() (*agent.Agent, context.Context, context.CancelFunc) {
				fs := memfs.New()
				logger := slog.Default()
				cfg := config.Config{
					Agent: config.AgentConfig{
						PKI: config.AgentPKI{
							KeyDir: "/keys",
						},
					},
				}

				a := agent.New(
					fs, cfg, logger,
					nil, "", nil, nil, nil, nil, nil, nil, "", "", nil, nil,
				)

				agent.SetAgentMachineID(a, "test-machine")
				ctx, cancel := context.WithCancel(context.Background())

				return a, ctx, cancel
			},
			validateFunc: func(a *agent.Agent, _ context.CancelFunc) {
				// natsClient is nil, so no subscription is created and
				// no goroutine is started. WaitGroup should complete
				// immediately, proving nothing was spawned.
				done := make(chan struct{})
				go func() {
					agent.WaitAgentWG(a)
					close(done)
				}()
				select {
				case <-done:
					// The WaitGroup completed at once: no goroutine started.
				case <-time.After(time.Second):
					suite.Fail("WaitGroup did not complete: a goroutine started")
				}
			},
		},
		{
			name: "when subscribe succeeds subscription is created and handler is callable",
			setupAgent: func() (*agent.Agent, context.Context, context.CancelFunc) {
				ctrl := gomock.NewController(suite.T())
				mockNATS := agentMocks.NewMockNATSClient(ctrl)
				mockNATS.EXPECT().
					Subscribe(gomock.Any(), "enroll.response.test-machine", gomock.Any()).
					DoAndReturn(func(
						_ context.Context,
						_ string,
						handler natsclient.MsgHandler,
					) (*nats.Subscription, error) {
						// Invoke the handler with invalid JSON to verify the
						// closure is wired correctly and early-returns on bad input.
						handler(context.Background(), &nats.Msg{Data: []byte("bad")})

						return &nats.Subscription{}, nil
					})

				fs := memfs.New()
				logger := slog.Default()
				cfg := config.Config{
					Agent: config.AgentConfig{
						PKI: config.AgentPKI{
							KeyDir: "/keys",
						},
					},
				}

				a := agent.New(
					fs, cfg, logger,
					nil, "", nil, nil, nil, nil, nil, nil, "", "", nil, mockNATS,
				)

				agent.SetAgentMachineID(a, "test-machine")
				ctx, cancel := context.WithCancel(context.Background())

				return a, ctx, cancel
			},
			validateFunc: func(a *agent.Agent, cancel context.CancelFunc) {
				// The handler was invoked with invalid JSON, so the
				// agent should NOT have transitioned to Ready.
				assert.Empty(
					suite.T(),
					agent.GetAgentState(a),
					"agent state should remain empty after invalid JSON",
				)
				// Goroutine was started; cancel to allow cleanup.
				cancel()
				agent.WaitAgentWG(a)
			},
		},
		{
			name: "when subscribe succeeds with namespace subject is prefixed",
			setupAgent: func() (*agent.Agent, context.Context, context.CancelFunc) {
				ctrl := gomock.NewController(suite.T())
				mockNATS := agentMocks.NewMockNATSClient(ctrl)
				mockNATS.EXPECT().
					Subscribe(gomock.Any(), "osapi.enroll.response.test-machine", gomock.Any()).
					Return(&nats.Subscription{}, nil)

				fs := memfs.New()
				logger := slog.Default()
				cfg := config.Config{
					Agent: config.AgentConfig{
						NATS: config.NATSConnection{
							Namespace: "osapi",
						},
						PKI: config.AgentPKI{
							KeyDir: "/keys",
						},
					},
				}

				a := agent.New(
					fs, cfg, logger,
					nil, "", nil, nil, nil, nil, nil, nil, "", "", nil, mockNATS,
				)

				agent.SetAgentMachineID(a, "test-machine")
				ctx, cancel := context.WithCancel(context.Background())

				return a, ctx, cancel
			},
			validateFunc: func(a *agent.Agent, cancel context.CancelFunc) {
				cancel()
				agent.WaitAgentWG(a)
			},
		},
		{
			name: "when subscribe fails logs warning and returns",
			setupAgent: func() (*agent.Agent, context.Context, context.CancelFunc) {
				ctrl := gomock.NewController(suite.T())
				mockNATS := agentMocks.NewMockNATSClient(ctrl)
				mockNATS.EXPECT().
					Subscribe(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil, errors.New("subscribe failed"))

				fs := memfs.New()
				logger := slog.Default()
				cfg := config.Config{
					Agent: config.AgentConfig{
						PKI: config.AgentPKI{
							KeyDir: "/keys",
						},
					},
				}

				a := agent.New(
					fs, cfg, logger,
					nil, "", nil, nil, nil, nil, nil, nil, "", "", nil, mockNATS,
				)

				agent.SetAgentMachineID(a, "test-machine")
				ctx, cancel := context.WithCancel(context.Background())

				return a, ctx, cancel
			},
			validateFunc: func(a *agent.Agent, _ context.CancelFunc) {
				// Subscribe failed, so no goroutine should be started.
				// WaitGroup should complete immediately.
				done := make(chan struct{})
				go func() {
					agent.WaitAgentWG(a)
					close(done)
				}()
				select {
				case <-done:
					// The WaitGroup completed at once: no goroutine started.
				case <-time.After(time.Second):
					suite.Fail("WaitGroup did not complete: a goroutine started")
				}
			},
		},
		{
			name: "when context is cancelled unsubscribes",
			setupAgent: func() (*agent.Agent, context.Context, context.CancelFunc) {
				ctrl := gomock.NewController(suite.T())
				mockNATS := agentMocks.NewMockNATSClient(ctrl)
				mockNATS.EXPECT().
					Subscribe(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(&nats.Subscription{}, nil)

				fs := memfs.New()
				logger := slog.Default()
				cfg := config.Config{
					Agent: config.AgentConfig{
						PKI: config.AgentPKI{
							KeyDir: "/keys",
						},
					},
				}

				a := agent.New(
					fs, cfg, logger,
					nil, "", nil, nil, nil, nil, nil, nil, "", "", nil, mockNATS,
				)

				agent.SetAgentMachineID(a, "test-machine")
				ctx, cancel := context.WithCancel(context.Background())

				return a, ctx, cancel
			},
			validateFunc: func(a *agent.Agent, cancel context.CancelFunc) {
				// Cancel triggers unsubscribe in the goroutine.
				cancel()
				agent.WaitAgentWG(a)
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			a, ctx, cancel := tc.setupAgent()
			defer cancel()

			agent.ExportStartEnrollmentListener(ctx, a)

			tc.validateFunc(a, cancel)
		})
	}
}

func (suite *EnrollmentPublicTestSuite) TestHandleEnrollmentResponse() {
	tests := []struct {
		name         string
		setupAgent   func() *agent.Agent
		msg          *nats.Msg
		validateFunc func(a *agent.Agent)
	}{
		{
			name: "when invalid JSON logs warning and returns",
			setupAgent: func() *agent.Agent {
				fs := memfs.New()
				logger := slog.Default()
				cfg := config.Config{
					Agent: config.AgentConfig{
						PKI: config.AgentPKI{
							KeyDir: "/keys",
						},
					},
				}

				a := agent.New(
					fs, cfg, logger,
					nil, "", nil, nil, nil, nil, nil, nil, "", "", nil, nil,
				)

				agent.SetAgentState(a, types.AgentPending)

				return a
			},
			msg: &nats.Msg{Data: []byte("not valid json")},
			validateFunc: func(a *agent.Agent) {
				// Invalid JSON should not change agent state.
				assert.Equal(
					suite.T(),
					types.AgentPending,
					agent.GetAgentState(a),
				)
			},
		},
		{
			name: "when the controller key is not an Ed25519 public key it changes nothing",
			setupAgent: func() *agent.Agent {
				fs := memfs.New()
				logger := slog.Default()
				cfg := config.Config{
					Agent: config.AgentConfig{
						PKI: config.AgentPKI{
							KeyDir: "/keys",
						},
					},
				}

				a := agent.New(
					fs, cfg, logger,
					nil, "", nil, nil, nil, nil, nil, nil, "", "", nil, nil,
				)

				agent.SetAgentState(a, types.AgentPending)

				return a
			},
			msg: func() *nats.Msg {
				resp := pki.EnrollmentResponse{
					Accepted:            true,
					ControllerPublicKey: []byte("short"),
				}
				data, err := json.Marshal(resp)
				suite.Require().NoError(err)

				return &nats.Msg{Data: data}
			}(),
			validateFunc: func(a *agent.Agent) {
				assert.Equal(
					suite.T(),
					types.AgentPending,
					agent.GetAgentState(a),
				)
			},
		},
		{
			name: "when accepted is false logs rejection and returns",
			setupAgent: func() *agent.Agent {
				fs := memfs.New()
				logger := slog.Default()
				cfg := config.Config{
					Agent: config.AgentConfig{
						PKI: config.AgentPKI{
							KeyDir: "/keys",
						},
					},
				}

				a := agent.New(
					fs, cfg, logger,
					nil, "", nil, nil, nil, nil, nil, nil, "", "", nil, nil,
				)

				agent.SetAgentState(a, types.AgentPending)

				return a
			},
			msg: &nats.Msg{Data: []byte(`{"accepted":false,"reason":"denied by admin"}`)},
			validateFunc: func(a *agent.Agent) {
				// Rejection should leave agent state unchanged (empty).
				assert.Equal(
					suite.T(),
					types.AgentPending,
					agent.GetAgentState(a),
				)
			},
		},
		{
			name: "when the agent is not pending the response changes nothing",
			setupAgent: func() *agent.Agent {
				a := agent.New(
					memfs.New(), config.Config{}, slog.Default(),
					nil, "", nil, nil, nil, nil, nil, nil, "", "", nil, nil,
				)
				agent.SetAgentState(a, types.AgentCordoned)

				return a
			},
			msg: func() *nats.Msg {
				ctrlPub, _, err := ed25519.GenerateKey(rand.Reader)
				suite.Require().NoError(err)
				data, err := json.Marshal(pki.EnrollmentResponse{
					Accepted:            true,
					ControllerPublicKey: ctrlPub,
				})
				suite.Require().NoError(err)

				return &nats.Msg{Data: data}
			}(),
			validateFunc: func(a *agent.Agent) {
				assert.Equal(suite.T(), types.AgentCordoned, agent.GetAgentState(a))
			},
		},
		{
			name: "when accepted is true saves controller key and transitions to ready",
			setupAgent: func() *agent.Agent {
				ctrl := gomock.NewController(suite.T())
				mockJobClient := jobMocks.NewMockJobClient(ctrl)
				mockJobClient.EXPECT().
					CreateOrUpdateConsumer(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					AnyTimes()
				mockJobClient.EXPECT().
					ConsumeJobs(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(context.Canceled).
					AnyTimes()

				fs := memfs.New()
				suite.Require().NoError(fs.MkdirAll("/keys", 0o700))

				logger := slog.Default()
				cfg := config.Config{
					Agent: config.AgentConfig{
						PKI: config.AgentPKI{
							KeyDir: "/keys",
						},
					},
				}

				a := agent.New(
					fs, cfg, logger,
					mockJobClient, "test-stream",
					nil, nil, nil, nil, nil, nil, "", "", nil, nil,
				)

				// Set up PKI manager.
				m := pki.New(fs, "/keys", "agent")
				require.NoError(suite.T(), m.LoadOrGenerate(context.Background()))
				agent.SetAgentPKIManager(a, m)

				agent.SetAgentMachineID(a, "test-machine")

				// Set agent context so startConsumers can create child context.
				ctx, cancel := context.WithCancel(context.Background())
				suite.T().Cleanup(cancel)
				agent.SetAgentLifecycle(ctx, ctx, a, cancel, cancel)

				agent.SetAgentState(a, types.AgentPending)

				return a
			},
			msg: func() *nats.Msg {
				ctrlPub, _, err := ed25519.GenerateKey(rand.Reader)
				suite.Require().NoError(err)
				resp := pki.EnrollmentResponse{
					Accepted:            true,
					ControllerPublicKey: ctrlPub,
				}
				data, err := json.Marshal(resp)
				suite.Require().NoError(err)

				return &nats.Msg{Data: data}
			}(),
			validateFunc: func(a *agent.Agent) {
				assert.Equal(suite.T(), types.AgentReady, agent.GetAgentState(a))

				m := agent.GetAgentPKIManager(a)
				assert.NotNil(suite.T(), m.ControllerPublicKey())
				assert.Len(suite.T(), m.ControllerPublicKey(), ed25519.PublicKeySize)
			},
		},
		{
			name: "when accepted but file write fails logs error and returns",
			setupAgent: func() *agent.Agent {
				baseFs := memfs.New()
				suite.Require().NoError(baseFs.MkdirAll("/keys", 0o700))

				// Pre-generate agent keys on the base fs before wrapping.
				m := pki.New(baseFs, "/keys", "agent")
				require.NoError(suite.T(), m.LoadOrGenerate(context.Background()))

				vfs := failfs.New(baseFs)
				//nolint:errcheck // SetFailFunc always returns nil
				_ = vfs.SetFailFunc(func(
					_ avfs.VFSBase,
					fn avfs.FnVFS,
					_ *failfs.FailParam,
				) error {
					if fn == avfs.FnOpenFile {
						return errors.New("disk full")
					}

					return nil
				})

				logger := slog.Default()
				cfg := config.Config{
					Agent: config.AgentConfig{
						PKI: config.AgentPKI{
							KeyDir: "/keys",
						},
					},
				}

				a := agent.New(
					vfs, cfg, logger,
					nil, "", nil, nil, nil, nil, nil, nil, "", "", nil, nil,
				)

				// Use the manager created from the base FS (keys already loaded).
				agent.SetAgentPKIManager(a, m)

				agent.SetAgentState(a, types.AgentPending)

				return a
			},
			msg: func() *nats.Msg {
				ctrlPub, _, err := ed25519.GenerateKey(rand.Reader)
				suite.Require().NoError(err)
				resp := pki.EnrollmentResponse{
					Accepted:            true,
					ControllerPublicKey: ctrlPub,
				}
				data, err := json.Marshal(resp)
				suite.Require().NoError(err)

				return &nats.Msg{Data: data}
			}(),
			validateFunc: func(a *agent.Agent) {
				// The file write failed, so the state is not Ready.
				assert.NotEqual(suite.T(), types.AgentReady, agent.GetAgentState(a))
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			a := tc.setupAgent()

			agent.ExportHandleEnrollmentResponse(context.Background(), a, tc.msg)

			tc.validateFunc(a)
		})
	}
}

func TestEnrollmentPublicTestSuite(t *testing.T) {
	t.Parallel()
	suite.Run(t, new(EnrollmentPublicTestSuite))
}

// pendingAgent builds an agent with a loaded keypair and the state the test wants.
func (suite *EnrollmentPublicTestSuite) pendingAgent(
	state types.AgentState,
	publisher *agentMocks.MockNATSClient,
) *agent.Agent {
	fs := memfs.New()
	cfg := config.Config{
		Agent: config.AgentConfig{
			PKI: config.AgentPKI{KeyDir: "/keys"},
		},
	}

	a := agent.New(
		fs, cfg, slog.Default(),
		nil, "", nil, nil, nil, nil, nil, nil, "", "", nil, publisher,
	)

	m := pki.New(fs, "/keys", "agent")
	suite.Require().NoError(m.LoadOrGenerate(context.Background()))
	agent.SetAgentPKIManager(a, m)
	agent.SetAgentState(a, state)
	agent.SetAgentMachineID(a, "machine-1")

	return a
}

func (suite *EnrollmentPublicTestSuite) TestRetryEnrollmentIfPending() {
	tests := []struct {
		name      string
		state     types.AgentState
		setupMock func(*agentMocks.MockNATSClient)
	}{
		{
			name:  "a pending agent asks again",
			state: types.AgentPending,
			setupMock: func(publisher *agentMocks.MockNATSClient) {
				// The controller keys acceptance by machine ID, so asking again
				// overwrites the pending entry rather than adding one.
				publisher.EXPECT().
					PublishCore(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil).
					Times(1)
			},
		},
		{
			name:  "a pending agent whose republish fails keeps trying",
			state: types.AgentPending,
			setupMock: func(publisher *agentMocks.MockNATSClient) {
				publisher.EXPECT().
					PublishCore(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(fmt.Errorf("no route to controller")).
					Times(1)
			},
		},
		{
			name:  "a ready agent asks for nothing",
			state: types.AgentReady,
			setupMock: func(publisher *agentMocks.MockNATSClient) {
				publisher.EXPECT().
					PublishCore(gomock.Any(), gomock.Any(), gomock.Any()).
					Times(0)
			},
		},
		{
			name:  "a cordoned agent asks for nothing either",
			state: types.AgentCordoned,
			setupMock: func(publisher *agentMocks.MockNATSClient) {
				publisher.EXPECT().
					PublishCore(gomock.Any(), gomock.Any(), gomock.Any()).
					Times(0)
			},
		},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			ctrl := gomock.NewController(suite.T())
			publisher := agentMocks.NewMockNATSClient(ctrl)

			tt.setupMock(publisher)

			a := suite.pendingAgent(tt.state, publisher)

			agent.ExportRetryEnrollmentIfPending(context.Background(), a)
		})
	}
}

// In order for `go test` to run this suite, we need to create
// a normal test function and pass our suite to suite.Run.

// callerKey marks the ctx of the caller, to show that a call passes it on.
type callerKey struct{}
