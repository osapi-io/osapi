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

package natsservice

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/serviceinstall"
)

// serviceName is the name of the unit of the NATS server.
const serviceName = "osapi-nats"

// ConfigFile is the config file of the NATS server that install writes.
const ConfigFile = "/etc/osapi/nats.yaml"

// user is the user of the NATS server.
const user = initsys.NATSUser

// header is the comment at the top of each file that install writes.
var header = []string{"Written by osapi nats service install."}

// Install makes the user and the groups of the NATS server, writes its
// config and the directories of its state, writes its unit, starts it, and
// waits for the certificate that the server makes at its first start.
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
	if err := serviceinstall.Accounts(ctx, d.Run, user, d.StoreDir); err != nil {
		return InstallOutput{}, err
	}
	if err := serviceinstall.Write(d.FS, d.ConfigFile, configYAML(d), 0o600); err != nil {
		return InstallOutput{}, err
	}
	if err := d.Run(ctx, "chown", user+":"+user, d.ConfigFile); err != nil {
		return InstallOutput{}, fmt.Errorf("chown %s: %w", d.ConfigFile, err)
	}
	if err := stateDirs(ctx, d); err != nil {
		return InstallOutput{}, err
	}
	path, body := unit(bin, d.ConfigFile)
	if err := serviceinstall.Write(d.FS, path, body, 0o644); err != nil {
		return InstallOutput{}, err
	}
	for _, c := range initsys.SystemdEnable(serviceName) {
		if err := d.Run(ctx, c[0], c[1:]...); err != nil {
			return InstallOutput{}, fmt.Errorf("%s: %w", strings.Join(c, " "), err)
		}
	}
	out := InstallOutput{Service: path, ConfigFile: d.ConfigFile}
	cert, _ := config.SelfSignedFiles(config.NATSTLSDir(d.KeyDir), "nats")
	out.Ready = d.Wait(ctx, cert)
	if out.Ready {
		out.Next = "osapi controller service install, on this host"
	} else {
		out.Next = "the server has not made its certificate yet: read the log of the service"
	}

	return out, nil
}

// Uninstall stops the service and removes its unit, and with Purge the
// config file and the state of the server.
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
		files = append(files, d.ConfigFile, d.StoreDir)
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

// stateDirs makes the state directory of the server, its key directory and
// the directory of its certificate, and the directory of root above them.
// The controller passes through the state and the key directory to the
// certificate, which it rotates: the directory of the certificate has the
// group of the server, which the controller's unit joins, and the
// set-group-ID bit gives each new file that group. Each directory is made
// through descriptors, and a link there is refused. An existing directory
// gets its owner and its mode again.
func stateDirs(
	ctx context.Context,
	d Deps,
) error {
	uid, gid, err := serviceinstall.IDs(ctx, d.Output, user)
	if err != nil {
		return err
	}
	base := filepath.Dir(d.StoreDir)
	if err := d.FS.MkdirAll(filepath.Dir(base), 0o755); err != nil {
		return fmt.Errorf("make %s: %w", filepath.Dir(base), err)
	}
	dirs := []struct {
		path     string
		mode     uint32
		uid, gid int
	}{
		{base, 0o755, 0, 0},
		{d.StoreDir, 0o711, uid, gid},
		{d.KeyDir, 0o711, uid, gid},
		{config.NATSTLSDir(d.KeyDir), 0o2770, uid, gid},
	}
	for _, dir := range dirs {
		if err := d.MakeDir(ctx, dir.path, dir.mode, dir.uid, dir.gid); err != nil {
			return err
		}
	}

	return nil
}

// configYAML is the config of the server: the directories of its store and
// of its keys. Each other key has its default.
func configYAML(
	d Deps,
) []byte {
	// Maps of strings marshal with no error.
	out, _ := yaml.Marshal(map[string]any{"nats": map[string]any{"server": map[string]any{
		"store_dir": d.StoreDir, "key_dir": d.KeyDir,
	}}})

	return append([]byte("# "+header[0]+"\n"), out...)
}

// unit is the path and the body of the unit of the server.
func unit(
	bin string,
	configFile string,
) (string, []byte) {
	return initsys.SystemdPath(serviceName), initsys.SystemdUnit(initsys.Service{
		Name: serviceName, Description: "osapi NATS server",
		Args:    []string{bin, "-f", configFile, "nats", "start"},
		Header:  header,
		Sandbox: initsys.NATSSandbox(),
	})
}
