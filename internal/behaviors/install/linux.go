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
	"github.com/osapi-io/gohai/pkg/gohai/source"
	"gopkg.in/yaml.v3"

	"github.com/osapi-io/osapi/internal/atomicfile"
	internalbehavior "github.com/osapi-io/osapi/internal/behavior"
	"github.com/osapi-io/osapi/internal/behaviors/directory"
	"github.com/osapi-io/osapi/internal/behaviors/file"
	"github.com/osapi-io/osapi/internal/behaviors/group"
	"github.com/osapi-io/osapi/internal/behaviors/service"
	"github.com/osapi-io/osapi/internal/behaviors/sysctl"
	"github.com/osapi-io/osapi/internal/behaviors/user"
	"github.com/osapi-io/osapi/internal/buildkey"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/safefile"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behavior"
	"github.com/osapi-io/osapi/pkg/sdk/types"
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
	exec    behavior.Exec
	fs      avfs.VFS
	now     func() time.Time
	after   func(d time.Duration) <-chan time.Time
	// buildInfo reads the build info of the binary of an upgrade.
	buildInfo func(r io.ReaderAt) (*debug.BuildInfo, error)
	// later is true when the agent of the host runs the install or the
	// uninstall: the agent restarts, or goes away, after agentDelay, not at
	// once.
	later bool
	// compared is the state of each file of the trust, by its path, that the
	// step compare gave the step plan, or nil: the plan then compares them.
	compared map[string]State
	// src are the sources of the host, which gohai reads the facts of a
	// limit from.
	src source.Sources
}

// chainOf is the chain of the install on h, whose required providers h
// has: each step runs in this process.
func chainOf(
	h behavior.Host,
) *linux {
	return &linux{
		groups:  behavior.Require[group.Provider](h, group.Behavior),
		users:   behavior.Require[user.Provider](h, user.Behavior),
		dirs:    behavior.Require[directory.Provider](h, directory.Behavior),
		files:   behavior.Require[file.Provider](h, file.Behavior),
		units:   behavior.Require[service.Provider](h, service.Behavior),
		sysctls: behavior.Require[sysctl.Provider](h, sysctl.Behavior),
		exec:    h.Exec,
		fs:      h.FS,
		now:     h.Time,
		after:   h.Wait,

		buildInfo: h.ReadBuildInfo,
		src:       h.Sources(),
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
	// limits are the limits of each component of the run, which readback
	// reads back after the restart.
	limits map[Part]limitSet
	// hostFacts are the facts of a limit, which facts reads one time.
	hostFacts *factsRead
	// compared is the state of each file of the trust of a plan, by its
	// path; nil in compare, which reads them.
	compared map[string]State
	// policyLoaded is whether the run loaded the policy of the build, which
	// has the domain of each migration of an extension.
	policyLoaded bool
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
		configs: map[string][]byte{}, limits: map[Part]limitSet{},
	}
	if has(in.Components, Agent) {
		if err := l.checkJoin(in); err != nil {
			return r.result, err
		}
	}
	if in.SHA256 != "" {
		replaced, err := r.upgrade(ctx, in)
		if err != nil {
			return r.result, err
		}
		// The broker of this build put the binary of the upgrade in place. The
		// broker of the new build runs the chain, with the migrations of its
		// build: the agent asks for the step again.
		if replaced && l.later {
			r.result.Replaced = true

			return r.result, nil
		}
	}
	// Each pending migration runs before the services start, as root on the
	// host, outside the mounts of each unit.
	if err := r.migrate(ctx, in.Binary); err != nil {
		return r.result, err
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
	sums, err := l.sums()
	if err != nil {
		return r.result, err
	}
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
			// A new binary signs the credentials of NATS again at its start:
			// NATS starts again before the controller gets its copy of them.
			if err = r.nats(ctx, in); err == nil {
				err = r.restart(ctx, in, NATS, newBinary[NATS])
			}
		case Controller:
			err = r.controller(ctx, in)
		case Agent:
			err = r.agent(ctx, in)
		}
		if err != nil {
			return r.result, err
		}
	}
	// The agent labels the files of the trust after it loads the module,
	// and it comes last. An install with no agent labels the directories
	// that NATS and the controller made.
	if !has(in.Components, Agent) {
		if err := r.relabelLoaded(ctx); err != nil {
			return r.result, err
		}
	}
	for _, c := range []Part{Controller, Agent} {
		if err := r.restart(ctx, in, c, newBinary[c]); err != nil {
			return r.result, err
		}
	}
	if err := r.readback(ctx); err != nil {
		return r.result, err
	}
	if _, err := r.file(ctx, fileItem{
		path: BinarySum, body: sumsBody(sums, in.Components, sum), mode: "0644",
		owner: superuser, group: superuser,
	}); err != nil {
		return r.result, err
	}

	return r.result, nil
}

