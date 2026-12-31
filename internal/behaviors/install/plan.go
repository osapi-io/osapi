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

package install

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/directory"
	"github.com/osapi-io/osapi/internal/behaviors/file"
	"github.com/osapi-io/osapi/internal/behaviors/group"
	"github.com/osapi-io/osapi/internal/behaviors/service"
	"github.com/osapi-io/osapi/internal/behaviors/sysctl"
	"github.com/osapi-io/osapi/internal/behaviors/user"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/natsauth"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/internal/secret"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
)

// executable is the path of the binary that runs, which the plan reads:
// the broker runs the step from the binary of the agent, and osapi install
// from itself. A test replaces it.
var executable = os.Executable

// Plan reads each item of the install of in with the binary that runs, and
// reports each step that the install would change. It takes the steps of
// Install, in its order, and changes nothing.
func (l *linux) Plan(
	ctx context.Context,
	in GetInput,
) (Result, error) {
	r := &run{
		l: l, result: Result{Steps: []Step{}}, changed: map[string]bool{},
		limits: map[Part]limitSet{},
	}
	bin, err := executable()
	if err != nil {
		return r.result, fmt.Errorf("find the binary that runs: %w", err)
	}
	sum, err := l.binarySum(bin)
	if err != nil {
		return r.result, err
	}
	sums := l.sums()
	for _, c := range []Part{NATS, Controller, Agent} {
		if !has(in.Components, c) {
			continue
		}
		var err error
		switch c {
		case NATS:
			if err = r.planNATS(ctx, in, bin); err == nil {
				r.planRestart(in, NATS, sums[NATS] != sum)
				r.changed[signedAgain] = r.signsAgain()
			}
		case Controller:
			err = r.planController(ctx, in, bin)
		case Agent:
			err = r.planAgent(ctx, in, bin)
		}
		if err != nil {
			return r.result, err
		}
	}
	for _, c := range []Part{Controller, Agent} {
		r.planRestart(in, c, sums[c] != sum)
	}
	err = r.planFile(ctx, fileItem{
		path: BinarySum, body: sumsBody(sums, in.Components, sum), mode: "0644",
		owner: superuser, group: superuser,
	})

	return r.result, err
}

// planRestart is the plan of the restart of the service of c, as restart
// takes it.
func (r *run) planRestart(
	in GetInput,
	c Part,
	newBinary bool,
) {
	if has(in.Components, c) && r.restarts(unitOf[c], in.Restart || newBinary) {
		r.step(service.Name, methodRestart, unitOf[c], true)
	}
}

// signedAgain is the key of run.changed for the credentials of NATS, which
// NATS signs again when the install starts it.
const signedAgain = "nats-auth"

// resigned are the files of credentials that a new signature changes: the
// others are keys, which stay.
var resigned = []string{controllerCreds, systemCreds, accountJWT}

// signsAgain is whether the install starts NATS, and NATS then signs its
// credentials again, as the binary that runs gives a role other permissions.
func (r *run) signsAgain() bool {
	if !r.changed["started:"+natsUnit] && !slices.Contains(r.result.Steps, Step{
		Behavior: service.Name, Method: methodRestart, Item: natsUnit, Changed: true,
	}) {
		return false
	}
	//nolint:errcheck // NATS with no config gets a new one, which has the defaults
	data, _ := r.l.fs.ReadFile(NATSConfig)
	c, err := config.Decode(data)

	return err == nil && makesOperator(c) &&
		!natsauth.Current(r.l.fs, natsAuth, c.NATS.Server.Namespace, c.NATS)
}

// unitOf is the service of each component.
var unitOf = map[Part]string{NATS: natsUnit, Controller: controllerUnit, Agent: agentUnit}

