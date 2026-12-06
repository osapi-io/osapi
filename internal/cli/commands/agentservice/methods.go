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

package agentservice

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/rescue"
)

// The files of the service on each platform, and the name of the service.
const (
	launchdLabel = "io.osapi.agent"
	serviceName  = "osapi-agent"
	rescueName   = "osapi-rescue-boot"
)

// enrolledKey is the file in agent.pki.key_dir that a join writes.
const enrolledKey = "enrolled-controller.pub"

// ErrNotRoot is install or uninstall run by a user that is not root.
var ErrNotRoot = errors.New("run this as root: the service and its config are root's")

// ErrPlatform is a platform with no service manager that osapi knows.
var ErrPlatform = errors.New("osapi installs a service on Linux (systemd) and macOS (launchd) only")

// ErrExists is a config file that exists, which install does not replace
// without --force.
var ErrExists = errors.New("the config file exists: --force replaces it")

// Install makes the users and the groups of the agent, writes the config
// with the join string, the directories of its state, on Linux the range of
// ping that holds the group of the agent, the units of the agent and of the
// root broker, and the enabled list, starts the two, and waits for the
// join.
func Install(
	ctx context.Context,
	d Deps,
	in InstallInput,
) (InstallOutput, error) {
	if d.EUID() != 0 {
		return InstallOutput{}, ErrNotRoot
	}
	if !validJoin(in.Join) {
		return InstallOutput{}, errors.New(
			"the join string starts with nats://, tls:// or osapi://",
		)
	}
	for _, n := range in.Privileged {
		if behavior.Lookup(n) == nil {
			return InstallOutput{}, fmt.Errorf("no behavior %s: osapi dsl behavior list "+
				"has the names", n)
		}
	}
	bin, err := d.Binary()
	if err != nil {
		return InstallOutput{}, fmt.Errorf("find this binary: %w", err)
	}
	p, err := platformOf(d.GOOS)
	if err != nil {
		return InstallOutput{}, err
	}
	if _, err := d.FS.Stat(d.ConfigFile); err == nil && !in.Force {
		return InstallOutput{}, fmt.Errorf("%s: %w", d.ConfigFile, ErrExists)
	}
	gid, err := accounts(ctx, d, p)
	if err != nil {
		return InstallOutput{}, err
	}
	keyDir := d.KeyDir
	if p.darwin && keyDir == linuxKeyDir {
		keyDir = darwinKeyDir
	}
	if err := writeFile(d, d.ConfigFile, configYAML(in, keyDir), 0o600); err != nil {
		return InstallOutput{}, err
	}
	if err := d.Run(ctx, "chown", p.user+":"+p.user, d.ConfigFile); err != nil {
		return InstallOutput{}, fmt.Errorf("chown %s: %w", d.ConfigFile, err)
	}
	if err := stateDirs(ctx, d, p, keyDir); err != nil {
		return InstallOutput{}, err
	}
	if !p.darwin {
		if err := pingRange(ctx, d, p); err != nil {
			return InstallOutput{}, err
		}
	}
	if err := writeEnabled(d, in.Privileged); err != nil {
		return InstallOutput{}, err
	}
	enabled, err := readEnabled(d)
	if err != nil {
		return InstallOutput{}, err
	}
	files, start := units(p, bin, d.ConfigFile, gid, behavior.GroupsOf(enabled))
	for _, f := range files {
		if err := writeFile(d, f.path, f.body, 0o644); err != nil {
			return InstallOutput{}, err
		}
	}
	if p.darwin {
		if err := d.Run(ctx, "install", "-d", "-m", "0755", "-o", p.user, "-g", p.user,
			filepath.Dir(darwinLog)); err != nil {
			return InstallOutput{}, fmt.Errorf("make %s: %w", filepath.Dir(darwinLog), err)
		}
	}
	for _, c := range start {
		if err := d.Run(ctx, c[0], c[1:]...); err != nil {
			return InstallOutput{}, fmt.Errorf("%s: %w", strings.Join(c, " "), err)
		}
	}
	out := InstallOutput{Service: files[0].path, ConfigFile: d.ConfigFile, Enabled: enabled}
	out.Joined = d.Wait(ctx, filepath.Join(keyDir, enrolledKey))
	if out.Joined {
		out.Next = "osapi client admission list, on a host with the CLI"
	} else {
		out.Next = "the host has not joined yet: read the log of the service"
	}

	return out, nil
}

