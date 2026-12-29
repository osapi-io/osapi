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

package cluster

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/viper"

	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/tlspolicy"
	"github.com/osapi-io/osapi/pkg/sdk/client"
)

// newCluster is how a role gets a different host.
const newCluster = "NATS and the controller do not move to a different host. A different host " +
	"needs a new cluster: run osapi cluster reset with the old file, then osapi cluster apply. " +
	"When a host of the old file is gone, first put the new host in its place in that file"

// moved is the refusal of a file that gives the role r, which the host at
// have has, to the host at want.
func moved(
	r Role,
	have string,
	want string,
) error {
	return fmt.Errorf("the host %s has the role %s, and the file gives it to %s: %s",
		have, r, want, newCluster)
}

// storedWait is how long apply waits for the stored spec: a controller that
// is gone does not answer.
const storedWait = 10 * time.Second

// checkStored refuses f when the spec of the controller that path, the config
// of the CLI, reaches has NATS or the controller at another address. A spec
// that it cannot read, such as at the first run, refuses nothing: checkKeys
// then finds a role that moves. It gives the client of that controller when
// it answered, which signs each binary before the run copies it to a host.
func checkStored(
	ctx context.Context,
	d Deps,
	f File,
	path string,
) (*client.Client, error) {
	c, ok := storedClient(d, path)
	if !ok {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, storedWait)
	defer cancel()
	got, err := c.Cluster.Get(ctx)
	if err != nil {
		return nil, nil //nolint:nilerr // checkKeys looks on the hosts
	}
	for _, r := range []Role{RoleController, RoleNATS} {
		want := f.Hosts.with(r)
		for _, h := range got.Data.Spec.Hosts {
			if !slices.Contains(h.Roles, client.HostRole(r)) ||
				hostOf(h.Address) == hostOf(want.Address) {
				continue
			}
			err := fmt.Errorf("%s: %w", path, moved(r, h.Address, want.Address))
			if r == RoleController {
				// The address of NATS on a host of its own is in each config.
				err = fmt.Errorf(
					"%w. When it is the same host with a new address, first write that "+
						"address in the spec with osapi client cluster update",
					err,
				)
			}

			return nil, err
		}
	}

	return c, nil
}