// planNATS is the plan of NATS, whose unit runs bin.
func (r *run) planNATS(
	ctx context.Context,
	in GetInput,
	bin string,
) error {
	if err := r.planAccounts(ctx, initsys.NATSUser, Admin); err != nil {
		return err
	}
	if err := r.planDirs(ctx, natsDirs()); err != nil {
		return err
	}

	cfg := withKeys(r.l, natsConfig(natsURL(in.URL, nil), tracing{}),
		CredentialKeys(NATS, in.Credentials, true))
	ls, err := r.limitsOf(ctx, NATS, cfg)
	if err != nil {
		return err
	}

	return r.planService(ctx, natsUnit, cfg, natsUnits(bin, ls.lines), ls)
}

// planController is the plan of the controller, whose unit runs bin, with
// the copy of the credentials of NATS when NATS made them.
func (r *run) planController(
	ctx context.Context,
	in GetInput,
	bin string,
) error {
	// The signer holds the keys of the controller, as a user of its own.
	if err := r.planAccounts(ctx, initsys.ControllerUser, Admin, initsys.SignerUser); err != nil {
		return err
	}
	if err := r.planDirs(ctx, controllerDirs()); err != nil {
		return err
	}
	if err := r.planCredentials(ctx, in.NATSAuth); err != nil {
		return err
	}
	_, statErr := r.l.fs.Stat(natsTLS)
	// The TLS keys of the config, as the update writes them.
	keys := CredentialKeys(Controller, in.Credentials, has(in.Components, NATS))
	cfg := withKeys(r.l, controllerConfig(false, in.URL, nil, tracing{}), keys)
	if u := natsURL(in.URL, nil); keys["nats.server.tls.cert_file"] != "" && u != "" {
		cfg = withKeys(r.l, cfg, map[string][]any{"controller.nats.urls": {u}})
	}
	ls, err := r.limitsOf(ctx, Controller, cfg)
	if err != nil {
		return err
	}
	if err := r.planService(ctx, controllerUnit, cfg,
		controllerUnits(bin, statErr == nil, ls.lines), ls); err != nil {
		return err
	}
	r.changed[controllerUnit] = r.changed[controllerUnit] || r.newAuth()

	return r.planControllerKey(ctx)
}

// planControllerKey is the plan of the copy of the public key of the
// controller for NATS. A controller that did not make its key yet has none
// to plan: Install copies it after the controller starts.
func (r *run) planControllerKey(
	ctx context.Context,
) error {
	if _, err := r.l.fs.Stat(NATSKeyDir); err != nil {
		return nil
	}
	if _, err := r.l.fs.Stat(filepath.Join(SignerDir, controllerPub)); err != nil {
		return nil
	}
	data, err := readFile(ctx, SignerDir, controllerPub)
	if err != nil {
		return err
	}
	u := initsys.NATSUser

	return r.planFile(ctx, fileItem{
		path: filepath.Join(NATSKeyDir, controllerPub), body: data,
		mode: "0644", owner: u, group: u,
	})
}

// planCredentials is the plan of the copy of the credentials of NATS, or of
// the files of auth, those of a NATS on another host. A NATS that did not make
// them yet has none to plan: Install copies them after NATS starts.
func (r *run) planCredentials(
	ctx context.Context,
	auth secret.Value,
) error {
	if !auth.IsZero() {
		files, err := remoteFiles(auth.Reveal())
		if err != nil {
			return err
		}
		for _, f := range remoteItems(files) {
			if err := r.planFile(ctx, f); err != nil {
				return err
			}
		}

		return nil
	}
	if _, err := r.l.fs.Stat(filepath.Join(natsAuth, controllerCreds)); err != nil {
		return nil
	}
	u := initsys.ControllerUser
	for _, name := range credentials {
		if r.changed[signedAgain] && slices.Contains(resigned, name) {
			r.step(file.Behavior.Name(), methodUpdate, filepath.Join(controllerAuth, name), true)

			continue
		}
		data, err := readFile(ctx, natsAuth, name)
		if err != nil {
			return err
		}
		if err := r.planFile(ctx, fileItem{
			path: filepath.Join(controllerAuth, name), body: data,
			mode: "0640", owner: u, group: Admin,
		}); err != nil {
			return err
		}
	}

	return nil
}

