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

package secret_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/internal/secret"
)

type SecretPublicTestSuite struct {
	suite.Suite
}

func (s *SecretPublicTestSuite) TestValue() {
	tests := []struct {
		name      string
		value     secret.Value
		reference bool
		shows     string
	}{
		{
			name:  "when the value is a literal",
			value: "hunter2",
			shows: secret.Redacted,
		},
		{
			name:      "when the value is a reference",
			value:     "secret://default/registry-token",
			reference: true,
			shows:     "secret://default/registry-token",
		},
		{
			name:  "when the value is empty",
			value: "",
			shows: "",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(string(tc.value), tc.value.Reveal())
			s.Equal(tc.reference, tc.value.IsReference())
			s.Equal(tc.value == "", tc.value.IsZero())
			s.Equal(tc.shows, tc.value.String())
			for _, verb := range []string{"%v", "%s", "%+v", "%#v", "%10s"} {
				s.NotContains(fmt.Sprintf(verb, tc.value), "hunter2", verb)
			}
			s.Equal(fmt.Sprintf("%q", tc.shows), fmt.Sprintf("%q", tc.value))

			data, err := json.Marshal(tc.value)
			s.Require().NoError(err)
			want, err := json.Marshal(tc.shows)
			s.Require().NoError(err)
			s.Equal(string(want), string(data))

			var buf bytes.Buffer
			slog.New(slog.NewJSONHandler(&buf, nil)).Info("x", "password", tc.value)
			s.NotContains(buf.String(), "hunter2")
			s.Contains(buf.String(), `"password":`+string(want))
		})
	}
}

