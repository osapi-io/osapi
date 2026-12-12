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

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"
)

type CheckTestSuite struct {
	suite.Suite
}

// prod is a production file of package p: the functions that its tests
// name.
const prod = `package p

func Get() {}
func Put() {}
func parse() {}

type Client struct{}

func (c *Client) Do() {}

type Box[T any] struct{}

func (b Box[T]) Fill() {}

type Pair[K, V any] struct{}

func (p *Pair[K, V]) Swap() {}

func (p (Client)) Odd() {}
`

// bare is the start of a test file of package p.
const bare = `package p

import (
	"testing"

	"github.com/stretchr/testify/assert"
	req "github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

type PSuite struct{ suite.Suite }

`

// head is bare, with an exception of the rules that most rows do not test:
// their methods have no table, and a test function is not a suite runner.
const head = "//testshape:allow table the rows test the other rules\n" +
	"//testshape:allow runner the rows test the other rules\n" + bare

// msg is the finding of a custom assertion message.
const msg = "a custom assertion message: remove it, the name of the test or of its row tells what failed"

const end = "\nSee Test file conventions in CONTRIBUTING.md. A file states an exception " +
	"with //testshape:allow <rule> <reason>.\n"

func (s *CheckTestSuite) TestRun() {
	tests := []struct {
		name     string
		files    map[string]string
		list     string
		root     string
		wantCode int
		wantOut  string
	}{
		{
			name: "a test method for each function, with no message, passes",
			files: map[string]string{
				"p/p.go": prod,
				"p/p_test.go": head + `func (s *PSuite) TestGet() {
	s.Equal(1, 1)
	s.Require().True(true)
	assert.Equal(nil, 1, 1)
	s.Equal([]any{1, 2}...)
	s.Fail("a failure states its own message")
	s.Run("a row", func() { s.NotNil(s) })
	other.Equal(1, 2, 3)
}
// TestPut is a plain comment.
func (s *PSuite) TestPut()              {}
func (s *PSuite) TestParse()            {}
func (s *PSuite) TestGetHTTP()          {}
func (s *PSuite) TestGetRBACHTTP()      {}
func (s *PSuite) TestClientDo()         {}
func (s *PSuite) TestBoxFill()          {}
func (s *PSuite) TestPairSwap()         {}
func (s *PSuite) TestGetter()           {}
func (s *PSuite) TestScenarios()        {}
func (s *PSuite) Test()                 {}
func (s *PSuite) TestGetOne(n int)      {}
func TestGetFromATopLevelFunction(t *testing.T) {}
func asm()
`,
			},
			wantOut: "",
		},
		{
			name: "a second test method for a function fails, with the table to fold it into",
			files: map[string]string{
				"p/p.go": prod,
				"p/p_test.go": head + `func (s *PSuite) TestGet() {}
func (s *PSuite) TestGetWithALabel() {}
func (s *PSuite) TestPut2() {}
`,
				"p/q_test.go": head + `func (s *PSuite) TestClientDoTwice() {}
`,
			},
			wantCode: 1,
			wantOut: "p/p_test.go:16: TestGetWithALabel is a second test method for Get: " +
				"make each of its cases a row of the table of TestGet\n" +
				"p/p_test.go:17: TestPut2 is a second test method for Put: " +
				"make each of its cases a row of the table of TestPut\n" +
				"p/q_test.go:15: TestClientDoTwice is a second test method for ClientDo: " +
				"make each of its cases a row of the table of TestClientDo" + end,
		},
		{
			name: "each form of a custom assertion message fails",
			files: map[string]string{
				"p/p.go": prod,
				"p/p_test.go": head + `func (s *PSuite) TestGet() {
	s.Equal(1, 2, "one")
	s.Require().True(false, "two")
	s.Assert().Nil(s, "three")
	r := s.Require()
	r.NoError(nil, "four")
	assert.Equal(nil, 1, 2, "five")
	q := req.New(nil)
	q.Zero(1, "six")
	s.Equalf(1, 2, "seven")
	var h struct{ r any }
	h.r = s.Require()
	n := len("")
	f := func() {}
	o := other.New(nil)
	_, _, _ = n, f, o
}

func helper(t *PSuite) {
	t.Empty(1, "eight")
}
`,
			},
			wantCode: 1,
			wantOut: "p/p_test.go:16: a custom assertion message: remove it, the name of the test or of its row tells what failed\n" +
				"p/p_test.go:17: a custom assertion message: remove it, the name of the test or of its row tells what failed\n" +
				"p/p_test.go:18: a custom assertion message: remove it, the name of the test or of its row tells what failed\n" +
				"p/p_test.go:20: a custom assertion message: remove it, the name of the test or of its row tells what failed\n" +
				"p/p_test.go:21: a custom assertion message: remove it, the name of the test or of its row tells what failed\n" +
				"p/p_test.go:23: a custom assertion message: remove it, the name of the test or of its row tells what failed\n" +
				"p/p_test.go:24: a custom assertion message: remove it, the name of the test or of its row tells what failed\n" +
				"p/p_test.go:34: a custom assertion message: remove it, the name of the test or of its row tells what failed" + end,
		},
		{
			name: "a message through a var, a field or an assertion of HTTP fails",
			files: map[string]string{
				"p/p.go": prod,
				"p/p_test.go": head + `type helper struct {
	r *req.Assertions
	a any
}

func (s *PSuite) SetupTest() {
	s.held = s.Require()
}

func (s *PSuite) TestGet() {
	var r = s.Require()
	r.True(false, "one")
	var q *req.Assertions
	q.True(false, "two")
	var n, m = 1, 2
	_, _ = n, m
	h := helper{r: s.Require(), a: 1}
	h.r.Nil(s, "three")
	s.held.Nil(s, "four")
	s.IsNotType(1, 2, "five")
	s.HTTPSuccess(nil, "GET", "/", nil, "six")
	h.a.Equal(1, 2, 3)
	var t assert.Other
	_ = t
	helper{1: s.Require()}.r.Nil(s)
}
`,
			},
			wantCode: 1,
			wantOut: "p/p_test.go:26: " + msg + "\n" +
				"p/p_test.go:28: " + msg + "\n" +
				"p/p_test.go:32: " + msg + "\n" +
				"p/p_test.go:33: " + msg + "\n" +
				"p/p_test.go:34: " + msg + "\n" +
				"p/p_test.go:35: " + msg + end,
		},
		{
			name: "a field of another type with the name of an asserter field is not an asserter",
			files: map[string]string{
				"p/p.go": prod,
				"p/p_test.go": head + `type holder struct{ r *req.Assertions }

type logger struct{}

func (logger) Error(a, b string) {}

type other struct{ r logger }

func (s *PSuite) TestGet() {
	h := holder{r: s.Require()}
	h.r.Nil(s)
	o := other{}
	o.r.Error("a", "b")
}
`,
			},
			wantOut: "",
		},
		{
			name: "a parameter typed as an asserter or a suite, of a function or a closure, is an asserter",
			files: map[string]string{
				"p/p.go": prod,
				"p/p_test.go": head + `func check(r *req.Assertions) {
	r.True(false, "one")
}

func (s *PSuite) TestGet() {
	f := func(a *assert.Assertions, t *PSuite) {
		a.True(false, "two")
		t.Equal(1, 2, "three")
	}
	_ = f
}
`,
			},
			wantCode: 1,
			wantOut: "p/p_test.go:16: " + msg + "\n" +
				"p/p_test.go:21: " + msg + "\n" +
				"p/p_test.go:22: " + msg + end,
		},
		{
			name: "an exception with a rule and a reason covers its function or its file",
			files: map[string]string{
				"p/p.go": prod,
				"p/p_test.go": `//testshape:allow message the harness prints the stderr of each run
` + head + `func (s *PSuite) TestGet() {
	s.Equal(1, 2, "one")
}

//testshape:allow method a benchmark of Get, which no table holds
func (s *PSuite) TestGetFast() {}

func (s *PSuite) TestGetSlow() {
	//testshape:allow method a second benchmark
}
`,
			},
			wantOut: "",
		},
		{
			name: "a directive with no reason or with no known rule states no exception",
			files: map[string]string{
				"p/p.go": prod,
				"p/p_test.go": head + `func (s *PSuite) TestGet() {
	//testshape:allow message
	s.Equal(1, 2, "one")
}

//testshape:allow everything because
func (s *PSuite) TestGetFast() {}
`,
			},
			wantCode: 1,
			wantOut: "p/p_test.go:17: a custom assertion message: remove it, the name of the test or of its row tells what failed\n" +
				"p/p_test.go:21: TestGetFast is a second test method for Get: " +
				"make each of its cases a row of the table of TestGet" + end,
		},
		{
			name: "the known list holds the breaks that it names, with comments and blank lines",
			files: map[string]string{
				"p/p.go": prod,
				"p/p_test.go": head + `func (s *PSuite) TestGet() {
	s.Equal(1, 2, "one")
	s.Equal(1, 2, "two")
}
func (s *PSuite) TestGetWithALabel() {}
`,
			},
			list:    "# the breaks\n\nmessage p/p_test.go 2\nmethod p/p_test.go TestGetWithALabel\n",
			wantOut: "",
		},
		{
			name: "an entry of the known list that no longer matches fails",
			files: map[string]string{
				"p/p.go": prod,
				"p/p_test.go": head + `func (s *PSuite) TestGet() {
	s.Equal(1, 2, "one")
}
`,
			},
			list:     "message p/p_test.go 2\nmethod p/p_test.go TestGetWithALabel\n",
			wantCode: 1,
			wantOut: "known.txt has the method p/p_test.go TestGetWithALabel, and it is not a second " +
				"test method: remove the line\n" +
				"p/p_test.go has 1 custom messages, and known.txt holds 2: lower the count to 1" + end,
		},
		{
			name: "a file with more messages than the known list holds fails, and one with none fails",
			files: map[string]string{
				"p/p.go": prod,
				"p/p_test.go": head + `func (s *PSuite) TestGet() {
	s.Equal(1, 2, "one")
	s.Equal(1, 2, "two")
}
`,
				"p/q_test.go": head + `func (s *PSuite) TestPut() {}
`,
			},
			list:     "message p/p_test.go 1\nmessage p/q_test.go 3\n",
			wantCode: 1,
			wantOut: "p/p_test.go has 2 custom messages, and known.txt holds 1: " +
				"remove the message that you added\n" +
				"p/q_test.go has no custom message, and known.txt holds 3: remove its line" + end,
		},
		{
			name: "an exception for the whole file after the package clause warns, and passes",
			files: map[string]string{
				"p/p.go": prod,
				"p/p_test.go": head + `func (s *PSuite) TestGet() {
	s.Equal(1, 2, "one")
}

//testshape:allow message a blank line cut it off its function

func (s *PSuite) TestPut() {}
`,
			},
			wantOut: "warning: p/p_test.go:19: the exception covers the whole file: to cover one " +
				"function, put it in the doc of the function, with no blank line; to cover the " +
				"file, put it before the package clause\n",
		},
		{
			name: "a test function that does more than run its suite fails, and t.Parallel() may come first",
			files: map[string]string{
				"p/p.go": prod,
				"p/p_test.go": bare + `func TestPSuite(t *testing.T) {
	t.Parallel()
	suite.Run(t, new(PSuite))
}

func TestHelper(t *testing.T) {
	t.Log("x")
}

func TestWait(t *testing.T) {
	<-done
}

func TestBlank(t *testing.T) {
	_ = t
}

func TestMain(m *testing.M) {}
`,
			},
			wantCode: 1,
			wantOut: "p/p_test.go:18: TestHelper is not a suite runner: put its cases in a table " +
				"of a method of a suite, and run the suite with suite.Run\n" +
				"p/p_test.go:22: TestWait is not a suite runner: put its cases in a table " +
				"of a method of a suite, and run the suite with suite.Run\n" +
				"p/p_test.go:26: TestBlank is not a suite runner: put its cases in a table " +
				"of a method of a suite, and run the suite with suite.Run" + end,
		},
		{
			name: "a test method with no table fails, and a range or a slice of cases is a table",
			files: map[string]string{
				"p/p.go": prod,
				"p/p_test.go": bare + `func (s *PSuite) TestGet() {
	s.Equal(1, 1)
}

func (s *PSuite) TestPut() {
	for range 2 {
	}
}

func (s *PSuite) TestParse() {
	s.Cases([]int{1})
}

func (s *PSuite) TestClientDo() {
	s.Cases([]int{})
}

func (s *PSuite) helper() {}

func (h helper) TestBoxFill() {}
`,
			},
			wantCode: 1,
			wantOut: "p/p_test.go:13: TestGet has no table: put its cases in a table, with " +
				"validateFunc rows\n" +
				"p/p_test.go:26: TestClientDo has no table: put its cases in a table, with " +
				"validateFunc rows" + end,
		},
		{
			name: "a test entry point on more than one line fails",
			files: map[string]string{
				"p/p.go": prod,
				"p/p_test.go": bare + `func TestPSuite(t *testing.T) { suite.Run(t, new(PSuite)) }

func TestQSuite(
	t *testing.T,
) {
	suite.Run(t, new(PSuite))
}

func TestMain(
	m *testing.M,
) {
}
`,
			},
			wantCode: 1,
			wantOut: "p/p_test.go:15: TestQSuite is on more than one line: write a test entry " +
				"point on one line, as go test shows it\n" +
				"p/p_test.go:21: TestMain is on more than one line: write a test entry " +
				"point on one line, as go test shows it" + end,
		},
		{
			name: "a setter of export_test.go that gives back a func that puts the value back fails",
			files: map[string]string{
				"p/p.go": prod,
				"p/export_test.go": `package p

func SetGet(f func()) func() { return func() {} }

func SetPut(f func()) {}

func ResetPut() {}

func SetParse(f func()) func() error { return nil }

func SetDo(f func()) (func(), bool) { return nil, false }

func (c *Client) SetFill() func() { return nil }

func Swap(f func()) func() { return nil }
`,
				"p/q_test.go": bare + "func SetHelper() func() { return nil }\n",
			},
			wantCode: 1,
			wantOut: "p/export_test.go:3: SetGet gives back a func that puts the value back: " +
				"return nothing, add ResetGet, and call it from TearDownSubTest or TearDownTest" + end,
		},
		{
			name: "a second suite in a file fails",
			files: map[string]string{
				"p/p.go":      prod,
				"p/p_test.go": bare + "type QSuite struct{ suite.Suite }\n",
			},
			wantCode: 1,
			wantOut: "p/p_test.go:13: QSuite is a second suite in the file: put it in a test " +
				"file of its own, named for what it tests" + end,
		},
		{
			name: "an exception covers a test function, a method with no table and a second suite",
			files: map[string]string{
				"p/p.go": prod,
				"p/p_test.go": "//testshape:allow suite the rows of two suites\n" + bare + `//testshape:allow runner a benchmark harness
func TestHelper(t *testing.T) { t.Log("x") }

func (s *PSuite) TestGet() {
	//testshape:allow table one case
	s.Equal(1, 1)
}

type QSuite struct{ suite.Suite }
`,
			},
			wantOut: "",
		},
		{
			name: "the known list holds a method with no table, and fails one that has a table now",
			files: map[string]string{
				"p/p.go": prod,
				"p/p_test.go": bare + `func (s *PSuite) TestGet() {
	s.Equal(1, 1)
}

func (s *PSuite) TestPut() {
	for range 2 {
	}
}
`,
			},
			list:     "table p/p_test.go TestGet\ntable p/p_test.go TestPut\n",
			wantCode: 1,
			wantOut: "known.txt has the table p/p_test.go TestPut, and the method has a table, " +
				"or is gone: remove the line" + end,
		},
		{
			name:     "a line of the known list with no three fields fails",
			list:     "message p/p_test.go\n",
			wantCode: 1,
			wantOut:  "testshape: known.txt:1: want <rule> <file> <value>\n",
		},
		{
			name:     "a count of the known list that is not a number above 0 fails",
			list:     "message p/p_test.go 0\n",
			wantCode: 1,
			wantOut:  "testshape: known.txt:1: the count is not a number above 0\n",
		},
		{
			name:     "a rule of the known list that is not known fails",
			list:     "name p/p_test.go TestGet\n",
			wantCode: 1,
			wantOut:  "testshape: known.txt:1: no rule \"name\"\n",
		},
		{
			name: "the directories of no Go test of the repository are not read",
			files: map[string]string{
				"p/testdata/bad_test.go":     "not Go",
				"p/.hidden/bad_test.go":      "not Go",
				"node_modules/x/bad_test.go": "not Go",
				"p/README.md":                "not Go",
			},
			wantOut: "",
		},
		{
			name:     "a file that does not parse fails",
			files:    map[string]string{"p/p_test.go": "not Go"},
			wantCode: 1,
			wantOut:  "testshape: ",
		},
		{
			name:     "a root that does not exist fails",
			root:     "missing",
			wantCode: 1,
			wantOut:  "testshape: ",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			root := s.T().TempDir()
			for name, text := range tc.files {
				path := filepath.Join(root, name)
				s.Require().NoError(os.MkdirAll(filepath.Dir(path), 0o750))
				s.Require().NoError(os.WriteFile(path, []byte(text), 0o600))
			}
			if tc.root != "" {
				root = filepath.Join(root, tc.root)
			}
			var out bytes.Buffer

			code := run(root, tc.list, &out)

			s.Equal(tc.wantCode, code)
			if tc.wantOut == "testshape: " {
				s.Contains(out.String(), tc.wantOut)
			} else {
				s.Equal(tc.wantOut, out.String())
			}
		})
	}
}

func TestCheckTestSuite(t *testing.T) {
	suite.Run(t, new(CheckTestSuite))
}
