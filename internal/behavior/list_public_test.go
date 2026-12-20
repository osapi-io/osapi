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

package behavior_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/behavior"
)

type ListPublicTestSuite struct {
	suite.Suite
}

// named is an item of a list whose items have a name.
type named struct {
	Name string `json:"name" doc:"The name"`
	Size int    `json:"size" doc:"The size"`
}

func listNamed(context.Context, testProvider, struct{}) ([]named, error) {
	return nil, nil
}

func listEntries(context.Context, testProvider, struct{}) ([]entry, error) {
	return nil, nil
}

// items is the answer of a host with an item for each name.
func items(
	names ...string,
) json.RawMessage {
	parts := make([]string, 0, len(names))
	for _, n := range names {
		parts = append(parts, fmt.Sprintf(`{"name":%q,"size":1}`, n))
	}

	return json.RawMessage("[" + strings.Join(parts, ",") + "]")
}

func (s *ListPublicTestSuite) TestCut() {
	many := make([]string, 101)
	for i := range many {
		many[i] = fmt.Sprintf("pkg-%03d", i)
	}

	tests := []struct {
		name         string
		method       *behavior.Method
		data         json.RawMessage
		match        string
		limit        int
		validateFunc func(out json.RawMessage, truncated bool, err error)
	}{
		{
			name:   "when the list is under the limit, the host keeps each item",
			method: behavior.Read("list", listNamed),
			data:   items("nginx", "curl"),
			limit:  10,
			validateFunc: func(out json.RawMessage, truncated bool, err error) {
				s.Require().NoError(err)
				s.JSONEq(string(items("nginx", "curl")), string(out))
				s.False(truncated)
			},
		},
		{
			name:   "when the request gives no limit, the host keeps the first 100 and says truncated",
			method: behavior.Read("list", listNamed),
			data:   items(many...),
			validateFunc: func(out json.RawMessage, truncated bool, err error) {
				s.Require().NoError(err)
				s.JSONEq(string(items(many[:behavior.DefaultLimit]...)), string(out))
				s.True(truncated)
			},
		},
		{
			name:   "when more items match than the limit, the host keeps the first that match",
			method: behavior.Read("list", listNamed),
			data:   items("web-1", "db-1", "web-2"),
			match:  "web*",
			limit:  1,
			validateFunc: func(out json.RawMessage, truncated bool, err error) {
				s.Require().NoError(err)
				s.JSONEq(string(items("web-1")), string(out))
				s.True(truncated)
			},
		},
		{
			name:   "when the match drops items and the rest fit the limit, it is not truncated",
			method: behavior.Read("list", listNamed),
			data:   items("web-1", "db-1", "web-2"),
			match:  "web*",
			limit:  2,
			validateFunc: func(out json.RawMessage, truncated bool, err error) {
				s.Require().NoError(err)
				s.JSONEq(string(items("web-1", "web-2")), string(out))
				s.False(truncated)
			},
		},
		{
			name:   "when the list matches on the field that Match names, the match reads it",
			method: behavior.Read("list", listEntries).Match("key"),
			data:   json.RawMessage(`[{"key":"net.ipv4.ip_forward"},{"key":"vm.swappiness"}]`),
			match:  "net.ipv4.*",
			validateFunc: func(out json.RawMessage, truncated bool, err error) {
				s.Require().NoError(err)
				s.JSONEq(`[{"key":"net.ipv4.ip_forward"}]`, string(out))
				s.False(truncated)
			},
		},
		{
			name:   "when the items have no name and no Match, the list takes only the limit",
			method: behavior.Read("list", listEntries),
			data:   json.RawMessage(`[{"key":"a"},{"key":"b"}]`),
			match:  "z*",
			limit:  1,
			validateFunc: func(out json.RawMessage, truncated bool, err error) {
				s.Require().NoError(err)
				s.JSONEq(`[{"key":"a"}]`, string(out))
				s.True(truncated)
			},
		},
		{
			name:   "when the match is not a pattern, it is ErrInvalid",
			method: behavior.Read("list", listNamed),
			data:   items("nginx"),
			match:  "[",
			validateFunc: func(_ json.RawMessage, _ bool, err error) {
				s.ErrorIs(err, behavior.ErrInvalid)
			},
		},
		{
			name:   "when the answer is not a list, it is an error",
			method: behavior.Read("list", listNamed),
			data:   json.RawMessage(`{"name":"nginx"}`),
			validateFunc: func(_ json.RawMessage, _ bool, err error) {
				s.ErrorContains(err, "is not a list")
			},
		},
		{
			name:   "when an item is not an object, the match is an error",
			method: behavior.Read("list", listNamed),
			data:   json.RawMessage(`["nginx"]`),
			match:  "nginx",
			validateFunc: func(_ json.RawMessage, _ bool, err error) {
				s.ErrorContains(err, "an item of list")
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc(tc.method.Cut(tc.data, tc.match, tc.limit))
		})
	}
}

func (s *ListPublicTestSuite) TestMatchKey() {
	tests := []struct {
		name   string
		method *behavior.Method
		want   string
	}{
		{
			name:   "when the items of a list have a name, the match reads it",
			method: behavior.Read("list", listNamed),
			want:   "name",
		},
		{
			name:   "when the list names a field with Match, the match reads it",
			method: behavior.Read("list", listEntries).Match("key"),
			want:   "key",
		},
		{
			name:   "when the items have no name and the list has no Match, it takes no match",
			method: behavior.Read("list", listEntries),
			want:   "",
		},
		{
			name:   "when the method is not a list, it takes no match",
			method: behavior.Read("get", get),
			want:   "",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.method.MatchKey())
		})
	}
}

func (s *ListPublicTestSuite) TestMatchDoc() {
	tests := []struct {
		name   string
		method *behavior.Method
		want   string
	}{
		{
			name:   "when the match reads the name, the doc gives a name as its example",
			method: behavior.Read("list", listNamed),
			want:   "Only the items whose name matches this pattern, such as nginx*",
		},
		{
			name:   "when the match reads another field, the doc names that field",
			method: behavior.Read("list", listEntries).Match("key"),
			want:   "Only the items whose key matches this pattern; * matches any text",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, tc.method.MatchDoc())
		})
	}
}

func TestListPublicTestSuite(t *testing.T) {
	suite.Run(t, new(ListPublicTestSuite))
}
