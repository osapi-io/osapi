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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/avfs/avfs"
	"github.com/spf13/viper"
	"gopkg.in/yaml.v3"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behavior/host"
	"github.com/osapi-io/osapi/internal/behaviors/directory"
	"github.com/osapi-io/osapi/internal/behaviors/file"
	"github.com/osapi-io/osapi/internal/behaviors/group"
	"github.com/osapi-io/osapi/internal/behaviors/service"
	"github.com/osapi-io/osapi/internal/behaviors/sysctl"
	"github.com/osapi-io/osapi/internal/behaviors/user"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/safefile"
	"github.com/osapi-io/osapi/internal/secret"
)

// pingRange is the parameter that names the groups that may open an ICMP
// datagram socket: the agent sends its pings on one, with no capability.
const pingRange = "net.ipv4.ping_group_range"

// nologin is the shell of the user of each component.
const nologin = "/usr/sbin/nologin"

// ErrJoinHasConfig is a join string for a host that has the config of the
// agent. The config is the file of the admin after the install wrote it.
var ErrJoinHasConfig = errors.New("the host has the config of the agent, so the install " +
	"does not write the join string: remove the config, or run osapi uninstall --purge first")

// ErrNoJoin is an install of the agent with no join string and no config.
var ErrNoJoin = errors.New("the agent has no config: give its join string")

// ErrJoinNotNATS is a join string that is not a NATS join string (nats://
// or tls://) for an agent with no config. An osapi:// join gives the agent
// no NATS settings, and the agent cannot read the certificate and the
// credentials of the NATS server of this host, so it cannot connect, and the
// next install refuses its config with ErrConfigNoJoin.
var ErrJoinNotNATS = errors.New("the join string is not a NATS join string (nats:// or " +
	"tls://), and an osapi:// join gives the agent no NATS settings: give a NATS join string " +
	"of osapi controller join token create")

// ErrConfigNoJoin is a config of the agent on the host with no NATS join
// string (nats:// or tls://) and no NATS of its own. An osapi:// join gives
// the agent no NATS settings. Such an agent reads the certificate and the
// credentials of the NATS server of this host, which only NATS and the
// controller can read, so it cannot connect.
var ErrConfigNoJoin = errors.New("the config of the agent has no NATS join string (nats:// or " +
	"tls://), and an osapi:// join gives no NATS settings: the agent cannot read the " +
	"certificate and the credentials of the NATS server of this host: set agent.join to a " +
	"NATS join string of osapi controller join token create, or give the agent a ca_file " +
	"or a fingerprint, and an auth of its own that it can read")

// ErrNATSNotReady is a NATS server that did not make its files in time.
var ErrNATSNotReady = errors.New("NATS did not make its certificate and its credentials: " +
	"read the log of osapi-nats")

// ErrConfig is a config of a component, from the keys of the Cluster spec,
// that the rules of a key of the spec or the check of the config refuse.
// The host keeps the file that it has. It is an input that the host
// refuses: a 400 of the API, and an ended key of the reconciler.
var ErrConfig = fmt.Errorf("%w: a config from the Cluster spec breaks a rule",
	behavior.ErrInvalid)

// ErrControllerNotReady is a controller that did not make its key in time.
var ErrControllerNotReady = errors.New("the controller did not make its key: " +
	"read the log of osapi-controller")

// waitFor is how long the install waits for NATS, and for the controller,
// to make its files at its first start.
var waitFor = time.Minute

// readFile reads the file name in dir, which a different user can write,
// with no link-following.
var readFile = safefile.ReadFile

// linux installs osapi with the behaviors that it requires, in this
// process, as root: in the privileged step of a method, or in osapi install.
type linux struct {
	groups  group.Provider
	users   user.Provider
	dirs    directory.Provider
	files   file.Provider
	units   service.Provider
	sysctls sysctl.Provider
	exec    host.Exec
	fs      avfs.VFS
	now     func() time.Time
	// buildInfo reads the build info of the binary of an upgrade.
	buildInfo func(r io.ReaderAt) (*debug.BuildInfo, error)
	// later is true when the agent of the host runs the install or the
	// uninstall: the agent restarts, or goes away, after agentDelay, not at
	// once.
	later bool
}

// chainOf is the chain of the install on h, whose required providers h
// has: each step runs in this process.
func chainOf(
	h host.Host,
) *linux {
	return &linux{
		groups:  host.Require[group.Provider](h, group.Behavior),
		users:   host.Require[user.Provider](h, user.Behavior),
		dirs:    host.Require[directory.Provider](h, directory.Behavior),
		files:   host.Require[file.Provider](h, file.Behavior),
		units:   host.Require[service.Provider](h, service.Behavior),
		sysctls: host.Require[sysctl.Provider](h, sysctl.Behavior),
		exec:    h.Exec,
		fs:      h.FS,
		now:     h.Time,

		buildInfo: h.ReadBuildInfo,
	}
}

