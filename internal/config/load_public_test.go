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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/secret/vault"
)

// validConfig is a config file holding the two required keys, then extra.
func validConfig(
	extra ...string,
) string {
	return strings.Join(append([]string{
		"controller:",
		"  api:",
		"    security:",
		"      signing_keys:",
		"        - id: test",
		"          key: " + testSigningKey,
		"  client:",
		"    security:",
		"      bearer_token: token",
	}, extra...), "\n")
}

type LoadPublicTestSuite struct {
	suite.Suite

	kv *behavior.Behavior
}

func (s *LoadPublicTestSuite) SetupTest() {
	s.kv = registerKV()
}

func (s *LoadPublicTestSuite) TearDownTest() {
	behavior.Reset()
}

func (s *LoadPublicTestSuite) TearDownSubTest() {
	config.ResetRegisterValidatorsFn()
}

// write puts body in a config file and returns its path.
func (s *LoadPublicTestSuite) write(
	body string,
) string {
	path := filepath.Join(s.T().TempDir(), "osapi.yaml")
	s.Require().NoError(os.WriteFile(path, []byte(body), 0o600))

	return path
}

func (s *LoadPublicTestSuite) TestLoad() {
	tests := []struct {
		name         string
		body         string
		missing      bool
		env          map[string]string
		register     func(*validator.Validate) error
		dir          bool
		wantErr      string
		wantRule     string
		validateFunc func(v *viper.Viper, c config.Config)
	}{
		{
			name: "when the file has a key that osapi does not have, the start takes the file",
			body: validConfig("nosuchsection:", "  a: 1"),
			validateFunc: func(_ *viper.Viper, c config.Config) {
				s.Equal(8080, c.Controller.API.Port)
			},
		},
		{
			name: "when the file is valid, the defaults apply",
			body: validConfig(),
			validateFunc: func(v *viper.Viper, c config.Config) {
				s.Equal(8080, c.Controller.API.Port)
				s.Equal([]string{"tls://localhost:4222"}, c.Controller.NATS.URLs,
					"the controller's NATS default")
				s.Equal(1, c.NATS.Replicas)
				s.Equal(1, c.NATS.KV.Replicas)
				s.Equal(
					int64(1),
					config.Value(v, config.Key{Name: "nats.kv.replicas", Type: "int"}),
				)
				s.Equal(config.SourceDefault, config.Source(v, "nats.kv.replicas"))
				s.Equal("/var/kv", behavior.Settings[kvSettings](s.kv).Dir,
					"a behavior's setting default")
				s.Equal(config.SourceDefault, config.Source(v, "behaviors.kv.dir"))
				s.Equal(config.SourceUnset, config.Source(v, "controller.api.url"),
					"a choice of the operator that nothing set")
				s.Equal(config.SourceUnset, config.Source(v, "no.such.key"))
			},
		},
		{
			name: "when nats.replicas is set, each stream and bucket that sets none takes it",
			body: validConfig(),
			env: map[string]string{
				"OSAPI_NATS_REPLICAS":          "3",
				"OSAPI_NATS_REGISTRY_REPLICAS": "1",
			},
			validateFunc: func(v *viper.Viper, c config.Config) {
				// config get and config list read v: each key shows the
				// value in effect, and where it came from.
				kv := config.Key{Name: "nats.kv.replicas", Type: "int"}
				s.Equal(int64(3), config.Value(v, kv))
				s.Equal(config.SourceDefault, config.Source(v, kv.Name))
				s.Equal(config.SourceEnv, config.Source(v, "nats.registry.replicas"))
				n := c.NATS
				s.Equal(
					[]int{3, 3, 3, 3, 1, 3, 3, 3, 3, 3, 3, 3, 3},
					[]int{
						n.Stream.Replicas, n.KV.Replicas, n.DLQ.Replicas, n.Audit.Replicas,
						n.Registry.Replicas, n.Facts.Replicas, n.State.Replicas,
						n.Objects.Replicas, n.FileState.Replicas, n.Secrets.Replicas,
						n.Enrollment.Replicas, n.Reconcile.Replicas, n.Cluster.Replicas,
					},
				)
			},
		},
		{
			name: "when the file and the environment set a behavior's settings",
			body: validConfig("behaviors:", "  kv:", "    dir: /srv/kv"),
			env:  map[string]string{"OSAPI_BEHAVIORS_KV_LEVEL": "3"},
			validateFunc: func(v *viper.Viper, _ config.Config) {
				got := behavior.Settings[kvSettings](s.kv)
				s.Equal("/srv/kv", got.Dir)
				s.Equal(3, got.Level)
				s.Equal(10, got.Limit.Max)
				s.Equal(config.SourceFile, config.Source(v, "behaviors.kv.dir"))
				s.Equal(config.SourceEnv, config.Source(v, "behaviors.kv.level"))
			},
		},
		{
			name: "when the file and the environment set an extension behavior's settings",
			body: validConfig("behaviors:", "  acme:", "    kv:", "      dir: /srv/acme"),
			env:  map[string]string{"OSAPI_BEHAVIORS_ACME_KV_LEVEL": "4"},
			validateFunc: func(v *viper.Viper, _ config.Config) {
				got := behavior.Settings[kvSettings](acmeKV)
				s.Equal("/srv/acme", got.Dir)
				s.Equal(4, got.Level)
				s.Equal(config.SourceFile, config.Source(v, "behaviors.acme.kv.dir"))
				s.Equal(config.SourceEnv, config.Source(v, "behaviors.acme.kv.level"))
				s.Equal("/var/kv", behavior.Settings[kvSettings](s.kv).Dir)
			},
		},
		{
			name: "when the file and the environment set an endpoint group's settings",
			body: validConfig("  endpoints:", "    kvgroup:", "      dir: /srv/kvgroup"),
			env:  map[string]string{"OSAPI_CONTROLLER_ENDPOINTS_KVGROUP_LEVEL": "4"},
			validateFunc: func(v *viper.Viper, _ config.Config) {
				got := endpoint.Settings[kvSettings](kvGroup)
				s.Equal("/srv/kvgroup", got.Dir)
				s.Equal(4, got.Level)
				s.Equal(config.SourceFile, config.Source(v, "controller.endpoints.kvgroup.dir"))
				s.Equal(config.SourceEnv, config.Source(v, "controller.endpoints.kvgroup.level"))
			},
		},
		{
			name:     "when an endpoint group's setting breaks its rule, it is a setting problem",
			body:     validConfig(),
			env:      map[string]string{"OSAPI_CONTROLLER_ENDPOINTS_KVGROUP_LEVEL": "9"},
			wantErr:  "controller.endpoints.kvgroup.level",
			wantRule: config.RuleSetting,
		},
		{
			name: "when the file has signing keys, the first is the signer",
			body: strings.Replace(validConfig(), "        - id: test",
				"        - id: new\n          key: "+testSigningKey+"-new\n        - id: test", 1),
			validateFunc: func(_ *viper.Viper, c config.Config) {
				keys := c.Controller.API.Security.Keys()
				s.Equal(authtoken.Keys{
					{ID: "new", Secret: testSigningKey + "-new"},
					{ID: "test", Secret: testSigningKey},
				}, keys)
			},
		},
		{
			name: "when the environment sets the signing keys, each id=key pair is a key",
			body: validConfig(),
			env: map[string]string{
				"OSAPI_CONTROLLER_API_SECURITY_SIGNING_KEYS": "new=" + testSigningKey +
					"-new,old=" + testSigningKey,
			},
			validateFunc: func(v *viper.Viper, c config.Config) {
				s.Equal([]config.SigningKey{
					{ID: "new", Key: testSigningKey + "-new"},
					{ID: "old", Key: testSigningKey},
				}, c.Controller.API.Security.SigningKeys)
				s.Equal(config.SourceEnv, config.Source(v, "controller.api.security.signing_keys"))
			},
		},
		{
			name: "when an environment pair has no id, the key has none",
			body: validConfig(),
			env: map[string]string{
				"OSAPI_CONTROLLER_API_SECURITY_SIGNING_KEYS": testSigningKey,
			},
			wantErr:  `controller.api.security.signing_keys[0].id breaks its rule "required"`,
			wantRule: config.RuleValue,
		},
		{
			name: "when an environment key with no id ends in base64 padding, the key has no id",
			body: validConfig(),
			env: map[string]string{
				"OSAPI_CONTROLLER_API_SECURITY_SIGNING_KEYS": testSigningKey + "==",
			},
			wantErr:  `controller.api.security.signing_keys[0].id breaks its rule "required"`,
			wantRule: config.RuleValue,
		},
		{
			name: "when the list of signing keys is empty, the config loads: the controller makes a key",
			body: strings.Replace(validConfig(),
				"      signing_keys:\n        - id: test\n          key: "+testSigningKey,
				`      signing_keys: ""`, 1),
			validateFunc: func(_ *viper.Viper, c config.Config) {
				s.Empty(c.Controller.API.Security.SigningKeys)
			},
		},
		{
			name: "when two signing keys have one id, the config does not load",
			body: validConfig(),
			env: map[string]string{
				"OSAPI_CONTROLLER_API_SECURITY_SIGNING_KEYS": "a=" + testSigningKey +
					",a=" + testSigningKey,
			},
			wantErr:  `controller.api.security.signing_keys breaks its rule "unique=ID"`,
			wantRule: config.RuleValue,
		},
		{
			name: "when the environment sets a list, each comma starts an item",
			body: validConfig(),
			env: map[string]string{
				"OSAPI_CONTROLLER_API_SECURITY_CORS_ALLOW_ORIGINS": "https://a,https://b",
			},
			validateFunc: func(_ *viper.Viper, c config.Config) {
				s.Equal([]string{"https://a", "https://b"},
					c.Controller.API.Security.CORS.AllowOrigins)
			},
		},
		{
			name: "when a list is an empty string, it is empty",
			body: validConfig("agent:", "  consumer:", `    back_off: ""`),
			validateFunc: func(_ *viper.Viper, c config.Config) {
				s.Empty(c.Agent.Consumer.BackOff)
			},
		},
		{
			name:     "when the file is missing",
			missing:  true,
			wantErr:  "read ",
			wantRule: config.RuleFile,
		},
		{
			name:     "when the path cannot be read as a file",
			dir:      true,
			wantErr:  "read ",
			wantRule: config.RuleFile,
		},
		{
			name:     "when the file is not YAML",
			body:     "controller:\n  api:\n    port: [\n",
			wantErr:  "read ",
			wantRule: config.RuleParse,
		},
		{
			name:     "when a value has the wrong shape",
			body:     validConfig("agent: [1]"),
			wantErr:  "parse ",
			wantRule: config.RuleParse,
		},
		{
			name:     "when a value breaks a constraint",
			body:     strings.Replace(validConfig(), testSigningKey, "short", 1),
			wantErr:  `controller.api.security.signing_keys[0].key breaks its rule "signing_key": signing key`,
			wantRule: config.RuleValue,
		},
		{
			name: "when a custom role grants a permission that osapi does not know",
			body: strings.Replace(validConfig(), testSigningKey, testSigningKey+
				"\n      roles:\n        auditor:\n          permissions: [helth:read]", 1),
			wantErr:  `roles[auditor].permissions[0] breaks its rule "permission": "helth:read" is not a permission`,
			wantRule: config.RuleValue,
		},
		{
			name:     "when a behavior's setting breaks its rule",
			body:     validConfig("behaviors:", "  kv:", "    level: 9"),
			wantErr:  `behaviors.kv.level breaks its rule "max=`,
			wantRule: config.RuleSetting,
		},
		{
			name:     "when a behavior's setting has the wrong shape",
			body:     validConfig("behaviors:", "  kv:", "    level: many"),
			wantErr:  "behaviors.kv",
			wantRule: config.RuleParse,
		},
		{
			name: "when two keys name one bucket",
			body: validConfig(),
			env: map[string]string{
				"OSAPI_NATS_REGISTRY_BUCKET": "shared",
				"OSAPI_NATS_KV_BUCKET":       "shared",
			},
			wantErr:  `are both "shared"`,
			wantRule: config.RuleBucket,
		},
		{
			name: "when a NATS URL has a user, the error names only its host",
			body: validConfig(
				"  nats:",
				"    urls:",
				"      - nats://alice:p@ss@nats-1.example.com:4222",
			),
			wantErr:  "controller.nats.urls: the URL of nats-1.example.com:4222 has a user",
			wantRule: config.RuleURLs,
		},
		{
			name: "when a NATS URL does not parse, its value rule names it",
			body: validConfig(
				"  nats:",
				"    urls:",
				"      - nats://bad host:4222",
			),
			wantErr:  `controller.nats.urls[0] breaks its rule "url"`,
			wantRule: config.RuleValue,
		},
		{
			name:     "when the fingerprint of the client is not one, its value rule names it",
			body:     "controller: {client: {tls: {fingerprint: \"0a:0b\"}}}\n",
			wantErr:  `controller.client.tls.fingerprint breaks its rule "cert_fingerprint"`,
			wantRule: config.RuleValue,
		},
		{
			name:     "when the extra checks fail",
			body:     validConfig(),
			register: func(*validator.Validate) error { return errors.New("boom") },
			wantErr:  "boom",
			wantRule: config.RuleValue,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.register != nil {
				config.SetRegisterValidatorsFn(tc.register)
			}
			for k, v := range tc.env {
				s.T().Setenv(k, v)
			}
			path := filepath.Join(s.T().TempDir(), "osapi.yaml")
			switch {
			case tc.dir:
				path = s.T().TempDir()
			case !tc.missing:
				path = s.write(tc.body)
			}

			v := viper.New()
			var c config.Config
			err := config.Load(v, path, &c)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)
				s.Equal(tc.wantRule, config.RuleOf(err))

				return
			}
			s.Require().NoError(err)
			tc.validateFunc(v, c)
		})
	}

	// A host with no config file at the default path runs on the defaults,
	// where a missing file that -f names is an error.
	if _, err := os.Stat(config.DefaultFile); err == nil {
		s.T().Skip(config.DefaultFile + " is there on this host")
	}
	var c config.Config
	s.Require().NoError(config.Load(viper.New(), config.DefaultFile, &c))
	s.Equal(8080, c.Controller.API.Port, "the default of controller start")
}

