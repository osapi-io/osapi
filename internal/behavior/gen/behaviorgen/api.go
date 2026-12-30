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

package behaviorgen

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/dave/jennifer/jen"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/command"
	"github.com/osapi-io/osapi/internal/controller/endpoint/gen/layout"
	"github.com/osapi-io/osapi/internal/jsontag"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// statusNames are the net/http names of the codes a behavior answers.
var statusNames = map[int]string{
	http.StatusOK:                  "StatusOK",
	http.StatusAccepted:            "StatusAccepted",
	http.StatusBadRequest:          "StatusBadRequest",
	http.StatusUnauthorized:        "StatusUnauthorized",
	http.StatusForbidden:           "StatusForbidden",
	http.StatusNotFound:            "StatusNotFound",
	http.StatusInternalServerError: "StatusInternalServerError",
}

// apiTestFile is gen/api.go's test: Routes lists every method with its
// HTTP method, path and permission. apiMethodTests adds the methods of
// each behavior method to the same suite.
func apiTestFile(
	b *behavior.Behavior,
	rel string,
) *jen.File {
	f := genTestFile(b, rel)

	rows := make([]jen.Code, 0, len(b.Methods))
	for _, m := range b.Methods {
		rows = append(rows, layout.Multi("{", "}",
			jen.Id("method").Op(":").Qual(httpPath, methodConst(m)),
			jen.Id("path").Op(":").Lit(echoRoute(b, m)),
			jen.Id("permission").Op(":").Lit(string(b.Permission(m.PermissionVerb()))),
		))
	}

	f.Type().Id("APIPublicTestSuite").Struct(
		jen.Qual(suitePath, "Suite"),
		jen.Line(),
		jen.Id("api").Op("*").Qual(servertestPath, "Harness"),
	)
	f.Line()
	f.Func().Params(jen.Id("s").Op("*").Id("APIPublicTestSuite")).Id("SetupSuite").Params().Block(
		jen.Id("s").Dot("api").Op("=").Qual(servertestPath, "New").Call(
			jen.Id("s").Dot("T").Call(),
			jen.Lit(path.Join(rel, "gen", "api.yaml")),
			jen.Qual(pkgPath(b)+"/gen", "Routes"),
		),
	)
	f.Line()
	f.Func().Params(jen.Id("s").Op("*").Id("APIPublicTestSuite")).Id("TestRoutes").Params().Block(
		jen.Id("routes").Op(":=").Qual(pkgPath(b)+"/gen", "Routes").Call(
			jen.Qual(serverPath, "New").Call(
				jen.Qual("log/slog", "Default").Call(), jen.Nil(), jen.Nil(),
				jen.Qual(dispatchPath, "Deps").Values(),
			),
		),
		jen.Id("want").Op(":=").Index().Struct(
			jen.Id("method").String(),
			jen.Id("path").String(),
			jen.Id("permission").String(),
		).Add(layout.Multi("{", "}", rows...)),
		jen.Line(),
		jen.Id("s").
			Dot("Require").
			Call().
			Dot("Len").
			Call(jen.Id("routes"), jen.Len(jen.Id("want"))),
		jen.For(jen.List(jen.Id("i"), jen.Id("w")).Op(":=").Range().Id("want")).Block(
			jen.Id("s").Dot("Run").Call(
				jen.Id("w").Dot("method").Op("+").Lit(" ").Op("+").Id("w").Dot("path"),
				jen.Func().Params().Block(
					jen.Id("s").
						Dot("Equal").
						Call(jen.Id("w").Dot("method"), jen.Id("routes").Index(jen.Id("i")).Dot("Method")),
					jen.Id("s").
						Dot("Equal").
						Call(jen.Id("w").Dot("path"), jen.Id("routes").Index(jen.Id("i")).Dot("Path")),
					jen.Id("s").
						Dot("Equal").
						Call(jen.Id("w").Dot("permission"), jen.Id("routes").Index(jen.Id("i")).Dot("Permission")),
					jen.Id("s").
						Dot("NotNil").
						Call(jen.Id("routes").Index(jen.Id("i")).Dot("Handler")),
				),
			),
		),
	)
	suiteRunner(f, "APIPublicTestSuite")

	return f
}