// restart starts the service of c again when the run installs c and did not
// start it: when its unit or its config changed, or with a new binary or with
// Restart.
func (r *run) restart(
	ctx context.Context,
	in UpdateInput,
	c Part,
	newBinary bool,
) error {
	name := unitOf[c]
	if !has(in.Components, c) || !r.restarts(name, in.Restart || newBinary) {
		return nil
	}
	changed := true
	var err error
	if name == agentUnit && r.l.later {
		err = r.l.restartLater(ctx)
	} else {
		var res service.Result
		res, err = behavior.Call(ctx, service.Behavior, service.Restart, r.l.units,
			service.RestartInput{Name: name})
		changed = err == nil && res.Changed
	}
	if err != nil {
		return err
	}
	r.step(service.Name, methodRestart, name, changed)
	r.result.Restarted = append(r.result.Restarted, Service(c))

	return nil
}

// restarts is whether the service name starts again: the run did not start
// it, and its unit or its config changed, or force.
func (r *run) restarts(
	name string,
	force bool,
) bool {
	return !r.changed["started:"+name] && (force || r.changed[name])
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
	c, err := config.Decode(data)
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
// in BinarySum. A host with no install has none.
func (l *linux) sums() (map[Part]string, error) {
	data, err := l.fs.ReadFile(BinarySum)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}

	return Sums(data), err
}

// natsConfig is the config of NATS on the host. NATS with no config gets a
// new one, which has the defaults: a host with none gives no data.
func (l *linux) natsConfig() ([]byte, error) {
	data, err := l.fs.ReadFile(NATSConfig)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	return data, err
}

// Sums are the sums of the binary of each component from the last install,
// from data, the lines "<component> <sum>" of BinarySum. A host with no
// install has none.
func Sums(
	data []byte,
) map[Part]string {
	out := map[Part]string{}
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
) (bool, error) {
	// The agent names the path, and the step writes as root: it copies the
	// binary of an upgrade only to the binary of osapi.
	if in.Binary != Binary {
		return false, fmt.Errorf("%w: the step copies the binary of an upgrade only to %s",
			behavior.ErrInvalid, Binary)
	}
	// The step reads the staged bytes one time: each check and the copy are
	// of these bytes, which the agent cannot change after the check.
	data, err := r.l.readBinary(Staged)
	if err != nil {
		return false, fmt.Errorf("read the binary of the upgrade: %w", err)
	}
	if got := sumOf(data); got != in.SHA256 {
		return false, fmt.Errorf("the binary of the upgrade has the SHA-256 %s, not %s", got,
			in.SHA256)
	}
	// Only the step has the bytes that it copies: the agent staged them after
	// the rule install_object checked the object.
	if why := BuildOf(r.l.buildInfo, data).Refusal(runtime.GOARCH); why != "" {
		return false, fmt.Errorf("%w: the binary of the upgrade %s", behavior.ErrInvalid, why)
	}
	cur, err := r.l.binarySum(in.Binary)
	changed := err != nil || cur != in.SHA256
	// Root checks the signature itself, before it runs the bytes in the plan
	// or puts them in place: the agent that asks for the step can skip its
	// own check.
	if changed {
		if err := r.l.trusted(data, in); err != nil {
			return false, err
		}
	}
	if changed && r.l.later {
		if err := r.checkUpgrade(ctx, data); err != nil {
			return false, err
		}
	}
	if changed {
		if err := atomicfile.Write(ctx, r.l.fs, in.Binary, data, 0o755); err != nil {
			return false, fmt.Errorf("copy the binary of the upgrade: %w", err)
		}
	}
	r.step(file.Behavior.Name(), methodUpdate, in.Binary, changed)

	return changed, nil
}