// run is one install: the steps that it took, and the services that changed.
type run struct {
	l       *linux
	result  Result
	changed map[string]bool
	// configs is the content of each config that the run wrote or kept,
	// by its path.
	configs map[string][]byte
}

// The methods of the behaviors that a step of the install names, as each
// behavior names them.
const (
	methodCreate  = "create"
	methodUpdate  = "update"
	methodDelete  = "delete"
	methodRestart = "restart"
	methodEnable  = "enable"
	methodStart   = "start"
)

// step records a step, and whether it changed the host.
func (r *run) step(
	b string,
	method string,
	item string,
	changed bool,
) bool {
	r.result.Steps = append(r.result.Steps, Step{
		Behavior: b, Method: method, Item: item,
		Changed: changed,
	})
	if changed {
		r.result.Changed = true
	}

	return changed
}

// Install makes each component of in, in order, and starts it.
func (l *linux) Install(
	ctx context.Context,
	in UpdateInput,
) (Result, error) {
	r := &run{
		l: l, result: Result{Steps: []Step{}}, changed: map[string]bool{},
		configs: map[string][]byte{},
	}
	if has(in.Components, Agent) {
		if err := l.checkJoin(in); err != nil {
			return r.result, err
		}
	}
	if in.SHA256 != "" {
		if err := r.upgrade(ctx, in); err != nil {
			return r.result, err
		}
	}
	sum, err := l.binarySum(in.Binary)
	if err != nil {
		return r.result, err
	}
	// The binary of a component is new when its sum from the last install
	// differs. Each component has its own sum, as osapi install installs
	// NATS and the controller in one call and the agent in a second. The
	// run writes the sums only at its end, so a run that failed before it
	// still restarts each component the next time.
	sums := l.sums()
	newBinary := map[Part]bool{}
	for _, c := range in.Components {
		newBinary[c] = sums[c] != sum
	}
	for _, c := range []Part{NATS, Controller, Agent} {
		if !has(in.Components, c) {
			continue
		}
		var err error
		switch c {
		case NATS:
			err = r.nats(ctx, in)
		case Controller:
			err = r.controller(ctx, in)
		case Agent:
			err = r.agent(ctx, in)
		}
		if err != nil {
			return r.result, err
		}
	}
	for _, name := range r.restarts(in, newBinary) {
		changed := true
		if name == agentUnit && l.later {
			err = l.restartLater(ctx)
		} else {
			var res service.Result
			res, err = behavior.Call(ctx, service.Behavior, service.Restart, l.units,
				service.RestartInput{Name: name})
			changed = err == nil && res.Changed
		}
		if err != nil {
			return r.result, err
		}
		r.step(service.Name, methodRestart, name, changed)
		r.result.Restarted = append(r.result.Restarted, "osapi-"+name)
	}
	if _, err := r.file(ctx, fileItem{
		path: BinarySum, body: sumsBody(sums, in.Components, sum), mode: "0644",
		owner: superuser, group: superuser,
	}); err != nil {
		return r.result, err
	}

	return r.result, nil
}

// restarts are the services to start again: each whose unit or config
// changed and that was running before, or each with a new binary or with
// Restart.
func (r *run) restarts(
	in UpdateInput,
	newBinary map[Part]bool,
) []string {
	var out []string
	for _, c := range []Part{NATS, Controller, Agent} {
		name := map[Part]string{
			NATS: natsUnit, Controller: controllerUnit,
			Agent: agentUnit,
		}[c]
		if !has(in.Components, c) || r.changed["started:"+name] {
			continue
		}
		if in.Restart || newBinary[c] || r.changed[name] {
			out = append(out, name)
		}
	}

	return out
}

// checkJoin refuses a join string for a host that has the config of the
// agent, an agent with neither, a join string that is not a NATS join
// string (nats:// or tls://) for an agent with no config, and a config
// with no NATS join string that would read the files of the NATS server of
// this host.
func (l *linux) checkJoin(
	in UpdateInput,
) error {
	data, err := l.fs.ReadFile(AgentConfig)
	switch {
	case err == nil && !in.Join.IsZero():
		return fmt.Errorf("%s: %w", AgentConfig, ErrJoinHasConfig)
	case errors.Is(err, fs.ErrNotExist) && in.Join.IsZero():
		return ErrNoJoin
	case errors.Is(err, fs.ErrNotExist) && !config.IsNATSJoin(in.Join.Reveal()):
		return ErrJoinNotNATS
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("read %s: %w", AgentConfig, err)
	case err == nil:
		return checkTrust(data)
	}

	return nil
}

