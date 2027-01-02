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
	"cmp"
	"fmt"
	"net"
	neturl "net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/osapi-io/osapi/internal/behaviors/sysctl"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/privileged"
	"github.com/osapi-io/osapi/internal/rescue"
	"github.com/osapi-io/osapi/internal/securitypolicy"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
)

// The paths of the install. Each is the default of the config of its
// component, so a command of the admin finds each file with no config. The
// tests of cmd hold them to the defaults.
const (
	// StateDir holds the state of each component.
	StateDir = "/var/lib/osapi"
	// NATSConfig is the config file of the NATS server.
	NATSConfig = "/etc/osapi/nats.yaml"
	// NATSStoreDir is nats.server.store_dir.
	NATSStoreDir = StateDir + "/nats"
	// NATSKeyDir is nats.server.key_dir.
	NATSKeyDir = NATSStoreDir + "/pki"
	// ControllerConfig is the config file of the controller.
	ControllerConfig = "/etc/osapi/controller.yaml"
	// SignerConfig is the config of the signer, which a host can leave out:
	// the signer then runs on the defaults.
	SignerConfig = "/etc/osapi/signer.yaml"
	// ControllerDir is the state of the controller.
	ControllerDir = initsys.ControllerDir
	// ControllerKeyDir is controller.pki.key_dir.
	ControllerKeyDir = ControllerDir + "/pki"
	// SignerDir is signer.key_dir, the keys that the signer holds.
	SignerDir = initsys.SignerDir
	// AgentConfig is the config file of the agent.
	AgentConfig = config.DefaultFile
	// AgentDir is the state of the agent.
	AgentDir = StateDir + "/agent"
	// AgentKeyDir is agent.pki.key_dir.
	AgentKeyDir = AgentDir + "/pki"
	// Staged is the binary of an upgrade, which the agent writes from the
	// object store for the install to check and copy as root.
	Staged = AgentDir + "/osapi.upgrade"
	// SpecJob is when the controller made the newest job with Managed that
	// the agent ran: an older install or delete, which NATS delivers late,
	// does not run.
	SpecJob = AgentDir + "/cluster-job"
	// Binary is where osapi cluster apply puts osapi on a host: the binary
	// that the units of a host of the Cluster spec run.
	Binary = "/usr/local/bin/osapi"
	// BinarySum is the SHA-256 of the binary that the units run. A new sum
	// is a new binary, so each component starts again.
	BinarySum = StateDir + "/osapi.sha256"
	// AgentUnit is the unit of the agent: a host that has it has the agent
	// installed.
	AgentUnit = "/etc/systemd/system/osapi-agent.service"
	// BinarySignature is the signature of the fleet beside Binary, which
	// osapi cluster apply writes as root on each host that it reaches, after
	// the controller signs the binary. Its build key is the key that the step
	// install takes for the binary of an upgrade: the agent cannot write the
	// file.
	BinarySignature = Binary + ".sig"
	// UnsignedSetting is the setting of root that lets the step install take the
	// binary of an upgrade with no signature: a development build. osapi
	// install --allow-unsigned writes it as root, beside the enabled list of
	// the broker, and an install with no --allow-unsigned removes it.
	UnsignedSetting = "/etc/osapi/privileged/allow-unsigned"
)

// AgentFiles are the files of the agent that its SELinux domain and its
// AppArmor profile let it read and write, and the files of the trust of
// osapi, which only the trust domain of the install writes: the keys of each
// component, the credentials of NATS of the controller, the store of NATS
// with the audit log, the config of the broker, and the policy of osapi.
var AgentFiles = securitypolicy.Agent{
	Config:  AgentConfig,
	State:   AgentDir,
	Socket:  privileged.Socket,
	Enabled: privileged.EnabledPath,
	Rescue:  rescue.RescueDir,
	Check:   rescue.CheckDir,
	Streams: privileged.Streams,
	Keys:    AgentKeyDir,
	Secrets: []string{ControllerKeyDir, controllerAuth, NATSStoreDir, SignerDir},
	Configs: []string{filepath.Dir(privileged.EnabledPath), PolicyFile, ProfileFile},
}

