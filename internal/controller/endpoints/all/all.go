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

// Package all registers every endpoint group, one blank import each.
package all

import (
	// Each import registers its group.
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/admission"
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/agent"
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/audit"
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/build"
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/catalog"
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/cluster"
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/extension"
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/file"
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/health"
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/job"
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/pki"
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/reconcilers"
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/secret"
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/telemetry"
	_ "github.com/osapi-io/osapi/internal/controller/endpoints/timeline"
)
