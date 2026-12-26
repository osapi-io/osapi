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

package types

// TypeSpec is one type of the SDK: its name, what it is, and its values for
// a closed set, or its fields for a struct, such as Facts. All lists them,
// so a program or an agent reads what the SDK has from the SDK itself.
type TypeSpec struct {
	// Name is the Go name of the type, such as ContentType.
	Name string `json:"name"`
	// Doc is what the type is, from its doc comment.
	Doc string `json:"doc"`
	// Values are its values, in the order of its Values. A struct has none.
	Values []string `json:"values,omitempty"`
	// Fields are the fields of a struct, in their order. A closed set has
	// none.
	Fields []FieldSpec `json:"fields,omitempty"`
}

// FieldSpec is a field of a struct of the SDK.
type FieldSpec struct {
	// Name is the Go name of the field, such as CPUCount, which a template
	// reads.
	Name string `json:"name"`
	// JSON is the JSON name of the field, such as cpu_count.
	JSON string `json:"json"`
	// Type is the Go type of the field, such as int.
	Type string `json:"type"`
	// Doc is what the field is, from its doc comment.
	Doc string `json:"doc"`
}

// names are vs as strings.
func names[T ~string](
	vs []T,
) []string {
	out := make([]string, 0, len(vs))
	for _, v := range vs {
		out = append(out, string(v))
	}

	return out
}