func (s *SecretPublicTestSuite) TestDecode() {
	type in struct {
		Password secret.Value            `json:"password"`
		Env      map[string]secret.Value `json:"env"`
	}

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a value and a reference decode from their strings",
			validateFunc: func() {
				var got in
				s.Require().NoError(json.Unmarshal(
					[]byte(
						`{"password":"hunter2","env":{"TOKEN":"secret://default/token"}}`,
					),
					&got,
				))
				s.Equal("hunter2", got.Password.Reveal())
				s.True(got.Env["TOKEN"].IsReference())
			},
		},
		{
			name: "when the secret is not a string, it is an error",
			validateFunc: func() {
				var got in
				s.Error(json.Unmarshal([]byte(`{"password":1}`), &got))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

type inner struct {
	Token secret.Value `json:"token,omitempty"`
	Name  string       `json:"name"`
}

type embedded struct {
	Key secret.Value `json:"key,omitempty"`
}

// Meta is an exported struct with a method and no secret, which
// reflect.StructOf cannot embed after the first field.
type Meta struct {
	Label string `json:"label"`
}

func (Meta) String() string { return "meta" }

type withMeta struct {
	Password secret.Value `json:"password"`
	Meta
}

type withNamedMeta struct {
	Password secret.Value `json:"password"`
	Meta     `json:"meta"`
}

// Shadowed has a Name that the Name of shadows hides, as JSON hides it.
type Shadowed struct {
	Name  string       `json:"name"`
	Token secret.Value `json:"token,omitempty"`
}

type shadows struct {
	Name string `json:"name"`
	Shadowed
}

// Left and Right each have a Label at the same depth of both, which JSON
// leaves out.
type Left struct {
	Label string
	Key   secret.Value `json:"key,omitempty"`
}

type Right struct {
	Label string
}

type both struct {
	Left
	Right
}

// Labeled has a Label with the JSON name of the Name of renamed, which is
// shallower and hides it.
type Labeled struct {
	Label string       `json:"name"`
	Token secret.Value `json:"token,omitempty"`
}

type renamed struct {
	Name string `json:"name"`
	Labeled
}

// Untagged and Tagged each have a field that JSON names Title, at one depth:
// the one with the tag is kept.
type Untagged struct {
	Title string
	Key   secret.Value `json:"key,omitempty"`
}

type Tagged struct {
	Heading string `json:"Title"`
}

type tagWins struct {
	Untagged
	Tagged
}

type input struct {
	embedded
	Password secret.Value            `json:"password,omitempty"`
	Env      map[string]secret.Value `json:"env,omitempty"`
	List     []secret.Value          `json:"list,omitempty"`
	Pair     [2]secret.Value         `json:"pair"`
	Ptr      *secret.Value           `json:"ptr,omitempty"`
	Inner    inner                   `json:"inner"`
	Inners   []*inner                `json:"inners,omitempty"`
	Skipped  secret.Value            `json:"-"`
	Plain    string                  `json:"plain,omitempty"`
	hidden   secret.Value
}

func (s *SecretPublicTestSuite) TestPlain() {
	ptr := secret.Value("p")
	tests := []struct {
		name string
		in   any
		want string
	}{
		{
			name: "when the input has a secret at each depth",
			in: input{
				embedded: embedded{Key: "k"},
				Password: "hunter2",
				Env:      map[string]secret.Value{"A": "a", "B": "secret://default/b"},
				List:     []secret.Value{"l"},
				Pair:     [2]secret.Value{"x", "y"},
				Ptr:      &ptr,
				Inner:    inner{Token: "t", Name: "n"},
				Inners:   []*inner{{Token: "u"}, nil},
				Skipped:  "s",
				Plain:    "plain",
				hidden:   "h",
			},
			want: `{"key":"k","password":"hunter2","env":{"A":"a","B":"secret://default/b"},` +
				`"list":["l"],"pair":["x","y"],"ptr":"p","inner":{"token":"t","name":"n"},` +
				`"inners":[{"token":"u","name":""},null],"plain":"plain"}`,
		},
		{
			name: "when the secrets are empty, omitempty leaves them out",
			in:   &input{},
			want: `{"pair":["",""],"inner":{"name":""}}`,
		},
		{
			name: "when an exported struct with a method is embedded, its fields are promoted",
			in:   withMeta{Password: "p", Meta: Meta{Label: "l"}},
			want: `{"password":"p","label":"l"}`,
		},
		{
			name: "when an outer field has the name of an embedded one, the outer one is kept",
			in:   shadows{Name: "outer", Shadowed: Shadowed{Name: "inner", Token: "ref"}},
			want: `{"name":"outer","token":"ref"}`,
		},
		{
			name: "when two embedded fields have one name at one depth, neither is kept",
			in:   both{Left: Left{Label: "l", Key: "k"}, Right: Right{Label: "r"}},
			want: `{"key":"k"}`,
		},
		{
			name: "when an outer field has the JSON name of an embedded one, the outer one is kept",
			in:   renamed{Name: "outer", Labeled: Labeled{Label: "inner", Token: "ref"}},
			want: `{"name":"outer","token":"ref"}`,
		},
		{
			name: "when two fields have one JSON name at one depth, the one with the tag is kept",
			in:   tagWins{Untagged: Untagged{Title: "u", Key: "k"}, Tagged: Tagged{Heading: "t"}},
			want: `{"key":"k","Title":"t"}`,
		},
		{
			name: "when an embedded struct has a JSON name, it stays under the name",
			in:   withNamedMeta{Password: "p", Meta: Meta{Label: "l"}},
			want: `{"password":"p","meta":{"label":"l"}}`,
		},
		{
			name: "when the input has no secret",
			in:   struct{ Name string }{Name: "n"},
			want: `{"Name":"n"}`,
		},
		{
			name: "when the input is nil",
			in:   nil,
			want: `null`,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			data, err := json.Marshal(secret.Plain(tc.in))
			s.Require().NoError(err)
			s.JSONEq(tc.want, string(data))
		})
	}

	redacted, err := json.Marshal(
		input{Password: "hunter2", Env: map[string]secret.Value{"A": "a"}},
	)
	s.Require().NoError(err)
	s.NotContains(string(redacted), "hunter2", "without Plain, a literal is redacted")
}

func (s *SecretPublicTestSuite) TestReferences() {
	ref := secret.Value("secret://v/ptr")
	in := &input{
		embedded: embedded{Key: "secret://v/key"},
		Password: "secret://v/password",
		Env:      map[string]secret.Value{"B": "secret://v/b", "A": "literal"},
		Ptr:      &ref,
		Inner:    inner{Token: "t"},
		hidden:   "secret://v/hidden",
	}
	s.Equal(
		[]string{"secret://v/key", "secret://v/password", "secret://v/b", "secret://v/ptr"},
		secret.References(in),
	)
	s.Empty(secret.References(nil))
	s.Empty(secret.References(any(input{Password: "literal"})))
}

func (s *SecretPublicTestSuite) TestResolve() {
	ref := secret.Value("secret://v/ptr")
	in := &input{
		embedded: embedded{Key: "secret://v/key"},
		Password: "secret://v/password",
		Env:      map[string]secret.Value{"B": "secret://v/b", "A": "literal"},
		List:     []secret.Value{"secret://v/list"},
		Pair:     [2]secret.Value{"secret://v/pair", ""},
		Ptr:      &ref,
		Inner:    inner{Token: "secret://v/token"},
		Inners:   []*inner{{Token: "secret://v/inners"}, nil},
		hidden:   "secret://v/hidden",
	}
	var asked []string
	err := secret.Resolve(in, func(ref string) (string, error) {
		asked = append(asked, ref)

		return "value of " + ref, nil
	})

	s.Require().NoError(err)
	s.Equal(secret.Value("value of secret://v/key"), in.Key)
	s.Equal(secret.Value("value of secret://v/password"), in.Password)
	s.Equal(map[string]secret.Value{"B": "value of secret://v/b", "A": "literal"}, in.Env)
	s.Equal([]secret.Value{"value of secret://v/list"}, in.List)
	s.Equal([2]secret.Value{"value of secret://v/pair", ""}, in.Pair)
	s.Equal(secret.Value("value of secret://v/ptr"), *in.Ptr)
	s.Equal(secret.Value("value of secret://v/token"), in.Inner.Token)
	s.Equal(secret.Value("value of secret://v/inners"), in.Inners[0].Token)
	s.Equal(secret.Value("secret://v/hidden"), in.hidden, "a field that is not exported stays")
	s.Len(asked, 8, "a literal and an empty value are not asked for")

	failed := &input{Password: "secret://v/a", Ptr: &ref}
	err = secret.Resolve(failed, func(ref string) (string, error) {
		return "", errors.New(ref + ": gone")
	})
	s.EqualError(err, "secret://v/a: gone", "the first error stops it")
	s.Equal(secret.Value("secret://v/a"), failed.Password)

	s.NoError(
		secret.Resolve(input{Password: "secret://v/a"}, nil),
		"a value that is not a pointer does not change",
	)

	// A secret in a list in a field of type any is refused.
	type anyIn struct {
		X any
	}
	s.ErrorIs(secret.Resolve(&anyIn{X: []any{secret.Value("secret://v/x")}},
		func(string) (string, error) { return "opened", nil }), secret.ErrInAny)
}

func (s *SecretPublicTestSuite) TestHas() {
	tests := []struct {
		name string
		in   any
		want bool
	}{
		{
			name: "when a secret is not empty it finds it",
			in:   &input{Password: "hunter2"},
			want: true,
		},
		{name: "when the secret is empty it is no secret", in: &input{Plain: "x"}},
		{name: "when there is no value it finds none", in: nil},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, secret.Has(tt.in))
		})
	}
}

