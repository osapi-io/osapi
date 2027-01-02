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

package config_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/validation"
)

// testSigningKey is a fixture signing key long enough to satisfy the
// minimum-length validation, used wherever a test only needs a valid value.
const testSigningKey = "test-signing-key-0123456789abcdef"

type ConfigPublicTestSuite struct {
	suite.Suite
}

func (s *ConfigPublicTestSuite) TestValidate() {
	// closedSet is a valid config with one change, for the cases of each
	// closed set, format and bound that validate checks.
	closedSet := func(set func(c *config.Config)) config.Config {
		c := s.validConfig(config.NATS{
			Stream:    config.NATSStream{Name: "JOBS", Subjects: "jobs.>"},
			KV:        config.NATSKV{Bucket: "job-queue"},
			Registry:  config.NATSRegistry{Bucket: "agent-registry"},
			Facts:     config.NATSFacts{Bucket: "agent-facts"},
			State:     config.NATSState{Bucket: "agent-state"},
			FileState: config.NATSFileState{Bucket: "file-state"},
			Objects:   config.NATSObjects{Bucket: "file-objects"},
		})
		set(&c)

		return c
	}

	tests := []struct {
		name         string
		config       config.Config
		validateFunc func(error)
	}{
		{
			name: "valid config",
			config: config.Config{
				Controller: config.Controller{
					Audit:   testAudit,
					Secrets: config.ControllerSecrets{Timeout: "3s"},
					Client: config.Client{
						Security: config.ClientSecurity{
							BearerToken: "test-bearer-token",
						},
					},
					API: config.APIServer{
						Port: 8080,
						Security: config.ServerSecurity{
							SigningKeys: []config.SigningKey{{ID: "test", Key: testSigningKey}},
						},
					},
					NATS: config.NATSConnection{URLs: []string{"nats://localhost:4222"}},
				},
				NATS: config.NATS{
					Stream:   config.NATSStream{Name: "JOBS", Subjects: "jobs.>"},
					KV:       config.NATSKV{Bucket: "job-queue"},
					Registry: config.NATSRegistry{Bucket: "agent-registry"},
				},
				Agent: config.AgentConfig{
					NATS:     config.NATSConnection{URLs: []string{"nats://localhost:4222"}},
					MaxJobs:  10,
					Consumer: config.AgentConsumer{MaxWaiting: 10000},
					Conditions: config.AgentConditions{
						MemoryPressureThreshold: 90,
						HighLoadMultiplier:      2.0,
						DiskPressureThreshold:   90,
					},
				},
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "missing signing key",
			config: config.Config{
				Controller: config.Controller{
					Audit:   testAudit,
					Secrets: config.ControllerSecrets{Timeout: "3s"},
					Client: config.Client{
						Security: config.ClientSecurity{
							BearerToken: "test-bearer-token",
						},
					},
					API: config.APIServer{
						Security: config.ServerSecurity{
							SigningKeys: []config.SigningKey{{ID: "test", Key: ""}},
						},
					},
				},
			},
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(
					err.Error(),
					"controller.api.security.signing_keys[0].key breaks its rule",
				)
			},
		},
		{
			name: "signing key one character under the minimum",
			config: config.Config{
				Controller: config.Controller{
					Audit:   testAudit,
					Secrets: config.ControllerSecrets{Timeout: "3s"},
					Client: config.Client{
						Security: config.ClientSecurity{
							BearerToken: "test-bearer-token",
						},
					},
					API: config.APIServer{
						Security: config.ServerSecurity{
							SigningKeys: []config.SigningKey{
								{ID: "test", Key: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
							}, // 31 characters
						},
					},
				},
			},
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(
					err.Error(),
					"controller.api.security.signing_keys[0].key breaks its rule",
				)
			},
		},
		{
			name: "signing key at the minimum length",
			config: config.Config{
				Controller: config.Controller{
					Audit:   testAudit,
					Secrets: config.ControllerSecrets{Timeout: "3s"},
					Client: config.Client{
						Security: config.ClientSecurity{
							BearerToken: "test-bearer-token",
						},
					},
					API: config.APIServer{
						Port: 8080,
						Security: config.ServerSecurity{
							SigningKeys: []config.SigningKey{
								{ID: "test", Key: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
							}, // 32 characters
						},
					},
					NATS: config.NATSConnection{URLs: []string{"nats://localhost:4222"}},
				},
				NATS: config.NATS{
					Stream:   config.NATSStream{Name: "JOBS", Subjects: "jobs.>"},
					KV:       config.NATSKV{Bucket: "job-queue"},
					Registry: config.NATSRegistry{Bucket: "agent-registry"},
				},
				Agent: config.AgentConfig{
					NATS:     config.NATSConnection{URLs: []string{"nats://localhost:4222"}},
					MaxJobs:  10,
					Consumer: config.AgentConsumer{MaxWaiting: 10000},
					Conditions: config.AgentConditions{
						MemoryPressureThreshold: 90,
						HighLoadMultiplier:      2.0,
						DiskPressureThreshold:   90,
					},
				},
			},
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "committed example placeholder signing key",
			config: config.Config{
				Controller: config.Controller{
					Audit:   testAudit,
					Secrets: config.ControllerSecrets{Timeout: "3s"},
					Client: config.Client{
						Security: config.ClientSecurity{
							BearerToken: "test-bearer-token",
						},
					},
					API: config.APIServer{
						Security: config.ServerSecurity{
							SigningKeys: []config.SigningKey{
								{ID: "test", Key: "CHANGE_ME_BEFORE_DEPLOYING"},
							},
						},
					},
				},
			},
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(
					err.Error(),
					"controller.api.security.signing_keys[0].key breaks its rule",
				)
			},
		},
		{
			name: "when there is no bearer token, it is valid: only the CLI needs one, when it calls",
			config: config.Config{
				Controller: config.Controller{
					Audit:   testAudit,
					Secrets: config.ControllerSecrets{Timeout: "3s"},
					Client: config.Client{
						Security: config.ClientSecurity{
							BearerToken: "",
						},
					},
					API: config.APIServer{
						Security: config.ServerSecurity{
							SigningKeys: []config.SigningKey{{ID: "test", Key: testSigningKey}},
						},
					},
				},
			},
			validateFunc: func(err error) {
				if err != nil {
					s.NotContains(err.Error(), "bearer_token")
				}
			},
		},
		{
			name: "when every closed-set value is one of its set passes",
			config: closedSet(func(c *config.Config) {
				c.NATS.Server.Auth.Type = "user_pass"
				c.NATS.Server.Auth.Users = []config.NATSServerUser{
					{Username: "a", Password: "b", Role: "controller"},
				}
				c.NATS.Server.Auth.NKeyRoles = map[string]string{"UABC": "agent"}
				c.NATS.Stream.Storage = "file"
				c.NATS.Stream.Discard = "old"
				c.NATS.KV.TTL = "24h"
				c.NATS.DLQ.MaxAge = "168h"
				c.Controller.NATS.Auth.Type = "nkey"
				c.Agent.NATS.Auth.Type = "creds"
				c.Telemetry.Tracing.Exporter = "otlp"
				c.Agent.Consumer.ReplayPolicy = "instant"
				c.Agent.Consumer.BackOff = []string{"30s", "2m"}
				c.Controller.Notifications.Notifier = "log"
				c.NATS.Server.Metrics.Enabled = true
				c.NATS.Server.Metrics.Port = 9091
			}),
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when a NATS server user has a role outside the set fails",
			config: closedSet(func(c *config.Config) {
				c.NATS.Server.Auth.Users = []config.NATSServerUser{
					{Username: "a", Password: "b", Role: "contoller"},
				}
			}),
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(strings.ToLower(err.Error()), "role")
			},
		},
		{
			name: "when a NATS server user has no username fails",
			config: closedSet(func(c *config.Config) {
				c.NATS.Server.Auth.Users = []config.NATSServerUser{{Password: "b"}}
			}),
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(strings.ToLower(err.Error()), "username")
			},
		},
		{
			name: "when a list of NATS URLs has one scheme and agrees with tls passes",
			config: closedSet(func(c *config.Config) {
				c.Controller.NATS.TLS.Enabled = true
				c.Controller.NATS.URLs = []string{
					"tls://nats-1.example.com:4222", "tls://nats-2.example.com:4222",
				}
			}),
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when a list of NATS URLs mixes schemes fails",
			config: closedSet(func(c *config.Config) {
				c.Controller.Join.URLs = []string{
					"tls://nats-1.example.com:4222", "nats://nats-2.example.com:4222",
				}
			}),
			validateFunc: func(err error) {
				s.ErrorContains(
					err,
					"controller.join.urls: nats://nats-2.example.com:4222 has the scheme nats",
				)
				s.Equal(config.RuleURLs, config.RuleOf(err))
			},
		},
		{
			name: "when a tls:// URL has tls.enabled off fails",
			config: closedSet(func(c *config.Config) {
				c.Agent.NATS.URLs = []string{"tls://nats-1.example.com:4222"}
			}),
			validateFunc: func(err error) {
				s.ErrorContains(
					err,
					"agent.nats.urls: tls://nats-1.example.com:4222 and tls.enabled: false do not agree",
				)
			},
		},
		{
			name: "when a NATS URL has a user fails",
			config: closedSet(func(c *config.Config) {
				c.Controller.NATS.URLs = []string{"nats://alice:secret@nats-1.example.com:4222"}
			}),
			validateFunc: func(err error) {
				s.ErrorContains(
					err,
					"controller.nats.urls: the URL of nats-1.example.com:4222 has a user",
				)
			},
		},
		{
			name: "when the name of the NATS server has a space fails",
			config: closedSet(func(c *config.Config) {
				c.NATS.Server.Name = "my hub"
			}),
			validateFunc: func(err error) {
				s.ErrorContains(err, `nats.server.name breaks its rule "excludes= "`)
			},
		},
		{
			name: "when the NATS server has a name with no space passes",
			config: closedSet(func(c *config.Config) {
				c.NATS.Server.Name = "hub.example.com"
			}),
			validateFunc: func(err error) {
				s.NoError(err)
			},
		},
		{
			name: "when an nkey role is outside the set fails",
			config: closedSet(
				func(c *config.Config) { c.NATS.Server.Auth.NKeyRoles = map[string]string{"UABC": "bogus"} },
			),
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(strings.ToLower(err.Error()), "nkey_roles")
			},
		},
		{
			name:   "when the server auth type is outside the set fails",
			config: closedSet(func(c *config.Config) { c.NATS.Server.Auth.Type = "bogus" }),
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(strings.ToLower(err.Error()), "type")
			},
		},
		{
			name:   "when a client auth type is outside the set fails",
			config: closedSet(func(c *config.Config) { c.Agent.NATS.Auth.Type = "bogus" }),
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(strings.ToLower(err.Error()), "type")
			},
		},
		{
			name:   "when a storage is outside the set fails",
			config: closedSet(func(c *config.Config) { c.NATS.Stream.Storage = "bogus" }),
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(strings.ToLower(err.Error()), "storage")
			},
		},
		{
			name:   "when a KV storage is outside the set fails",
			config: closedSet(func(c *config.Config) { c.NATS.Registry.Storage = "disk" }),
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(strings.ToLower(err.Error()), "storage")
			},
		},
		{
			name:   "when the discard policy is outside the set fails",
			config: closedSet(func(c *config.Config) { c.NATS.Stream.Discard = "bogus" }),
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(strings.ToLower(err.Error()), "discard")
			},
		},
		{
			name:   "when the tracing exporter is outside the set fails",
			config: closedSet(func(c *config.Config) { c.Telemetry.Tracing.Exporter = "bogus" }),
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(strings.ToLower(err.Error()), "exporter")
			},
		},
		{
			name:   "when the replay policy is outside the set fails",
			config: closedSet(func(c *config.Config) { c.Agent.Consumer.ReplayPolicy = "bogus" }),
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(strings.ToLower(err.Error()), "replay_policy")
			},
		},
		{
			name:   "when a back off is not a Go duration fails",
			config: closedSet(func(c *config.Config) { c.Agent.Consumer.BackOff = []string{"x"} }),
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(strings.ToLower(err.Error()), "back_off")
			},
		},
		{
			name: "when the notifier is outside the set fails",
			config: closedSet(
				func(c *config.Config) { c.Controller.Notifications.Notifier = "bogus" },
			),
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(strings.ToLower(err.Error()), "notifier")
			},
		},
		{
			name:   "when the job KV ttl is not a Go duration fails",
			config: closedSet(func(c *config.Config) { c.NATS.KV.TTL = "7d" }),
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(strings.ToLower(err.Error()), "ttl")
			},
		},
		{
			name:   "when a replica count is negative fails",
			config: closedSet(func(c *config.Config) { c.NATS.KV.Replicas = -1 }),
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(strings.ToLower(err.Error()), "replicas")
			},
		},
		{
			name:   "when max bytes is below -1, the unlimited value, fails",
			config: closedSet(func(c *config.Config) { c.NATS.KV.MaxBytes = -2 }),
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(strings.ToLower(err.Error()), "max_bytes")
			},
		},
		{
			name: "when the high CPU percent is negative fails",
			config: closedSet(
				func(c *config.Config) { c.Agent.ProcessConditions.HighCPUPercent = -1 },
			),
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(strings.ToLower(err.Error()), "high_cpu_percent")
			},
		},
		{
			name:   "when the audit stream name has a space fails",
			config: closedSet(func(c *config.Config) { c.NATS.Audit.Stream = "AUDIT LOG" }),
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(strings.ToLower(err.Error()), "stream")
			},
		},
		{
			name: "when metrics is on with port 0 fails",
			config: closedSet(func(c *config.Config) {
				c.NATS.Server.Metrics.Enabled = true
				c.NATS.Server.Metrics.Port = 0
			}),
			validateFunc: func(err error) {
				s.Require().Error(err)
				s.Contains(strings.ToLower(err.Error()), "port")
			},
		},
		{
			name:   "when nothing is set and no owner gave defaults, it is not valid",
			config: config.Config{},
			validateFunc: func(err error) {
				s.Error(err)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			c := withKeys(tt.config)
			tt.validateFunc(validated(&c))
		})
	}

	base := func() config.NATS {
		return config.NATS{
			Stream:    config.NATSStream{Name: "JOBS", Subjects: "jobs.>"},
			KV:        config.NATSKV{Bucket: "job-queue"},
			Registry:  config.NATSRegistry{Bucket: "agent-registry"},
			Facts:     config.NATSFacts{Bucket: "agent-facts"},
			State:     config.NATSState{Bucket: "agent-state"},
			FileState: config.NATSFileState{Bucket: "file-state"},
			Objects:   config.NATSObjects{Bucket: "file-objects"},
		}
	}

	bucketsTests := []struct {
		name    string
		change  func(*config.NATS)
		wantErr string
	}{
		{
			name:   "when each bucket has its own name passes",
			change: func(*config.NATS) {},
		},
		{
			name:   "when an optional bucket is unset passes",
			change: func(n *config.NATS) { n.Facts.Bucket, n.State.Bucket = "", "" },
		},
		{
			name: "when an Object Store bucket has the name of a KV bucket passes",
			change: func(n *config.NATS) {
				n.Objects.Bucket = "file-state"
			},
		},
		{
			name:    "when a bucket name is not valid in NATS fails",
			change:  func(n *config.NATS) { n.Registry.Bucket = "agent.registry" },
			wantErr: "not a valid NATS bucket name",
		},
		{
			name:    "when an optional bucket name is not valid in NATS fails",
			change:  func(n *config.NATS) { n.State.Bucket = "agent state" },
			wantErr: "not a valid NATS bucket name",
		},
		{
			name:    "when the namespace is not valid in NATS fails",
			change:  func(n *config.NATS) { n.Server.Namespace = "osapi.prod" },
			wantErr: "not a valid NATS bucket name",
		},
		{
			name:    "when two KV settings name the same bucket fails",
			change:  func(n *config.NATS) { n.Registry.Bucket = "job-queue" },
			wantErr: `nats.kv.bucket and nats.registry.bucket are both "job-queue": each needs its own bucket`,
		},
	}

	for _, tt := range bucketsTests {
		s.Run(tt.name, func() {
			n := base()
			tt.change(&n)
			c := withKeys(s.validConfig(n))

			err := validated(&c)
			if tt.wantErr == "" {
				s.NoError(err)
				return
			}
			s.Require().Error(err)
			msg := err.Error()
			if m, ok := validation.Struct(context.Background(), c); !ok {
				msg = m
			}
			s.Contains(msg, tt.wantErr)
		})
	}

	s.Run("when two Object Store settings name the same bucket fails", func() {
		// There is one Object Store setting today, so the check runs on a
		// list that has two.
		err := config.ExportSharedObjectStoreBucket([]config.ObjectStoreBucketInfo{
			{Key: "nats.objects.bucket", Bucket: "files"},
			{Key: "nats.other.bucket", Bucket: "files"},
		})
		s.EqualError(
			err,
			`nats.objects.bucket and nats.other.bucket are both "files": each needs its own bucket`,
		)
	})

	registerValidatorsErrorTests := []struct {
		name         string
		setupMock    func()
		validateFunc func(err error)
	}{
		{
			name: "when validator registration fails returns error",
			setupMock: func() {
				config.SetRegisterValidatorsFn(func(_ *validator.Validate) error {
					return errors.New("validator registration failed")
				})
			},
			validateFunc: func(err error) {
				s.Error(err)
				s.Contains(err.Error(), "validator registration failed")
			},
		},
	}

	for _, tt := range registerValidatorsErrorTests {
		s.Run(tt.name, func() {
			tt.setupMock()
			defer config.ResetRegisterValidatorsFn()
			c := &config.Config{
				Controller: config.Controller{
					Audit:   testAudit,
					Secrets: config.ControllerSecrets{Timeout: "3s"},
					Client: config.Client{
						Security: config.ClientSecurity{
							BearerToken: "test-token",
						},
					},
					API: config.APIServer{
						Security: config.ServerSecurity{
							SigningKeys: []config.SigningKey{{ID: "test", Key: testSigningKey}},
						},
					},
				},
			}

			k := withKeys(*c)
			err := validated(&k)
			tt.validateFunc(err)
		})
	}

	valid := func() config.Config {
		return config.Config{
			Controller: config.Controller{
				Audit:   testAudit,
				Secrets: config.ControllerSecrets{Timeout: "3s"},
				Client: config.Client{
					Security: config.ClientSecurity{BearerToken: "test-bearer-token"},
				},
				API: config.APIServer{
					Port: 8080,
					Security: config.ServerSecurity{
						SigningKeys: []config.SigningKey{{ID: "test", Key: testSigningKey}},
					},
				},
				NATS: config.NATSConnection{URLs: []string{"nats://localhost:4222"}},
			},
			NATS: config.NATS{
				Stream:   config.NATSStream{Name: "JOBS", Subjects: "jobs.>"},
				KV:       config.NATSKV{Bucket: "job-queue"},
				Registry: config.NATSRegistry{Bucket: "agent-registry"},
			},
			Agent: config.AgentConfig{
				NATS:     config.NATSConnection{URLs: []string{"nats://localhost:4222"}},
				MaxJobs:  10,
				Consumer: config.AgentConsumer{MaxWaiting: 10000},
				Conditions: config.AgentConditions{
					MemoryPressureThreshold: 90,
					HighLoadMultiplier:      2.0,
					DiskPressureThreshold:   90,
				},
			},
		}
	}

	uRLTests := []struct {
		name    string
		set     func(c *config.Config)
		wantErr string
	}{
		{
			name: "every url set to an http or https URL",
			set: func(c *config.Config) {
				c.Controller.API.Host = "127.0.0.1"
				c.Controller.API.URL = "https://hub.example.ts.net/"
				c.Controller.UI.URL = "https://hub.example.ts.net/"
				c.Controller.Metrics.URL = "http://hub.example.ts.net:9090/metrics"
				c.Telemetry.Tracing.URL = "http://hub.example.ts.net:16686/"
				c.Agent.Metrics.URL = "http://vm.example:9091/metrics"
				c.NATS.Server.URL = "nats://hub.example.ts.net:4222"
				c.NATS.Server.Metrics.URL = "http://hub.example.ts.net:9092/"
			},
		},
		{
			name: "api url without a scheme",
			set: func(c *config.Config) {
				c.Controller.API.URL = "hub.example.ts.net:8080"
			},
			wantErr: "controller.api.url breaks its rule",
		},
		{
			name: "tracing url with a scheme other than http",
			set: func(c *config.Config) {
				c.Telemetry.Tracing.URL = "grpc://hub.example.ts.net:4317"
			},
			wantErr: "telemetry.tracing.url breaks its rule",
		},
		{
			name: "ui url that is a path",
			set: func(c *config.Config) {
				c.Controller.UI.URL = "/ui"
			},
			wantErr: "controller.ui.url breaks its rule",
		},
		{
			name: "http url without a host",
			set: func(c *config.Config) {
				c.Controller.Metrics.URL = "http://"
			},
			wantErr: "controller.metrics.url breaks its rule",
		},
		{
			name: "nats server url with http",
			set: func(c *config.Config) {
				c.NATS.Server.URL = "http://hub.example.ts.net:4222"
			},
			wantErr: "nats.server.url breaks its rule \"startswith=nats://|startswith=tls://\"",
		},
		{
			name: "nats server url with a made-up scheme",
			set: func(c *config.Config) {
				c.NATS.Server.URL = "hub:4222"
			},
			wantErr: "nats.server.url breaks its rule \"startswith=nats://|startswith=tls://\"",
		},
		{
			name: "nats server url with tls",
			set: func(c *config.Config) {
				c.NATS.Server.URL = "tls://hub.example.ts.net:4222"
			},
		},
		{
			name: "nats server url that is a bare hostname",
			set: func(c *config.Config) {
				c.NATS.Server.URL = "hub.example.ts.net"
			},
			wantErr: "nats.server.url breaks its rule \"url\"",
		},
	}

	for _, tt := range uRLTests {
		s.Run(tt.name, func() {
			c := valid()
			tt.set(&c)
			c = withKeys(c)

			err := validated(&c)

			if tt.wantErr == "" {
				s.NoError(err)

				return
			}
			s.Error(err)
			s.Contains(err.Error(), tt.wantErr)
		})
	}
}