// Uninstall stops the service and removes its unit and, on Linux, the
// range of ping that install wrote, and with Purge the config file and
// agent.pki.key_dir.
func Uninstall(
	ctx context.Context,
	d Deps,
	in UninstallInput,
) (UninstallOutput, error) {
	if d.EUID() != 0 {
		return UninstallOutput{}, ErrNotRoot
	}
	p, err := platformOf(d.GOOS)
	if err != nil {
		return UninstallOutput{}, err
	}
	// A service that is not running is not an error: uninstall ends with
	// none, whatever it found.
	for _, c := range stop(p) {
		_ = d.Run(ctx, c[0], c[1:]...)
	}
	out := UninstallOutput{Removed: []string{}}
	var pingErr error
	if !p.darwin {
		removed, err := unpingRange(ctx, d)
		if removed != "" {
			out.Removed = append(out.Removed, removed)
		}
		// The units go also when the range fails: uninstall ends with no
		// service, and returns the error of the range at the end.
		pingErr = err
	}
	unitFiles, _ := units(p, "", "", 0, nil)
	var files []string
	for _, f := range unitFiles {
		files = append(files, f.path)
	}
	if in.Purge {
		files = append(files, d.ConfigFile, d.KeyDir, d.Enabled)
	}
	for _, f := range files {
		if _, err := d.FS.Stat(f); err != nil {
			continue
		}
		if err := d.FS.RemoveAll(f); err != nil {
			return out, errors.Join(pingErr, fmt.Errorf("remove %s: %w", f, err))
		}
		out.Removed = append(out.Removed, f)
	}

	return out, pingErr
}

// stateDirs makes the state directory of the agent and its key directory,
// and the directories of root above and beside them. The state directory
// lets the admin pass through it, and the key directory gives each new file
// the admin group, which the agent is not in. Root owns the directory above
// the state directory, so the agent cannot rename what root keeps there:
// on Linux, the directory of the rescue. Each directory is made through
// descriptors, and a link there is refused. An existing directory gets its
// owner and its mode again.
func stateDirs(
	ctx context.Context,
	d Deps,
	p platform,
	keyDir string,
) error {
	uid, err := idOf(ctx, d, "id", "-u", p.user)
	if err != nil {
		return err
	}
	gid, err := idOf(ctx, d, "id", "-g", p.user)
	if err != nil {
		return err
	}
	admin, err := adminGID(ctx, d, p)
	if err != nil {
		return err
	}
	state := filepath.Dir(keyDir)
	base := filepath.Dir(state)
	if err := d.FS.MkdirAll(filepath.Dir(base), 0o755); err != nil {
		return fmt.Errorf("make %s: %w", filepath.Dir(base), err)
	}
	type dir struct {
		path     string
		mode     uint32
		uid, gid int
	}
	dirs := []dir{
		{base, 0o755, 0, 0},
		{state, 0o711, uid, gid},
		{keyDir, 0o2750, uid, admin},
	}
	if !p.darwin {
		// The agent reads what the rescue did, so it may pass through.
		dirs = append(dirs, dir{filepath.Dir(rescue.RescueDir), 0o711, 0, 0})
	}
	for _, dir := range dirs {
		if err := d.MakeDir(ctx, dir.path, dir.mode, dir.uid, dir.gid); err != nil {
			return err
		}
	}

	return nil
}

// idOf is the number that the command prints, such as id -u osapi.
func idOf(
	ctx context.Context,
	d Deps,
	name string,
	args ...string,
) (int, error) {
	c := strings.Join(append([]string{name}, args...), " ")
	out, err := d.Output(ctx, name, args...)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", c, err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return 0, fmt.Errorf("%s printed %q, not a number", c, strings.TrimSpace(out))
	}

	return n, nil
}

// adminGID is the GID of the group of the admin.
func adminGID(
	ctx context.Context,
	d Deps,
	p platform,
) (int, error) {
	if p.darwin {
		return darwinGroup(ctx, d, p.admin)
	}
	out, err := d.Output(ctx, "getent", "group", p.admin)
	if err != nil {
		return 0, fmt.Errorf("getent group %s: %w", p.admin, err)
	}
	fields := strings.Split(strings.TrimSpace(out), ":")
	if len(fields) < 3 {
		return 0, fmt.Errorf("getent group %s printed %q", p.admin, strings.TrimSpace(out))
	}
	gid, err := strconv.Atoi(fields[2])
	if err != nil {
		return 0, fmt.Errorf("getent group %s printed %q", p.admin, strings.TrimSpace(out))
	}

	return gid, nil
}

// validJoin is whether s has the scheme of a join string.
func validJoin(
	s string,
) bool {
	for _, p := range []string{"nats://", "tls://", "osapi://"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}

	return false
}