// trustWrites are the paths that the steps install and uninstall write and
// remove: the files of the trust, the state and the configs of each
// component, the binary, the units and the slices, and the conf files of
// sysctl. A directory is the tree below it too. The policy files are only
// the file, so the unit opens their directory: systemd binds each path of
// ReadWritePaths= on itself, and the rename of atomicfile over a bound file
// fails with EBUSY.
var trustWrites = func() []string {
	var out []string
	for _, p := range slices.Concat([]string{AgentFiles.Keys}, AgentFiles.Secrets,
		AgentFiles.Configs, []string{StateDir, filepath.Dir(AgentConfig)}) {
		if p != PolicyFile && p != ProfileFile {
			p += "/**"
		}
		out = append(out, p)
	}

	return append(out, Binary, initsys.SystemdDir+"/osapi*",
		sysctl.ConfDir+"/"+rescue.SysctlFiles)
}()

// Admin is the group of the admin, which reads the keys of each component.
const Admin = "osapi-admin"

// header is the comment at the top of each file that the install writes.
var header = []string{"Written by osapi install."}

// The words of the osapi command that a unit of the install runs.
const (
	cmdNATS       = "nats"
	cmdController = "controller"
	cmdSigner     = "signer"
	cmdAgent      = "agent"
	cmdStart      = "start"
	cmdRescue     = "rescue"
	cmdInstall    = "install"
)

// The keys of the configs that the install writes, which more than one
// config has.
const (
	cfgKeyDir  = "key_dir"
	cfgEnabled = "enabled"
	cfgAgent   = "agent"
)

// The kinds of a unit of the install, as the service behavior lists them.
const (
	unitService = "service"
	unitSocket  = "socket"
)

// The names of the services, as the service behavior takes them: without
// the prefix osapi-.
const (
	natsUnit       = "nats"
	controllerUnit = "controller"
	signerUnit     = "signer"
	agentUnit      = "agent"
	rescueBootUnit = "rescue-boot"
)

// unitName is name of an initsys unit, such as osapi-rescue@, as the
// service behavior takes it: rescue@.
func unitName(
	name string,
) string {
	return name[len("osapi-"):]
}

// brokerSocket is the socket unit of the root broker, as the service
// behavior names it: privileged.socket for osapi-privileged.socket.
var brokerSocket = unitName(initsys.BrokerSocketName)

// dir is a directory of the install.
type dir struct {
	path  string
	mode  string
	owner string
	group string
}

// fileItem is a file of the install. The content of a config is written
// only when the host does not have it: after that it is the file of the
// admin. A config of the agent that the host has gets the keys of owned,
// from agentConfigOf. Its owner and its mode are set on each run.
type fileItem struct {
	path   string
	body   []byte
	mode   string
	owner  string
	group  string
	config bool
}

// unit is a unit of the install, by the name that the service behavior
// takes.
type unit struct {
	name string
	body []byte
}

// The credentials of NATS that the controller uses, which the install
// copies from the nats-auth of NATS into the state of the controller. The
// controller reads account.pub beside join-signing.nk.
const (
	controllerCreds = "controller.creds"
	systemCreds     = "system.creds"
	agentSigning    = "agent-signing.nk"
	joinSigning     = "join-signing.nk"
	ckSigning       = "controller-key-signing.nk"
	operatorSigning = "operator-signing.nk"
	accountJWT      = "account.jwt"
	accountPub      = "account.pub"
)

// credentials are the files that the install copies, in order.
var credentials = []string{
	controllerCreds, systemCreds, agentSigning, joinSigning, ckSigning, accountPub,
	operatorSigning, accountJWT,
}

// natsTLS is the directory of the certificate of NATS, which NATS rotates
// itself. A client on this host reads nats.crt through it as its ca_file.
var natsTLS = config.NATSTLSDir(NATSKeyDir)

// natsAuth is where NATS makes its credentials at its first start.
var natsAuth = config.NATSAuthDir(NATSKeyDir)

// natsJetStream is the directory of the key of the JetStream store, which
// NATS makes at its first start when nats.server.jetstream.key_file names a
// file that does not exist.
var natsJetStream = filepath.Join(NATSKeyDir, "jetstream")

// controllerPub is the public key of the controller, which the signer makes
// in its key directory at the first start of the controller, and which the
// install copies to the key directory of NATS.
const controllerPub = "controller.pub"

// controllerAuth is the copy of the credentials of NATS that the
// controller uses.
var controllerAuth = filepath.Join(ControllerDir, "nats-auth")

// superuser is the owner and the group of what only root changes.
const superuser = "root"

// root is the directory above the state of each component.
var root = dir{path: StateDir, mode: "0755", owner: superuser, group: superuser}