// checkTrust refuses data, the config of the agent, when TrustLocal gives
// the agent a file of the NATS server of this host: nats.crt as its
// ca_file, or agent.creds as its credentials. TrustLocal does that for an
// agent with no NATS join string (nats:// or tls://) and no NATS of its
// own. An osapi:// join gives the agent no NATS settings, so TrustLocal
// does it for that agent too. The agent reads only its own file, so data
// is read over the default of each key.
func checkTrust(
	data []byte,
) error {
	v := viper.New()
	v.SetConfigType("yaml")
	for _, k := range config.Keys() {
		if k.Default != nil {
			v.SetDefault(k.Name, k.Default)
		}
	}
	var c config.Config
	err := v.ReadConfig(bytes.NewReader(data))
	if err == nil {
		err = v.Unmarshal(&c)
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", AgentConfig, err)
	}
	if trusted := config.TrustLocal(c).Agent.NATS; trusted.TLS.CAFile != c.Agent.NATS.TLS.CAFile ||
		trusted.Auth != c.Agent.NATS.Auth {
		return fmt.Errorf("%s: %w", AgentConfig, ErrConfigNoJoin)
	}

	return nil
}

// sums are the sums of the binary of each component from the last install,
// from the lines "<component> <sum>" of BinarySum. A host with no install
// has none.
func (l *linux) sums() map[Part]string {
	out := map[Part]string{}
	//nolint:errcheck // with no sums that read, each binary is new, and the install writes them again
	data, _ := l.fs.ReadFile(BinarySum)
	for _, line := range strings.Split(string(data), "\n") {
		if c, sum, ok := strings.Cut(line, " "); ok {
			out[Part(c)] = sum
		}
	}

	return out
}

// sumsBody is the content of BinarySum: the sums of last, with sum for each
// component of components, in the order of the install.
func sumsBody(
	last map[Part]string,
	components []Part,
	sum string,
) []byte {
	var b strings.Builder
	for _, c := range []Part{NATS, Controller, Agent} {
		s := last[c]
		if has(components, c) {
			s = sum
		}
		if s != "" {
			b.WriteString(string(c) + " " + s + "\n")
		}
	}

	return []byte(b.String())
}

// agentDelay is how long the agent has to write the result of its job
// before the install restarts it, or the uninstall removes it.
const agentDelay = "5s"

// restartLater restarts the agent after agentDelay, in a transient timer of
// systemd: a restart at once stops the agent that waits for the result of
// the step.
func (l *linux) restartLater(
	ctx context.Context,
) error {
	if _, err := l.exec.RunCmd(ctx, "systemd-run", []string{
		"--on-active=" + agentDelay, "--collect",
		"--description=osapi restart of the agent after its install",
		"/usr/bin/systemctl", "restart", "osapi-" + agentUnit + ".service",
	}); err != nil {
		return fmt.Errorf("restart the agent later: %w", err)
	}

	return nil
}

// streamer is the guard of a step, which opens a file to read with no
// limit on its size: a binary has more bytes than a step reads.
type streamer interface {
	OpenStream(name string) (avfs.File, error)
}

// readBinary is the content of the binary at path.
func (l *linux) readBinary(
	path string,
) ([]byte, error) {
	var f avfs.File
	var err error
	if s, ok := l.fs.(streamer); ok {
		f, err = s.OpenStream(path)
	} else {
		f, err = l.fs.Open(path)
	}
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(f)
	if err = errors.Join(err, f.Close()); err != nil {
		return nil, err
	}

	return data, nil
}

// binarySum is the SHA-256 of the binary at path.
func (l *linux) binarySum(
	path string,
) (string, error) {
	data, err := l.readBinary(path)
	if err != nil {
		return "", fmt.Errorf("read the binary: %w", err)
	}

	return sumOf(data), nil
}

// sumOf is the SHA-256 of data, in hex.
func sumOf(
	data []byte,
) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

// upgrade copies the binary at Staged to in.Binary when its SHA-256 is
// in.SHA256 and it is osapi for the CPU of this host. It reads the file one
// time and checks and copies the same bytes, so the agent that wrote it cannot
// change it after the check.
func (r *run) upgrade(
	ctx context.Context,
	in UpdateInput,
) error {
	data, err := r.l.readBinary(Staged)
	if err != nil {
		return fmt.Errorf("read the binary of the upgrade: %w", err)
	}
	if got := sumOf(data); got != in.SHA256 {
		return fmt.Errorf("the binary of the upgrade has the SHA-256 %s, not %s", got, in.SHA256)
	}
	if why := BuildOf(r.l.buildInfo, data).Refusal(runtime.GOARCH); why != "" {
		return fmt.Errorf("%w: the binary of the upgrade %s", behavior.ErrInvalid, why)
	}
	cur, err := r.l.binarySum(in.Binary)
	changed := err != nil || cur != in.SHA256
	if changed {
		if err := atomicfile.Write(ctx, r.l.fs, in.Binary, data, 0o755); err != nil {
			return fmt.Errorf("copy the binary of the upgrade: %w", err)
		}
	}
	r.step(file.Behavior.Name, methodUpdate, in.Binary, changed)

	return nil
}

