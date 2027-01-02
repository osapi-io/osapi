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

// Package all imports each reconciler, so that each one registers. The
// controller imports it.
package all

import (
	// Each import registers its reconciler.
	_ "github.com/osapi-io/osapi/internal/reconcilers/agentcache"
	_ "github.com/osapi-io/osapi/internal/reconcilers/agentconfig"
	_ "github.com/osapi-io/osapi/internal/reconcilers/agentenroll"
	_ "github.com/osapi-io/osapi/internal/reconcilers/agentfacts"
	_ "github.com/osapi-io/osapi/internal/reconcilers/agentfollow"
	_ "github.com/osapi-io/osapi/internal/reconcilers/agentheartbeat"
	_ "github.com/osapi-io/osapi/internal/reconcilers/agentpending"
	_ "github.com/osapi-io/osapi/internal/reconcilers/agentrenew"
	_ "github.com/osapi-io/osapi/internal/reconcilers/authcallout"
	_ "github.com/osapi-io/osapi/internal/reconcilers/cluster"
	_ "github.com/osapi-io/osapi/internal/reconcilers/conditions"
	_ "github.com/osapi-io/osapi/internal/reconcilers/controllerheartbeat"
	_ "github.com/osapi-io/osapi/internal/reconcilers/controllerkey"
	_ "github.com/osapi-io/osapi/internal/reconcilers/controllerkeyrequests"
	_ "github.com/osapi-io/osapi/internal/reconcilers/deadletters"
	_ "github.com/osapi-io/osapi/internal/reconcilers/enrollmentrequests"
	_ "github.com/osapi-io/osapi/internal/reconcilers/healthmetrics"
	_ "github.com/osapi-io/osapi/internal/reconcilers/hostname"
	_ "github.com/osapi-io/osapi/internal/reconcilers/jobcut"
	_ "github.com/osapi-io/osapi/internal/reconcilers/jobevict"
	_ "github.com/osapi-io/osapi/internal/reconcilers/jobindex"
	_ "github.com/osapi-io/osapi/internal/reconcilers/joinrequests"
	_ "github.com/osapi-io/osapi/internal/reconcilers/keycache"
	_ "github.com/osapi-io/osapi/internal/reconcilers/natscert"
	_ "github.com/osapi-io/osapi/internal/reconcilers/natsfollow"
	_ "github.com/osapi-io/osapi/internal/reconcilers/natsheartbeat"
	_ "github.com/osapi-io/osapi/internal/reconcilers/pendingconfirm"
	_ "github.com/osapi-io/osapi/internal/reconcilers/renewrequests"
	_ "github.com/osapi-io/osapi/internal/reconcilers/revocation"
	_ "github.com/osapi-io/osapi/internal/reconcilers/rotaterequests"
	_ "github.com/osapi-io/osapi/internal/reconcilers/stalemachine"
)