// trusted is nil when root may put data, the binary of an upgrade with the
// SHA-256 of in, in place: the build key of BinarySignature signed it, with
// each module that it has, or UnsignedSetting allows a binary with no
// signature. The agent gives the signature in in, and it cannot write either
// file. The signature beside Binary pins its key and its time: it need not be
// of the binary that is there now, but the signature of data is not older.
func (l *linux) trusted(
	data []byte,
	in UpdateInput,
) error {
	if _, err := l.fs.Stat(UnsignedSetting); err == nil {
		return nil
	}
	pinned, err := l.fs.ReadFile(BinarySignature)
	if err != nil {
		return fmt.Errorf("%w: read %s: %w", ErrUntrusted, BinarySignature, err)
	}
	var key types.BuildSignature
	if err := json.Unmarshal(pinned, &key); err != nil || len(key.PublicKey) == 0 {
		return fmt.Errorf("%w: %s has no build key", ErrUntrusted, BinarySignature)
	}
	var sig types.BuildSignature
	if err := json.Unmarshal([]byte(in.Signature), &sig); err != nil {
		return fmt.Errorf("%w: the step has no signature of the binary", ErrUntrusted)
	}
	if sig.Key != key.Key {
		return fmt.Errorf("%w: build key %d signed the binary, not build key %d", ErrUntrusted,
			sig.Key, key.Key)
	}
	// upgrade refused data already when its build information does not read.
	info, _ := l.buildInfo(bytes.NewReader(data))
	keys := []types.BuildKey{{Number: key.Key, PublicKey: key.PublicKey}}
	if err := buildkey.Check(sig, keys, in.SHA256, extensions.Built(info)); err != nil {
		return fmt.Errorf("%w: %w", ErrUntrusted, err)
	}
	// Root does not go back to a build that the key signed before the pinned
	// one: an older build can have no check of its own upgrades.
	if sig.SignedAt.Before(key.SignedAt) {
		return fmt.Errorf("%w: build key %d signed the binary before the build of %s",
			ErrUntrusted, sig.Key, BinarySignature)
	}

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
	cfg, err := r.l.managed(ctx, in, NATS, natsConfig(in.natsURL(), in.tracing()), in.NATSKeys,
		"nats.server.auth")
	if err != nil {
		return err
	}
	cfg = withKeys(r.l, cfg, CredentialKeys(NATS, in.Credentials, true))
	ls, err := r.limitsOf(ctx, NATS, cfg)
	if err != nil {
		return err
	}
	if err := r.component(ctx, natsUnit, cfg, natsUnits(in.Binary, ls.lines), ls); err != nil {
		return err
	}
	r.limits[NATS] = ls
	if !r.l.wait(ctx, natsFiles(ls.conf)...) {
		return ErrNATSNotReady
	}

	return nil
}

// natsFiles are the files that NATS makes at its first start with c, the
// config on the host: the certificate of its TLS, and in operator mode the
// credentials of the controller. Each is the default. A config that an
// admin changed to static users, or to a certificate of its own, makes
// fewer.
func natsFiles(
	c config.Config,
) []string {
	var files []string
	if tls := c.NATS.Server.TLS; tls.Enabled && tls.CertFile == "" {
		files = append(files, filepath.Join(natsTLS, "nats.crt"))
	}
	if makesOperator(c) {
		files = append(files, filepath.Join(natsAuth, controllerCreds))
	}

	return files
}

// makesOperator is whether NATS with the config c makes its credentials, and
// signs them again at its start.
func makesOperator(
	c config.Config,
) bool {
	return c.NATS.Server.Auth.Type == "operator" && c.NATS.Server.Auth.ResolverFile == ""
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
	// The signer holds the keys of the controller, as a user of its own.
	if err := r.account(ctx, initsys.SignerUser); err != nil {
		return err
	}
	if err := r.dirs(ctx, controllerDirs()); err != nil {
		return err
	}
	var creds, cert bool
	var err error
	if in.NATSAuth.IsZero() {
		creds, err = r.credentials(ctx)
	} else {
		creds = true
		cert, err = r.remoteCredentials(ctx, in.NATSAuth.Reveal())
	}
	var nats map[string]any
	if err == nil {
		nats, err = decode(r.configs[NATSConfig])
	}
	if err != nil {
		return err
	}
	fresh := controllerConfig(creds, in.URL, nats, in.tracing())
	if in.NATSURL != "" {
		fresh = remoteNATS(fresh, in.NATSURL, cert)
	}
	_, statErr := r.l.fs.Stat(natsTLS)
	cfg, err := r.l.managed(ctx, in, Controller, fresh, in.ControllerKeys, "controller.nats")
	if err != nil {
		return err
	}
	keys := CredentialKeys(Controller, in.Credentials, has(in.Components, NATS))
	cfg = withKeys(r.l, cfg, keys)
	// A certificate of NATS from the operator names the host of the URL, and not
	// localhost, where the controller connects by default.
	if u := natsURL(in.URL, nats); keys["nats.server.tls.cert_file"] != "" && u != "" {
		cfg = withKeys(r.l, cfg, map[string][]any{"controller.nats.urls": {u}})
	}
	ls, err := r.limitsOf(ctx, Controller, cfg)
	if err != nil {
		return err
	}
	units := controllerUnits(in.Binary, statErr == nil, ls.lines)
	if err := r.component(ctx, controllerUnit, cfg, units, ls); err != nil {
		return err
	}
	r.limits[Controller] = ls
	// The controller reads its credentials only at its start.
	r.changed[controllerUnit] = r.changed[controllerUnit] || r.newAuth()

	return r.controllerKey(ctx)
}