// natsDirs are the directories of NATS. A client on this host passes
// through the state, the key directory and the directory of the
// certificate to nats.crt, its ca_file: each has mode 0711. The setgid bit
// of the directory of the JetStream key gives the key the admin group, so
// pki key list reads it.
func natsDirs() []dir {
	u := initsys.NATSUser

	return []dir{
		root,
		{NATSStoreDir, "0711", u, u},
		{NATSKeyDir, "0711", u, u},
		{natsTLS, "0711", u, u},
		{natsJetStream, "2750", u, Admin},
	}
}

// controllerDirs are the directories of the controller and of its signer.
// The state directory lets the admin pass through it. It, and the
// directories of its keys and of its credentials of NATS, give each new file
// the admin group: an admin command, such as controller join token create,
// reads them. The directory of the signer gives each key the admin group
// too, so pki key get --name vault:default reads it, and the controller,
// which is not in the group, does not.
func controllerDirs() []dir {
	u := initsys.ControllerUser

	return []dir{
		root,
		{ControllerDir, "2711", u, Admin},
		{ControllerKeyDir, "2750", u, Admin},
		{controllerAuth, "2750", u, Admin},
		{SignerDir, "2750", initsys.SignerUser, Admin},
	}
}

// agentDirs are the directories of the agent. The state directory lets the
// admin pass through it, and the key directory gives each new file the
// admin group, which the agent is not in. Root owns the directory of the
// rescue beside it, so the agent cannot rename what root keeps there; the
// agent reads what the rescue did, so it may pass through.
func agentDirs() []dir {
	u := initsys.AgentUser

	return []dir{
		root,
		{AgentDir, "0711", u, u},
		{AgentKeyDir, "2750", u, Admin},
		{filepath.Dir(rescue.RescueDir), "0711", superuser, superuser},
		{filepath.Dir(privileged.EnabledPath), "0755", superuser, superuser},
	}
}

// joinURLs is the key of where each join string says that NATS is.
const joinURLs = "controller.join.urls"

// natsConfig is the config of NATS: the directories of its store and of
// its keys, and with url, the URL that each host reaches it at and a listener
// on each interface, so that an agent of another host joins it. With no
// url, it listens on loopback only, the default. Each other key has its
// default.
func natsConfig(
	url string,
	t tracing,
) fileItem {
	server := map[string]any{"store_dir": NATSStoreDir, cfgKeyDir: NATSKeyDir}
	if url != "" {
		server["url"] = url
		server["host"] = "0.0.0.0"
	}

	return fileItem{
		path: NATSConfig, mode: "0600",
		body:  encode(t.into(map[string]any{cmdNATS: map[string]any{"server": server}})),
		owner: initsys.NATSUser, group: initsys.NATSUser, config: true,
	}
}

// natsPort is the port of NATS, the default of osapi nats start.
const natsPort = "4222"

// natsURL is where an agent reaches the NATS of this host, with TLS: the host
// of url, the URL of the controller, on the port that conf, the config of NATS,
// has, or natsPort. It is empty for no url.
func natsURL(
	url string,
	conf map[string]any,
) string {
	u, err := neturl.Parse(url)
	if url == "" || err != nil {
		return ""
	}

	port := valueAt(conf, []string{cmdNATS, "server", "port"})
	if port == nil {
		port = natsPort
	}

	return "tls://" + net.JoinHostPort(u.Hostname(), fmt.Sprint(port))
}

// natsURL is where each host reaches NATS: NATSURL, or the host of URL on the
// port of NATS.
func (in UpdateInput) natsURL() string {
	return cmp.Or(in.NATSURL, natsURL(in.URL, nil))
}