// validated is each problem of c, as config.Validate finds them, as one
// error with the rule of the first, or nil.
func validated(
	c *config.Config,
) error {
	problems := config.Validate(context.Background(), c)
	if len(problems) == 0 {
		return nil
	}
	msgs := make([]string, 0, len(problems))
	for _, p := range problems {
		msgs = append(msgs, p.String())
	}

	return &config.Error{Rule: problems[0].Rule, Err: errors.New(strings.Join(msgs, "; "))}
}

// withKeys is c with a value of each key that has no zero value, as the
// defaults give it: the durations that the code waits on, the workers of
// the reconcilers, and the suite.
func withKeys(
	c config.Config,
) config.Config {
	set := func(v *string, d string) {
		if *v == "" {
			*v = d
		}
	}
	set(&c.Controller.Client.Timeout, "10m")
	set(&c.Controller.API.JobTimeout, "30s")
	set(&c.Controller.PKI.RotationGracePeriod, "24h")
	set(&c.Controller.PKI.RetiredKeyLifetime, "168h")
	set(&c.Controller.PKI.NameGracePeriod, "5m")
	set(&c.Agent.Consumer.AckWait, "2m")
	set(&c.Agent.Facts.Interval, "60s")
	set(&c.Agent.Pending.RescueAfter, "90s")
	set(&c.Agent.Exec.Timeout, "10m")
	set(&c.Agent.Broker.Runtime, "5m")
	set(&c.Agent.ShutdownTimeout, "35m")
	set(&c.Controller.Cluster.QuietTimeout, "5m")
	set(&c.Controller.Join.AgentTTL, "720h")
	set(&c.Agent.PKI.JoinTimeout, "1m")
	set(&c.Crypto.Suite, "hybrid")
	if c.Controller.API.MaxUpload == 0 {
		c.Controller.API.MaxUpload = 1 << 30
	}
	for _, r := range []*config.Reconcilers{
		&c.Controller.Reconcilers, &c.Agent.Reconcilers, &c.NATS.Server.Reconcilers,
	} {
		set(&r.Resync, "10m")
		if r.Workers == 0 {
			r.Workers = 1
		}
	}

	return c
}