// httpCase is one generated request and what it should get.
type httpCase struct {
	name     string
	method   string
	path     string
	body     string
	token    string
	job      jen.Code
	code     int
	wantBody string
}

// apiMethodTests adds m's methods to f's APIPublicTestSuite, gen/api.go's
// test: each example on one host and across hosts, each way a host or the
// job client can answer, each way the request can be wrong, and each token
// that must be refused, sent through the real handler and middleware and
// checked against the spec.
func apiMethodTests(
	f *jen.File,
	b *behavior.Behavior,
	m *behavior.Method,
) error {
	name := "APIPublicTestSuite"

	responses, err := responseCases(b, m)
	if err != nil {
		return err
	}
	validations, err := validationCases(b, m)
	if err != nil {
		return err
	}
	rbac, err := rbacCases(b, m)
	if err != nil {
		return err
	}

	method := func(test string, doc string, cases []httpCase) {
		f.Line()
		comment(f, doc)
		f.Func().Params(jen.Id("s").Op("*").Id(name)).Id(test).Params().Block(
			jen.Id("s").Dot("api").Dot("Run").Call(
				jen.Id("s").Dot("T").Call(),
				jen.Index().
					Qual(servertestPath, "Case").
					Add(layout.Multi("{", "}", render(cases)...)),
			),
		)
	}

	method("Test"+title(m.Name),
		fmt.Sprintf("Test%s sends %s %s and checks each answer's response.",
			title(m.Name), m.HTTPMethod(), b.Path(m)), responses)
	method("Test"+title(m.Name)+"ValidationHTTP",
		fmt.Sprintf("Test%sValidationHTTP sends requests the API refuses before any job is queued.",
			title(m.Name)), validations)
	method("Test"+title(m.Name)+"RBACHTTP",
		fmt.Sprintf("Test%sRBACHTTP sends tokens that do not grant %s.",
			title(m.Name), b.Permission(m.PermissionVerb())), rbac)
	return nil
}