// nats makes the user, the directories, the config and the unit of NATS,
// starts it, and waits for the files that it makes at its first start.
func (r *run) nats(
	ctx context.Context,
	in UpdateInput,
) error {
	if err := r.account(ctx, initsys.NATSUser); err != nil {
		return err
	}
	// The directory of the JetStream key has the admin group.
	if err := r.group(ctx, Admin); err != nil {
		return err
	}
	if err := r.dirs(ctx, natsDirs()); err != nil {
		return err
	}
	cfg, err := r.l.managed(ctx, in, NATS, natsConfig(in.URL, in.tracing()), in.NATSKeys,
		"nats.server.auth")
	if err != nil {
		return err
	}
	if err := r.component(ctx, natsUnit, cfg, natsUnits(in.Binary)); err != nil {
		return err
	}
	files, err := natsFiles(r.configs[NATSConfig])
	if err != nil {
		return err
	}
	if !r.l.wait(ctx, files...) {
		return ErrNATSNotReady
	}

	return nil
}

// natsServer is the part of the config of NATS that tells which files NATS
// makes at its first start.
type natsServer struct {
	NATS struct {
		Server struct {
			Auth struct {
				Type         string `yaml:"type"`
				ResolverFile string `yaml:"resolver_file"`
			} `yaml:"auth"`
			TLS struct {
				Enabled  *bool  `yaml:"enabled"`
				CertFile string `yaml:"cert_file"`
			} `yaml:"tls"`
		} `yaml:"server"`
	} `yaml:"nats"`
}

// natsFiles are the files that NATS makes at its first start with the
// config on the host: the certificate of its TLS, and in operator mode the
// credentials of the controller. Each is the default. A config that an
// admin changed to static users, or to a certificate of its own, makes
// fewer.
func natsFiles(
	data []byte,
) ([]string, error) {
	var c natsServer
	if err := yaml.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parse %s: %w", NATSConfig, err)
	}
	s := c.NATS.Server
	var files []string
	if (s.TLS.Enabled == nil || *s.TLS.Enabled) && s.TLS.CertFile == "" {
		files = append(files, filepath.Join(natsTLS, "nats.crt"))
	}
	if (s.Auth.Type == "" || s.Auth.Type == "operator") && s.Auth.ResolverFile == "" {
		files = append(files, filepath.Join(natsAuth, controllerCreds))
	}

	return files, nil
}

// controller makes the user, the directories, the copy of the credentials
// of NATS, the config and the unit of the controller, and starts it.
func (r *run) controller(
	ctx context.Context,
	in UpdateInput,
) error {
	if err := r.account(ctx, initsys.ControllerUser); err != nil {
		return err
	}
	if err := r.group(ctx, Admin); err != nil {
		return err
	}
	if err := r.dirs(ctx, controllerDirs()); err != nil {
		return err
	}
	creds, err := r.credentials(ctx)
	if err != nil {
		return err
	}
	// A host with no NATS gets the secrets of the controller in the input,
	// which the job sealed to the key of its agent.
	if !creds && !in.NATSAuth.IsZero() {
		if err := r.remoteCredentials(ctx, in.NATSAuth.Reveal()); err != nil {
			return err
		}
		creds = true
	}
	if err := r.secretFile(ctx, config.DefaultVaultKeyFile, in.VaultKey); err != nil {
		return err
	}
	if err := r.secretFile(ctx, filepath.Join(ControllerKeyDir, config.SigningKeyFile),
		in.SigningKey); err != nil {
		return err
	}
	fresh := controllerConfig(creds, in.URL, decode(r.configs[NATSConfig]), in.tracing())
	if in.NATSURL != "" {
		if fresh, err = r.remoteNATS(ctx, fresh, in.NATSURL, in.NATSCA); err != nil {
			return err
		}
	}
	_, statErr := r.l.fs.Stat(natsTLS)
	units := controllerUnits(in.Binary, statErr == nil)
	cfg, err := r.l.managed(ctx, in, Controller, fresh, in.ControllerKeys, "controller.nats")
	if err != nil {
		return err
	}
	if err := r.component(ctx, controllerUnit, cfg, units); err != nil {
		return err
	}

	return r.controllerKey(ctx)
}

// natsAuthFiles reports whether text is the value of nats_auth: a reference,
// which the route resolves and then checks again, or what remoteFiles reads.
func natsAuthFiles(
	text string,
) bool {
	if secret.Value(text).IsReference() {
		return true
	}
	_, err := remoteFiles(text)

	return err == nil
}

