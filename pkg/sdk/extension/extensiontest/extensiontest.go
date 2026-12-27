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

// Package extensiontest is the test kit of the extension kit of the SDK.
// Check runs each example and each refusal of a behavior on a fake host, with
// the provider of each platform, and fails the test with each problem. A
// built-in behavior of osapi and the behavior of an extension use the same
// checks:
//
//	func TestBehavior(t *testing.T) {
//		extensiontest.Check(t, hello.Behavior)
//	}
//
// The fake host has a filesystem in memory and records each program that a
// provider runs. Each example gives it what the host has before the example,
// and says what the example changes. A provider that does more than its
// examples say, or less, fails.
//
// It is a package of its own, as net/http/httptest is, so that a binary does
// not link the code of the tests.
package extensiontest

import (
	"testing"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/behaviortest"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// Check fails t with each problem of b, as Problems finds them. First it
// resolves each behavior that a behavior names with Lookup, as the start
// of osapi does, and stops at a name that no package registers. It also reads
// the Go files of the directory of the test, which is the package of b, and
// fails a direct call of a method of a behavior that b requires.
func Check(
	t testing.TB,
	b *behavior.Behavior,
) {
	t.Helper()
	def := internalbehavior.Lookup(b.Name())
	if def == nil {
		t.Fatal(notRegistered(b))

		return
	}
	if err := internalbehavior.Resolve(); err != nil {
		t.Fatal(err.Error())

		return
	}
	for _, p := range internalbehavior.ValidateBehavior(def) {
		t.Error(sentence(p))
	}
	behaviortest.Check(t, def)
}

// Problems are the problems of b, each as a sentence, after the names that
// Lookup gives resolve, or the error of a name that no package registers: each rule of the
// definition that b breaks, as osapi dsl behavior validate finds it, then
// each example and each refusal that does not hold on the fake host, on each
// platform of b.
func Problems(
	b *behavior.Behavior,
) []string {
	def := internalbehavior.Lookup(b.Name())
	if def == nil {
		return []string{notRegistered(b)}
	}
	if err := internalbehavior.Resolve(); err != nil {
		return []string{err.Error()}
	}
	var out []string
	for _, p := range internalbehavior.ValidateBehavior(def) {
		out = append(out, sentence(p))
	}

	return append(out, behaviortest.Problems(def)...)
}

// notRegistered is the problem of b when osapi does not have it.
func notRegistered(
	b *behavior.Behavior,
) string {
	return b.Name() + " is not registered: define it with behavior.Register in a package variable"
}

// sentence is p as one line: what is wrong, and its fix.
func sentence(
	p internalbehavior.Problem,
) string {
	where := p.Behavior
	if p.Method != "" {
		where += " " + p.Method
	}
	out := where + ": " + p.Rule + ": " + p.Message
	if p.Fix != "" {
		out += ". Fix: " + p.Fix
	}

	return out
}