// responseCases are the requests that reach a host: each example on one
// host and broadcast, then each other way a host or the job client answers.
func responseCases(
	b *behavior.Behavior,
	m *behavior.Method,
) ([]httpCase, error) {
	var cases []httpCase
	for _, ex := range m.Examples {
		out, err := json.Marshal(ex.Output)
		if err != nil {
			return nil, err
		}
		exIn, err := inputCode(ex.Doc, ex.Input)
		if err != nil {
			return nil, err
		}
		one, err := request(b, m, "server1", ex.Input)
		if err != nil {
			return nil, err
		}
		one.name = "when the example " + strconv.Quote(
			ex.Doc,
		) + " is sent, the host's result is returned"
		one.job = jobCall(b, m, "server1", exIn, completed("server1", string(out)))
		one.code = http.StatusOK
		one.wantBody = body(rows(m, "server1", out))
		cases = append(cases, one)

		all, err := request(b, m, string(types.TargetAll), ex.Input)
		if err != nil {
			return nil, err
		}
		all.name = "when the example " + strconv.Quote(ex.Doc) +
			" is broadcast, every host's result is returned"
		all.job = jobCall(b, m, string(types.TargetAll), exIn,
			completed("server1", string(out)),
			jen.Qual(servertestPath, "Skipped").Call(jen.Lit("server2")),
			jen.Qual(servertestPath, "Failed").Call(jen.Lit("server3"), jen.Lit("boom")),
		)
		all.code = http.StatusOK
		all.wantBody = body(append(rows(m, "server1", out),
			failedRow("server2", "skipped", "unsupported"),
			failedRow("server3", "failed", "boom")))
		cases = append(cases, all)
	}

	input := firstInput(m)
	in, err := inputCode("the first example", input)
	if err != nil {
		return nil, err
	}
	base, err := request(b, m, "server1", input)
	if err != nil {
		return nil, err
	}
	all, err := request(b, m, string(types.TargetAll), input)
	if err != nil {
		return nil, err
	}

	add := func(c httpCase, name string, job jen.Code, code int, wantBody string) {
		c.name, c.job, c.code, c.wantBody = name, job, code, wantBody
		cases = append(cases, c)
	}
	add(
		base,
		"when the host skips it, its row says skipped",
		jobCall(
			b,
			m,
			"server1",
			in,
			jen.Qual(servertestPath, "Skipped").Call(jen.Lit("server1")),
		),
		http.StatusOK,
		body([]map[string]any{failedRow("server1", "skipped", "unsupported")}),
	)
	add(base, "when the host fails it, its row says failed",
		jobCall(b, m, "server1", in,
			jen.Qual(servertestPath, "Failed").Call(jen.Lit("server1"), jen.Lit("boom"))),
		http.StatusOK, body([]map[string]any{failedRow("server1", "failed", "boom")}))
	add(
		base,
		"when the host never answers, its row says timeout",
		jobCall(
			b,
			m,
			"server1",
			in,
			jen.Qual(servertestPath, "TimedOut").Call(jen.Lit("server1")),
		),
		http.StatusOK,
		body([]map[string]any{failedRow("server1", "timeout", "")}),
	)
	add(base, "when the job client fails, it is a 500",
		failing(jobCall(b, m, "server1", in), jen.Qual(servertestPath, "ErrUnreachable")),
		http.StatusInternalServerError, "")
	add(
		all,
		"when broadcast and the job client fails, it is a 500",
		failing(
			jobCall(b, m, string(types.TargetAll), in),
			jen.Qual(servertestPath, "ErrUnreachable"),
		),
		http.StatusInternalServerError,
		"",
	)
	noWait := base
	sep := "?"
	if strings.Contains(base.path, "?") {
		sep = "&"
	}
	noWait.path += sep + "no_wait=true"
	add(noWait, "when the request does not wait, it answers 202 with the job and no rows",
		jobCall(b, m, "server1", in).Dot("NoWait").Call(), http.StatusAccepted, body(nil))
	if m.KeyField != "" {
		add(base, "when the host does not have it, it is a 404",
			failing(jobCall(b, m, "server1", in),
				jen.Qual(servertestPath, "NotFound").Call(jen.Lit("server1"))),
			http.StatusNotFound, "")
	}

	return cases, nil
}

// validationCases are the requests the API refuses with a 400.
func validationCases(
	b *behavior.Behavior,
	m *behavior.Method,
) ([]httpCase, error) {
	input := firstInput(m)
	base, err := request(b, m, "server1", input)
	if err != nil {
		return nil, err
	}

	var cases []httpCase
	add := func(c httpCase, name string) {
		c.name, c.code = name, http.StatusBadRequest
		cases = append(cases, c)
	}

	target, err := request(b, m, "nowhere", input)
	if err != nil {
		return nil, err
	}
	add(target, "when the target is not an agent, it is a 400")

	empty, err := request(b, m, "", input)
	if err != nil {
		return nil, err
	}
	add(empty, "when the target is empty, it is a 400")

	for _, fl := range command.Flags(m.In) {
		if !fl.Required || m.InPath(fl.JSON) {
			continue
		}
		c, err := request(b, m, "server1", without(input, fl.Index))
		if err != nil {
			return nil, err
		}
		add(c, "when "+fl.JSON+" is missing, it is a 400")
	}

	// A write has a body when it has a field besides its key. One that has
	// only the key, such as a delete, has no body in its spec, and its route
	// reads none.
	hasBody := false
	for _, fl := range command.Flags(m.In) {
		hasBody = hasBody || !m.InPath(fl.JSON)
	}
	if m.Verb == types.VerbWrite && hasBody {
		c := base
		c.body = "{"
		add(c, "when the body is not JSON, it is a 400")
		for _, fl := range command.Flags(m.In) {
			if m.InPath(fl.JSON) {
				continue
			}
			// A list is the wrong type for every field but a list.
			wrong := "[]"
			if fl.Kind == reflect.Slice {
				wrong = `"one"`
			}
			c := base
			c.body = `{"` + fl.JSON + `":` + wrong + `}`
			add(c, "when "+fl.JSON+" has the wrong type, it is a 400")

			break
		}
	}

	// A list refuses a limit of zero, which would keep each item, a limit
	// over the most that a host sends, and a match that is not a pattern.
	if m.List() {
		sep := "?"
		if strings.Contains(base.path, "?") {
			sep = "&"
		}
		c := base
		c.path += fmt.Sprintf("%s%s=0", sep, behavior.FieldLimit)
		add(c, "when the limit is 0, it is a 400")
		c = base
		c.path += fmt.Sprintf("%s%s=%d", sep, behavior.FieldLimit, behavior.MaxLimit+1)
		add(c, fmt.Sprintf("when the limit is over %d, it is a 400", behavior.MaxLimit))
		if m.MatchKey() != "" {
			c := base
			c.path += sep + behavior.FieldMatch + "=" + url.QueryEscape("[")
			add(c, "when the match is not a pattern, it is a 400")
		}
	}

	for _, tf := range behavior.TemplateFields(m.In) {
		in := withText(templateInput(m, tf.Field), "content_type", string(types.ContentTemplate))
		c, err := request(b, m, "server1", withText(in, tf.Field, "{{.Vars.osapi_missing}}"))
		if err != nil {
			return nil, err
		}
		add(c, "when "+tf.Field+" reads a var that "+tf.Vars+" does not have, it is a 400")
	}

	for _, r := range m.Refusals {
		// A refusal the API cannot see, such as a parameter osapi does not
		// manage, is the provider's, which behaviortest checks; and a keyed
		// method with no key has no route.
		data, err := json.Marshal(secret.Plain(r.Input))
		if err != nil {
			return nil, err
		}
		if m.Check(context.Background(), data) == nil {
			continue
		}
		if emptyKey(m, r.Input) {
			continue
		}
		c, err := request(b, m, "server1", r.Input)
		if err != nil {
			return nil, err
		}
		add(c, "when sent "+lower(r.Doc)+", it is a 400")
	}

	return cases, nil
}