// remoteFiles reads text, a JSON object of each file of nats-auth and its
// content. A file that is not one of nats-auth, and an object with no
// credentials of the controller, are an invalid input.
func remoteFiles(
	text string,
) (map[string]string, error) {
	var files map[string]string
	if err := json.Unmarshal([]byte(text), &files); err != nil {
		return nil, fmt.Errorf("%w: nats_auth is not a JSON object of files: %w",
			behavior.ErrInvalid, err)
	}
	for name := range files {
		if !slices.Contains(credentials, name) {
			return nil, fmt.Errorf("%w: nats_auth has %s, which is no file of nats-auth",
				behavior.ErrInvalid, name)
		}
	}
	if files[controllerCreds] == "" {
		return nil, fmt.Errorf("%w: nats_auth has no %s", behavior.ErrInvalid, controllerCreds)
	}

	return files, nil
}

// remoteCredentials writes each file of text, as remoteFiles reads it, in the
// copy of the credentials of NATS that the controller uses, as credentials
// copies them on the host of NATS.
func (r *run) remoteCredentials(
	ctx context.Context,
	text string,
) error {
	files, err := remoteFiles(text)
	if err != nil {
		return err
	}
	for _, name := range credentials {
		if err := r.secretFile(ctx, filepath.Join(controllerAuth, name),
			secret.Value(files[name])); err != nil {
			return err
		}
	}

	return nil
}

// secretFile writes v, a secret, at path, as the copy of the credentials of
// NATS: mode 0640, the controller its owner and the admin group its group.
// Its step has the fingerprint of v, and no record has v. An empty v
// writes nothing.
func (r *run) secretFile(
	ctx context.Context,
	path string,
	v secret.Value,
) error {
	if v.IsZero() {
		return nil
	}
	data := []byte(v.Reveal())
	if _, err := r.file(ctx, fileItem{
		path: path, body: data, mode: "0640", owner: initsys.ControllerUser, group: Admin,
	}); err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	r.result.Steps[len(r.result.Steps)-1].Fingerprint = hex.EncodeToString(sum[:])[:16]

	return nil
}

// natsCAFile is where a controller on a host with no NATS keeps the
// certificate of NATS that it trusts, its ca_file.
var natsCAFile = filepath.Join(ControllerKeyDir, "nats-ca.pem")

// remoteNATS is f, the config of the controller, with its connection to the
// NATS of url, on another host: url as its one URL, TLS for tls://, and as
// its ca_file the certificate ca, which it writes, when there is one.
func (r *run) remoteNATS(
	ctx context.Context,
	f fileItem,
	url string,
	ca string,
) (fileItem, error) {
	tls := map[string]any{"enabled": strings.HasPrefix(url, "tls://")}
	if ca != "" {
		if _, err := r.file(ctx, fileItem{
			path: natsCAFile, body: []byte(ca), mode: "0644",
			owner: initsys.ControllerUser, group: initsys.ControllerUser,
		}); err != nil {
			return f, err
		}
		tls["ca_file"] = natsCAFile
	}
	out := decode(f.body)
	setKey(out, []string{cmdController, cmdNATS, "urls"}, []any{url})
	setKey(out, []string{cmdController, cmdNATS, "tls"}, tls)
	f.body = encode(out)

	return f, nil
}

// controllerKey copies the public key of the controller to the key
// directory of NATS, owner osapi-nats and mode 0644, after the controller
// made it at its first start: NATS takes a record of the rotation of its
// certificate only when a key that it trusts signed it
// (osapi-io/osapi#2257). A host with no NATS has no key directory of NATS,
// and gets no copy.
func (r *run) controllerKey(
	ctx context.Context,
) error {
	// The read of the credentials of NATS, under this directory, already
	// failed on each error but one that it is not there.
	if _, err := r.l.fs.Stat(NATSKeyDir); err != nil {
		return nil
	}
	if !r.l.wait(ctx, filepath.Join(ControllerKeyDir, controllerPub)) {
		return ErrControllerNotReady
	}
	data, err := readFile(ctx, ControllerKeyDir, controllerPub)
	if err != nil {
		return err
	}
	u := initsys.NATSUser
	_, err = r.file(ctx, fileItem{
		path: filepath.Join(NATSKeyDir, controllerPub), body: data,
		mode: "0644", owner: u, group: u,
	})

	return err
}

