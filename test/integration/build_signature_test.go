//go:build integration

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

package integration_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"regexp"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// signRoute is the route that signs a build. It has no command: osapi
// xbuild --sign and cluster apply send it.
var signRoute = route{method: http.MethodPost, path: "/api/build/signature"}

// requestID is the ID of the approval request that the 409 of a sign names.
var requestID = regexp.MustCompile(`\(request ([^)]+)\)`)

// buildStep is a step of a test of the build routes against a fixture: a
// request over raw HTTP, or a command of the CLI. code is the status of the
// request, or the exit of the command, and want is what its answer has.
type buildStep struct {
	name string
	// send is the request, or the command, and its answer.
	send func() (int, string)
	code int
	want []string
	// keep keeps a value of the answer for a later step.
	keep func(answer string)
}

// randomHex is n random bytes in hex.
func randomHex(
	n int,
) string {
	b := make([]byte, n)
	//nolint:errcheck // crypto/rand.Read does not fail
	_, _ = rand.Read(b)

	return hex.EncodeToString(b)
}

// signBody is the body of a sign of a build with sha, with the module of
// each of modules at v1.0.0 and a go.sum hash, and part, when it is not "",
// a behavior of the first module.
func signBody(
	sha string,
	part string,
	modules ...string,
) string {
	exts := "["
	for i, m := range modules {
		if i > 0 {
			exts += ","
		}
		sum := sha256.Sum256([]byte(m))
		exts += fmt.Sprintf(`{"module":%q,"module_version":"v1.0.0","sum":"h1:%s"}`,
			m, base64.StdEncoding.EncodeToString(sum[:]))
	}
	exts += "]"
	parts := ""
	if part != "" {
		parts = fmt.Sprintf(`,"parts":[{"name":%q,"kind":"behavior","module":%q}]`,
			part, modules[0])
	}

	return fmt.Sprintf(`{"sha256":%q,"extensions":%s%s}`, sha, exts, parts)
}

// runBuildSteps runs steps in order.
func (s *AuthorizationSuite) runBuildSteps(
	steps []buildStep,
) {
	for _, st := range steps {
		s.Run(st.name, func() {
			code, answer := st.send()
			s.T().Logf("%s: %d %s", st.name, code, answer)
			s.Require().Equal(st.code, code)
			for _, w := range st.want {
				s.Contains(answer, w)
			}
			if st.keep != nil {
				st.keep(answer)
			}
		})
	}
}

// fixtureSteps are the two kinds of step against f: sign, a request over
// raw HTTP with the token of signer, and cli, a command with the token of
// the fixture, whose subject is not the signer's.
func (s *AuthorizationSuite) fixtureSteps(
	f *fixtureServer,
	signer string,
) (func(body string) func() (int, string), func(args ...string) func() (int, string)) {
	base := fmt.Sprintf("https://127.0.0.1:%d", f.apiPort)
	sign := func(body string) func() (int, string) {
		return func() (int, string) {
			code, data := s.sendAt(base, f.dir, signRoute, signer, body)

			return code, string(data)
		}
	}
	cli := func(args ...string) func() (int, string) {
		return func() (int, string) {
			stdout, stderr, code := f.cli(append(args, "--json")...)

			return code, stdout + stderr
		}
	}

	return sign, cli
}

// TestBuildSignature signs a build over raw HTTP, as osapi xbuild --sign
// does, and client build signature get reads the signature. A revocation of
// the key that signs lets client build key create make a key, which signs
// the build again. It runs against a fixture of its own, whose build keys
// no other test reads.
func (s *AuthorizationSuite) TestBuildSignature() {
	skipWrite(s.T())
	f := startFixture(s.T(), true)
	signer, err := authtoken.New().
		Generate(signingKey, []types.Role{types.RoleAdmin}, "build-sign@test", nil, nil)
	s.Require().NoError(err)
	sign, cli := s.fixtureSteps(f, signer)
	sha := randomHex(32)
	s.runBuildSteps([]buildStep{
		{
			name: "an admin signs a build with no extension",
			send: sign(fmt.Sprintf(`{"sha256":%q,"extensions":[]}`, sha)),
			code: http.StatusOK,
			want: []string{`"sha256":"` + sha + `"`, `"key":1`, `"signed_by":"build-sign@test"`},
		},
		{
			name: "client build signature get reads the signature",
			send: cli("client", "build", "signature", "get", "--sha256", sha),
			want: []string{`"sha256":"` + sha + `"`, `"key":1`, `"signed_by":"build-sign@test"`},
		},
		{
			name: "a revocation stops the key that signs",
			send: cli("client", "build", "key", "revoke", "--number", "1"),
		},
		{
			name: "the signature of a revoked key is not valid",
			send: cli("client", "build", "signature", "get", "--sha256", sha),
			code: 1,
			want: []string{"build key 1, which signed the build, is revoked"},
		},
		{
			name: "client build key create makes a key that signs",
			send: cli("client", "build", "key", "create"),
			want: []string{`"number":2`, `"signs":true`},
		},
		{
			name: "the new key signs the build again",
			send: sign(fmt.Sprintf(`{"sha256":%q,"extensions":[]}`, sha)),
			code: http.StatusOK,
			want: []string{`"key":2`},
		},
	})
}