func (s *LoadPublicTestSuite) TestLoadOptional() {
	tests := []struct {
		name         string
		body         string
		missing      bool
		env          map[string]string
		validateFunc func(c config.Config, err error)
	}{
		{
			name:    "when the file is not there, it is the defaults and the environment",
			missing: true,
			env:     map[string]string{"OSAPI_CONTROLLER_API_JOB_TIMEOUT": "7s"},
			validateFunc: func(c config.Config, err error) {
				s.Require().NoError(err)
				s.Equal(8080, c.Controller.API.Port)
				s.Equal("7s", c.Controller.API.JobTimeout)
			},
		},
		{
			name: "when the file is there, it is read",
			body: "controller: {api: {port: 9443}}\n",
			validateFunc: func(c config.Config, err error) {
				s.Require().NoError(err)
				s.Equal(9443, c.Controller.API.Port)
			},
		},
		{
			name: "when the file is not YAML, it is the error",
			body: "controller: [",
			validateFunc: func(_ config.Config, err error) {
				s.Equal(config.RuleParse, config.RuleOf(err))
			},
		},
		{
			name:    "when the environment breaks a rule and the file is not there, it is the error",
			missing: true,
			env:     map[string]string{"OSAPI_CONTROLLER_API_PORT": "70000"},
			validateFunc: func(_ config.Config, err error) {
				s.Equal(config.RuleValue, config.RuleOf(err))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			for k, v := range tc.env {
				s.T().Setenv(k, v)
			}
			path := filepath.Join(s.T().TempDir(), "osapi.yaml")
			if !tc.missing {
				path = s.write(tc.body)
			}
			var c config.Config
			err := config.LoadOptional(viper.New(), path, &c)

			tc.validateFunc(c, err)
		})
	}
}

