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

package join

import (
	"time"

	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/internal/validation/rule"
)

// The rules of the inputs: a token admits only before it expires, and
// the labels of a token become the labels of an agent, which a target
// such as group:web names.
func init() {
	rule.Declare(rule.Custom{
		Tag: "positive_duration",
		Check: func(v string) bool {
			d, err := time.ParseDuration(v)
			return err == nil && d > 0
		},
		Schema:  rule.None,
		Message: "is not a duration of more than zero, such as 1h",
	})
	rule.Declare(rule.Custom{
		Tag:     "label_key",
		Check:   validation.LabelKey,
		Schema:  rule.None,
		Message: "is not a label key: letters, digits, _ and - only, such as group",
	})
	rule.Declare(rule.Custom{
		Tag:     "label_value",
		Check:   validation.LabelValue,
		Schema:  rule.None,
		Message: "is not a label value: letters, digits, _ and -, with a dot between parts, such as web.dev",
	})
}