// controllerConfig is the config of the controller: its key directory, the
// URL where a person reaches its API and its UI, TLS as the scheme of the URL
// says, with the credentials of NATS, the paths of each copy, and the tracing
// of t. nats is the config of the NATS of this host, or nil.
func controllerConfig(
	creds bool,
	url string,
	nats map[string]any,
	t tracing,
) fileItem {
	join := map[string]any{}
	controller := map[string]any{"pki": map[string]any{cfgKeyDir: ControllerKeyDir}}
	if url != "" {
		// The controller serves TLS by default, with a self-signed
		// certificate that names the host of the URL: an http URL turns it
		// off, so the controller serves what the URL says.
		controller["api"] = map[string]any{
			"url": url,
			"tls": map[string]any{cfgEnabled: strings.HasPrefix(url, "https://")},
		}
		controller["ui"] = map[string]any{"url": url}
		// The join string of each agent carries where it reaches NATS:
		// the host of the URL, on the port of NATS.
		if u := natsURL(url, nats); u != "" {
			join["urls"] = []string{u}
		}
	}
	if creds {
		path := func(name string) string { return filepath.Join(controllerAuth, name) }
		controller["nats"] = map[string]any{"auth": map[string]any{
			"type": "creds", "creds_file": path(controllerCreds),
		}}
		join["scoped"] = true
		join["signing_key_file"] = path(agentSigning)
		join["join_signing_key_file"] = path(joinSigning)
		join["controller_key_signing_key_file"] = path(ckSigning)
		join["revocation"] = map[string]any{
			"account_jwt_file":          path(accountJWT),
			"operator_signing_key_file": path(operatorSigning),
			"system_creds_file":         path(systemCreds),
		}
	}
	if len(join) > 0 {
		controller["join"] = join
	}

	return fileItem{
		path: ControllerConfig, mode: "0600",
		body:  encode(t.into(map[string]any{cmdController: controller})),
		owner: initsys.ControllerUser, group: initsys.ControllerUser, config: true,
	}
}

// tracing is where a component sends its traces: the OTLP endpoint, and the
// TLS of the connection, as telemetry.tracing of its config has them.
type tracing struct {
	endpoint   string
	tls        bool
	serverName string
	caFile     string
}

// tracing is the tracing of the config of each component of in.
func (in UpdateInput) tracing() tracing {
	return tracing{
		endpoint: in.Tracing, tls: in.TracingTLS,
		serverName: in.TracingServerName, caFile: in.TracingCAFile,
	}
}

// into adds telemetry.tracing of t to cfg, the config of a component, when
// t has an endpoint, and gives cfg.
func (t tracing) into(
	cfg map[string]any,
) map[string]any {
	if t.endpoint == "" {
		return cfg
	}
	trace := map[string]any{cfgEnabled: true, "exporter": "otlp", "otlp_endpoint": t.endpoint}
	if t.tls || t.serverName != "" || t.caFile != "" {
		tls := map[string]any{cfgEnabled: t.tls}
		if t.serverName != "" {
			tls["server_name"] = t.serverName
		}
		if t.caFile != "" {
			tls["ca_file"] = t.caFile
		}
		trace["tls"] = tls
	}
	cfg["telemetry"] = map[string]any{"tracing": trace}

	return cfg
}

// The servers whose certificate and key a unit can load as credentials.
const (
	ServerAPI  = "api"
	ServerNATS = "nats"
)

// Service is the service of component c, as Result.Restarted names it.
func Service(
	c Part,
) string {
	return "osapi-" + unitOf[c]
}

// Unit is the systemd unit of the service of component c.
func Unit(
	c Part,
) string {
	return Service(c) + ".service"
}

// CredentialsDir is the directory where systemd puts the credentials that
// the unit of component c loads, for the user of the unit only.
func CredentialsDir(
	c Part,
) string {
	return filepath.Join("/run/credentials", Unit(c))
}

// CertCredential is the name of the credential of the certificate of
// server s.
func CertCredential(
	s string,
) string {
	return s + ".crt"
}

// KeyCredential is the name of the credential of the key of server s.
func KeyCredential(
	s string,
) string {
	return s + ".key"
}

// CredentialKeys are the keys of the TLS of the config of component c that
// name the credentials of its unit, for each server of servers whose
// certificate and key the unit loads as CertCredential and KeyCredential, in
// CredentialsDir. The controller has the keys of NATS only when NATS runs on
// its host (withNATS): it reads them to tell which certificate NATS serves.
func CredentialKeys(
	c Part,
	servers []string,
	withNATS bool,
) map[string]string {
	keys := map[string]string{}
	dir := CredentialsDir(c)
	for _, s := range servers {
		var at string
		switch {
		case s == ServerAPI && c == Controller:
			at = "controller.api.tls."
		case s == ServerNATS && (c == NATS || c == Controller && withNATS):
			at = "nats.server.tls."
		default:
			continue
		}
		keys[at+"cert_file"] = filepath.Join(dir, CertCredential(s))
		keys[at+"key_file"] = filepath.Join(dir, KeyCredential(s))
	}

	return keys
}