// agent makes the groups, the user, the directories, the config, the
// enabled list, the range of ping and the units of the agent, and starts
// the socket of the broker and the agent.
func (r *run) agent(
	ctx context.Context,
	in UpdateInput,
) error {
	if err := r.account(ctx, initsys.AgentUser); err != nil {
		return err
	}
	if err := r.group(ctx, Admin); err != nil {
		return err
	}
	if err := r.dirs(ctx, agentDirs()); err != nil {
		return err
	}
	names, err := r.enabled(ctx, in.Privileged)
	if err != nil {
		return err
	}
	if err := r.ping(ctx); err != nil {
		return err
	}
	if err := r.selinux(ctx); err != nil {
		return err
	}
	if err := r.apparmor(ctx); err != nil {
		return err
	}
	cfg := r.l.agentConfigOf(in.Join.Reveal(), in.Labels, in.tracing())
	switch {
	case in.KeepConfig:
		// The write of a new config keeps the config that the host has.
		cfg = agentConfig(in.Join.Reveal(), in.Labels, in.tracing())
	case in.Managed:
		cfg, err = r.l.managed(
			ctx,
			in,
			Agent,
			agentConfig("", in.Labels, in.tracing()),
			in.AgentKeys,
			"agent.join",
			"agent.nats",
		)
		if err != nil {
			return err
		}
	}

	return r.component(ctx, agentUnit, cfg, agentUnits(in.Binary, behavior.GroupsOf(names)))
}

// managed is f, the config of component c that a new install writes, as a
// host of the Cluster spec gets it when in is managed: f with the value of
// each key of kept that the file of the host has, which the join wrote, with
// the value of the file for each key that the spec does not take, such as a
// certificate of the operator, and each key of keys as its type. Thus the
// file has no other edit of an admin: an edit goes in the spec. keys obey
// the rules of a key of the spec, as the route of the spec checks them: a
// key of c, no key of clusterspec.HostKeys, and a secret only as a reference. A key that breaks one, and a file that
// the check of the config refuses, are ErrConfig, and the host keeps the
// file that it has. With in not managed, f is as it is.
func (l *linux) managed(
	ctx context.Context,
	in UpdateInput,
	c Part,
	f fileItem,
	keys map[string]string,
	kept ...string,
) (fileItem, error) {
	if !in.Managed {
		return f, nil
	}
	if problems := clusterspec.KeyProblems(clusterspec.HostRole(c), keys); len(problems) > 0 {
		return f, fmt.Errorf("%w: %s", ErrConfig, strings.Join(problems, "; "))
	}
	out, have := decode(f.body), map[string]any{}
	data, err := l.fs.ReadFile(f.path)
	switch {
	case err == nil:
		if err := yaml.Unmarshal(data, &have); err != nil {
			return f, fmt.Errorf("parse %s: %w", f.path, err)
		}
		// A host with no file keeps the settings of the new config.
		for _, k := range kept {
			path := strings.Split(k, ".")
			setKey(out, path, valueAt(have, path))
		}
		// The URL of NATS follows the URL of the spec, on the port of the file.
		for _, k := range clusterspec.HostKeys(clusterspec.HostRole(c)) {
			path := strings.Split(k, ".")
			if v := valueAt(have, path); v != nil && k != clusterspec.NATSURL {
				setKey(out, path, v)
			}
		}
		if u := natsURL(in.URL, out); c == NATS && u != "" {
			setKey(out, strings.Split(clusterspec.NATSURL, "."), u)
		}
	case !errors.Is(err, fs.ErrNotExist):
		return f, fmt.Errorf("read %s: %w", f.path, err)
	}
	byName := map[string]config.Key{}
	for _, k := range config.Keys() {
		byName[k.Name] = k
	}
	for _, name := range slices.Sorted(maps.Keys(keys)) {
		//nolint:errcheck // KeyProblems refused a value that is not of the type of its key
		v, _ := byName[name].FromText(keys[name])
		setKey(out, strings.Split(name, "."), v)
	}
	f.body, f.config = encode(out), false
	if problems := config.CheckData(ctx, f.body); len(problems) > 0 {
		msgs := make([]string, 0, len(problems))
		for _, p := range problems {
			msgs = append(msgs, p.String())
		}

		return f, fmt.Errorf("%w: %s from the Cluster spec: %s", ErrConfig, f.path,
			strings.Join(msgs, "; "))
	}

	return f, nil
}

// agentConfigOf is the config of the agent that the install writes: a new
// config with join, labels and t, or the config that the host has with each
// key of owned set as the new config has it. A config whose keys of owned
// have those values already stays as it is. A config that is not a YAML
// map stays as it is too: the update refuses it, in checkJoin.
func (l *linux) agentConfigOf(
	join string,
	labels map[string]string,
	t tracing,
) fileItem {
	f := agentConfig(join, labels, t)
	data, err := l.fs.ReadFile(AgentConfig)
	have := map[string]any{}
	if err != nil || yaml.Unmarshal(data, &have) != nil {
		// The write reads it again: it keeps the new config for a host with
		// none, and the config that the host has, and gives each other error.
		return f
	}
	fresh := decode(f.body)
	f.body, f.config = data, false
	for _, path := range owned {
		if v := valueAt(fresh, path); !reflect.DeepEqual(valueAt(have, path), v) {
			setKey(have, path, v)
			f.body = encode(have)
		}
	}

	return f
}