func (s *LoadPublicTestSuite) TestCheck() {
	tests := []struct {
		name    string
		body    string
		missing bool
		want    []config.Problem
	}{
		{name: "when the file is valid there are no problems", body: validConfig()},
		{
			name:    "when the file is missing it is one problem",
			missing: true,
			want: []config.Problem{{
				Rule: config.RuleFile,
				Fix:  config.Checks.Fix(config.RuleFile),
			}},
		},
		{
			name: "when values break rules each is a problem with its key",
			body: strings.Replace(
				validConfig("behaviors:", "  kv:", "    level: 9"), testSigningKey, "short", 1),
			want: []config.Problem{
				{
					Rule: config.RuleValue,
					Key:  "controller.api.security.signing_keys[0].key",
					Fix:  config.Checks.Fix(config.RuleValue),
				},
				{
					Rule: config.RuleSetting,
					Key:  "behaviors.kv.level",
					Fix:  config.Checks.Fix(config.RuleSetting),
				},
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			path := filepath.Join(s.T().TempDir(), "osapi.yaml")
			if !tc.missing {
				path = s.write(tc.body)
			}

			var c config.Config
			got := config.Check(context.Background(), viper.New(), path, &c)

			s.Require().Len(got, len(tc.want))
			for i, want := range tc.want {
				s.Equal(want.Rule, got[i].Rule)
				s.Equal(want.Key, got[i].Key)
				s.Equal(want.Fix, got[i].Fix)
				s.NotEmpty(got[i].Message)
			}
		})
	}
}