func (s *SecretPublicTestSuite) TestMap() {
	type anyIn struct {
		X any
	}
	angle := func(v secret.Value) (secret.Value, error) { return "<" + v + ">", nil }
	same := func(v secret.Value) (secret.Value, error) { return v, nil }
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			// An empty value is not mapped.
			name: "when Map runs, each secret that is not empty is mapped",
			validateFunc: func() {
				in := &input{
					Password: "hunter2",
					Env:      map[string]secret.Value{"A": "a", "B": ""},
					Inner:    inner{Token: "secret://v/token"},
				}
				s.Require().NoError(secret.Map(in, angle))
				s.Equal(secret.Value("<hunter2>"), in.Password)
				s.Equal(map[string]secret.Value{"A": "<a>", "B": ""}, in.Env)
				s.Equal(secret.Value("<secret://v/token>"), in.Inner.Token)
			},
		},
		{
			name: "when the function fails, it is the error",
			validateFunc: func() {
				s.EqualError(secret.Map(&input{Password: "hunter2"},
					func(secret.Value) (secret.Value, error) {
						return "", errors.New("does not open")
					}), "does not open")
			},
		},
		{
			name: "when a secret is in a field of type any, Map refuses it and changes nothing",
			validateFunc: func() {
				held := &anyIn{X: secret.Value("secret://v/x")}
				s.ErrorIs(secret.Map(held, angle), secret.ErrInAny)
				s.Equal(secret.Value("secret://v/x"), held.X)
			},
		},
		{
			name: "when a field of type any holds no secret, Map runs",
			validateFunc: func() {
				s.NoError(secret.Map(&anyIn{X: "plain"}, same))
				s.NoError(secret.Map(&anyIn{X: secret.Value("")}, same))
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.validateFunc()
		})
	}
}

