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

package command

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/go-playground/validator/v10"
	"github.com/spf13/cobra"

	"github.com/osapi-io/osapi/internal/jsontag"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/internal/validation"
)

// UsageError is a command that was called wrong, such as a flag whose
// value breaks a rule of its field. The CLI prints it with a pointer to the
// help, and exits 2.
type UsageError struct {
	// Msg says what is wrong, and names the flag.
	Msg string
}

// Error is the message of the error.
func (e *UsageError) Error() string {
	return e.Msg
}

// FailedError is the error of a method whose output says what failed, such as the
// problems of a config: Run prints the output, then the command exits 1 with
// no message of its own. Fail returns it.
type FailedError struct{}

// Error is the message of the error.
func (FailedError) Error() string {
	return "the command failed: its output says why"
}

// Fail is the error a handler returns with its output when the output says
// what failed, so that a script or CI fails on it: return out, command.Fail().
// The output prints as it does on success, then the command exits 1.
func Fail() error {
	return FailedError{}
}

// Run runs method of g with in, the input that the command's flags made:
// it checks in against its validate tags, calls the method's handler with
// the deps that Provide gave, and gives the output to Output, which prints
// it. An input that breaks a rule is a *UsageError, and the handler does not
// run. The generated command of each local method calls it.
func Run(
	cmd *cobra.Command,
	g *LocalGroup,
	method string,
	in any,
) error {
	m := g.Method(method)
	if m == nil {
		return fmt.Errorf("the %s group has no method %s", g.Name, method)
	}
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	if err := Check(ctx, in); err != nil {
		return err
	}
	// A command resolves a reference from the vaults of its config, and no
	// config has a vault yet (osapi #1241): a reference names a vault that
	// does not exist.
	if refs := secret.References(in); len(refs) > 0 {
		return secret.Unresolved(refs[0])
	}
	d, err := g.deps()
	if err != nil {
		return err
	}

	d, undeclared, err := auditing(d, m)
	if err != nil {
		return fmt.Errorf("%s %s: %w", g.Name, m.MethodName(), err)
	}

	results := reflect.ValueOf(m.handler).Call([]reflect.Value{
		reflect.ValueOf(ctx), d, reflect.ValueOf(in),
	})
	if len(*undeclared) > 0 {
		return fmt.Errorf(
			"%s %s recorded the audit action %s, which it does not declare: add it to .Audits",
			g.Name, m.MethodName(), (*undeclared)[0],
		)
	}
	failed, _ := results[1].Interface().(error)
	if failed != nil && !errors.Is(failed, FailedError{}) {
		return failed
	}
	body, err := json.Marshal(results[0].Interface())
	if err != nil {
		return fmt.Errorf("encode %s %s: %w", g.Name, method, err)
	}
	Output(g, method, in, body)

	return failed
}

// auditing is d with its Audit field, when it has one that is set, in a
// recorder that notes each action that m does not declare with Audits.
// The entry is still written: the change was made. The field is an
// audit.Recorder, func(context.Context, audit.Entry) error. This package
// cannot import audit, which imports it, so it finds the action of the entry
// by its field name. A method that declares Audits and gets no recorder is
// an error: its entries would go nowhere, and nothing would fail.
func auditing(
	d reflect.Value,
	m *LocalMethod,
) (reflect.Value, *[]string, error) {
	undeclared := &[]string{}
	var f reflect.Value
	if d.Kind() == reflect.Struct {
		f = d.FieldByName("Audit")
	}
	if !f.IsValid() || !isRecorder(f.Type()) || f.IsNil() {
		if len(m.audits) > 0 {
			return d, undeclared, errors.New(
				"the method declares Audits, and its Deps has no Audit recorder: " +
					"give the Deps an Audit field, and set it in cmd/commands.go",
			)
		}

		return d, undeclared, nil
	}
	record := f
	wrapped := reflect.MakeFunc(f.Type(), func(args []reflect.Value) []reflect.Value {
		if action := args[1].FieldByName("Action").String(); !slices.Contains(m.audits, action) {
			*undeclared = append(*undeclared, action)
		}

		return record.Call(args)
	})
	out := reflect.New(d.Type()).Elem()
	out.Set(d)
	out.FieldByName("Audit").Set(wrapped)

	return out, undeclared, nil
}

// isRecorder is true for the type of an audit.Recorder: a func of a ctx and
// an entry with a string Action.
func isRecorder(
	t reflect.Type,
) bool {
	if t.Kind() != reflect.Func || t.NumIn() != 2 || t.In(1).Kind() != reflect.Struct {
		return false
	}
	a, ok := t.In(1).FieldByName("Action")

	return ok && a.Type.Kind() == reflect.String
}

// deps is the value of the group's Deps: the one Provide gives, or the zero
// value of a Deps with no field. A Deps with fields that nothing gives is a
// mistake in the wiring.
func (g *LocalGroup) deps() (reflect.Value, error) {
	switch {
	case g.provide != nil:
		return reflect.ValueOf(g.provide()), nil
	case g.Deps == nil:
		return reflect.Value{}, fmt.Errorf("the %s group Uses no type", g.Name)
	case g.Deps.Kind() == reflect.Struct && g.Deps.NumField() > 0:
		return reflect.Value{}, fmt.Errorf(
			"the %s group's %v is not given: add command.Provide to cmd/commands.go",
			g.Name,
			g.Deps,
		)
	}

	return reflect.New(g.Deps).Elem(), nil
}

// Check validates in against the validate tags of its fields, as Run does
// before the handler runs. A value that breaks a rule is a *UsageError that
// names the flag of its field.
func Check(
	ctx context.Context,
	in any,
) error {
	ctx = validation.WithRefusals(ctx)
	err := validation.Instance().StructCtx(ctx, in)
	var errs validator.ValidationErrors
	if !errors.As(err, &errs) {
		return err
	}
	msgs := make([]string, 0, len(errs))
	for _, fe := range errs {
		msgs = append(msgs, problem(ctx, reflect.TypeOf(in), fe))
	}

	return &UsageError{Msg: strings.Join(msgs, "; ")}
}

// problem says which flag breaks which rule, and how.
func problem(
	ctx context.Context,
	t reflect.Type,
	fe validator.FieldError,
) string {
	_, path, _ := strings.Cut(fe.StructNamespace(), ".")
	field, _, _ := strings.Cut(path, "[")
	flag := "--" + field
	if f, ok := t.FieldByName(field); ok {
		flag = "--" + FlagName(f)
	}
	rule := fe.Tag()
	if fe.Param() != "" {
		rule += "=" + fe.Param()
	}

	switch {
	case fe.Tag() == "required":
		return flag + " is required"
	case validation.Hint(ctx, fe) != "":
		return flag + ": " + validation.Hint(ctx, fe)
	default:
		return fmt.Sprintf("%s: %q breaks %s", flag, fmt.Sprint(fe.Value()), rule)
	}
}

// FlagName is the flag of an input field: its json name, with _ as -. It
// is "" for a field that JSON leaves out, which has no flag.
func FlagName(
	f reflect.StructField,
) string {
	return strings.ReplaceAll(jsontag.Name(f), "_", "-")
}