// account makes the group and the system user of a component, with no home
// and no login shell.
func (r *run) account(
	ctx context.Context,
	name string,
) error {
	if err := r.group(ctx, name); err != nil {
		return err
	}
	g, err := behavior.Call(ctx, group.Behavior, group.Get, r.l.groups,
		group.GetInput{Name: name})
	if err != nil {
		return err
	}
	res, err := behavior.Call(ctx, user.Behavior, user.Create, r.l.users, user.CreateInput{
		Name: name, GID: g.GID, Shell: nologin, System: true, NoHome: true,
	})
	if err != nil {
		return err
	}
	r.step(user.Name, methodCreate, name, res.Changed)

	return nil
}

// group makes the system group name.
func (r *run) group(
	ctx context.Context,
	name string,
) error {
	res, err := behavior.Call(ctx, group.Behavior, group.Create, r.l.groups,
		group.CreateInput{Name: name, System: true})
	if err != nil {
		return err
	}
	r.step(group.Name, methodCreate, name, res.Changed)

	return nil
}

// dirs makes each directory, or gives it its mode and owner.
func (r *run) dirs(
	ctx context.Context,
	dirs []dir,
) error {
	for _, d := range dirs {
		res, err := behavior.Call(ctx, directory.Behavior, directory.Update, r.l.dirs,
			directory.UpdateInput{Path: d.path, Mode: d.mode, Owner: d.owner, Group: d.group})
		if err != nil {
			return err
		}
		r.step(directory.Behavior.Name, methodUpdate, d.path, res.Changed)
	}

	return nil
}

// file writes f, and reports whether it changed. A config that the host
// has stays as it is.
func (r *run) file(
	ctx context.Context,
	f fileItem,
) (bool, error) {
	// A config that the host has keeps its content: the admin may have
	// changed it. The deploy still sets its owner and its mode, as the
	// service cannot read it otherwise.
	if f.config {
		data, err := r.l.fs.ReadFile(f.path)
		switch {
		case err == nil:
			f.body = data
		case !errors.Is(err, fs.ErrNotExist):
			return false, fmt.Errorf("read %s: %w", f.path, err)
		}
	}
	r.configs[f.path] = f.body
	res, err := behavior.Call(ctx, file.Behavior, file.Update, r.l.files, file.UpdateInput{
		Path: f.path, Content: string(f.body), Mode: f.mode, Owner: f.owner, Group: f.group,
	})
	if err != nil {
		return false, err
	}

	return r.step(file.Behavior.Name, methodUpdate, f.path, res.Changed), nil
}

// component writes the config and the units of a component, and enables
// and starts its service, the last unit.
func (r *run) component(
	ctx context.Context,
	name string,
	cfg fileItem,
	units []unit,
) error {
	changed, err := r.file(ctx, cfg)
	if err != nil {
		return err
	}
	for _, u := range units {
		c, err := r.unit(ctx, u)
		if err != nil {
			return err
		}
		changed = changed || c
	}
	r.changed[name] = changed
	if name == agentUnit {
		if err := r.act(ctx, methodEnable, rescueBootUnit); err != nil {
			return err
		}
		// The socket of the broker listens before the agent starts, and
		// after each boot.
		for _, action := range []string{methodEnable, methodStart} {
			if err := r.act(ctx, action, brokerSocket); err != nil {
				return err
			}
		}
	}
	if err := r.act(ctx, methodEnable, name); err != nil {
		return err
	}

	return r.act(ctx, methodStart, name)
}

// unit deploys u: create for a new unit, update for one that osapi has.
func (r *run) unit(
	ctx context.Context,
	u unit,
) (bool, error) {
	res, err := behavior.Call(ctx, service.Behavior, service.Create, r.l.units,
		service.CreateInput{Name: u.name, Content: string(u.body)})
	if err != nil {
		return false, err
	}
	if res.Changed {
		return r.step(service.Name, methodCreate, u.name, true), nil
	}
	res, err = behavior.Call(ctx, service.Behavior, service.Update, r.l.units,
		service.UpdateInput{Name: u.name, Content: string(u.body)})
	if err != nil {
		return false, err
	}

	return r.step(service.Name, methodUpdate, u.name, res.Changed), nil
}

