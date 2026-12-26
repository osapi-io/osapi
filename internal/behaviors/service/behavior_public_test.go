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

package service_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/behaviortest"
	"github.com/osapi-io/osapi/internal/behaviors/service"
)

type BehaviorPublicTestSuite struct {
	suite.Suite
}

func (s *BehaviorPublicTestSuite) TestBehavior() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "the behavior is registered and valid",
			validateFunc: func() {
				s.Same(service.Behavior, behavior.Lookup("service"))
				s.Empty(behavior.ValidateBehavior(service.Behavior))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestExamples runs every example and refusal on a fake host with each
// platform's provider, through the methods, and checks what each changes.
func (s *BehaviorPublicTestSuite) TestExamples() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "each example holds on each platform",
			validateFunc: func() {
				behaviortest.Check(s.T(), service.Behavior)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

// TestRootCalls holds the shape of the stop of an instance of a template:
// systemd names the instance of an Accept=yes socket after its connection,
// with a :, which action does not take.
func (s *BehaviorPublicTestSuite) TestRootCalls() {
	const (
		tcp4 = "osapi-app@3-192.0.2.1:8080-192.0.2.2:5555.service"
		tcp6 = "osapi-app@4-2001:db8::1:22-2001:db8::2:5555.service"
	)
	tests := []struct {
		name         string
		call         string
		args         []string
		validateFunc func(matched bool)
	}{
		{
			name: "when a delete stops the instance of a TCP socket, stop-instance takes it",
			call: "stop-instance",
			args: []string{"stop", tcp4},
			validateFunc: func(matched bool) {
				s.True(matched)
			},
		},
		{
			name: "when a delete stops the instance of an IPv6 socket, stop-instance takes it",
			call: "stop-instance",
			args: []string{"stop", tcp6},
			validateFunc: func(matched bool) {
				s.True(matched)
			},
		},
		{
			name: "when a delete stops the instance of a unix socket, stop-instance takes it",
			call: "stop-instance",
			args: []string{"stop", "osapi-app@0-1234-1000.service"},
			validateFunc: func(matched bool) {
				s.True(matched)
			},
		},
		{
			name: "when the instance has a :, action does not take it",
			call: "action",
			args: []string{"stop", tcp4},
			validateFunc: func(matched bool) {
				s.False(matched)
			},
		},
		{
			name: "when the call is not a stop, stop-instance refuses it",
			call: "stop-instance",
			args: []string{"start", tcp4},
			validateFunc: func(matched bool) {
				s.False(matched)
			},
		},
		{
			name: "when the instance has a ;, stop-instance refuses it",
			call: "stop-instance",
			args: []string{"stop", "osapi-app@x;y.service"},
			validateFunc: func(matched bool) {
				s.False(matched)
			},
		},
		{
			name: "when the instance has a /, stop-instance refuses it",
			call: "stop-instance",
			args: []string{"stop", "osapi-app@x/y.service"},
			validateFunc: func(matched bool) {
				s.False(matched)
			},
		},
		{
			name: "when the name has a /, stop-instance refuses it",
			call: "stop-instance",
			args: []string{"stop", "osapi-a/b@x.service"},
			validateFunc: func(matched bool) {
				s.False(matched)
			},
		},
		{
			name: "when the instance has a space, stop-instance refuses it",
			call: "stop-instance",
			args: []string{"stop", "osapi-app@x y.service"},
			validateFunc: func(matched bool) {
				s.False(matched)
			},
		},
		{
			name: "when the instance is empty, stop-instance refuses it",
			call: "stop-instance",
			args: []string{"stop", "osapi-app@.service"},
			validateFunc: func(matched bool) {
				s.False(matched)
			},
		},
		{
			name: "when the name has an @, stop-instance refuses it",
			call: "stop-instance",
			args: []string{"stop", "osapi-a@b@x.service"},
			validateFunc: func(matched bool) {
				s.False(matched)
			},
		},
		{
			name: "when the unit is not a service, stop-instance refuses it",
			call: "stop-instance",
			args: []string{"stop", "osapi-app@x.socket"},
			validateFunc: func(matched bool) {
				s.False(matched)
			},
		},
		{
			name: "when the unit is not osapi's, stop-instance refuses it",
			call: "stop-instance",
			args: []string{"stop", "ssh@x.service"},
			validateFunc: func(matched bool) {
				s.False(matched)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			var call *behavior.RootCall
			for _, c := range service.Behavior.RootCalls {
				if c.Name == tc.call {
					call = c
				}
			}
			s.Require().NotNil(call)
			s.Equal("systemctl", call.Program)
			tc.validateFunc(call.Matches(tc.args))
		})
	}
}

func TestBehaviorPublicTestSuite(t *testing.T) {
	suite.Run(t, new(BehaviorPublicTestSuite))
}