// configYAML is the config of a host that joins: the join string, the key
// directory, and the labels of the host.
func configYAML(
	in InstallInput,
	keyDir string,
) []byte {
	agent := map[string]any{"join": in.Join, "pki": map[string]any{"key_dir": keyDir}}
	if len(in.Labels) > 0 {
		agent["labels"] = in.Labels
	}
	// Maps of strings marshal with no error.
	out, _ := yaml.Marshal(map[string]any{"agent": agent})

	return append([]byte("# Written by osapi agent service install. The join string is\n"+
		"# used one time: after the join the agent reads agent.pki.key_dir.\n"), out...)
}

// The key directory of the agent: the default of the config, under the
// state directory of its unit on Linux, and the directory of the agent on
// macOS, which install writes in the config there.
const (
	linuxKeyDir  = "/var/lib/osapi/agent/pki"
	darwinKeyDir = "/Library/Application Support/osapi/agent/pki"
	darwinLog    = "/var/log/osapi/agent.log"
)

// platform is what install writes on one platform: the user of the agent
// and the group of the admin.
type platform struct {
	darwin bool
	user   string
	admin  string
}

// File is a file that Install writes, with its body.
type File struct {
	Path string
	Body []byte
}

// RescueFiles are the units of the rescue on Linux, which Install writes and
// a test of a host writes the same way:
//
//   - the boot unit rolls back each pending change, because the controller
//     cannot confirm a change from before a reboot;
//   - the rescue template, whose instance for a job waits for the rescue
//     time and rolls the change back. Its command is in a file of root, so
//     the broker call of the agent names only the unit. The unit tells
//     systemd that it is ready after it loaded the job, so a start that
//     returns is a rescue that waits, and it runs again when it ends with an
//     error;
//   - the check template, whose instance runs as root in the same way, and
//     whose start returns the exit status of the check.
func RescueFiles(
	bin string,
	configFile string,
) []File {
	return []File{
		{
			Path: initsys.SystemdPath(rescueName),
			Body: initsys.SystemdOneshot(rescueService(bin, configFile), serviceName),
		},
		{
			Path: initsys.SystemdPath(rescue.TemplateUnit),
			Body: initsys.SystemdInstance(
				rescueUnit(bin, configFile), "--job", "Type=notify", "Restart=on-failure"),
		},
		{
			Path: initsys.SystemdPath(rescue.CheckTemplate),
			Body: initsys.SystemdInstance(
				checkUnit(bin, configFile), "--job", "Type=oneshot"),
		},
	}
}

// rescueService is the boot step that rolls back each pending change.
func rescueService(
	bin string,
	configFile string,
) initsys.Service {
	return initsys.Service{
		Name: rescueName, Description: "osapi rescue of the pending changes at boot",
		Args:   []string{bin, "-f", configFile, "agent", "rescue", "--all"},
		Header: []string{"Written by osapi agent service install."},
	}
}

// rescueUnit is the rescue of one pending change: it waits for the rescue
// time of the job that the instance names, then rolls the change back.
func rescueUnit(
	bin string,
	configFile string,
) initsys.Service {
	return initsys.Service{
		Name: rescue.TemplateUnit, Description: "osapi rescue of job",
		Args:   []string{bin, "-f", configFile, "agent", "rescue", "--wait"},
		Header: []string{"Written by osapi agent service install."},
	}
}

// checkUnit is the check of a new config for the job that the instance names.
func checkUnit(
	bin string,
	configFile string,
) initsys.Service {
	return initsys.Service{
		Name: rescue.CheckTemplate, Description: "osapi check of the config of job",
		Args:   []string{bin, "-f", configFile, "agent", "rescue", "--check"},
		Header: []string{"Written by osapi agent service install."},
	}
}

// platformOf is the platform of goos.
func platformOf(
	goos string,
) (platform, error) {
	switch goos {
	case "linux":
		return platform{user: "osapi", admin: "osapi-admin"}, nil
	case "darwin":
		return platform{darwin: true, user: "_osapi", admin: "_osapi-admin"}, nil
	}

	return platform{}, fmt.Errorf("%s: %w", goos, ErrPlatform)
}

// file is one file of the service.
type file struct {
	path string
	body []byte
}

// header is the comment at the top of each file that install writes.
var header = []string{"Written by osapi agent service install."}

