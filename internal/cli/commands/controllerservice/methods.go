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

package controllerservice

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/serviceinstall"
)

// serviceName is the name of the unit of the controller.
const serviceName = "osapi-controller"

// natsService is the unit of the NATS server, which the controller starts
// after when NATS runs on its host.
const natsService = "osapi-nats.service"

// ConfigFile is the config file of the controller that install writes.
const ConfigFile = "/etc/osapi/controller.yaml"

// user is the user of the controller.
const user = initsys.ControllerUser

// header is the comment at the top of each file that install writes.
var header = []string{"Written by osapi controller service install."}

// The files of config.NATSAuthDir that the controller uses: its own
// credentials, the credentials of the system account and the signing keys
// of the join and of the revocation. The keys of the operator and of the
// account, and the credentials of setup, stay with NATS.
const (
	controllerCreds = "controller.creds"
	systemCreds     = "system.creds"
	agentSigning    = "agent-signing.nk"
	joinSigning     = "join-signing.nk"
	operatorSigning = "operator-signing.nk"
	accountJWT      = "account.jwt"
	// accountPub is beside the signing key of the join: the controller reads
	// the account of the users that it mints from it.
	accountPub = "account.pub"
)

// credentialsDir is the directory of the copies, in the state of the
// controller.
const credentialsDir = "nats-auth"

// credentialFiles are the files that install copies, in order.
var credentialFiles = []string{
	controllerCreds, systemCreds, agentSigning, joinSigning, accountPub, operatorSigning,
	accountJWT,
}

// Install makes the user and the groups of the controller, the directories
// of its state, a copy of the NATS credentials that it uses when the NATS
// server of this host made them, its config and its unit, starts it, and
// waits for the certificate of its API.
func Install(
	ctx context.Context,
	d Deps,
	in InstallInput,
) (InstallOutput, error) {
	if err := serviceinstall.Check(d.EUID(), d.GOOS); err != nil {
		return InstallOutput{}, err
	}
	bin, err := d.Binary()
	if err != nil {
		return InstallOutput{}, fmt.Errorf("find this binary: %w", err)
	}
	if _, err := d.FS.Stat(d.ConfigFile); err == nil && !in.Force {
		return InstallOutput{}, fmt.Errorf("%s: %w", d.ConfigFile, serviceinstall.ErrExists)
	}
	state := filepath.Dir(d.KeyDir)
	if err := serviceinstall.Accounts(ctx, d.Run, user, state); err != nil {
		return InstallOutput{}, err
	}
	uid, gid, err := serviceinstall.IDs(ctx, d.Output, user)
	if err != nil {
		return InstallOutput{}, err
	}
	if err := stateDirs(ctx, d, uid, gid); err != nil {
		return InstallOutput{}, err
	}
	creds, err := copyCredentials(ctx, d, uid, gid)
	if err != nil {
		return InstallOutput{}, err
	}
	if err := serviceinstall.Write(d.FS, d.ConfigFile, configYAML(d, creds), 0o600); err != nil {
		return InstallOutput{}, err
	}
	if err := d.Run(ctx, "chown", user+":"+user, d.ConfigFile); err != nil {
		return InstallOutput{}, fmt.Errorf("chown %s: %w", d.ConfigFile, err)
	}
	path, body := unit(bin, d.ConfigFile, natsTLS(d))
	if err := serviceinstall.Write(d.FS, path, body, 0o644); err != nil {
		return InstallOutput{}, err
	}
	for _, c := range initsys.SystemdEnable(serviceName) {
		if err := d.Run(ctx, c[0], c[1:]...); err != nil {
			return InstallOutput{}, fmt.Errorf("%s: %w", strings.Join(c, " "), err)
		}
	}
	out := InstallOutput{Service: path, ConfigFile: d.ConfigFile, Credentials: creds}
	cert, _ := config.SelfSignedFiles(d.KeyDir, "api")
	out.Ready = d.Wait(ctx, cert)
	if out.Ready {
		out.Next = "osapi controller token generate -r admin -u <you>, on this host"
	} else {
		out.Next = "the controller has not made its certificate yet: read the log of the service"
	}

	return out, nil
}

// Uninstall stops the service and removes its unit, and with Purge the
// config file and the state of the controller.
func Uninstall(
	ctx context.Context,
	d Deps,
	in UninstallInput,
) (UninstallOutput, error) {
	if err := serviceinstall.Check(d.EUID(), d.GOOS); err != nil {
		return UninstallOutput{}, err
	}
	// A service that is not running is not an error: uninstall ends with
	// none, whatever it found.
	for _, c := range initsys.SystemdDisable(serviceName) {
		_ = d.Run(ctx, c[0], c[1:]...)
	}
	files := []string{initsys.SystemdPath(serviceName)}
	if in.Purge {
		files = append(files, d.ConfigFile, filepath.Dir(d.KeyDir))
	}
	out := UninstallOutput{Removed: []string{}}
	for _, f := range files {
		if _, err := d.FS.Stat(f); err != nil {
			continue
		}
		if err := d.FS.RemoveAll(f); err != nil {
			return out, fmt.Errorf("remove %s: %w", f, err)
		}
		out.Removed = append(out.Removed, f)
	}

	return out, nil
}

