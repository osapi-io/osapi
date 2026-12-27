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

package facts

import (
	"encoding/json"
	"reflect"
	"slices"

	"github.com/osapi-io/gohai/pkg/gohai/collector"
)

// ExportKeysOf is keysOf.
func ExportKeysOf(
	exts []collector.Extension,
) ([]ExtensionKey, error) {
	return keysOf(exts)
}

// ExportWithoutDecode is keys with no decode, to compare with keys that a
// test writes: a func is equal only to nil.
func ExportWithoutDecode(
	keys []ExtensionKey,
) []ExtensionKey {
	out := slices.Clone(keys)
	for i := range out {
		out[i].decode = nil
	}

	return out
}

// ExportField is field.
func ExportField(
	key string,
	v reflect.Value,
	name string,
) (any, error) {
	return field(key, v, name)
}

// SetMarshal makes marshal fn.
func SetMarshal(
	fn func(any) ([]byte, error),
) {
	marshal = fn
}

// ResetMarshal puts json.Marshal back.
func ResetMarshal() {
	marshal = json.Marshal
}