// units are the files of the agent and of the root broker on p, the agent
// first, and the commands that start them. gid is the group of the agent
// on macOS, which may connect to the socket of the broker; groups are the
// groups of the enabled behaviors.
func units(
	p platform,
	bin string,
	configFile string,
	gid int,
	groups []string,
) ([]file, [][]string) {
	agent := initsys.Service{
		Name: serviceName, Label: launchdLabel, Description: "osapi agent",
		Args:   []string{bin, "-f", configFile, "agent", "start"},
		Header: header,
	}
	if p.darwin {
		agent.Log, agent.User, agent.Group = darwinLog, p.user, p.user
		socket := privileged.Socket(behavior.PlatformDarwin)

		return []file{
			{initsys.LaunchdPath(launchdLabel), initsys.LaunchdPlist(agent)},
			{
				initsys.LaunchdPath(initsys.BrokerLabel),
				initsys.BrokerPlist(bin, socket, gid, header),
			},
		}, append(initsys.LaunchdLoad(initsys.BrokerLabel),
			initsys.LaunchdLoad(launchdLabel)...)
	}
	agent.Sandbox = initsys.AgentSandbox(groups)
	// The agent gets root only through the broker: start its socket first.
	agent.Needs = []string{initsys.BrokerSocketName}

	files := []file{
		{initsys.SystemdPath(serviceName), initsys.SystemdUnit(agent)},
		{
			filepath.Join(initsys.SystemdDir, initsys.BrokerSocketName),
			initsys.BrokerSocket(privileged.Socket(behavior.PlatformLinux), header),
		},
		{
			filepath.Join(initsys.SystemdDir, initsys.BrokerServiceName),
			initsys.BrokerService(bin, header),
		},
	}
	for _, f := range RescueFiles(bin, configFile) {
		files = append(files, file{f.Path, f.Body})
	}

	return files, [][]string{
		initsys.SystemdReload(),
		{"systemctl", "enable", "--now", initsys.BrokerSocketName},
		{"systemctl", "enable", rescueName},
		{"systemctl", "enable", "--now", serviceName},
	}
}

// stop is the commands that stop and disable the agent and the broker.
func stop(
	p platform,
) [][]string {
	if p.darwin {
		return append(initsys.LaunchdUnload(launchdLabel),
			initsys.LaunchdUnload(initsys.BrokerLabel)...)
	}

	return [][]string{
		{"systemctl", "disable", "--now", serviceName},
		{"systemctl", "disable", rescueName},
		{"systemctl", "disable", "--now", initsys.BrokerSocketName},
		initsys.SystemdReload(),
	}
}

// writeEnabled writes the enabled list: names, when the install names
// any, else an empty list when there is none. The directory and the file
// are root's, and only root writes them.
func writeEnabled(
	d Deps,
	names []string,
) error {
	if _, err := d.FS.Stat(d.Enabled); err == nil && len(names) == 0 {
		return nil
	}

	return writeFile(d, d.Enabled, privileged.FormatEnabled(names), 0o644)
}

// readEnabled is the enabled list.
func readEnabled(
	d Deps,
) ([]string, error) {
	data, err := d.FS.ReadFile(d.Enabled)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", d.Enabled, err)
	}
	names := privileged.ParseEnabled(data)
	if names == nil {
		names = []string{}
	}

	return names, nil
}

// ApplyGroups writes the agent's unit again with groups, and restarts the
// agent, when the unit is there and its groups changed. It reports whether
// they changed. macOS gives a daemon the groups of its user, so it changes
// nothing there.
func ApplyGroups(
	ctx context.Context,
	d Deps,
	groups []string,
) (bool, error) {
	p, err := platformOf(d.GOOS)
	if err != nil || p.darwin {
		return false, err
	}
	bin, err := d.Binary()
	if err != nil {
		return false, fmt.Errorf("find this binary: %w", err)
	}
	files, _ := units(p, bin, d.ConfigFile, 0, groups)
	old, err := d.FS.ReadFile(files[0].path)
	if err != nil || bytes.Equal(old, files[0].body) {
		return false, nil
	}
	if err := writeFile(d, files[0].path, files[0].body, 0o644); err != nil {
		return false, err
	}
	for _, c := range [][]string{initsys.SystemdReload(), {"systemctl", "restart", serviceName}} {
		if err := d.Run(ctx, c[0], c[1:]...); err != nil {
			return false, fmt.Errorf("%s: %w", strings.Join(c, " "), err)
		}
	}

	return true, nil
}

// writeFile writes data to file with perm, and makes its directory.
func writeFile(
	d Deps,
	file string,
	data []byte,
	perm os.FileMode,
) error {
	if err := d.FS.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return fmt.Errorf("make the directory of %s: %w", file, err)
	}
	if err := d.FS.WriteFile(file, data, perm); err != nil {
		return fmt.Errorf("write %s: %w", file, err)
	}

	return nil
}
