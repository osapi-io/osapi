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
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/agent"
	"github.com/osapi-io/osapi/internal/facts"
)

type FactRefPublicTestSuite struct {
	suite.Suite
}

func (s *FactRefPublicTestSuite) TestResolveFacts() {
	tests := []struct {
		name         string
		params       map[string]any
		facts        *facts.Registration
		hostname     string
		wantErr      bool
		errContains  string
		validateFunc func(result map[string]any)
	}{
		{
			name: "when simple interface.primary substitution",
			params: map[string]any{
				"interface_name": "@fact.interface.primary",
			},
			facts: &facts.Registration{
				PrimaryInterface: "eth0",
			},
			hostname: "web-01",
			validateFunc: func(result map[string]any) {
				s.Equal("eth0", result["interface_name"])
			},
		},
		{
			name: "when a reference in a string is a number or a string, it is its text",
			params: map[string]any{
				"cmd": "echo @fact.cpu.count @fact.service.manager",
			},
			facts: &facts.Registration{
				CPUCount:   4,
				ServiceMgr: "systemd",
			},
			hostname: "web-01",
			validateFunc: func(result map[string]any) {
				s.Equal("echo 4 systemd", result["cmd"])
			},
		},
		{
			name: "when a reference in a string is a list, it is refused",
			params: map[string]any{
				"cmd": "echo @fact.routes",
			},
			facts: &facts.Registration{
				Routes: []facts.Route{
					{Destination: "0.0.0.0", Gateway: "192.0.2.1", Interface: "eth0"},
				},
			},
			hostname: "web-01",
			wantErr:  true,
			errContains: "@fact.routes is []facts.Route, not one value: " +
				"use a key of one value, such as interface.primary",
		},
		{
			name: "when the value of a fact holds a reference, it stays as its text",
			params: map[string]any{
				"cmd": "echo @fact.hostname and @fact.arch",
			},
			facts: &facts.Registration{
				Architecture: "x86_64",
			},
			hostname: "@fact.arch",
			validateFunc: func(result map[string]any) {
				s.Equal("echo @fact.arch and x86_64", result["cmd"])
			},
		},
		{
			name: "when hostname substitution",
			params: map[string]any{
				"target": "@fact.hostname",
			},
			facts:    &facts.Registration{},
			hostname: "web-01",
			validateFunc: func(result map[string]any) {
				s.Equal("web-01", result["target"])
			},
		},
		{
			name: "when arch substitution",
			params: map[string]any{
				"arch": "@fact.arch",
			},
			facts: &facts.Registration{
				Architecture: "x86_64",
			},
			hostname: "web-01",
			validateFunc: func(result map[string]any) {
				s.Equal("x86_64", result["arch"])
			},
		},
		{
			name: "when kernel substitution",
			params: map[string]any{
				"kernel": "@fact.kernel",
			},
			facts: &facts.Registration{
				KernelVersion: "6.1.0",
			},
			hostname: "web-01",
			validateFunc: func(result map[string]any) {
				s.Equal("6.1.0", result["kernel"])
			},
		},
		{
			name: "when fqdn substitution",
			params: map[string]any{
				"fqdn": "@fact.fqdn",
			},
			facts: &facts.Registration{
				FQDN: "web-01.example.com",
			},
			hostname: "web-01",
			validateFunc: func(result map[string]any) {
				s.Equal("web-01.example.com", result["fqdn"])
			},
		},
		{
			name: "when containerized is true",
			params: map[string]any{
				"in_container": "@fact.containerized",
			},
			facts: &facts.Registration{
				Containerized: true,
			},
			hostname: "web-01",
			validateFunc: func(result map[string]any) {
				s.Equal("true", result["in_container"])
			},
		},
		{
			name: "when containerized is false",
			params: map[string]any{
				"in_container": "@fact.containerized",
			},
			facts: &facts.Registration{
				Containerized: false,
			},
			hostname: "web-01",
			validateFunc: func(result map[string]any) {
				s.Equal("false", result["in_container"])
			},
		},
		{
			name:        "when os, which is not a fact key, is an unknown key",
			params:      map[string]any{"os": "@fact.os"},
			facts:       &facts.Registration{},
			hostname:    "web-01",
			wantErr:     true,
			errContains: "@fact.os is not a fact key",
		},
		{
			name: "when a field of a gohai extension is a list, it is refused",
			params: map[string]any{
				"disks": "@fact.test.raid.disks",
			},
			facts: &facts.Registration{
				Facts: map[string]any{
					"test.raid": map[string]any{"disks": []any{"sda", "sdb"}},
				},
			},
			hostname:    "web-01",
			wantErr:     true,
			errContains: "@fact.test.raid.disks is []string, not one value",
		},
		{
			name: "when the whole fact of a gohai extension is an object, it is refused",
			params: map[string]any{
				"raid": "@fact.test.raid",
			},
			facts: &facts.Registration{
				Facts: map[string]any{
					"test.raid": map[string]any{"disks": []any{"sda"}},
				},
			},
			hostname:    "web-01",
			wantErr:     true,
			errContains: "@fact.test.raid is collectorstest.Raid, not one value",
		},
		{
			name: "when multiple references in one string",
			params: map[string]any{
				"desc": "@fact.interface.primary on @fact.hostname",
			},
			facts: &facts.Registration{
				PrimaryInterface: "eth0",
			},
			hostname: "web-01",
			validateFunc: func(result map[string]any) {
				s.Equal("eth0 on web-01", result["desc"])
			},
		},
		{
			name: "when nested map values",
			params: map[string]any{
				"config": map[string]any{
					"iface": "@fact.interface.primary",
					"host":  "@fact.hostname",
				},
			},
			facts: &facts.Registration{
				PrimaryInterface: "eth0",
			},
			hostname: "web-01",
			validateFunc: func(result map[string]any) {
				config := result["config"].(map[string]any)
				s.Equal("eth0", config["iface"])
				s.Equal("web-01", config["host"])
			},
		},
		{
			name: "when no fact references params unchanged",
			params: map[string]any{
				"address":        "192.0.2.1",
				"count":          4,
				"interface_name": "eth0",
			},
			facts:    &facts.Registration{},
			hostname: "web-01",
			validateFunc: func(result map[string]any) {
				s.Equal("192.0.2.1", result["address"])
				s.Equal(4, result["count"])
				s.Equal("eth0", result["interface_name"])
			},
		},
		{
			name:     "when nil params returns nil",
			params:   nil,
			facts:    &facts.Registration{},
			hostname: "web-01",
			validateFunc: func(result map[string]any) {
				s.Nil(result)
			},
		},
		{
			name: "when nil facts returns error for any reference",
			params: map[string]any{
				"iface": "@fact.interface.primary",
			},
			facts:       nil,
			hostname:    "web-01",
			wantErr:     true,
			errContains: "facts not available",
		},
		{
			name: "when unknown fact reference returns error",
			params: map[string]any{
				"value": "@fact.nonexistent",
			},
			facts:       &facts.Registration{},
			hostname:    "web-01",
			wantErr:     true,
			errContains: "is not a fact key",
		},
		{
			name: "when the host has no built-in fact returns error",
			params: map[string]any{
				"val": "@fact.cpu.count",
			},
			facts:       &facts.Registration{},
			hostname:    "web-01",
			wantErr:     true,
			errContains: `the host has no fact "cpu.count"`,
		},
		{
			name: "when custom.environment, which no gohai extension has, is an unknown key",
			params: map[string]any{
				"val": "@fact.custom.environment",
			},
			facts: &facts.Registration{
				Facts: map[string]any{"environment": "production"},
			},
			hostname:    "web-01",
			wantErr:     true,
			errContains: "@fact.custom.environment is not a fact key",
		},
		{
			name: "when primary interface not set returns error",
			params: map[string]any{
				"iface": "@fact.interface.primary",
			},
			facts:       &facts.Registration{PrimaryInterface: ""},
			hostname:    "web-01",
			wantErr:     true,
			errContains: `the host has no fact "interface.primary"`,
		},
		{
			name: "when hostname not set returns error",
			params: map[string]any{
				"host": "@fact.hostname",
			},
			facts:       &facts.Registration{},
			hostname:    "",
			wantErr:     true,
			errContains: `the host has no fact "hostname"`,
		},
		{
			name: "when arch not set returns error",
			params: map[string]any{
				"arch": "@fact.arch",
			},
			facts:       &facts.Registration{Architecture: ""},
			hostname:    "web-01",
			wantErr:     true,
			errContains: `the host has no fact "arch"`,
		},
		{
			name: "when kernel not set returns error",
			params: map[string]any{
				"kernel": "@fact.kernel",
			},
			facts:       &facts.Registration{KernelVersion: ""},
			hostname:    "web-01",
			wantErr:     true,
			errContains: `the host has no fact "kernel"`,
		},
		{
			name: "when fqdn not set returns error",
			params: map[string]any{
				"fqdn": "@fact.fqdn",
			},
			facts:       &facts.Registration{FQDN: ""},
			hostname:    "web-01",
			wantErr:     true,
			errContains: `the host has no fact "fqdn"`,
		},
		{
			name: "when non-string values pass through unchanged",
			params: map[string]any{
				"count":   42,
				"enabled": true,
				"ratio":   3.14,
			},
			facts:    &facts.Registration{},
			hostname: "web-01",
			validateFunc: func(result map[string]any) {
				s.Equal(42, result["count"])
				s.Equal(true, result["enabled"])
				s.Equal(3.14, result["ratio"])
			},
		},
		{
			name: "when slice values are resolved",
			params: map[string]any{
				"args": []any{"addr", "show", "dev", "@fact.interface.primary"},
			},
			facts: &facts.Registration{
				PrimaryInterface: "eth0",
			},
			hostname: "web-01",
			validateFunc: func(result map[string]any) {
				args := result["args"].([]any)
				s.Equal("addr", args[0])
				s.Equal("show", args[1])
				s.Equal("dev", args[2])
				s.Equal("eth0", args[3])
			},
		},
		{
			name: "when slice error propagates",
			params: map[string]any{
				"args": []any{"ok", "@fact.nonexistent"},
			},
			facts:       &facts.Registration{},
			hostname:    "web-01",
			wantErr:     true,
			errContains: "is not a fact key",
		},
		{
			name: "when nested slice in map is resolved",
			params: map[string]any{
				"config": map[string]any{
					"hosts": []any{"@fact.hostname", "other"},
				},
			},
			facts:    &facts.Registration{},
			hostname: "web-01",
			validateFunc: func(result map[string]any) {
				config := result["config"].(map[string]any)
				hosts := config["hosts"].([]any)
				s.Equal("web-01", hosts[0])
				s.Equal("other", hosts[1])
			},
		},
		{
			name: "when nested map error propagates",
			params: map[string]any{
				"config": map[string]any{
					"bad": "@fact.nonexistent",
				},
			},
			facts:       &facts.Registration{},
			hostname:    "web-01",
			wantErr:     true,
			errContains: "is not a fact key",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			result, err := agent.ResolveFacts(tc.params, tc.facts, tc.hostname)

			if tc.wantErr {
				s.Error(err)
				s.Contains(err.Error(), tc.errContains)
			} else {
				s.NoError(err)
				if tc.validateFunc != nil {
					tc.validateFunc(result)
				}
			}
		})
	}
}

func TestFactRefPublicTestSuite(t *testing.T) {
	suite.Run(t, new(FactRefPublicTestSuite))
}