// newAuth is whether a step of the run changed a credential or the
// certificate that the controller connects to NATS with.
func (r *run) newAuth() bool {
	return slices.ContainsFunc(r.result.Steps, func(s Step) bool {
		return s.Changed && (filepath.Dir(s.Item) == controllerAuth || s.Item == natsCAFile)
	})
}

// remoteFiles are the files of text, a JSON object of each file that the
// controller takes from the host of NATS and its content: those of
// credentials, and natsCert. Another file, and an object with no credentials
// of the controller, fail. It is not a refusal: the rule nats_files of osapi
// install refused such a text before the install.
func remoteFiles(
	text string,
) (map[string]string, error) {
	var files map[string]string
	if err := json.Unmarshal([]byte(text), &files); err != nil {
		return nil, errors.New("the files of NATS are not a JSON object of each name and " +
			"its content")
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if name != natsCert && !slices.Contains(credentials, name) {
			return nil, fmt.Errorf("the files of NATS have %s, which the controller does "+
				"not take", name)
		}
	}
	if files[controllerCreds] == "" {
		return nil, fmt.Errorf("the files of NATS have no %s", controllerCreds)
	}

	return files, nil
}

// validRemoteFiles is the rule nats_files: text is as remoteFiles takes it.
func validRemoteFiles(
	text string,
) bool {
	_, err := remoteFiles(text)

	return err == nil
}

// remoteItems are files, from remoteFiles, as the install writes them on the
// host of the controller: the copy of the credentials of NATS, as credentials
// copies them on the host of NATS, and then the certificate that the
// controller trusts.
func remoteItems(
	files map[string]string,
) []fileItem {
	u := initsys.ControllerUser
	var out []fileItem
	for _, name := range credentials {
		if files[name] != "" {
			out = append(out, fileItem{
				path: filepath.Join(controllerAuth, name), body: []byte(files[name]),
				mode: "0640", owner: u, group: Admin,
			})
		}
	}
	if files[natsCert] != "" {
		out = append(out, fileItem{
			path: natsCAFile, body: []byte(files[natsCert]), mode: "0644", owner: u, group: u,
		})
	}

	return out
}

// remoteCredentials writes the files of text, as remoteFiles reads them, and
// reports whether they have the certificate of NATS. The step of each has the
// fingerprint of its content, and no record has the content.
func (r *run) remoteCredentials(
	ctx context.Context,
	text string,
) (bool, error) {
	files, err := remoteFiles(text)
	if err != nil {
		return false, err
	}
	for _, f := range remoteItems(files) {
		if _, err := r.file(ctx, f); err != nil {
			return false, err
		}
		r.result.Steps[len(r.result.Steps)-1].Fingerprint = sumOf(f.body)[:16]
	}

	return files[natsCert] != "", nil
}

// natsCert is the certificate of NATS. While it rotates, the next one is
// after it in the files that the controller takes.
const natsCert = "nats.crt"

// natsCAFile is where a controller on a host with no NATS keeps the
// certificate of NATS that it trusts, its ca_file.
var natsCAFile = filepath.Join(ControllerKeyDir, "nats-ca.pem")