// planAgent is the plan of the agent: its accounts and directories, the
// enabled list of the broker, the range of ping, and its service, whose
// unit runs bin.
func (r *run) planAgent(
	ctx context.Context,
	in GetInput,
	bin string,
) error {
	if err := r.planAccounts(ctx, initsys.AgentUser, Admin); err != nil {
		return err
	}
	if err := r.planDirs(ctx, agentDirs()); err != nil {
		return err
	}
	names, err := r.planEnabled(ctx, in.Privileged)
	if err != nil {
		return err
	}
	if err := r.planPing(ctx); err != nil {
		return err
	}

	runtime, err := brokerRuntime(r.l.agentConfigOf("", nil, tracing{}).body)
	if err != nil {
		return err
	}

	// GetInput has no labels: a query of a GET holds no map. Thus the plan
	// shows a config of the agent that the host has as it is.
	cfg := agentConfig("", nil, tracing{})
	ls, err := r.limitsOf(ctx, Agent, cfg)
	if err != nil {
		return err
	}

	return r.planService(ctx, agentUnit, cfg,
		agentUnits(bin, internalbehavior.GroupsOf(names), runtime, ls.lines), ls)
}

// planEnabled is the plan of the enabled list of the broker, as enabled
// writes it, and the list that the agent gets.
func (r *run) planEnabled(
	ctx context.Context,
	names []string,
) ([]string, error) {
	if len(names) == 0 {
		data, err := r.l.fs.ReadFile(privileged.EnabledPath)
		if err == nil {
			r.step(file.Behavior.Name(), methodUpdate, privileged.EnabledPath, false)

			return privileged.ParseEnabled(data), nil
		}
	}

	return names, r.planFile(ctx, enabledList(names))
}

// planPing is the plan of the range of ping.
func (r *run) planPing(
	ctx context.Context,
) error {
	// With no group of the agent yet, the range is new too.
	if slices.Contains(r.result.Steps, Step{
		Behavior: group.Name, Method: methodCreate, Item: initsys.AgentUser, Changed: true,
	}) {
		r.step(sysctl.Name, methodCreate, pingRange, true)

		return r.planPolicy(ctx)
	}
	value, err := r.pingRange(ctx)
	if err != nil {
		return err
	}
	r.step(sysctl.Name, methodCreate, pingRange, value != "")

	return r.planPolicy(ctx)
}

// planPolicy is the plan of the SELinux module and the AppArmor profile.
func (r *run) planPolicy(
	ctx context.Context,
) error {
	if err := r.planSELinux(ctx); err != nil {
		return err
	}

	return r.planAppArmor(ctx)
}

// planAccounts is the plan of the accounts of a component: each is a user
// with its group, such as the user of the component, but Admin, which is a
// group. It reads the lists, which answer an account that the host does not have,
// where a get of it fails and leaves a failed call in the chain of the job.
func (r *run) planAccounts(
	ctx context.Context,
	accounts ...string,
) error {
	groups, err := behavior.Call(ctx, group.Behavior, group.List, r.l.groups, group.ListInput{})
	if err != nil {
		return err
	}
	users, err := behavior.Call(ctx, user.Behavior, user.List, r.l.users, user.ListInput{})
	if err != nil {
		return err
	}
	for _, a := range accounts {
		r.step(
			group.Name,
			methodCreate,
			a,
			!slices.ContainsFunc(groups, func(g group.Account) bool {
				return g.Name == a
			}),
		)
		if a != Admin {
			r.step(
				user.Name,
				methodCreate,
				a,
				!slices.ContainsFunc(users, func(u user.Account) bool {
					return u.Name == a
				}),
			)
		}
	}

	return nil
}

// planDirs is the plan of each directory.
func (r *run) planDirs(
	ctx context.Context,
	dirs []dir,
) error {
	for _, d := range dirs {
		e, err := behavior.Call(ctx, directory.Behavior, directory.Get, r.l.dirs,
			directory.GetInput{Path: d.path})
		if err != nil {
			return err
		}
		r.step(directory.Behavior.Name(), methodUpdate, d.path, !e.Exists || e.Mode != d.mode ||
			e.Owner != d.owner || e.Group != d.group)
	}

	return nil
}

