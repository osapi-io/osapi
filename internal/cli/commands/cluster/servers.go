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
// then finds a role that moves.
func checkStored(
	ctx context.Context,
	d Deps,
	f File,
	path string,
) error {
	c, ok := storedClient(d, path)
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, storedWait)
	defer cancel()
	got, err := c.Cluster.Get(ctx)
	if err != nil {
		return nil //nolint:nilerr // checkKeys looks on the hosts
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

			return err
		}
	}

	return nil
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
// trusts, and controllerKey is the key of the controller.
var (
	natsKeys = []string{
		filepath.Join(natsAuth, "operator.nk"),
		filepath.Join(install.NATSKeyDir, "jetstream", "jetstream.key"),
		filepath.Join(config.NATSTLSDir(install.NATSKeyDir), "nats.key"),
	}
	natsTrusts    = config.NATSControllerKey(install.NATSKeyDir)
	controllerKey = filepath.Join(install.ControllerKeyDir, "controller.skey")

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
			slices.Concat(natsKeys, []string{natsTrusts, controllerKey}, oldKeys)...)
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
		if have[controllerKey] && !h.has(RoleController) {
			return moved(RoleController, h.Address, controller.Address)
		}
		hasNATS = hasNATS || ofNATS
		trusts = trusts || have[natsTrusts]
		hasController = hasController || have[controllerKey]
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
// it, as --nats-auth of osapi install reads it.
func startNATS(
	ctx context.Context,
	f File,
	st *store,
	h Host,
	sh Shell,
) ([]byte, error) {
	if err := put(ctx, st, sh, h.Address); err != nil {
		return nil, err
	}
	args := append([]string{"--nats", "--nats-url", f.natsURL()}, tracingArgs(f.Tracing)...)
	if err := runInstall(ctx, sh, h.Address, args, nil); err != nil {
		return nil, err
	}

	return natsFiles(ctx, sh, h.Address)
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
// again and again, and takes the key with no restart. The controller makes its
// key at its first start, after its install.
func trustKey(
	ctx context.Context,
	nats *host,
	controller *host,
) error {
	asController := func(words ...string) []string {
		return append([]string{sudoProgram, "-n", "-u", initsys.ControllerUser}, words...)
	}
	path := filepath.Join(install.ControllerKeyDir, "controller.pub")
	key, err := waitRun(ctx, controller.sh, controller.address, asController(head(path)...))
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