// remoteNATS is f, the config of the controller, with its connection to the
// NATS of url, on another host: url as its one URL and as the URL that each
// agent joins at, TLS, and natsCAFile as its ca_file with cert.
func remoteNATS(
	f fileItem,
	url string,
	cert bool,
) fileItem {
	tls := map[string]any{cfgEnabled: true}
	if cert {
		tls["ca_file"] = natsCAFile
	}
	out, err := decode(f.body)
	if err != nil {
		// A config that is not a YAML map stays as it is.
		return f
	}
	setKey(out, []string{cmdController, cmdNATS, "urls"}, []any{url})
	setKey(out, []string{cmdController, cmdNATS, "tls"}, tls)
	setKey(out, strings.Split(joinURLs, "."), []any{url})
	f.body = encode(out)

	return f
}

// controllerKey copies the public key of the controller to the key
// directory of NATS, owner osapi-nats and mode 0644, after the signer made
// it at the first start of the controller: NATS takes a record of the rotation of its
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
	if !r.l.wait(ctx, filepath.Join(SignerDir, controllerPub)) {
		return ErrControllerNotReady
	}
	data, err := readFile(ctx, SignerDir, controllerPub)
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
	// runs is the config that the agent runs with: the unit of the broker
	// takes agent.broker.runtime and behaviors.managedfile.staging of it, and the
	// unit of the agent takes agent.shutdown_timeout.
	runs := cfg.body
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
		runs = cfg.body
	}
	args, err := unitArgsOf(runs)
	if err != nil {
		return err
	}
	ls, err := r.limitsOf(ctx, Agent, cfg)
	if err != nil {
		return err
	}
	r.limits[Agent] = ls

	return r.component(ctx, agentUnit, cfg,
		agentUnits(in.Binary, internalbehavior.GroupsOf(names), args, ls.lines), ls)
}

