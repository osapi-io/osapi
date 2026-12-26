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

package natsauth

import (
	"context"
	"errors"
	"fmt"
	iofs "io/fs"
	"path/filepath"
	"strings"

	"github.com/avfs/avfs"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/natsauth"
)

// nameOperator is the NATS operator: its command, and the role of its
// files.
const nameOperator = "operator"

// Password makes a user and a password for each osapi role.
func Password(
	ctx context.Context,
	d Deps,
	in CreateInput,
) (CreateOutput, error) {
	return create(ctx, d, in, "password", natsauth.PasswordFiles, natsauth.Password, passwordNext)
}

// Operator makes an operator, an account and a credentials file for each
// osapi role.
func Operator(
	ctx context.Context,
	d Deps,
	in CreateInput,
) (CreateOutput, error) {
	return create(ctx, d, in, nameOperator, natsauth.OperatorFiles, natsauth.Operator, operatorNext)
}

// OperatorUpdate signs the account and the credentials of each osapi role
// again, with the keys that operator create made and the permissions that
// each role has now.
func OperatorUpdate(
	ctx context.Context,
	d Deps,
	in UpdateInput,
) (CreateOutput, error) {
	return write(
		ctx,
		d,
		in.Dir,
		in.Print,
		"natsauth.update",
		nameOperator,
		natsauth.UpdateOperator,
		updateNext,
	)
}

// NKey makes an nkey for each osapi role.
func NKey(
	ctx context.Context,
	d Deps,
	in CreateInput,
) (CreateOutput, error) {
	return create(ctx, d, in, "nkey", natsauth.NKeyFiles, natsauth.NKey, nkeyNext)
}

// The steps after each create and the update, as the NATS page of the docs
// tells them.
var (
	passwordNext = []Step{
		{
			Step: "load the authorization block of nats-server.conf into the config of the NATS server",
		},
		{Step: "give the controller its user, and the join its users, from nats-server.conf"},
		{Step: "osapi nats setup, as the setup user"},
	}
	nkeyNext = []Step{
		{
			Step: "load the authorization block of nats-server.conf into the config of the NATS server",
		},
		{Step: "give the controller controller.nk, as osapi-nats.yaml shows"},
		{Step: "osapi nats setup, with setup.nk"},
	}
	operatorNext = []Step{
		{
			Step: "include resolver.conf in the config of the NATS server, with max_control_line: 32KB",
		},
		{
			Step: "merge osapi-nats.yaml into the config of the controller, without its nats.server part",
		},
		{Step: "osapi nats setup"},
	}
	updateNext = []Step{
		{Step: "restart the NATS server, which reads resolver.conf when it starts"},
		{Step: "restart the controller, for its new credentials"},
	}
)

// create makes in.Dir, mode 0700, and writes the files of fn to it. The
// directory holds the seeds of the keys, so a directory that is there
// already gets the mode 0700 too.
func create(
	ctx context.Context,
	d Deps,
	in CreateInput,
	kind string,
	files []string,
	fn func(context.Context, avfs.VFS, string, string, config.NATS) (natsauth.Result, error),
	next []Step,
) (CreateOutput, error) {
	if err := d.FS.MkdirAll(in.Dir, 0o700); err != nil {
		return CreateOutput{}, fmt.Errorf("make %s: %w", in.Dir, err)
	}
	if !in.Force {
		if err := refuseSetup(d.FS, in.Dir, files); err != nil {
			return CreateOutput{}, err
		}
	}
	if err := d.FS.Chmod(in.Dir, 0o700); err != nil {
		return CreateOutput{}, fmt.Errorf("set the mode of %s: %w", in.Dir, err)
	}

	return write(ctx, d, in.Dir, in.Print, "natsauth.create", kind, fn, next)
}

// refuseSetup is an error that names each of files that dir has: a create
// would replace the keys of a setup that agents use, and their old keys
// are gone. A dir that is not there has none.
func refuseSetup(
	fs avfs.VFS,
	dir string,
	files []string,
) error {
	var there []string
	for _, name := range files {
		_, err := fs.Stat(filepath.Join(dir, name))
		if err == nil {
			there = append(there, name)

			continue
		}
		if !errors.Is(err, iofs.ErrNotExist) {
			return fmt.Errorf("check %s: %w", filepath.Join(dir, name), err)
		}
	}
	if len(there) == 0 {
		return nil
	}

	return fmt.Errorf(
		"%s has a setup (%s): a new one replaces its keys, and each agent must join "+
			"again. Give --force to replace it; operator update signs an operator setup "+
			"again with its keys",
		dir, strings.Join(there, ", "))
}

// write writes the files of fn to dir, and records action in the audit
// log. printServer adds the server's part to the output, and next are the
// steps after it.
func write(
	ctx context.Context,
	d Deps,
	dir string,
	printServer bool,
	action string,
	kind string,
	fn func(context.Context, avfs.VFS, string, string, config.NATS) (natsauth.Result, error),
	next []Step,
) (CreateOutput, error) {
	r, err := fn(ctx, d.FS, dir, d.Config.Controller.NATS.Namespace, d.Config.NATS)
	if err != nil {
		return CreateOutput{}, err
	}
	out := CreateOutput{Files: []Written{}, Next: next}
	for _, f := range r.Files {
		out.Files = append(out.Files, Written{Role: f.Role, Path: f.Path})
	}
	if printServer {
		out.Server = r.Server
	}
	audit.RecordLocal(ctx, d.Audit, action, dir,
		fmt.Sprintf("type=%s files=%d", kind, len(out.Files)))

	return out, nil
}