// testAudit is the controller.audit of a config that passes Validate: the
// defaults of controller start.
var testAudit = config.ControllerAudit{
	StoreTimeout: "5s", Batch: 100, Wait: "1s", Timeout: "10s", RetryMin: "1s", RetryMax: "5m",
	Behind: 1000,
}

// validConfig returns a config that passes Validate, with nats replaced.
func (s *ConfigPublicTestSuite) validConfig(
	nats config.NATS,
) config.Config {
	return config.Config{
		Controller: config.Controller{
			Audit:   testAudit,
			Secrets: config.ControllerSecrets{Timeout: "3s"},
			Client: config.Client{
				Security: config.ClientSecurity{BearerToken: "test-bearer-token"},
			},
			API: config.APIServer{
				Port: 8080,
				Security: config.ServerSecurity{
					SigningKeys: []config.SigningKey{{ID: "test", Key: testSigningKey}},
				},
			},
			NATS: config.NATSConnection{URLs: []string{"nats://localhost:4222"}},
		},
		NATS: nats,
		Agent: config.AgentConfig{
			NATS:     config.NATSConnection{URLs: []string{"nats://localhost:4222"}},
			MaxJobs:  10,
			Consumer: config.AgentConsumer{MaxWaiting: 10000},
			Conditions: config.AgentConditions{
				MemoryPressureThreshold: 90,
				HighLoadMultiplier:      2.0,
				DiskPressureThreshold:   90,
			},
		},
	}
}

func TestConfigPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ConfigPublicTestSuite))
}