// managed is f, the config of component c that a new install writes, as a
// host of the Cluster spec gets it when in is managed: f with the value of
// each key of kept that the file of the host has, which the join wrote, with
// the value of the file for each key that the spec does not take, such as a
// certificate of the operator, and each key of keys as its type. With NATS and
// the controller on two hosts, f also keeps where each host reaches NATS, and
// a host with no file is ErrConfig: only the first osapi cluster apply knows
// these. Thus the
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
	keys map[string]any,
	kept ...string,
) (fileItem, error) {
	if !in.Managed {
		return f, nil
	}
	// A new config has the NATS settings of one host with both roles.
	apart := c != Agent && has(in.Components, NATS) != has(in.Components, Controller)
	if apart {
		kept = append(kept, map[Part][]string{
			NATS: {clusterspec.NATSURL, "nats.server.host"}, Controller: {joinURLs},
		}[c]...)
	}
	// The rule of each key refuses a key first. The step checks the value of
	// each key as root, as the rule of a value comes from its key.
	if problems := clusterspec.KeyProblems(clusterspec.HostRole(c), keys); len(problems) > 0 {
		return f, fmt.Errorf("%w: %s", ErrConfig, strings.Join(problems, "; "))
	}
	out, err := decode(f.body)
	if err != nil {
		return f, fmt.Errorf("%w: %s: %w", ErrConfig, f.path, err)
	}
	have := map[string]any{}
	data, err := l.fs.ReadFile(f.path)
	switch {
	case err == nil:
		if err := yaml.Unmarshal(data, &have); err != nil {
			return f, fmt.Errorf("parse %s: %w", f.path, err)
		}
		// A host with no file keeps the settings of the new config. The file
		// keeps only the keys of the release that runs the install. An
		// upgrade writes it with the release before the new one, so a start
		// warns of a key that its release does not have, and does not stop.
		for _, k := range kept {
			setKey(out, strings.Split(k, "."), nil)
		}
		for _, name := range keysUnder(kept) {
			path := strings.Split(name, ".")
			if v := valueAt(have, path); v != nil {
				setKey(out, path, v)
			}
		}
		// The URL of NATS follows the URL of the spec, on the port of the file.
		for _, k := range clusterspec.HostKeys(clusterspec.HostRole(c)) {
			path := strings.Split(k, ".")
			if v := valueAt(have, path); v != nil && k != clusterspec.NATSURL {
				setKey(out, path, v)
			}
		}
		if u := natsURL(in.URL, out); c == NATS && !apart && u != "" {
			setKey(out, strings.Split(clusterspec.NATSURL, "."), u)
		}
	case !errors.Is(err, fs.ErrNotExist):
		return f, fmt.Errorf("read %s: %w", f.path, err)
	case apart:
		return f, fmt.Errorf("%w: %s is not there, and NATS is not on the host of the "+
			"controller: run osapi cluster apply, which writes it", ErrConfig, f.path)
	}
	// KeyProblems refused a value that is not of the type of its key, so
	// each value goes in the file as YAML or JSON gave it.
	for _, name := range slices.Sorted(maps.Keys(keys)) {
		setKey(out, strings.Split(name, "."), keys[name])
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

// keysUnder are the keys of osapi that are each of prefixes, or under one,
// in the order of the keys.
func keysUnder(
	prefixes []string,
) []string {
	var out []string
	for _, k := range config.Keys() {
		if slices.ContainsFunc(prefixes, func(p string) bool {
			return k.Name == p || strings.HasPrefix(k.Name, p+".")
		}) {
			out = append(out, k.Name)
		}
	}

	return out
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
	fresh, err := decode(f.body)
	data, readErr := l.fs.ReadFile(AgentConfig)
	have := map[string]any{}
	if err != nil || readErr != nil || yaml.Unmarshal(data, &have) != nil {
		// The write reads it again: it keeps the new config for a host with
		// none, and the config that the host has, and gives each other error.
		return f
	}
	f.body, f.config = data, false
	for _, path := range owned {
		if v := valueAt(fresh, path); !reflect.DeepEqual(valueAt(have, path), v) {
			setKey(have, path, v)
			f.body = encode(have)
		}
	}

	return f
}

// withKeys is f, the config of a component that the install writes, with the
// value of each key of keys, by its name in osapi config: in a new config, and
// in the config that the host has, which stays byte for byte when it has each
// value. A config that is not a YAML map stays as it is.
func withKeys[V any](
	l *linux,
	f fileItem,
	keys map[string]V,
) fileItem {
	if len(keys) == 0 {
		return f
	}
	cfg, err := decode(f.body)
	if data, readErr := l.fs.ReadFile(f.path); readErr == nil && f.config {
		have := map[string]any{}
		if err = yaml.Unmarshal(data, &have); err == nil {
			cfg, f.body, f.config = have, data, false
		}
	}
	if err != nil {
		return f
	}
	for _, name := range slices.Sorted(maps.Keys(keys)) {
		path := strings.Split(name, ".")
		if !reflect.DeepEqual(valueAt(cfg, path), any(keys[name])) {
			setKey(cfg, path, keys[name])
			f.body = encode(cfg)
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
		r.step(directory.Behavior.Name(), methodUpdate, d.path, res.Changed)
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

	return r.step(file.Behavior.Name(), methodUpdate, f.path, res.Changed), nil
}

// component writes the config, the slices and the units of a component,
// after systemd-analyze verify takes the units of ls, and enables and starts
// its service, the last unit. A slice that changed is loaded again: its
// limits apply to the units in it with no restart.
func (r *run) component(
	ctx context.Context,
	name string,
	cfg fileItem,
	units []unit,
	ls limitSet,
) error {
	if err := r.verify(ctx, units, ls); err != nil {
		return err
	}
	changed, err := r.file(ctx, cfg)
	if err != nil {
		return err
	}
	reload := false
	for _, f := range ls.slices {
		c, err := r.file(ctx, f)
		if err != nil {
			return err
		}
		reload = reload || c
	}
	if reload {
		reloadCmd := initsys.SystemdReload()
		if _, err := r.l.exec.RunCmd(ctx, reloadCmd[0], reloadCmd[1:]); err != nil {
			return fmt.Errorf("load the slices of osapi: %w", err)
		}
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
// admin gives the controller its auth. On a host with no NATS, the copy that
// remoteCredentials wrote stays.
func (r *run) credentials(
	ctx context.Context,
) (bool, error) {
	if _, err := r.l.fs.Stat(filepath.Join(natsAuth, controllerCreds)); errors.Is(err,
		fs.ErrNotExist) {
		_, err := r.l.fs.Stat(filepath.Join(controllerAuth, controllerCreds))

		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, fmt.Errorf("read the credentials of NATS: %w", err)
		}

		return err == nil, nil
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
			r.step(file.Behavior.Name(), methodUpdate, privileged.EnabledPath, false)

			return privileged.ParseEnabled(data), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("read %s: %w", privileged.EnabledPath, err)
		}
	}
	for _, n := range names {
		if internalbehavior.Lookup(n) == nil {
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
		case <-l.after(500 * time.Millisecond):
		}
	}
}