func (s *LoadPublicTestSuite) TestDecode() {
	tests := []struct {
		name         string
		data         string
		validateFunc func(c config.Config, err error)
	}{
		{
			name: "when the data has a key, it has it, with the default of each other key",
			data: "nats: {server: {namespace: prod}}\n",
			validateFunc: func(c config.Config, err error) {
				s.Require().NoError(err)
				s.Equal("prod", c.NATS.Server.Namespace)
				s.Equal("operator", c.NATS.Server.Auth.Type)
			},
		},
		{
			name: "when there is no data, it is the defaults",
			validateFunc: func(c config.Config, err error) {
				s.Require().NoError(err)
				s.Equal("osapi", c.NATS.Server.Namespace)
			},
		},
		{
			name: "when the data has a setting of a behavior, the settings of the behavior have it",
			data: "behaviors: {kv: {dir: /srv/kv}}\n",
			validateFunc: func(c config.Config, err error) {
				s.Require().NoError(err)
				got, ok := c.Settings("behaviors.kv").(kvSettings)
				s.Require().True(ok)
				s.Equal("/srv/kv", got.Dir)
				s.Nil(c.Settings("behaviors.none"))
			},
		},
		{
			name: "when the data is not YAML, it is an error",
			data: "agent: [\n",
			validateFunc: func(_ config.Config, err error) {
				s.Error(err)
			},
		},
		{
			name: "when the data has a map of resources, each component has its map, with the directives in lower case",
			data: "agent: {resources: {systemd: {MemoryHigh: 512M}}, broker: {resources: {systemd: {TasksMax: 64}}}}\n" +
				"controller: {resources: {systemd: {CPUWeight: 50}}}\n" +
				"nats: {resources: {systemd: {IOWeight: 200}, gomemlimit_percent: 80}}\n",
			validateFunc: func(c config.Config, err error) {
				s.Require().NoError(err)
				s.Equal(initsys.Directives{"memoryhigh": "512M"}, c.Agent.Resources.Systemd)
				s.Equal(initsys.Directives{"tasksmax": 64}, c.Agent.Broker.Resources.Systemd)
				s.Equal(initsys.Directives{"cpuweight": 50}, c.Controller.Resources.Systemd)
				s.Equal(initsys.Directives{"ioweight": 200}, c.NATS.Resources.Systemd)
				s.Equal(80, c.NATS.Resources.GOMEMLimitPercent)
				s.Equal(90, c.Agent.Resources.GOMEMLimitPercent)
			},
		},
		{
			name: "when the data has no map of resources, each map is empty",
			validateFunc: func(c config.Config, err error) {
				s.Require().NoError(err)
				s.Empty(c.Agent.Resources.Systemd)
				s.Empty(c.Agent.Broker.Resources.Systemd)
				s.Empty(c.Controller.Resources.Systemd)
				s.Empty(c.NATS.Resources.Systemd)
			},
		},
		{
			name: "when the data has no caps of NATS, the pending bytes are 64 MiB and NATS sizes the store",
			validateFunc: func(c config.Config, err error) {
				s.Require().NoError(err)
				s.Equal(64<<20, c.NATS.Server.MaxPending)
				s.Zero(c.NATS.Server.JetStream.MaxFileStore)
			},
		},
		{
			name: "when the data caps NATS, it has the caps",
			data: "nats: {server: {max_pending: 16777216, jetstream: {max_file_store: 2147483648}}}\n",
			validateFunc: func(c config.Config, err error) {
				s.Require().NoError(err)
				s.Equal(16<<20, c.NATS.Server.MaxPending)
				s.Equal(2<<30, c.NATS.Server.JetStream.MaxFileStore)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(config.Decode([]byte(tc.data)))
		})
	}
}