// planService is the plan of the config, the slices and the units of a
// component, and of its start, as component takes them: for the agent also
// the rescue at boot and the socket of the broker.
func (r *run) planService(
	ctx context.Context,
	name string,
	cfg fileItem,
	units []unit,
	ls limitSet,
) error {
	if err := r.planFile(ctx, cfg); err != nil {
		return err
	}
	changed := r.last().Changed
	for _, f := range ls.slices {
		if err := r.planFile(ctx, f); err != nil {
			return err
		}
	}
	for _, u := range units {
		data, err := r.l.fs.ReadFile(initsys.SystemdPath("osapi-" + u.name))
		if err != nil {
			r.step(service.Name, methodCreate, u.name, true)
		} else {
			r.step(service.Name, methodUpdate, u.name, !bytes.Equal(data, u.body))
		}
		changed = changed || r.last().Changed
	}
	r.changed[name] = changed
	if name == agentUnit {
		if err := r.planAct(ctx, rescueBootUnit, false); err != nil {
			return err
		}
		if err := r.planAct(ctx, brokerSocket, true); err != nil {
			return err
		}
	}

	return r.planAct(ctx, name, true)
}

// planAct is the plan of the enable of the service name, and with start of
// its start.
func (r *run) planAct(
	ctx context.Context,
	name string,
	start bool,
) error {
	// The list answers a unit that the host does not have, as planAccounts
	// reads the accounts. A unit of the install is osapi's: a socket is
	// name.socket, and the rest are services.
	list, err := behavior.Call(ctx, service.Behavior, service.List, r.l.units,
		service.ListInput{})
	if err != nil {
		return err
	}
	base, kind := name, unitService
	if b, ok := strings.CutSuffix(name, ".socket"); ok {
		base, kind = b, unitSocket
	}
	i := slices.IndexFunc(list, func(s service.Entry) bool {
		return s.Managed && s.Name == base && s.Kind == kind
	})
	r.step(service.Name, methodEnable, name, i < 0 || !list[i].Enabled)
	if start {
		running := i >= 0 && list[i].State != "dead" && list[i].State != "failed"
		r.changed["started:"+name] = !running
		r.step(service.Name, methodStart, name, !running)
	}

	return nil
}

// last is the last step of the run.
func (r *run) last() Step {
	return r.result.Steps[len(r.result.Steps)-1]
}

// planFile is the step of f: a config changes only when the host does not
// have it, and another file when its content differs. A file of the host
// with another owner or mode changes too, as Install sets them.
func (r *run) planFile(
	ctx context.Context,
	f fileItem,
) error {
	info, err := r.l.fs.Lstat(f.path)
	if err != nil {
		r.step(file.Behavior.Name(), methodUpdate, f.path, true)

		return nil
	}
	data, err := r.l.fs.ReadFile(f.path)
	if err != nil || (!f.config && !bytes.Equal(data, f.body)) {
		r.step(file.Behavior.Name(), methodUpdate, f.path, true)

		return nil
	}
	same, err := r.owned(ctx, f, info)
	if err != nil {
		return err
	}
	r.step(file.Behavior.Name(), methodUpdate, f.path, !same)

	return nil
}

// owned is whether the file of f on the host, with info, has its owner,
// its group and its mode.
func (r *run) owned(
	ctx context.Context,
	f fileItem,
	info fs.FileInfo,
) (bool, error) {
	if behavior.OctalMode(info.Mode()) != f.mode {
		return false, nil
	}
	// The lists answer an owner that the host does not have, as
	// planAccounts reads them.
	users, err := behavior.Call(ctx, user.Behavior, user.List, r.l.users, user.ListInput{})
	if err != nil {
		return false, err
	}
	groups, err := behavior.Call(ctx, group.Behavior, group.List, r.l.groups, group.ListInput{})
	if err != nil {
		return false, err
	}
	u := slices.IndexFunc(users, func(u user.Account) bool { return u.Name == f.owner })
	g := slices.IndexFunc(groups, func(g group.Account) bool { return g.Name == f.group })
	if u < 0 || g < 0 {
		return false, nil
	}
	st := r.l.fs.ToSysStat(info)

	return st.Uid() == users[u].UID && st.Gid() == groups[g].GID, nil
}

