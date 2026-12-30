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

package clusterspec_test

import (
	"context"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/validation"
)

type ParsePublicTestSuite struct {
	suite.Suite
}

// specYAML is a spec that obeys each rule, as a person writes it.
const specYAML = `
url: https://ops.example.com
version: 0.3.0
hosts:
  - address: 192.0.2.10
    machine_id: eccbc87e4b5ce2fe28308fd9f2a7baf3
    roles: [nats, controller, agent]
  - address: 192.0.2.11
    machine_id: d530664edc1c431eb5ef1e9dfd6617a5
    roles: [agent]
    labels: { group: web }
    config:
      agent:
        agent.max_jobs: 16
config:
  agent:
    agent.max_jobs: 8
    agent.facts.disabled: [docker]
`

func (s *ParsePublicTestSuite) TestParse() {
	tests := []struct {
		name         string
		data         string
		servers      clusterspec.Servers
		validateFunc func(clusterspec.Spec, error)
	}{
		{
			name: "when the YAML obeys each rule, it is the spec",
			data: specYAML,
			validateFunc: func(sp clusterspec.Spec, err error) {
				s.Require().NoError(err)
				s.Equal("0.3.0", sp.Version)
				s.Require().Len(sp.Hosts, 2)
				s.Equal("web", sp.Hosts[1].Labels["group"])
				s.Equal(8.0, sp.Config.Agent["agent.max_jobs"])
				s.Equal([]any{"docker"}, sp.Config.Agent["agent.facts.disabled"])
				s.Equal(16.0, sp.Hosts[1].Config.Agent["agent.max_jobs"])
			},
		},
		{
			name: "when the spec is JSON, it is read too",
			data: `{"url":"https://ops.example.com","version":"0.3.0","hosts":[` +
				`{"address":"192.0.2.10","machine_id":"eccbc87e4b5ce2fe28308fd9f2a7baf3",` +
				`"roles":["nats","controller","agent"]}]}`,
			validateFunc: func(sp clusterspec.Spec, err error) {
				s.Require().NoError(err)
				s.Equal("https://ops.example.com", sp.URL)
			},
		},
		{
			name: "when the file is not YAML, it is invalid",
			data: "url: [",
			validateFunc: func(_ clusterspec.Spec, err error) {
				s.ErrorIs(err, clusterspec.ErrInvalid)
				s.ErrorContains(err, "read the YAML")
			},
		},
		{
			name: "when a value of the file is not a number, it is invalid",
			data: "version: .nan\n",
			validateFunc: func(_ clusterspec.Spec, err error) {
				s.ErrorIs(err, clusterspec.ErrInvalid)
				s.ErrorContains(err, "read the values")
			},
		},
		{
			name: "when the file has a field that the spec does not have, it is invalid",
			data: specYAML + "ssh: { user: ubuntu }\n",
			validateFunc: func(_ clusterspec.Spec, err error) {
				s.ErrorIs(err, clusterspec.ErrInvalid)
				s.ErrorContains(err, "unknown field")
			},
		},
		{
			name: "when a host has external, it is a field that the spec does not have",
			data: strings.Replace(specYAML, "    roles: [agent]\n",
				"    roles: [agent]\n    external: true\n", 1),
			validateFunc: func(_ clusterspec.Spec, err error) {
				s.ErrorIs(err, clusterspec.ErrInvalid)
				s.ErrorContains(err, `unknown field "external"`)
			},
		},
		{
			name: "when a host has no machine ID, it is invalid",
			data: strings.Replace(
				specYAML,
				"    machine_id: d530664edc1c431eb5ef1e9dfd6617a5\n",
				"",
				1,
			),
			validateFunc: func(_ clusterspec.Spec, err error) {
				s.ErrorIs(err, clusterspec.ErrInvalid)
				s.ErrorContains(err, "hosts[1].machine_id: is required")
			},
		},
		{
			name: "when a field breaks its tag, it is invalid",
			data: "version: 0.3.0\nhosts: []\n",
			validateFunc: func(_ clusterspec.Spec, err error) {
				s.ErrorIs(err, clusterspec.ErrInvalid)
				s.ErrorContains(err, "url: is required")
			},
		},
		{
			name: "when the spec breaks a rule of Check, it is invalid",
			data: specYAML + "  controller:\n    controller.nope: x\n",
			validateFunc: func(_ clusterspec.Spec, err error) {
				s.ErrorIs(err, clusterspec.ErrInvalid)
				s.ErrorContains(err, "controller.nope is no key of osapi")
			},
		},
		{
			name:    "when nats moves, it is invalid, and the error is on hosts",
			data:    specYAML,
			servers: clusterspec.Servers{NATS: []string{otherID}, Controller: firstID},
			validateFunc: func(_ clusterspec.Spec, err error) {
				s.ErrorIs(err, clusterspec.ErrInvalid)
				s.ErrorContains(err, "hosts: 192.0.2.10 has the role nats")
				s.ErrorContains(err, "(rule cluster_servers)")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			if tc.servers.NATS != nil {
				validation.RegisterLookup(validation.RuleClusterServers, refuse(tc.servers))
				defer validation.RegisterLookup(validation.RuleClusterServers, nil)
			}

			tc.validateFunc(clusterspec.Parse(context.Background(), []byte(tc.data)))
		})
	}
}