func (s *LoadPublicTestSuite) TestCheckData() {
	tests := []struct {
		name string
		data string
		want []config.Problem
	}{
		{
			name: "when the data obeys each rule there are no problems",
			data: "agent: {max_jobs: 8}\n",
		},
		{
			name: "when a value breaks its rule it is a problem with its key",
			data: "agent: {max_jobs: 0}\n",
			want: []config.Problem{{Rule: config.RuleValue, Key: "agent.max_jobs"}},
		},
		{
			name: "when the max waiting of the consumer is 0 it is a problem",
			data: "agent: {consumer: {max_waiting: 0}}\n",
			want: []config.Problem{{Rule: config.RuleValue, Key: "agent.consumer.max_waiting"}},
		},
		{
			name: "when the resync of the reconcilers of a process is under one minute it is a problem",
			data: "controller: {reconcilers: {resync: 1s}}\n",
			want: []config.Problem{
				{Rule: config.RuleValue, Key: "controller.reconcilers.resync"},
			},
		},
		{
			name: "when the resync of the reconcilers of a process is one minute there are no problems",
			data: "agent: {reconcilers: {resync: 1m}}\n",
		},
		{
			name: "when the data is not YAML it is one problem",
			data: "agent: [\n",
			want: []config.Problem{{Rule: config.RuleParse}},
		},
		{
			name: "when a value is not of the type of its key it is one problem",
			data: "agent: {max_jobs: [1, 2]}\n",
			want: []config.Problem{{Rule: config.RuleParse}},
		},
		{
			name: "when a setting of a behavior in the data breaks its rule, it is a problem of the data, not of the process",
			data: "behaviors: {kv: {level: 9}}\n",
			want: []config.Problem{{Rule: config.RuleSetting, Key: "behaviors.kv.level"}},
		},
		{
			name: "when a setting of a behavior is not of its type, it is one problem",
			data: "behaviors: {kv: {level: [1]}}\n",
			want: []config.Problem{{Rule: config.RuleParse}},
		},
		{
			name: "when the data has a key that osapi does not have, it is a problem of the rule key",
			data: "agent: {nosuchkey: 1}\n",
			want: []config.Problem{{Rule: config.RuleKey, Key: "agent.nosuchkey"}},
		},
		{
			name: "when each map of resources has resource directives of their types there are no problems",
			data: "agent: {resources: {systemd: {MemoryHigh: 512M, CPUWeight: 100}}, " +
				"broker: {resources: {systemd: {TasksMax: infinity}}}}\n" +
				"nats: {resources: {systemd: {MemoryMax: 50%}}}\n",
		},
		{
			name: "when a map of resources has a directive that is not a resource directive it is a problem with its key",
			data: "controller: {resources: {systemd: {ExecStart: /bin/sh}}}\n",
			want: []config.Problem{
				{Rule: config.RuleValue, Key: "controller.resources.systemd"},
			},
		},
		{
			name: "when a value of the map of the broker is not of the type of its directive it is a problem with its key",
			data: "agent: {broker: {resources: {systemd: {CPUWeight: 0}}}}\n",
			want: []config.Problem{
				{Rule: config.RuleValue, Key: "agent.broker.resources.systemd"},
			},
		},
		{
			name: "when a value of a map of resources has a line break it is a problem with its key",
			data: "nats: {resources: {systemd: {MemoryHigh: \"1G\\nUser=root\"}}}\n",
			want: []config.Problem{{Rule: config.RuleValue, Key: "nats.resources.systemd"}},
		},
		{
			name: "when the pending bytes or the store of NATS are under 0, each is a problem with its key",
			data: "nats: {server: {max_pending: -1, jetstream: {max_file_store: -1}}}\n",
			want: []config.Problem{
				{Rule: config.RuleValue, Key: "nats.server.jetstream.max_file_store"},
				{Rule: config.RuleValue, Key: "nats.server.max_pending"},
			},
		},
		{
			name: "when the percent of GOMEMLIMIT is over 100 it is a problem with its key",
			data: "agent: {resources: {gomemlimit_percent: 101}}\n",
			want: []config.Problem{
				{Rule: config.RuleValue, Key: "agent.resources.gomemlimit_percent"},
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got := config.CheckData(context.Background(), []byte(tc.data))

			s.Require().Len(got, len(tc.want))
			for i, want := range tc.want {
				s.Equal(want.Rule, got[i].Rule)
				s.Equal(want.Key, got[i].Key)
				s.NotEmpty(got[i].Message)
			}
		})
	}
}