// rbacCases are the tokens that must be refused, and the admin role, which
// must not be.
func rbacCases(
	b *behavior.Behavior,
	m *behavior.Method,
) ([]httpCase, error) {
	base, err := request(b, m, "server1", firstInput(m))
	if err != nil {
		return nil, err
	}

	none, lacking := base, base
	none.name, none.token, none.code = "when there is no token, it is a 401", "NoToken", http.StatusUnauthorized
	lacking.name, lacking.token, lacking.code = "when the token lacks "+string(
		b.Permission(m.PermissionVerb()),
	)+
		", it is a 403", "Lacking", http.StatusForbidden
	cases := []httpCase{none, lacking}

	if m.Verb == types.VerbWrite {
		read := base
		read.name, read.token, read.code = "when the token has only the read role, it is a 403",
			"Read", http.StatusForbidden
		cases = append(cases, read)
	}
	if m.AdminRole() {
		write := base
		write.name, write.token, write.code = "when the token has the write role, it is a 403: the method is admin only",
			"Write", http.StatusForbidden
		cases = append(cases, write)
	}

	admin := base
	admin.name, admin.token, admin.code = "when the token has the admin role, the request runs",
		"Admin", http.StatusOK
	in, err := inputCode("the first example", firstInput(m))
	if err != nil {
		return nil, err
	}
	admin.job = jobCall(b, m, "server1", in,
		jen.Qual(servertestPath, "Skipped").Call(jen.Lit("server1")))
	admin.wantBody = body([]map[string]any{failedRow("server1", "skipped", "unsupported")})
	cases = append(cases, admin)

	return cases, nil
}

