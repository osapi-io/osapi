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

// Package all registers every behavior. Importing it is how the controller,
// the agent and the CLI see them; adding a behavior is one line here.
package all

import (
	// Each import registers its behavior.
	_ "github.com/osapi-io/osapi/internal/behaviors/certificate"
	_ "github.com/osapi-io/osapi/internal/behaviors/command"
	_ "github.com/osapi-io/osapi/internal/behaviors/container/docker"
	_ "github.com/osapi-io/osapi/internal/behaviors/container/image"
	_ "github.com/osapi-io/osapi/internal/behaviors/directory"
	_ "github.com/osapi-io/osapi/internal/behaviors/disk"
	_ "github.com/osapi-io/osapi/internal/behaviors/file"
	_ "github.com/osapi-io/osapi/internal/behaviors/group"
	_ "github.com/osapi-io/osapi/internal/behaviors/hostname"
	_ "github.com/osapi-io/osapi/internal/behaviors/install"
	_ "github.com/osapi-io/osapi/internal/behaviors/load"
	_ "github.com/osapi-io/osapi/internal/behaviors/log/entry"
	_ "github.com/osapi-io/osapi/internal/behaviors/log/source"
	_ "github.com/osapi-io/osapi/internal/behaviors/memory"
	_ "github.com/osapi-io/osapi/internal/behaviors/network/connectivity"
	_ "github.com/osapi-io/osapi/internal/behaviors/network/dns"
	_ "github.com/osapi-io/osapi/internal/behaviors/network/iface"
	_ "github.com/osapi-io/osapi/internal/behaviors/network/route"
	_ "github.com/osapi-io/osapi/internal/behaviors/ntp"
	_ "github.com/osapi-io/osapi/internal/behaviors/os"
	_ "github.com/osapi-io/osapi/internal/behaviors/packages"
	_ "github.com/osapi-io/osapi/internal/behaviors/password"
	_ "github.com/osapi-io/osapi/internal/behaviors/pending"
	_ "github.com/osapi-io/osapi/internal/behaviors/power"
	_ "github.com/osapi-io/osapi/internal/behaviors/process"
	_ "github.com/osapi-io/osapi/internal/behaviors/schedule"
	_ "github.com/osapi-io/osapi/internal/behaviors/service"
	_ "github.com/osapi-io/osapi/internal/behaviors/sshkey"
	_ "github.com/osapi-io/osapi/internal/behaviors/status"
	_ "github.com/osapi-io/osapi/internal/behaviors/sysctl"
	_ "github.com/osapi-io/osapi/internal/behaviors/timezone"
	_ "github.com/osapi-io/osapi/internal/behaviors/updatepackages"
	_ "github.com/osapi-io/osapi/internal/behaviors/uptime"
	_ "github.com/osapi-io/osapi/internal/behaviors/user"
	_ "github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	_ "github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/netconfig"
	_ "github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/object"
)