// refuse is the lookup of cluster_servers with servers, as the controller
// gives it.
func refuse(
	servers clusterspec.Servers,
) validation.Lookup {
	return func(_ context.Context, _ string, fl validator.FieldLevel) (string, error) {
		return servers.Refuse(fl.Field().Interface()), nil
	}
}

func (s *ParsePublicTestSuite) TestDecode() {
	tests := []struct {
		name         string
		data         string
		validateFunc func(clusterspec.Spec, error)
	}{
		{
			name: "when the file breaks a rule of the spec, it is the spec: the rule checked it",
			data: "version: 0.3.0\nhosts: []\n",
			validateFunc: func(sp clusterspec.Spec, err error) {
				s.Require().NoError(err)
				s.Equal("0.3.0", sp.Version)
			},
		},
		{
			name: "when the file has a field that the spec does not have, it is invalid",
			data: specYAML + "ssh: { user: ubuntu }\n",
			validateFunc: func(_ clusterspec.Spec, err error) {
				s.ErrorIs(err, clusterspec.ErrInvalid)
				s.ErrorContains(err, "unknown field")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(clusterspec.Decode([]byte(tc.data)))
		})
	}
}

// specFile has the field of a request that cluster_spec checks.
type specFile struct {
	File []byte `json:"file" validate:"required,cluster_spec"`
	Name string `json:"name" validate:"omitempty,cluster_spec"`
}

func (s *ParsePublicTestSuite) TestRule() {
	tests := []struct {
		name string
		in   specFile
		want string
	}{
		{
			name: "when the file is a spec that obeys each rule, it passes",
			in:   specFile{File: []byte(specYAML)},
		},
		{
			name: "when the file breaks a rule of the spec, the error is on the field with the reason",
			in:   specFile{File: []byte("version: 0.3.0\nhosts: []\n")},
			want: "file: the Cluster spec is not valid: url: is required (rule required); " +
				"hosts: has fewer than 1 items (rule min) (rule cluster_spec)",
		},
		{
			name: "when the field is not a file, it is refused",
			in:   specFile{File: []byte(specYAML), Name: "x"},
			want: "name: the value is not a file (rule cluster_spec)",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			got, ok := validation.Struct(context.Background(), tc.in)

			s.Equal(tc.want == "", ok)
			s.Equal(tc.want, got)
		})
	}
}

func TestParsePublicTestSuite(t *testing.T) {
	suite.Run(t, new(ParsePublicTestSuite))
}