// request is the request for input on target: the key in the path, a
// read's other fields in the query, a write's input as its body.
func request(
	b *behavior.Behavior,
	m *behavior.Method,
	target string,
	input any,
) (httpCase, error) {
	c := httpCase{method: m.HTTPMethod(), token: "Read"}
	switch {
	case m.AdminRole():
		// Only the admin role grants an admin-only method's permission.
		c.token = "Admin"
	case m.Verb == types.VerbWrite:
		c.token = "Write"
	}

	path := strings.Replace(b.Path(m), "{hostname}", url.PathEscape(target), 1)
	v := reflect.ValueOf(input)
	for _, key := range m.PathKeys() {
		field, _ := fieldByJSON(m.In, key)
		path = strings.Replace(path, "{"+key+"}",
			url.PathEscape(fmt.Sprint(v.FieldByIndex(field.Index).Interface())), 1)
	}

	if m.Verb == types.VerbWrite {
		data, err := json.Marshal(secret.Plain(input))
		if err != nil {
			return c, err
		}
		c.body = string(data)
	} else {
		q := url.Values{}
		for _, fl := range command.Flags(m.In) {
			fv := v.FieldByIndex(fl.Index)
			switch {
			case m.InPath(fl.JSON) || fv.IsZero():
			case fl.Kind == reflect.Slice:
				// A list is the parameter given once for each value, also a
				// list of an enum.
				for j := range fv.Len() {
					q.Add(fl.JSON, fmt.Sprint(fv.Index(j).Interface()))
				}
			default:
				q.Set(fl.JSON, fmt.Sprint(fv.Interface()))
			}
		}
		if len(q) > 0 {
			path += "?" + q.Encode()
		}
	}
	c.path = path

	return c, nil
}

// render is each case as an servertest.Case literal.
func render(
	cases []httpCase,
) []jen.Code {
	out := make([]jen.Code, 0, len(cases))
	for _, c := range cases {
		fields := []jen.Code{
			jen.Id("Name").Op(":").Lit(c.name),
			jen.Id("Request").Op(":").Qual(servertestPath, "Request").Add(layout.Multi("{", "}",
				jen.Id("Method").Op(":").Qual(httpPath, "Method"+title(strings.ToLower(c.method))),
				jen.Id("Path").Op(":").Lit(c.path),
				bodyField(c.body),
			)),
			jen.Id("Token").Op(":").Qual(servertestPath, c.token),
		}
		if c.job != nil {
			fields = append(fields, jen.Id("Job").Op(":").Add(c.job))
		}
		fields = append(fields, jen.Id("WantCode").Op(":").Qual(httpPath, statusNames[c.code]))
		if c.wantBody != "" {
			fields = append(fields, jen.Id("WantBody").Op(":").Add(raw(c.wantBody)))
		}
		out = append(out, layout.Multi("{", "}", fields...))
	}

	return out
}

func bodyField(
	body string,
) jen.Code {
	if body == "" {
		return jen.Null()
	}

	return jen.Id("Body").Op(":").Add(raw(body))
}

// inputCode is input as the Go literal that a generated test sends. An
// input with no literal is an error of the generator: a test that sent
// something else would check the wrong input.
func inputCode(
	ex string,
	input any,
) (jen.Code, error) {
	in, err := literal(reflect.ValueOf(input))
	if err != nil {
		return nil, fmt.Errorf("example %q: %w", ex, err)
	}

	return in, nil
}

// jobCall is the servertest call the job client expects for in, an input as
// inputCode writes it, on target.
func jobCall(
	b *behavior.Behavior,
	m *behavior.Method,
	target string,
	in jen.Code,
	replies ...jen.Code,
) *jen.Statement {
	fn := "Query"
	if m.Verb == types.VerbWrite {
		fn = "Modify"
	}
	args := append([]jen.Code{jen.Lit(target), jen.Lit(b.Operation(m)), in}, replies...)

	return jen.Qual(servertestPath, fn).Add(layout.Multi("(", ")", args...))
}

func failing(
	call *jen.Statement,
	err jen.Code,
) jen.Code {
	return call.Dot("Fails").Call(err)
}

func completed(
	host string,
	data string,
) jen.Code {
	return jen.Qual(servertestPath, "Completed").Call(jen.Lit(host), raw(data))
}

// rows are the result rows the handler makes of one host's output, as
// dispatch's rows does: one per element of a list, else one, each with the
// host's name and status. An empty list is one row with only those, so the
// host still shows that it answered.
func rows(
	m *behavior.Method,
	host string,
	out []byte,
) []map[string]any {
	var outputs []map[string]any
	if m.Out.Kind() == reflect.Slice {
		// An output that is not a list of objects is one row, as below.
		//nolint:errcheck // see above
		_ = json.Unmarshal(out, &outputs)
	} else {
		var one map[string]any
		if err := json.Unmarshal(out, &one); err == nil && one != nil {
			outputs = []map[string]any{one}
		}
	}
	if len(outputs) == 0 {
		outputs = []map[string]any{{}}
	}
	for _, row := range outputs {
		row[fieldHostname] = host
		row[fieldStatus] = "ok"
	}

	return outputs
}