func (s *LoadPublicTestSuite) TestRead() {
	tests := []struct {
		name      string
		body      string
		missing   bool
		wantFound bool
		wantErr   string
	}{
		{name: "when the file is missing the defaults still apply", missing: true},
		{name: "when the file is not YAML", body: "controller: [", wantErr: "read "},
		{
			name:      "when the file is there it is read, unchecked",
			body:      "agent:\n  max_jobs: 0",
			wantFound: true,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			path := filepath.Join(s.T().TempDir(), "osapi.yaml")
			if !tc.missing {
				path = s.write(tc.body)
			}

			var c config.Config
			found, err := config.Read(viper.New(), path, &c)

			if tc.wantErr != "" {
				s.ErrorContains(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.wantFound, found)
			s.Equal(8080, c.Controller.API.Port)
		})
	}
}

func (s *LoadPublicTestSuite) TestSource() {
	tests := []struct {
		name         string
		load         bool
		validateFunc func(v *viper.Viper, c config.Config, walks *int)
	}{
		{
			name: "when a key is in the environment, its source is env",
			load: true,
			validateFunc: func(v *viper.Viper, c config.Config, _ *int) {
				s.Equal(config.SourceEnv, config.Source(v, "agent.hostname"))
				s.Equal(
					"web-01",
					c.Agent.Hostname,
					"an environment variable applies with no key in the file",
				)
			},
		},
		{
			name: "when a key is in the file, its source is file",
			load: true,
			validateFunc: func(v *viper.Viper, _ config.Config, _ *int) {
				s.Equal(config.SourceFile, config.Source(v, "controller.api.port"))
			},
		},
		{
			name: "when a key has only its default, its source is default",
			load: true,
			validateFunc: func(v *viper.Viper, _ config.Config, _ *int) {
				s.Equal(config.SourceDefault, config.Source(v, "agent.max_jobs"))
			},
		},
		{
			name: "when a key has no value, it is unset",
			load: true,
			validateFunc: func(v *viper.Viper, _ config.Config, _ *int) {
				s.Equal(config.SourceUnset, config.Source(v, "agent.labels"))
			},
		},
		{
			name: "when the config loaded, a lookup does not walk the keys again",
			load: true,
			validateFunc: func(v *viper.Viper, _ config.Config, walks *int) {
				config.Source(v, "agent.max_jobs")
				config.Source(v, "agent.labels")
				s.Equal(1, *walks)
			},
		},
		{
			name: "when no config loaded, a lookup reads the defaults",
			validateFunc: func(v *viper.Viper, _ config.Config, walks *int) {
				s.Equal(config.SourceDefault, config.Source(v, "agent.max_jobs"))
				s.Equal(config.SourceDefault, config.Source(v, "agent.max_jobs"))
				s.Equal(1, *walks)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.T().Setenv("OSAPI_AGENT_HOSTNAME", "web-01")
			walks := 0
			config.CountKeys(&walks)
			defer config.ResetKeys()
			v := viper.New()
			var c config.Config
			if tc.load {
				s.Require().NoError(config.Load(v, s.write(strings.Replace(validConfig(),
					"  api:\n", "  api:\n    port: 9000\n", 1)), &c))
			}

			tc.validateFunc(v, c, &walks)
		})
	}
}