// act runs the action enable or start on the service name.
func (r *run) act(
	ctx context.Context,
	action string,
	name string,
) error {
	var res service.Result
	var err error
	switch action {
	case methodEnable:
		res, err = behavior.Call(ctx, service.Behavior, service.Enable, r.l.units,
			service.EnableInput{Name: name})
	default:
		res, err = behavior.Call(ctx, service.Behavior, service.Start, r.l.units,
			service.StartInput{Name: name})
		r.changed["started:"+name] = res.Changed
	}
	if err != nil {
		return err
	}
	r.step(service.Name, action, name, res.Changed)

	return nil
}

// credentials copies the credentials of NATS that the controller uses, with
// the admin group, which reads them, and reports whether there are any.
// NATS with no operator, such as with static users, makes none, and the
// admin gives the controller its auth.
func (r *run) credentials(
	ctx context.Context,
) (bool, error) {
	if _, err := r.l.fs.Stat(filepath.Join(natsAuth, controllerCreds)); errors.Is(err,
		fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("read the credentials of NATS: %w", err)
	}
	u := initsys.ControllerUser
	for _, name := range credentials {
		data, err := readFile(ctx, natsAuth, name)
		if err != nil {
			return false, err
		}
		if _, err := r.file(ctx, fileItem{
			path: filepath.Join(controllerAuth, name), body: data,
			mode: "0640", owner: u, group: Admin,
		}); err != nil {
			return false, err
		}
	}

	return true, nil
}

// enabled writes the enabled list of the broker when names has any, or an
// empty list when the host has none, and returns the list.
func (r *run) enabled(
	ctx context.Context,
	names []string,
) ([]string, error) {
	if len(names) == 0 {
		data, err := r.l.fs.ReadFile(privileged.EnabledPath)
		if err == nil {
			r.step(file.Behavior.Name, methodUpdate, privileged.EnabledPath, false)

			return privileged.ParseEnabled(data), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("read %s: %w", privileged.EnabledPath, err)
		}
	}
	for _, n := range names {
		if behavior.Lookup(n) == nil {
			return nil, fmt.Errorf("no behavior %s: osapi dsl behavior list has the names", n)
		}
	}
	if _, err := r.file(ctx, enabledList(names)); err != nil {
		return nil, err
	}

	return names, nil
}

// ping widens the range of ping to hold the group of the agent, and never
// makes it smaller. An empty range, such as the kernel default "1 0", is
// the group alone.
func (r *run) ping(
	ctx context.Context,
) error {
	value, err := r.pingRange(ctx)
	if err != nil || value == "" {
		return err
	}
	res, err := behavior.Call(ctx, sysctl.Behavior, sysctl.Create, r.l.sysctls,
		sysctl.CreateInput{Key: pingRange, Value: value})
	if err != nil {
		return err
	}
	r.step(sysctl.Name, methodCreate, pingRange, res.Changed)

	return nil
}

// pingRange is the range of ping that holds the group of the agent, or ""
// when the range holds it already.
func (r *run) pingRange(
	ctx context.Context,
) (string, error) {
	g, err := behavior.Call(ctx, group.Behavior, group.Get, r.l.groups,
		group.GetInput{Name: initsys.AgentUser})
	if err != nil {
		return "", err
	}
	e, err := behavior.Call(ctx, sysctl.Behavior, sysctl.Get, r.l.sysctls,
		sysctl.GetInput{Key: pingRange})
	if err != nil {
		return "", err
	}
	lo, hi, err := parseRange(e.Value)
	if err != nil {
		return "", err
	}
	gid := g.GID
	switch {
	case lo > hi:
		lo, hi = gid, gid
	case gid >= lo && gid <= hi:
		return "", nil
	default:
		lo, hi = min(lo, gid), max(hi, gid)
	}

	return strconv.Itoa(lo) + " " + strconv.Itoa(hi), nil
}

// parseRange is the low and the high end of a range of ping, such as
// "1\t0".
func parseRange(
	s string,
) (int, int, error) {
	f := strings.Fields(s)
	if len(f) != 2 {
		return 0, 0, fmt.Errorf("%s is %q, not two numbers", pingRange, s)
	}
	lo, err1 := strconv.Atoi(f[0])
	hi, err2 := strconv.Atoi(f[1])
	if err := errors.Join(err1, err2); err != nil {
		return 0, 0, fmt.Errorf("%s is %q: %w", pingRange, s, err)
	}

	return lo, hi, nil
}

// wait is whether each of paths is there within waitFor, or before ctx
// ends.
func (l *linux) wait(
	ctx context.Context,
	paths ...string,
) bool {
	deadline := l.now().Add(waitFor)
	for {
		ready := true
		for _, p := range paths {
			if _, err := l.fs.Stat(p); err != nil {
				ready = false
			}
		}
		if ready {
			return true
		}
		if !l.now().Before(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(500 * time.Millisecond):
		}
	}
}
