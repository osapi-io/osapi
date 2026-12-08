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

package agentpolicy

// The sample outputs of the examples, which the docs page of each command
// shows as the CLI prints it.
var (
	sampleGet = GetOutput{
		Kind: "selinux",
		Name: "osapi",
		Policy: ";; The SELinux module of osapi, written by osapi from its behaviors.\n" +
			";; Print it with: osapi agent policy get\n\n" +
			";; systemd makes the mount point of each path that a unit of the root\n" +
			";; broker binds into its empty /etc, and mounts on it.\n" +
			"(optional osapi_mount_net_conf_t_file (allow init_t net_conf_t " +
			"(file (create getattr setattr open read mounton))))\n",
	}
	sampleGetAppArmor = GetOutput{
		Kind: "apparmor",
		Name: "osapi-agent",
		Policy: "# The AppArmor profile of the osapi agent, written by osapi from its\n" +
			"# behaviors. Print it with: osapi agent policy get --kind apparmor\n\n" +
			"abi <abi/3.0>,\n\ninclude <tunables/global>\n\n" +
			"profile osapi-agent flags=(complain,attach_disconnected) {\n" +
			"  include <abstractions/base>\n\n" +
			"  /etc/os-release{,/**} r,\n" +
			"}\n",
	}
	sampleStatus = StatusOutput{
		SELinux: "enforcing", Module: "osapi", Loaded: true,
		AppArmor: "absent", Profile: "osapi-agent",
	}
)