// stateDirs makes the state directory of the controller and its key
// directory, and the directory of root above them. Each directory is made
// through descriptors, and a link there is refused. An existing directory
// gets its owner and its mode again.
func stateDirs(
	ctx context.Context,
	d Deps,
	uid int,
	gid int,
) error {
	state := filepath.Dir(d.KeyDir)
	base := filepath.Dir(state)
	if err := d.FS.MkdirAll(filepath.Dir(base), 0o755); err != nil {
		return fmt.Errorf("make %s: %w", filepath.Dir(base), err)
	}
	dirs := []struct {
		path     string
		mode     uint32
		uid, gid int
	}{
		{base, 0o755, 0, 0},
		{state, 0o700, uid, gid},
		{d.KeyDir, 0o700, uid, gid},
	}
	for _, dir := range dirs {
		if err := d.MakeDir(ctx, dir.path, dir.mode, dir.uid, dir.gid); err != nil {
			return err
		}
	}

	return nil
}

// copyCredentials copies the NATS files that the controller uses from
// config.NATSAuthDir of the NATS server of this host into nats-auth of the
// state of the controller, which the controller owns, and gives their
// paths. It copies nothing, and gives none, when NATS made no operator
// there, such as with static users or with NATS on another host. NATS and
// the controller each own the directory that holds the files, so each file
// is read and written through descriptors, and a link is refused.
func copyCredentials(
	ctx context.Context,
	d Deps,
	uid int,
	gid int,
) ([]string, error) {
	src := config.NATSAuthDir(d.NATSKeyDir)
	if _, err := d.FS.Stat(filepath.Join(src, controllerCreds)); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("read the credentials of NATS: %w", err)
	}
	dst := filepath.Join(filepath.Dir(d.KeyDir), credentialsDir)
	if err := d.MakeDir(ctx, dst, 0o700, uid, gid); err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(credentialFiles))
	for _, name := range credentialFiles {
		data, err := d.ReadFile(ctx, src, name)
		if err != nil {
			return nil, err
		}
		if err := d.WriteFile(ctx, dst, name, data, 0o600, uid, gid); err != nil {
			return nil, err
		}
		paths = append(paths, filepath.Join(dst, name))
	}

	return paths, nil
}

// natsTLS is the directory of the certificate of the NATS server of this
// host, or "" when there is none.
func natsTLS(
	d Deps,
) string {
	dir := config.NATSTLSDir(d.NATSKeyDir)
	if info, err := d.FS.Stat(dir); err != nil || !info.IsDir() {
		return ""
	}

	return dir
}

// configYAML is the config of the controller: its key directory, and, with
// creds, the NATS credentials and the signing keys that install copied.
// Each other key has its default.
func configYAML(
	d Deps,
	creds []string,
) []byte {
	controller := map[string]any{"pki": map[string]any{"key_dir": d.KeyDir}}
	if len(creds) > 0 {
		dir := filepath.Dir(creds[0])
		file := func(name string) string { return filepath.Join(dir, name) }
		controller["nats"] = map[string]any{"auth": map[string]any{
			"type": "creds", "creds_file": file(controllerCreds),
		}}
		controller["join"] = map[string]any{
			"scoped":                true,
			"signing_key_file":      file(agentSigning),
			"join_signing_key_file": file(joinSigning),
			"revocation": map[string]any{
				"account_jwt_file":          file(accountJWT),
				"operator_signing_key_file": file(operatorSigning),
				"system_creds_file":         file(systemCreds),
			},
		}
	}
	// Maps of strings and booleans marshal with no error.
	out, _ := yaml.Marshal(map[string]any{"controller": controller})

	return append([]byte("# "+header[0]+"\n"), out...)
}

// unit is the path and the body of the unit of the controller. With natsTLS,
// NATS runs on this host: the controller starts after it, joins its group
// and may write the directory of its certificate.
func unit(
	bin string,
	configFile string,
	natsTLS string,
) (string, []byte) {
	s := initsys.Service{
		Name: serviceName, Description: "osapi controller",
		Args:    []string{bin, "-f", configFile, "controller", "start"},
		Header:  header,
		Sandbox: initsys.ControllerSandbox(natsTLS),
	}
	if natsTLS != "" {
		s.Needs = []string{natsService}
	}

	return initsys.SystemdPath(serviceName), initsys.SystemdUnit(s)
}