// Uninstall stops and removes the units of each component of in, and the
// range of ping of the agent. With Purge it also removes the config files
// and the state directories. It keeps the users and the groups: a file
// that a user owns can stay on the host, and a new user with its ID would
// get it. When the agent of the host runs the uninstall of itself, a timer
// does it later.
func (l *linux) Uninstall(
	ctx context.Context,
	in DeleteInput,
) (Result, error) {
	if l.later && has(in.Components, Agent) {
		return l.uninstallLater(ctx, in)
	}
	r := &run{l: l, result: Result{Steps: []Step{}}, changed: map[string]bool{}}
	// The agent first, then the controller, then NATS: the reverse of the
	// install.
	for _, c := range []Part{Agent, Controller, NATS} {
		if !has(in.Components, c) {
			continue
		}
		if err := r.remove(ctx, c, in.Purge); err != nil {
			return r.result, err
		}
	}
	// With each component gone, osapi.slice goes too, also when an earlier
	// uninstall removed the other components.
	if r.lastComponents(in.Components) {
		if err := r.removeFile(ctx, componentSlice.path); err != nil {
			return r.result, err
		}
	}
	// With each component gone, the purge removes the sum of the binary and
	// then the rest of the state, the local state of each file included.
	// The host is then new to osapi.
	if in.Purge && len(in.Components) == len(Part("").Values()) {
		if err := r.removeFile(ctx, BinarySum); err != nil {
			return r.result, err
		}
		if err := r.removeDir(ctx, StateDir); err != nil {
			return r.result, err
		}
	}
	// The module of SELinux goes last: it has the trust domain that the
	// uninstall of the agent runs in, and the kernel refuses each access of
	// a process whose domain the policy no longer has.
	if has(in.Components, Agent) {
		if err := r.unselinux(ctx); err != nil {
			return r.result, err
		}
	}

	return r.result, nil
}

// uninstallUnit is the transient unit that runs an uninstall of the agent
// which the agent asked for. Its log has the steps of the uninstall.
const uninstallUnit = "osapi-uninstall"

// uninstallLater starts a transient timer of systemd that runs the uninstall
// of in after agentDelay, in a unit of its own. The uninstall of the agent
// stops the root broker and the agent, so it cannot run in the step that the
// broker runs: the agent would not get the result. The timer runs the step
// uninstall with the binary that runs, and not later, so it removes the
// components. Its input is a property of the unit, which each user of the
// host can read: it holds no secret. systemd can fire a timer up to a minute
// late, so AccuracySec keeps it to agentDelay.
func (l *linux) uninstallLater(
	ctx context.Context,
	in DeleteInput,
) (Result, error) {
	r := &run{l: l, result: Result{Steps: []Step{}}}
	bin, err := executable()
	if err != nil {
		return r.result, fmt.Errorf("find the binary that runs: %w", err)
	}
	//nolint:errcheck // a list of strings and a bool marshal with no error
	data, _ := json.Marshal(UninstallStepInput{
		Components: names(in.Components), Purge: in.Purge,
	})
	if _, err := l.exec.RunCmd(ctx, "systemd-run", append([]string{
		"--unit=" + uninstallUnit, "--on-active=" + agentDelay,
		"--timer-property=AccuracySec=1s", "--collect",
		"--description=osapi uninstall of the agent after its job",
		"--property=StandardInput=data",
		"--property=StandardInputData=" + base64.StdEncoding.EncodeToString(data),
	}, append(trustUnit(), append([]string{bin},
		behavior.PrivilegedArgs(name, stepUninstall)...)...)...)); err != nil {
		return r.result, fmt.Errorf("uninstall the agent later: %w", err)
	}
	r.step(service.Name, methodDelete, agentUnit, true)

	return r.result, nil
}

