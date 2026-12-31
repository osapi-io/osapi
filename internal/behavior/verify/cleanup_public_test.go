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

package verify_test

import (
	"context"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/verify"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type CleanupPublicTestSuite struct {
	suite.Suite
}

// child is a behavior under motd, whose method takes the input of none of
// motd's.
func child(
	parent *behavior.Behavior,
) *behavior.Behavior {
	return &behavior.Behavior{
		Name: "line", Parent: parent, CLI: true, Platforms: linux,
		Methods: []*behavior.Method{
			{Name: "create", Verb: types.VerbWrite, In: reflect.TypeFor[liveIn]()},
		},
	}
}

func (s *CleanupPublicTestSuite) TestMethodFor() {
	parent := motd()
	tests := []struct {
		name         string
		b            *behavior.Behavior
		input        any
		validateFunc func(on *behavior.Behavior, m *behavior.Method)
	}{
		{
			name:  "when a method of the behavior takes the input, it is that method",
			b:     child(parent),
			input: liveIn{},
			validateFunc: func(on *behavior.Behavior, m *behavior.Method) {
				s.Equal("line", on.Name)
				s.Equal("create", m.Name)
			},
		},
		{
			name:  "when a method of the parent takes the input, it is that method",
			b:     child(parent),
			input: keyIn{},
			validateFunc: func(on *behavior.Behavior, m *behavior.Method) {
				s.Equal("motd", on.Name)
				s.Equal("update", m.Name)
			},
		},
		{
			name:  "when no method takes the input, it is none",
			b:     motd(),
			input: nameIn{},
			validateFunc: func(on *behavior.Behavior, m *behavior.Method) {
				s.Nil(on)
				s.Nil(m)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			tt.validateFunc(verify.MethodFor(tt.b, tt.input))
		})
	}
}

func (s *CleanupPublicTestSuite) TestMadeBy() {
	b := motd()
	tests := []struct {
		name string
		ex   behavior.Example
		want verify.Made
	}{
		{
			name: "when the example has calls and objects before it, it can leave each",
			ex: behavior.Example{Input: keyIn{Key: "k"}, Given: []behavior.Given{
				behavior.After(keyIn{Key: "base"}),
				behavior.After(nameIn{Name: "x"}),
				behavior.Stored("obj", "data", types.ContentRaw),
			}},
			want: verify.Made{
				Items: []verify.Item{
					{Behavior: b, Input: keyIn{Key: "k"}},
					{Behavior: b, Input: keyIn{Key: "base"}},
					{Behavior: b, Input: nameIn{Name: "x"}},
				},
				Objects: []string{"obj"},
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, verify.MadeBy(b, tt.ex))
		})
	}
}

// optIn is an input of a delete whose second field is not required, and
// numIn an input whose key is a number.
type optIn struct {
	Key  string `json:"key"            validate:"required"`
	Path string `json:"path,omitempty"`
}

type numIn struct {
	Key int `json:"key"`
}

func (s *CleanupPublicTestSuite) TestDelete() {
	tests := []struct {
		name         string
		del          reflect.Type
		input        any
		answers      map[string][]answer
		validateFunc func(rows []map[string]any, f *verify.Finding, calls []string)
	}{
		{
			name:    "when the input names the item, the delete runs with its key",
			del:     reflect.TypeFor[optIn](),
			input:   keyIn{Key: "k", Value: "v"},
			answers: map[string][]answer{deleteLine: {result(true)}},
			validateFunc: func(rows []map[string]any, f *verify.Finding, calls []string) {
				s.Empty(f.Problems)
				s.Len(rows, 1)
				s.Equal([]string{deleteLine}, calls)
			},
		},
		{
			name:  "when the input does not encode, the finding says so and nothing runs",
			del:   reflect.TypeFor[optIn](),
			input: struct{ Ratio float64 }{Ratio: math.NaN()},
			validateFunc: func(rows []map[string]any, f *verify.Finding, calls []string) {
				s.Nil(rows)
				s.Empty(calls)
				s.Require().Len(f.Problems, 1)
				s.Contains(f.Problems[0], "unsupported value: NaN")
			},
		},
		{
			name:  "when the input lacks a required field, nothing runs",
			del:   reflect.TypeFor[delIn](),
			input: nameIn{Name: "x"},
			validateFunc: func(rows []map[string]any, _ *verify.Finding, calls []string) {
				s.Nil(rows)
				s.Empty(calls)
			},
		},
		{
			name:  "when the input gives no field of a delete with fields, nothing runs",
			del:   reflect.TypeFor[nameIn](),
			input: keyIn{Key: "k"},
			validateFunc: func(rows []map[string]any, _ *verify.Finding, calls []string) {
				s.Nil(rows)
				s.Empty(calls)
			},
		},
		{
			name:  "when the delete has no field, it removes the one item",
			del:   reflect.TypeFor[struct{}](),
			input: keyIn{Key: "k"},
			answers: map[string][]answer{
				"client node motd delete --target web-01 --json": {result(true)},
			},
			validateFunc: func(_ []map[string]any, f *verify.Finding, calls []string) {
				s.Empty(f.Problems)
				s.Equal([]string{"client node motd delete --target web-01 --json"}, calls)
			},
		},
		{
			name:  "when a field of the input is not of the type of the delete, it fails",
			del:   reflect.TypeFor[delIn](),
			input: numIn{Key: 7},
			validateFunc: func(rows []map[string]any, f *verify.Finding, calls []string) {
				s.Nil(rows)
				s.Empty(calls)
				s.Require().Len(f.Problems, 1)
				s.Contains(f.Problems[0], "the input of motd delete from verify_test.numIn")
			},
		},
		{
			name: "when the behavior has no delete, nothing runs",
			validateFunc: func(rows []map[string]any, _ *verify.Finding, calls []string) {
				s.Nil(rows)
				s.Empty(calls)
			},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			b := motd()
			b.Methods = b.Methods[:3]
			if tt.del != nil {
				b.Methods = append(
					b.Methods,
					&behavior.Method{Name: "delete", Verb: types.VerbWrite, In: tt.del},
				)
			}
			sc := &script{answers: tt.answers}
			r := verify.Runner{Run: sc.run, Target: "web-01", Wait: time.Millisecond}
			f := &verify.Finding{}
			tt.validateFunc(r.Delete(context.Background(), f, b, tt.input), f, sc.calls)
		})
	}
}

func TestCleanupPublicTestSuite(t *testing.T) { suite.Run(t, new(CleanupPublicTestSuite)) }