func (s *LoadPublicTestSuite) TestDefaultVault() {
	v := viper.New()
	var c config.Config
	s.Require().NoError(config.Load(v, s.write(validConfig()), &c))
	s.Equal([]vault.Spec{{Name: "default", Type: "nats"}},
		c.Controller.Secrets.Vaults, "a config with no vault has the default vault")

	v = viper.New()
	c = config.Config{}
	s.Require().NoError(config.Load(v, s.write(strings.Replace(
		validConfig(),
		"controller:\n",
		"controller:\n  secrets:\n    vaults:\n      - name: prod\n        type: nats\n",
		1,
	)), &c))
	s.Equal([]vault.Spec{{Name: "prod", Type: "nats"}},
		c.Controller.Secrets.Vaults, "the vaults of the config replace the default")
}

func (s *LoadPublicTestSuite) TestValue() {
	s.T().Setenv("OSAPI_CONTROLLER_API_PORT", "9000")
	s.T().Setenv("OSAPI_AGENT_CONDITIONS_HIGH_LOAD_MULTIPLIER", "1.5")
	s.T().Setenv("OSAPI_DEBUG", "true")
	v := viper.New()
	var c config.Config
	s.Require().NoError(config.Load(v, s.write(validConfig()), &c))

	byName := map[string]config.Key{}
	for _, k := range config.Keys() {
		byName[k.Name] = k
	}

	tests := []struct {
		key  string
		want any
	}{
		{key: "controller.api.port", want: int64(9000)},
		{key: "agent.conditions.high_load_multiplier", want: 1.5},
		{key: "debug", want: true},
		{key: "controller.api.job_timeout", want: "30s"},
		{key: "agent.labels", want: nil},
	}

	for _, tc := range tests {
		s.Run(tc.key, func() {
			s.Equal(tc.want, config.Value(v, byName[tc.key]))
		})
	}
}

func TestLoadPublicTestSuite(t *testing.T) {
	suite.Run(t, new(LoadPublicTestSuite))
}