// agentConfig is the config of an agent that joins: the join string, the
// key directory, the labels of the host, and the tracing of t, when it has
// an endpoint. The join string is used one time: after the join, the
// agent reads its key directory.
func agentConfig(
	join string,
	labels map[string]string,
	t tracing,
) fileItem {
	agent := map[string]any{"join": join, "pki": map[string]any{cfgKeyDir: AgentKeyDir}}
	if len(labels) > 0 {
		agent["labels"] = labels
	}

	return fileItem{
		path: AgentConfig, body: encode(t.into(map[string]any{cfgAgent: agent})), mode: "0600",
		owner: initsys.AgentUser, group: initsys.AgentUser, config: true,
	}
}

// owned are the keys of the config of the agent that the install sets from
// its input. In a config that the host has, each key gets the value of a new
// config, or goes away when a new config has none. The other keys stay,
// such as the join string, the key directory and the NATS settings.
var owned = [][]string{{cfgAgent, "labels"}, {"telemetry", "tracing"}}

// valueAt is the value at path in m, or nil.
func valueAt(
	m map[string]any,
	path []string,
) any {
	var v any = m
	for _, k := range path {
		next, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = next[k]
	}

	return v
}

// setKey sets the value at path in m to v, and removes it when v is nil.
func setKey(
	m map[string]any,
	path []string,
	v any,
) {
	last := len(path) - 1
	for _, k := range path[:last] {
		next, ok := m[k].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[k] = next
		}
		m = next
	}
	if v == nil {
		delete(m, path[last])

		return
	}
	m[path[last]] = v
}

// encode is cfg, the config of a component, as YAML with the header of the
// install above it.
func encode(
	cfg map[string]any,
) []byte {
	body, _ := yaml.Marshal(cfg)

	return append([]byte("# "+header[0]+"\n"), body...)
}

// unitArgs are the values of a config of the agent that its units give:
// the flags of the root broker, which reads no config, and
// agent.shutdown_timeout to the stop of the agent. The flags of the broker
// are agent.broker.runtime and behaviors.managedfile.staging, thus the copy
// step reads the staging directory that the agent writes.
type unitArgs struct {
	broker   []string
	shutdown string
}

// unitArgsOf is the unitArgs of body, a config of the agent, with the
// default of each key that body does not set, or the error of a body that
// does not decode.
func unitArgsOf(
	body []byte,
) (unitArgs, error) {
	c, err := config.Decode(body)
	if err != nil {
		return unitArgs{}, fmt.Errorf("the settings of the units of %s: %w", AgentConfig, err)
	}
	// The registry of the binary has managedfile and its settings.
	staged, _ := c.Settings("behaviors." + managedfile.Name).(managedfile.Settings)

	return unitArgs{
		broker: []string{
			"--runtime", c.Agent.Broker.Runtime, privileged.StagingFlag, staged.Staging,
		},
		shutdown: c.Agent.ShutdownTimeout,
	}, nil
}

// decode is the map of body, a config that encode wrote, and the error of
// a body that is not a YAML map.
func decode(
	body []byte,
) (map[string]any, error) {
	out := map[string]any{}
	err := yaml.Unmarshal(body, &out)

	return out, err
}

// natsUnits is the unit of NATS, with the lines of limits. A start of it
// returns when NATS is ready, after it signed its credentials: the install
// then copies them.
func natsUnits(
	bin string,
	limits []string,
) []unit {
	return []unit{{natsUnit, initsys.SystemdUnit(initsys.Service{
		Name: "osapi-" + natsUnit, Description: "osapi NATS server",
		Args:    []string{bin, "-f", NATSConfig, cmdNATS, cmdStart},
		Header:  header,
		Sandbox: append([]string{"Type=notify"}, initsys.NATSSandbox()...),
		Limits:  limits,
	})}}
}

