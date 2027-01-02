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

// Package all registers every local group, one blank import each.
package all

import (
	// Each import registers its group.
	_ "github.com/osapi-io/osapi/internal/cli/commands/agentcmd"
	_ "github.com/osapi-io/osapi/internal/cli/commands/agentpolicy"
	_ "github.com/osapi-io/osapi/internal/cli/commands/agentprivileged"
	_ "github.com/osapi-io/osapi/internal/cli/commands/behaviordsl"
	_ "github.com/osapi-io/osapi/internal/cli/commands/chain"
	_ "github.com/osapi-io/osapi/internal/cli/commands/clidocs"
	_ "github.com/osapi-io/osapi/internal/cli/commands/cluster"
	_ "github.com/osapi-io/osapi/internal/cli/commands/commanddsl"
	_ "github.com/osapi-io/osapi/internal/cli/commands/config"
	_ "github.com/osapi-io/osapi/internal/cli/commands/controllercmd"
	_ "github.com/osapi-io/osapi/internal/cli/commands/endpointdsl"
	_ "github.com/osapi-io/osapi/internal/cli/commands/extensioncmd"
	_ "github.com/osapi-io/osapi/internal/cli/commands/installcmd"
	_ "github.com/osapi-io/osapi/internal/cli/commands/join"
	_ "github.com/osapi-io/osapi/internal/cli/commands/migrationdsl"
	_ "github.com/osapi-io/osapi/internal/cli/commands/natsauth"
	_ "github.com/osapi-io/osapi/internal/cli/commands/natsperms"
	_ "github.com/osapi-io/osapi/internal/cli/commands/natsserver"
	_ "github.com/osapi-io/osapi/internal/cli/commands/natssetup"
	_ "github.com/osapi-io/osapi/internal/cli/commands/pkicert"
	_ "github.com/osapi-io/osapi/internal/cli/commands/pkikey"
	_ "github.com/osapi-io/osapi/internal/cli/commands/pkilist"
	_ "github.com/osapi-io/osapi/internal/cli/commands/reconcilerdsl"
	_ "github.com/osapi-io/osapi/internal/cli/commands/role"
	_ "github.com/osapi-io/osapi/internal/cli/commands/sdk"
	_ "github.com/osapi-io/osapi/internal/cli/commands/signercmd"
	_ "github.com/osapi-io/osapi/internal/cli/commands/sinkdsl"
	_ "github.com/osapi-io/osapi/internal/cli/commands/skill"
	_ "github.com/osapi-io/osapi/internal/cli/commands/snapshot"
	_ "github.com/osapi-io/osapi/internal/cli/commands/token"
	_ "github.com/osapi-io/osapi/internal/cli/commands/vaultdsl"
	_ "github.com/osapi-io/osapi/internal/cli/commands/version"
	_ "github.com/osapi-io/osapi/internal/cli/commands/xbuildcmd"
)