func failedRow(
	host string,
	status string,
	msg string,
) map[string]any {
	return map[string]any{fieldHostname: host, fieldStatus: status, "error": msg}
}

// body is the response body for rows, with the rows in hostname order.
func body(
	results []map[string]any,
) string {
	sort.SliceStable(results, func(i, j int) bool {
		return fmt.Sprint(results[i][fieldHostname]) < fmt.Sprint(results[j][fieldHostname])
	})
	if results == nil {
		results = []map[string]any{}
	}
	// Rows that came from JSON always marshal.
	//nolint:errcheck // see above
	data, _ := json.Marshal(map[string]any{"job_id": "job-1", "results": results})

	return string(data)
}

// firstInput is the first example's input, or the zero input when the
// method has none.
func firstInput(
	m *behavior.Method,
) any {
	if len(m.Examples) > 0 {
		return m.Examples[0].Input
	}

	return reflect.New(m.In).Elem().Interface()
}

// templateInput is the first example of m that gives field, a template, or
// the first input. An example that gives an object in place of the
// template is refused for that, not for its template.
func templateInput(
	m *behavior.Method,
	field string,
) any {
	for _, ex := range m.Examples {
		v := reflect.ValueOf(ex.Input)
		if f, ok := fieldByJSON(v.Type(), field); ok && !v.FieldByIndex(f.Index).IsZero() {
			return ex.Input
		}
	}

	return firstInput(m)
}

// without is input with field i zeroed.
func without(
	input any,
	i []int,
) any {
	v := reflect.New(reflect.TypeOf(input)).Elem()
	v.Set(reflect.ValueOf(input))
	v.FieldByIndex(i).SetZero()

	return v.Interface()
}

// withText is input with its string field named name, by JSON name, set to
// value.
func withText(
	input any,
	name string,
	value string,
) any {
	v := reflect.New(reflect.TypeOf(input)).Elem()
	v.Set(reflect.ValueOf(input))
	for i := range v.NumField() {
		if jsontag.Name(v.Type().Field(i)) == name {
			v.Field(i).SetString(value)
		}
	}

	return v.Interface()
}

func fieldByJSON(
	t reflect.Type,
	name string,
) (reflect.StructField, bool) {
	for _, fl := range command.Flags(t) {
		if fl.JSON == name {
			return t.FieldByIndex(fl.Index), true
		}
	}

	return reflect.StructField{}, false
}

// methodConst is the net/http constant for m's HTTP method.
func methodConst(
	m *behavior.Method,
) string {
	return "Method" + title(strings.ToLower(m.HTTPMethod()))
}

func title(
	s string,
) string {
	if s == "" {
		return ""
	}

	return strings.ToUpper(s[:1]) + s[1:]
}

func lower(
	s string,
) string {
	if s == "" {
		return ""
	}

	return strings.ToLower(s[:1]) + s[1:]
}

// raw is s as a raw string literal, so JSON reads without escapes, or as a
// quoted one when s holds a backquote.
func raw(
	s string,
) *jen.Statement {
	if strings.Contains(s, "`") {
		return jen.Lit(s)
	}

	return jen.Id("`" + s + "`")
}

// echoRoute is the echo path of a method: its route, with {param} written
// as :param.
func echoRoute(
	b *behavior.Behavior,
	m *behavior.Method,
) string {
	p := strings.ReplaceAll(b.Path(m), "{", ":")

	return strings.ReplaceAll(p, "}", "")
}

// emptyKey reports whether input leaves a key of the method's path empty: a
// request with no route.
func emptyKey(
	m *behavior.Method,
	input any,
) bool {
	for _, key := range m.PathKeys() {
		if field, ok := fieldByJSON(m.In, key); ok &&
			reflect.ValueOf(input).FieldByIndex(field.Index).IsZero() {
			return true
		}
	}

	return false
}