func (s *SecretPublicTestSuite) TestPlainFunc() {
	out := secret.PlainFunc(input{Password: "hunter2", Plain: "p"}, func(v secret.Value) string {
		return "sealed(" + v.Reveal() + ")"
	})
	data, err := json.Marshal(out)
	s.Require().NoError(err)

	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "a secret is what the func makes of it",
			validateFunc: func() {
				s.Contains(string(data), `"password":"sealed(hunter2)"`)
			},
		},
		{
			name: "a field that is not a secret stays",
			validateFunc: func() {
				s.Contains(string(data), `"plain":"p"`)
			},
		},
		{
			name: "an empty secret stays empty",
			validateFunc: func() {
				s.NotContains(string(data), `"key"`)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func (s *SecretPublicTestSuite) TestParse() {
	tests := []struct {
		name      string
		ref       string
		wantVault string
		wantKey   string
		wantErr   string
	}{
		{
			name:      "when the reference has a vault and a key, it gives both",
			ref:       "secret://default/registry-token",
			wantVault: "default",
			wantKey:   "registry-token",
		},
		{
			name:    "when the reference has no key, it is an error",
			ref:     "secret://default",
			wantErr: "secret://default: a reference is secret://<vault>/<key>",
		},
		{
			name:    "when the reference has no vault, it is an error",
			ref:     "secret:///key",
			wantErr: "secret:///key: a reference is secret://<vault>/<key>",
		},
		{
			name:    "when it is not a reference, it is an error",
			ref:     "default/key",
			wantErr: "default/key: a reference is secret://<vault>/<key>",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			vault, key, err := secret.Parse(tc.ref)

			if tc.wantErr != "" {
				s.EqualError(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.wantVault, vault)
			s.Equal(tc.wantKey, key)
		})
	}
}

func (s *SecretPublicTestSuite) TestIs() {
	tests := []struct {
		name string
		typ  reflect.Type
		want bool
	}{
		{
			name: "when the type is a Value it is a secret",
			typ:  reflectTypeOf[secret.Value](),
			want: true,
		},
		{
			name: "when the type is a map of Value it is a secret",
			typ:  reflectTypeOf[map[string]secret.Value](),
			want: true,
		},
		{
			name: "when the type is a pointer to a list of Value it is a secret",
			typ:  reflectTypeOf[*[]secret.Value](),
			want: true,
		},
		{name: "when the type is a string it is not a secret", typ: reflectTypeOf[string]()},
		{name: "when the type is a struct it is not a secret", typ: reflectTypeOf[inner]()},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			s.Equal(tt.want, secret.Is(tt.typ))
		})
	}
}

func (s *SecretPublicTestSuite) TestFields() {
	type self struct {
		Next *self        `json:"next"`
		Pass secret.Value `json:"pass"`
	}

	tests := []struct {
		name string
		typ  reflect.Type
		want []string
	}{
		{
			name: "when the struct has secrets it lists their JSON names",
			typ:  reflectTypeOf[*input](),
			want: []string{"env", "key", "list", "pair", "password", "ptr", "token"},
		},
		{
			name: "when the struct refers to itself it lists each secret once",
			typ:  reflectTypeOf[self](),
			want: []string{"pass"},
		},
		{name: "when the type is not a struct it lists none", typ: reflectTypeOf[string]()},
		{
			name: "when a field has no JSON tag it lists its Go name",
			typ:  reflectTypeOf[struct{ Untagged secret.Value }](),
			want: []string{"Untagged"},
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			got := secret.Fields(tt.typ)

			if tt.want == nil {
				s.Empty(got)

				return
			}
			s.Equal(tt.want, got)
		})
	}
}

func (s *SecretPublicTestSuite) TestDescribe() {
	tests := []struct {
		name string
		doc  string
		want string
	}{
		{name: "when there is no doc, it is what a secret takes", want: secret.Takes},
		{
			name: "when the doc ends with a period, what a secret takes follows it",
			doc:  "The password.",
			want: "The password. " + secret.Takes,
		},
		{
			name: "when the doc has no period, it gets one",
			doc:  "The password",
			want: "The password. " + secret.Takes,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Equal(tc.want, secret.Describe(tc.doc))
		})
	}
}

func (s *SecretPublicTestSuite) TestUnresolved() {
	tests := []struct {
		name         string
		validateFunc func()
	}{
		{
			name: "it says that the vault does not exist",
			validateFunc: func() {
				s.EqualError(
					secret.Unresolved("secret://default/registry-token"),
					`secret://default/registry-token: the vault "default" does not exist`,
				)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, tc.validateFunc)
	}
}

func TestSecretPublicTestSuite(t *testing.T) {
	suite.Run(t, new(SecretPublicTestSuite))
}

func reflectTypeOf[T any]() reflect.Type {
	return reflect.TypeFor[T]()
}