// TestExtensionDecisions makes real requests of the approval list: a sign
// of a build with the module of an extension that no admin decided on is a
// 409 with a pending request. client extension approval get, approve and
// deny decide on them, and client extension disable and enable change the
// deny list, which a sign then obeys. The token that signs is not the
// fixture's, so the admin that approves did not ask.
func (s *AuthorizationSuite) TestExtensionDecisions() {
	skipWrite(s.T())
	f := startFixture(s.T(), true)
	signer, err := authtoken.New().
		Generate(signingKey, []types.Role{types.RoleAdmin}, "build-sign@test", nil, nil)
	s.Require().NoError(err)
	sign, cli := s.fixtureSteps(f, signer)
	const approve, deny = "example.com/osapi-int/approve", "example.com/osapi-int/deny"
	const part = "osapiint.approve"
	var approveID, denyID string
	keep := func(id *string) func(string) {
		return func(answer string) {
			if m := requestID.FindStringSubmatch(answer); m != nil {
				*id = m[1]
			}
		}
	}
	s.runBuildSteps([]buildStep{
		{
			name: "a build with a module that no admin decided on waits for an approval",
			send: sign(signBody(randomHex(32), "", approve)),
			code: http.StatusConflict,
			want: []string{"the build waits for an approval of " + approve + "@v1.0.0"},
			keep: keep(&approveID),
		},
		{
			name: "client extension approval get reads the request, with the subject that asked",
			send: func() (int, string) {
				return cli("client", "extension", "approval", "get", "--id", approveID)()
			},
			want: []string{
				`"state":"pending"`, `"module":"` + approve + `"`,
				`"requested_by":"build-sign@test"`,
			},
		},
		{
			name: "client extension approval approve approves it",
			send: func() (int, string) {
				return cli("client", "extension", "approval", "approve", "--id", approveID)()
			},
		},
		{
			name: "the request is approved, by the admin that decided",
			send: func() (int, string) {
				return cli("client", "extension", "approval", "get", "--id", approveID)()
			},
			want: []string{`"state":"approved"`, `"decided_by":"integration-fixture@test"`},
		},
		{
			name: "the build of the approved module is signed",
			send: sign(signBody(randomHex(32), "", approve)),
			code: http.StatusOK,
			want: []string{`"module":"` + approve + `"`},
		},
		{
			name: "a build with a second module waits too",
			send: sign(signBody(randomHex(32), "", deny)),
			code: http.StatusConflict,
			keep: keep(&denyID),
		},
		{
			name: "client extension approval deny denies it, with the reason",
			send: func() (int, string) {
				return cli("client", "extension", "approval", "deny", "--id", denyID,
					"--reason", "the suite denies it")()
			},
		},
		{
			name: "the build of the denied module is refused, with the reason",
			send: sign(signBody(randomHex(32), "", deny)),
			code: http.StatusConflict,
			want: []string{"the build has the module " + deny + "@v1.0.0", "the suite denies it"},
		},
		{
			name: "client extension disable puts the extension in the deny list",
			send: cli("client", "extension", "disable", "--name", part,
				"--reason", "the suite disables it"),
		},
		{
			name: "the build of the approved module with the disabled extension is refused",
			send: sign(signBody(randomHex(32), part, approve)),
			code: http.StatusConflict,
			want: []string{
				"the build has the module " + approve + "@v1.0.0",
				"the suite disables it",
			},
		},
		{
			name: "client extension enable takes it out of the deny list",
			send: cli("client", "extension", "enable", "--name", part),
		},
		{
			name: "the build is signed again",
			send: sign(signBody(randomHex(32), part, approve)),
			code: http.StatusOK,
			want: []string{`"module":"` + approve + `"`},
		},
	})
}