// trustUnit are the options of systemd-run that run the unit of the
// uninstall in the trust domain and its profile, as the root broker runs
// the step uninstall.
func trustUnit() []string {
	props := internalbehavior.StepConfinementOf(name, stepUninstall).Unit()
	out := make([]string, 0, len(props))
	for _, p := range props {
		out = append(out, "--property="+p)
	}

	return out
}

// lastComponents reports whether parts are the last components of the
// host: each other component has no unit. A unit that does not stat stays.
func (r *run) lastComponents(
	parts []Part,
) bool {
	for _, c := range Part("").Values() {
		if has(parts, c) {
			continue
		}
		if _, err := r.l.fs.Stat(initsys.SystemdPath(Service(c))); !errors.Is(err, fs.ErrNotExist) {
			return false
		}
	}

	return true
}

// remove takes a component away.
func (r *run) remove(
	ctx context.Context,
	c Part,
	purge bool,
) error {
	var units []unit
	var files, states []string
	switch c {
	case NATS:
		units, files, states = natsUnits("", nil), []string{NATSConfig}, []string{NATSStoreDir}
	case Controller:
		units, files = controllerUnits("", false, nil), []string{ControllerConfig}
		states = []string{ControllerDir, SignerDir}
	case Agent:
		units = agentUnits("", nil, "", nil)
		files = []string{AgentConfig, privileged.EnabledPath}
		states = []string{
			AgentDir, filepath.Dir(rescue.RescueDir), filepath.Dir(privileged.EnabledPath),
		}
	}
	// The service first: a unit that it needs stays until it stops.
	for i := len(units) - 1; i >= 0; i-- {
		res, err := behavior.Call(ctx, service.Behavior, service.Delete, r.l.units,
			service.DeleteInput{Name: units[i].name})
		if err != nil && !errors.Is(err, behavior.ErrNotFound) {
			return err
		}
		r.step(service.Name, methodDelete, units[i].name, err == nil && res.Changed)
	}
	if c == Agent {
		// The slice of the broker goes with the broker.
		if err := r.removeFile(ctx, workSlice(nil).path); err != nil {
			return err
		}
		if err := r.unping(ctx); err != nil {
			return err
		}
		if err := r.unapparmor(ctx); err != nil {
			return err
		}
	}
	if !purge {
		return nil
	}
	for _, f := range files {
		if err := r.removeFile(ctx, f); err != nil {
			return err
		}
	}
	if c == Controller {
		for _, name := range credentials {
			if err := r.removeFile(ctx, filepath.Join(controllerAuth, name)); err != nil {
				return err
			}
		}
	}
	for _, d := range states {
		if err := r.removeDir(ctx, d); err != nil {
			return err
		}
	}

	return nil
}

// removeDir removes the directory at path and each file in it.
func (r *run) removeDir(
	ctx context.Context,
	path string,
) error {
	res, err := behavior.Call(ctx, directory.Behavior, directory.Delete, r.l.dirs,
		directory.DeleteInput{Path: path, Recursive: true})
	if err != nil {
		return err
	}
	r.step(directory.Behavior.Name(), methodDelete, path, res.Changed)

	return nil
}

// removeFile removes the file at path, which the install wrote.
func (r *run) removeFile(
	ctx context.Context,
	path string,
) error {
	res, err := behavior.Call(ctx, file.Behavior, file.Delete, r.l.files,
		file.DeleteInput{Path: path})
	if err != nil {
		return err
	}
	r.step(file.Behavior.Name(), methodDelete, path, res.Changed)

	return nil
}

// unping removes the range of ping that the install wrote. The sysctl
// behavior removes its file and loads the files of the host again.
func (r *run) unping(
	ctx context.Context,
) error {
	res, err := behavior.Call(ctx, sysctl.Behavior, sysctl.Delete, r.l.sysctls,
		sysctl.DeleteInput{Key: pingRange})
	if err != nil {
		return err
	}
	r.step(sysctl.Name, methodDelete, pingRange, res.Changed)

	return nil
}