// storedClient is the client of the controller that the config of the CLI at
// path names, and whether path names one.
func storedClient(
	d Deps,
	path string,
) (*client.Client, bool) {
	data, err := d.FS.ReadFile(path)
	if err != nil {
		return nil, false
	}
	v := viper.New()
	v.SetConfigType("yaml")
	err = v.ReadConfig(bytes.NewReader(data))
	url := v.GetString("controller.client.url")
	if err != nil || url == "" {
		return nil, false
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	if pin := v.GetString("controller.client.tls.fingerprint"); pin != "" {
		t.TLSClientConfig = tlspolicy.Pinned(pin, errPin)
	}

	return d.Client(url, v.GetString("controller.client.security.bearer_token"), t), true
}

// natsKeys are the files that NATS makes at its first start, of which each
// config makes one or more, natsTrusts is the key of the controller that NATS
// trusts, and controllerKeys are the key of the controller: in the key
// directory of its signer, or in its own key directory, where an older
// install kept it and from where the signer takes it at its next start.
var (
	natsKeys = []string{
		filepath.Join(natsAuth, "operator.nk"),
		filepath.Join(install.NATSKeyDir, "jetstream", "jetstream.key"),
		filepath.Join(config.NATSTLSDir(install.NATSKeyDir), "nats.key"),
	}
	natsTrusts     = config.NATSControllerKey(install.NATSKeyDir)
	controllerKeys = []string{
		filepath.Join(install.SignerDir, "controller.skey"),
		filepath.Join(install.ControllerKeyDir, "controller.skey"),
	}

	// oldKeys are the key files of an osapi from before the hybrid suite,
	// which this build does not read.
	oldKeys = []string{
		filepath.Join(install.ControllerKeyDir, "controller.key"),
		filepath.Join(install.AgentKeyDir, "agent.key"),
		filepath.Join(install.AgentKeyDir, "agent.ekey"),
	}
)

// oldFormat is the refusal of a host that has the key file path of an osapi
// from before the hybrid suite.
func oldFormat(
	host string,
	path string,
) error {
	return fmt.Errorf("the host %s has %s, a key of an older format from before the hybrid "+
		"keys, and this build does not take it. The cluster needs a new install: run osapi "+
		"cluster reset with this file, then osapi cluster apply", host, path)
}

// checkKeys refuses f when a host of shells has a key of an older format, the
// keys of NATS or of the controller and not its role, or when the keys of the
// one show that the other was on a different host. It changes no host.
func checkKeys(
	ctx context.Context,
	f File,
	shells map[string]Shell,
) error {
	nats, controller := f.Hosts.with(RoleNATS), f.Hosts.with(RoleController)
	var hasNATS, trusts, hasController bool
	for _, h := range f.ordered() {
		sh, ok := shells[h.Address]
		if !ok {
			continue
		}
		have, err := exist(ctx, sh, h.Address,
			slices.Concat(natsKeys, []string{natsTrusts}, controllerKeys, oldKeys)...)
		if err != nil {
			return err
		}
		for _, k := range oldKeys {
			if have[k] {
				return oldFormat(h.Address, k)
			}
		}
		ofNATS := slices.ContainsFunc(natsKeys, func(k string) bool { return have[k] })
		if ofNATS && !h.has(RoleNATS) {
			return moved(RoleNATS, h.Address, nats.Address)
		}
		ofController := slices.ContainsFunc(controllerKeys, func(k string) bool { return have[k] })
		if ofController && !h.has(RoleController) {
			return moved(RoleController, h.Address, controller.Address)
		}
		hasNATS = hasNATS || ofNATS
		trusts = trusts || have[natsTrusts]
		hasController = hasController || ofController
	}
	if hasController && !hasNATS {
		return fmt.Errorf("the host %s has the role controller, and its NATS is not on %s: %s",
			controller.Address, nats.Address, newCluster)
	}
	if trusts && !hasController {
		return fmt.Errorf("the host %s has the role nats, and its controller is not on %s: %s",
			nats.Address, controller.Address, newCluster)
	}

	return nil
}

// exist are the paths that are on host, as root sees them.
func exist(
	ctx context.Context,
	sh Shell,
	host string,
	paths ...string,
) (map[string]bool, error) {
	res, err := run(ctx, sh, host, append([]string{
		sudoProgram, "-n", "sh", "-c",
		`for f in "$@"; do if [ -e "$f" ]; then echo "$f"; fi; done`, "sh",
	}, paths...), nil)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for line := range strings.Lines(string(res.Stdout)) {
		out[strings.TrimSpace(line)] = true
	}

	return out, nil
}

// startNATS puts osapi of this build on the host of NATS, h, which has no
// controller, installs NATS there, and gives what the controller takes from
// it, as --nats-auth of osapi install reads it, and whether it changed h.
func startNATS(
	ctx context.Context,
	f File,
	st *store,
	h Host,
	sh Shell,
) ([]byte, bool, error) {
	copied, err := put(ctx, st, sh, h.Address)
	if err != nil {
		return nil, false, err
	}
	args, again, dropped, err := credentials(ctx, f, h, sh, RoleNATS)
	if err != nil {
		return nil, false, err
	}
	args = slices.Concat(args, []string{"--nats", "--nats-url", f.natsURL()},
		tracingArgs(f.Tracing), st.unsignedArgs())
	installed, err := runInstall(ctx, sh, h.Address, args, nil, again)
	if err != nil {
		return nil, false, err
	}
	auth, err := natsFiles(ctx, sh, h.Address)

	return auth, copied || dropped || installed, err
}

// dropIn is the drop-in that apply writes for the unit of role r.
func dropIn(
	r Role,
) string {
	return filepath.Join(
		initsys.SystemdDir,
		install.Unit(install.Part(r))+".d",
		"osapi-cluster.conf",
	)
}

// writeDropIn writes its standard input to the drop-in $1 of the unit $2 when
// the drop-in differs, reloads systemd, and prints changed. Each argument after
// $3, the credentials directory of the unit, is name=path, a credential that
// the drop-in loads. When the unit runs and the copy in $3 of a credential
// differs from its path, it prints again. Thus the files of the host decide the
// restart: a renewed certificate, and a drop-in of an earlier run that stopped
// before the restart.
const writeDropIn = `umask 022 && d="$1" && u="$2" && run="$3" && shift 3 && ` +
	`mkdir -p "${d%/*}" && cat > "$d.new" && ` +
	`if cmp -s "$d.new" "$d"; then rm -f "$d.new"; else mv -f "$d.new" "$d" && ` +
	`systemctl daemon-reload && echo changed; fi && ` +
	`if systemctl is-active -q "$u"; then for c in "$@"; do ` +
	`if ! cmp -s "${c#*=}" "$run/${c%%=*}"; then echo again; break; fi; done; fi`

// removeDropIns removes each drop-in of its arguments, and its directory when
// that is empty.
const removeDropIns = `for f in "$@"; do rm -f "$f" && if [ -d "${f%/*}" ]; then ` +
	`rmdir --ignore-fail-on-non-empty "${f%/*}"; fi; done`

// credentials writes the drop-in of the unit of each role of roles, nats or
// controller, on h, with the TLS files of f that the unit loads as
// credentials: the controller those of the API, and those of NATS when NATS is
// on its host. It gives the flag of osapi install that names them in the
// configs, the units whose process runs with TLS files that the host no longer
// has, and whether it changed a drop-in or found such a unit.
func credentials(
	ctx context.Context,
	f File,
	h Host,
	sh Shell,
	roles ...Role,
) (args []string, again []string, changed bool, err error) {
	var servers []string
	for _, r := range roles {
		files := map[string]TLSFiles{}
		if r == RoleController && f.TLS.API.CertFile != "" {
			files[install.ServerAPI] = f.TLS.API
		}
		if f.TLS.NATS.CertFile != "" && h.has(RoleNATS) {
			files[install.ServerNATS] = f.TLS.NATS
		}
		if len(files) == 0 {
			continue
		}
		body := "# Written by osapi cluster apply: the TLS files of the cluster file.\n[Service]\n"
		creds := make([]string, 0, 2*len(files))
		for _, s := range slices.Sorted(maps.Keys(files)) {
			cert, key := install.CertCredential(s), install.KeyCredential(s)
			body += "LoadCredential=" + cert + ":" + files[s].CertFile + "\n" +
				"LoadCredential=" + key + ":" + files[s].KeyFile + "\n"
			creds = append(creds, cert+"="+files[s].CertFile, key+"="+files[s].KeyFile)
			if !slices.Contains(servers, s) {
				servers = append(servers, s)
			}
		}
		unit := install.Unit(install.Part(r))
		res, err := run(ctx, sh, h.Address, slices.Concat([]string{
			sudoProgram, "-n", "sh", "-c", writeDropIn, "sh", dropIn(r), unit,
			install.CredentialsDir(install.Part(r)),
		}, creds), []byte(body))
		if err != nil {
			return nil, nil, false, err
		}
		said := strings.Fields(string(res.Stdout))
		changed = changed || len(said) > 0
		if slices.Contains(said, "again") {
			again = append(again, unit)
		}
	}
	if len(servers) > 0 {
		slices.Sort(servers)
		args = []string{"--tls-credentials", strings.Join(servers, ",")}
	}

	return args, again, changed, nil
}

// natsFiles are the files of NATS on host that the controller takes, as a
// JSON object of each name and its content: its credentials, and as nats.crt
// the certificate of NATS, with the next one while it rotates. A NATS with a
// certificate of the operator has no nats.crt. The user of NATS reads each
// file, and no span or error has one.
func natsFiles(
	ctx context.Context,
	sh Shell,
	host string,
) ([]byte, error) {
	dir := config.NATSTLSDir(install.NATSKeyDir)
	cert, _ := config.SelfSignedFiles(dir, "nats")
	next, _ := config.SelfSignedFiles(dir, "nats.next")
	creds := filepath.Join(natsAuth, "controller.creds")
	have, err := exist(ctx, sh, host, creds, next, cert)
	if err != nil {
		return nil, err
	}
	if !have[creds] {
		return nil, fmt.Errorf("on %s: %w", host, errNoAuth)
	}
	files := map[string]string{}
	for _, name := range install.Credentials() {
		data, err := readNATS(ctx, sh, host, filepath.Join(natsAuth, name))
		if err != nil {
			return nil, err
		}
		files[name] = string(data)
	}
	// It reads the next one first, as it becomes nats.crt when NATS switches.
	for _, path := range []string{next, cert} {
		if !have[path] {
			continue
		}
		data, err := readNATS(ctx, sh, host, path)
		if err != nil {
			return nil, err
		}
		files[filepath.Base(cert)] = string(data) + files[filepath.Base(cert)]
	}
	// A map of strings always encodes.
	data, _ := json.Marshal(files) //nolint:errcheck // it always encodes

	return data, nil
}

// errNoAuth is a NATS that makes no credentials for a controller on another
// host to take.
var errNoAuth = errors.New("NATS has no nats-auth, such as with static users, so a controller on " +
	"a different host gets no credentials: give nats and controller to one host, or take " +
	"nats.server.auth out of " + install.NATSConfig)

// trustKey copies controller.pub, the public key of the controller, to the
// host of NATS when NATS does not have it, or has another: NATS reads the file
// again and again, and takes the key with no restart. The signer makes the key
// at the first start of the controller, after its install, and the user of
// the signer reads it.
func trustKey(
	ctx context.Context,
	nats *host,
	controller *host,
) error {
	asSigner := func(words ...string) []string {
		return append([]string{sudoProgram, "-n", "-u", initsys.SignerUser}, words...)
	}
	path := filepath.Join(install.SignerDir, "controller.pub")
	key, err := waitRun(ctx, controller.sh, controller.address, asSigner(head(path)...))
	if err != nil {
		return err
	}
	res, err := try(ctx, nats.sh, nats.address, asNATS(head(natsTrusts)...), nil)
	if err != nil || res.Code == 0 && bytes.Equal(res.Stdout, key) {
		return err
	}
	_, err = run(ctx, nats.sh, nats.address, asNATS("sh", "-c",
		`umask 022 && cat > "$1.new" && mv -f "$1.new" "$1"`, "sh", natsTrusts), key)

	return err
}

// readNATS is the file at path on host, which the user of NATS reads.
func readNATS(
	ctx context.Context,
	sh Shell,
	host string,
	path string,
) ([]byte, error) {
	res, err := run(ctx, sh, host, asNATS(head(path)...), nil)

	return res.Stdout, err
}

// head are the words that print the file at path, at most maxKeyFile bytes:
// the user of a component owns it, and can make it longer.
func head(
	path string,
) []string {
	return []string{"head", "-c", strconv.Itoa(maxKeyFile), path}
}