// controllerUnits are the units of the signer and of the controller, the
// controller last. The controller starts after the signer, which holds its
// keys, and a stop or a restart of the controller does the same to the
// signer. withNATS is whether NATS runs on this host: then the controller
// starts after it. limits are the lines of the limits of the controller; the
// signer is in osapi.slice with no limit of its own.
func controllerUnits(
	bin string,
	withNATS bool,
	limits []string,
) []unit {
	controller := "osapi-" + controllerUnit + ".service"
	signer := initsys.Service{
		Name: "osapi-" + signerUnit, Description: "osapi signer",
		Args:    []string{bin, "-f", SignerConfig, cmdController, cmdSigner, cmdStart},
		Header:  header,
		Sandbox: append([]string{"Type=notify"}, initsys.SignerSandbox()...),
		PartOf:  controller,
		Limits:  signerLimits(limits),
	}
	s := initsys.Service{
		Name: "osapi-" + controllerUnit, Description: "osapi controller",
		Args:    []string{bin, "-f", ControllerConfig, cmdController, cmdStart},
		Header:  header,
		Sandbox: initsys.ControllerSandbox(),
		Needs:   []string{"osapi-" + signerUnit + ".service"},
		Limits:  limits,
	}
	if withNATS {
		s.Needs = append(s.Needs, "osapi-"+natsUnit+".service")
	}

	return []unit{
		{signerUnit, initsys.SystemdUnit(signer)},
		{controllerUnit, initsys.SystemdUnit(s)},
	}
}

// signerLimits are the lines of the limits of the signer, from limits, those
// of the controller: osapi.slice, and the namespace of the journal when the
// controller logs into it. The signer has no map of its own.
func signerLimits(
	limits []string,
) []string {
	lines := []string{initsys.SliceLine}
	if slices.Contains(limits, initsys.NamespaceLine) {
		lines = append(lines, initsys.NamespaceLine)
	}

	return lines
}

// agentUnits are the units of the agent, the root broker and the rescue,
// the agent last. groups are the groups of the enabled behaviors, which
// the agent joins. args are the values of the config of the agent that the
// units give, unitArgsOf: the flags of the broker, which reads no config,
// and agent.shutdown_timeout: systemd waits 1m more for a stop of the
// agent, so the agent cuts its jobs before systemd kills it. limits are the
// lines of the limits of the agent; the rescue is in osapi.slice with no
// limit of its own, and the broker in osapi-work.slice.
func agentUnits(
	bin string,
	groups []string,
	args unitArgs,
	limits []string,
) []unit {
	agent := initsys.Service{
		Name: "osapi-" + agentUnit, Description: "osapi agent",
		Args:   []string{bin, "-f", AgentConfig, cmdAgent, cmdStart},
		Header: header,
		Limits: limits,
	}
	slice := []string{initsys.SliceLine}
	agent.Sandbox = initsys.AgentSandbox(groups)
	if d, err := time.ParseDuration(args.shutdown); err == nil {
		agent.Sandbox = append(agent.Sandbox,
			fmt.Sprintf("TimeoutStopSec=%d", int((d+time.Minute).Seconds())))
	}
	// The agent gets root only through the broker: start its socket first.
	agent.Needs = []string{initsys.BrokerSocketName}

	return []unit{
		{brokerSocket, initsys.BrokerSocket(privileged.Socket, header)},
		{
			unitName(initsys.BrokerServiceName[:len(initsys.BrokerServiceName)-len(".service")]),
			initsys.BrokerService(bin, args.broker, header),
		},
		{rescueBootUnit, initsys.SystemdOneshot(initsys.Service{
			Name:        "osapi-" + rescueBootUnit,
			Description: "osapi rescue of the pending changes at boot",
			Args:        []string{bin, "-f", AgentConfig, cmdAgent, cmdRescue, "--all"},
			Header:      header,
			Limits:      slice,
		}, "osapi-"+agentUnit)},
		{unitName(rescue.TemplateUnit), initsys.SystemdInstance(initsys.Service{
			Name: rescue.TemplateUnit, Description: "osapi rescue of job",
			Args:   []string{bin, "-f", AgentConfig, cmdAgent, cmdRescue, "--wait"},
			Header: header,
			Limits: slice,
		}, "--job", "Type=notify", "Restart=on-failure")},
		{unitName(rescue.CheckTemplate), initsys.SystemdInstance(initsys.Service{
			Name: rescue.CheckTemplate, Description: "osapi check of the config of job",
			Args:   []string{bin, "-f", AgentConfig, cmdAgent, cmdRescue, "--check"},
			Header: header,
			Limits: slice,
		}, "--job", "Type=oneshot")},
		{agentUnit, initsys.SystemdUnit(agent)},
	}
}

// enabledList is the enabled list of the root broker, with names.
func enabledList(
	names []string,
) fileItem {
	return fileItem{
		path: privileged.EnabledPath, body: privileged.FormatEnabled(names), mode: "0644",
		owner: superuser, group: superuser,
	}
}
