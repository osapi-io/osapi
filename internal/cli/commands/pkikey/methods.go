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

package pkikey

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/bus/storekey"
	"github.com/osapi-io/osapi/internal/controller/keyrotation"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/secret/vault/natsvault"
)

// Errors of the key commands.
var (
	ErrNoKey    = errors.New("no key with this name: list shows each")
	ErrNotMade  = errors.New("not made")
	ErrExists   = errors.New("the key exists")
	ErrNoCreate = errors.New("osapi pki key create does not make this key")
)

// List is each key of osapi on this host, with its state.
func List(
	_ context.Context,
	d Deps,
	_ ListInput,
) (ListOutput, error) {
	return ListOutput{Items: Keys(d)}, nil
}

// Keys is each key of osapi on this host. A key that cannot be read is in
// the list too, with its state.
func Keys(
	d Deps,
) []Key {
	srcs := sources(d)
	out := make([]Key, 0, len(srcs))
	for _, s := range srcs {
		out = append(out, read(d, s))
	}

	return out
}

// Get is one key in full. The agent's signing key has the machine ID of
// this machine, and the command that admits it.
func Get(
	_ context.Context,
	d Deps,
	in GetInput,
) (Key, error) {
	s, err := find(d, in.Name)
	if err != nil {
		return Key{}, err
	}
	k := read(d, s)
	if k.State == StateNotMade {
		how := "make it with osapi pki key create --name " + s.name
		if s.typ == typeJetStream {
			how = "NATS makes it at its first start"
		}

		return Key{}, fmt.Errorf("%s is not on this host: %s; %s: %w",
			s.name, s.component, how, ErrNotMade)
	}
	if s.name == agentName && k.State == StateOK && k.Fingerprint != "" && d.Identity != nil {
		if ident, err := d.Identity(); err == nil {
			k.MachineID = ident.MachineID
			k.Admit = fmt.Sprintf("osapi client admission admit --machine-id %s --fingerprint %s",
				ident.MachineID, k.Fingerprint)
		}
	}

	return k, nil
}

// Create makes the key with the name. It refuses a key that is there: a new
// key in its place is a rotation, and only a vault key rotates. It refuses
// the JetStream key, which NATS makes at its first start.
func Create(
	ctx context.Context,
	d Deps,
	in CreateInput,
) (CreateOutput, error) {
	s, err := find(d, in.Name)
	if err != nil {
		return CreateOutput{}, err
	}
	if s.typ == typeJetStream {
		return CreateOutput{}, fmt.Errorf("%s: %w: NATS makes it at its first start, when "+
			"nats.server.jetstream.key_file names a file that does not exist", s.name, ErrNoCreate)
	}
	if s.typ == typeAgentEKey {
		// The two keys of the agent are made together.
		//nolint:errcheck // sources always has the key of the agent
		s, _ = find(d, agentName)
	}
	switch k := read(d, s); {
	case k.State == StateNotMade:
	case k.State == StateOK && s.name == agentName && halfAgent(d):
		// An agent made before it had an encryption key gets it now.
	case k.State == StateOK:
		return CreateOutput{}, fmt.Errorf("%s: %w: %s", s.name, ErrExists, rotateHint(s))
	default:
		return CreateOutput{}, fmt.Errorf(
			"%s is %s: osapi does not replace a key that it cannot read",
			s.name,
			k.State,
		)
	}
	switch s.typ {
	case typeSigning:
		opts := []pki.Option{}
		if s.name == agentName {
			opts = append(opts, pki.WithEncryptionKey())
		} else {
			opts = append(opts, pki.WithAdminRead())
		}
		if err := pki.New(d.FS, s.dir, s.prefix, opts...).LoadOrGenerate(ctx); err != nil {
			return CreateOutput{}, fmt.Errorf("make the %s key in %s: %w", s.name, s.dir, err)
		}
	default:
		if s.file == "" {
			return CreateOutput{}, fmt.Errorf(
				"vault %q has no key_file: set it to the file to write, "+
					"or put the key in its key_env",
				strings.TrimPrefix(s.name, vaultPrefix),
			)
		}
		if _, err := natsvault.CreateKey(ctx, d.FS, s.file); err != nil {
			return CreateOutput{}, fmt.Errorf("%s: %w", s.name, err)
		}
	}
	k := read(d, s)
	audit.RecordLocal(ctx, d.Audit, "key.create", s.name, summary(k))

	return CreateOutput{Key: k, Next: createNext(s)}, nil
}

// createNext are the steps after the create of the key of s.
func createNext(
	s source,
) []Step {
	switch {
	case s.name == agentName:
		return agentCreateNext
	case s.typ == typeVault:
		return vaultCreateNext
	default:
		return controllerCreateNext
	}
}

// The steps after a create and a rotation, for each kind of key.
var (
	agentCreateNext = []Step{
		{Step: "admit this machine: osapi pki key get --name agent --json gives the command"},
	}
	vaultCreateNext = []Step{
		{Step: "keep a copy of the key apart from the backup of the values that it encrypts"},
	}
	controllerCreateNext = []Step{
		{Step: "start the controller: it uses this key, and makes none"},
	}
	agentRotateNext = []Step{
		{Step: "in 10 seconds, the running agent uses the new keys: osapi client agent list"},
	}
	controllerRotateNext = []Step{
		{Step: "watch the switch, and the agents that it waits for: osapi client pki key get"},
	}
	vaultRotateNext = []Step{
		{Step: "keep a copy of the new key apart from the backup of the values"},
	}
	jetStreamRotateNext = []Step{
		{Step: "keep a copy of the new key apart from the backup of the store"},
	}
)

// Rotate makes a new key in place of the one with the name. The agent's two
// keys go to the controller, which takes them in place of the admitted ones.
// A vault gets a new key, each value of the vault is encrypted again with
// it, and the old key is dropped. The JetStream store is copied to the key
// in the key file of in.
func Rotate(
	ctx context.Context,
	d Deps,
	in RotateInput,
) (RotateOutput, error) {
	s, err := find(d, in.Name)
	if err != nil {
		return RotateOutput{}, err
	}
	if s.name == agentName || s.typ == typeAgentEKey {
		return rotateAgent(ctx, d)
	}
	if s.name == controllerName {
		return rotateController(ctx, d, s)
	}
	if s.typ == typeJetStream {
		return rotateJetStream(ctx, d, s, in.KeyFile)
	}
	kv, closeKV, err := d.Dial(ctx)
	if err != nil {
		return RotateOutput{}, err
	}
	defer closeKV()
	bucket := ""
	if d.Config.NATS.Secrets.Bucket != "" {
		bucket = job.ApplyNamespaceToInfraName(
			d.Config.Controller.NATS.Namespace, d.Config.NATS.Secrets.Bucket,
		)
	}
	name := strings.TrimPrefix(s.name, vaultPrefix)
	v, err := natsvault.Open(ctx, kv, bucket, name, natsvault.Keys{
		FS: d.FS, File: s.file, Env: s.env, LookupEnv: d.LookupEnv,
	})
	if err != nil {
		return RotateOutput{}, fmt.Errorf("vault %q: %w", name, err)
	}
	_, n, err := natsvault.RotateKey(ctx, v)
	if err != nil {
		return RotateOutput{}, fmt.Errorf("vault %q: %w", name, err)
	}
	k := read(d, s)
	audit.RecordLocal(
		ctx,
		d.Audit,
		"key.rotate",
		s.name,
		fmt.Sprintf("%s values=%d", summary(k), n),
	)

	return RotateOutput{Key: k, Values: n, Next: vaultRotateNext}, nil
}

// rotateJetStream copies the JetStream store to the key in file, which the
// rule jetstream_new_key checked. The audit entry comes after NATS started
// on the new store, or with the code 500 when the rotation failed and put
// the old store back.
func rotateJetStream(
	ctx context.Context,
	d Deps,
	s source,
	file string,
) (RotateOutput, error) {
	data, err := d.FS.ReadFile(file)
	if err != nil {
		return RotateOutput{}, fmt.Errorf("read the new key: %w", err)
	}
	key := strings.TrimSpace(string(data))
	res, err := d.RotateStore(ctx, storekey.Rotation{
		FS: d.FS, StoreDir: d.Config.NATS.Server.StoreDir, KeyFile: s.file,
		NewKey: key, Unit: d.Unit,
	})
	out := RotateOutput{Streams: len(res.Streams), Next: jetStreamRotateNext}
	for _, c := range res.Streams {
		out.Messages += c.Messages
		out.Consumers += c.Consumers
	}
	summ := fmt.Sprintf("key_id=%s streams=%d messages=%d consumers=%d",
		storekey.ID(key), out.Streams, out.Messages, out.Consumers)
	// A rotation that failed with no ID did not start NATS on the new
	// store, and put the old one back.
	if err != nil && res.KeyID == "" {
		audit.RecordLocalFailure(ctx, d.Audit, "key.rotate", s.name, summ, err)

		return RotateOutput{}, err
	}
	audit.RecordLocal(ctx, d.Audit, "key.rotate", s.name, summ)
	out.Key = read(d, s)

	return out, err
}

// rotateAgent rotates the agent's two keys with the controller.
func rotateAgent(
	ctx context.Context,
	d Deps,
) (RotateOutput, error) {
	//nolint:errcheck // sources always has the key of the agent
	s, _ := find(d, agentName)
	if k := read(d, s); k.State != StateOK {
		return RotateOutput{}, fmt.Errorf("%s is %s: osapi rotates only the keys of an "+
			"admitted agent, which makes them at its first start", s.name, k.State)
	}
	if _, err := d.RotateAgent(ctx); err != nil {
		return RotateOutput{}, err
	}
	k := read(d, s)
	audit.RecordLocal(ctx, d.Audit, "key.rotate", s.name, summary(k))

	return RotateOutput{Key: k, Next: agentRotateNext}, nil
}

// rotateController starts the rotation of the controller's key, on the
// controller's host: it makes the next key beside the current one, and
// writes the record that gives it to the agents, over NATS as the
// controller connects. The running controller switches to it when each
// agent has it.
func rotateController(
	ctx context.Context,
	d Deps,
	s source,
) (RotateOutput, error) {
	keys := pki.New(d.FS, s.dir, s.prefix, pki.WithAdminRead())
	if err := keys.Load(); err != nil {
		return RotateOutput{}, fmt.Errorf("%s: osapi rotates the controller's key on the "+
			"controller's host, or with osapi client pki key rotate: %w", s.name, err)
	}
	kv, closeKV, err := d.Dial(ctx)
	if err != nil {
		return RotateOutput{}, err
	}
	defer closeKV()
	bucket := bus.StateKV(d.Config.Controller.NATS.Namespace, d.Config.NATS.State).Bucket
	// The config check refuses a bad duration. An empty one is 0, which
	// keyrotation takes as its default.
	//nolint:errcheck // empty is the default
	lifetime, _ := time.ParseDuration(d.Config.Controller.PKI.RetiredKeyLifetime)
	status, err := keyrotation.New(keyrotation.Config{
		KV: kv, Bucket: bucket, Keys: keys, RetiredKeyLifetime: lifetime,
	}).Start(ctx)
	if err != nil {
		return RotateOutput{}, err
	}
	k := read(d, s)
	audit.RecordLocal(ctx, d.Audit, "key.rotate", s.name, summary(k)+" next="+status.Next)

	return RotateOutput{Key: k, NextKey: status.Next, Next: controllerRotateNext}, nil
}

// find is the key named name.
func find(
	d Deps,
	name string,
) (source, error) {
	for _, s := range sources(d) {
		if s.name == name {
			return s, nil
		}
	}

	return source{}, fmt.Errorf("%s: %w", name, ErrNoKey)
}

// rotateHint is what to do instead of a new key in place of s.
func rotateHint(
	s source,
) string {
	switch {
	case s.typ == typeVault:
		return "osapi pki key rotate --name " + s.name + " makes a new one and " +
			"encrypts each value again with it"
	case s.name == controllerName:
		return "osapi pki key rotate --name controller makes the next key, which " +
			"each agent takes before the controller switches to it"
	default:
		return "osapi pki key rotate --name agent makes new keys, which the " +
			"controller takes in place of the admitted ones"
	}
}

// summary is what the audit log records of k: its ID or fingerprint, never
// the key.
func summary(
	k Key,
) string {
	if k.KeyID != "" {
		return "key_id=" + k.KeyID
	}

	return "fingerprint=" + k.Fingerprint
}

// halfAgent reports whether the agent has its signing key and not its
// encryption key, as an agent made before the encryption key had. Create
// makes the encryption key then.
func halfAgent(
	d Deps,
) bool {
	//nolint:errcheck // sources always has the key
	x, _ := find(d, agentEncryptionName)

	return read(d, x).State == StateNotMade
}

// read is the key of s as list shows it.
func read(
	d Deps,
	s source,
) Key {
	k := Key{
		Name: s.name, Kind: s.kind, Component: s.component, File: s.display(),
		Algorithm: s.algorithm, Approved: s.use.Approved, State: StateOK,
	}
	var err error
	switch s.typ {
	case typeSigning:
		err = readSigning(d, s, &k)
	case typeAgentEKey:
		k.PublicKey, err = readEKey(d, s.files())
	case typeJetStream:
		if s.file == "" {
			k.State, k.File = StateOff, ""

			return k
		}
		err = readJetStream(d, s.file, &k)
	default:
		err = readVault(d, s, &k)
	}
	if err != nil {
		k.State = state(err)
	}

	return k
}

// readSigning reads the signing key pair of s: its fingerprint, and for the
// agent the fingerprint that covers its encryption key too, as its
// admission does.
func readSigning(
	d Deps,
	s source,
	k *Key,
) error {
	files := s.files()
	_, privErr := d.FS.Stat(files[0])
	pubData, pubErr := d.FS.ReadFile(files[1])
	if errors.Is(privErr, fs.ErrNotExist) && errors.Is(pubErr, fs.ErrNotExist) {
		return pubErr
	}
	for _, f := range []struct {
		path string
		err  error
	}{{files[0], privErr}, {files[1], pubErr}} {
		if errors.Is(f.err, fs.ErrNotExist) {
			return fmt.Errorf("half a key pair: %s is not there", f.path)
		}
		if f.err != nil {
			return f.err
		}
	}
	pub, err := pki.ParsePublicKeyPEM(pubData)
	if err != nil {
		return fmt.Errorf("%s: %w", files[1], err)
	}
	k.Fingerprint = pki.FingerprintOf(pub)
	if s.name == agentName {
		//nolint:errcheck // sources always has the key
		x, _ := find(d, agentEncryptionName)
		if xpub, err := readEPub(d, x.files()[1]); err == nil {
			k.Fingerprint = pki.FingerprintOfKeys(pub, xpub)
		}
	}

	return nil
}

// readEKey is the public key of the encryption key whose private
// and public files are files, in pki.EncryptionKeyEncoding. It reads the
// public file, so that a person who cannot read the private key sees it.
func readEKey(
	d Deps,
	files []string,
) (string, error) {
	if _, err := d.FS.Stat(files[0]); err != nil {
		return "", err
	}
	key, err := readEPub(d, files[1])
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%s is not there: the agent writes it at its start", files[1])
	}

	return key, err
}

// readEPub is the public encryption key in file, an {prefix}.epub file.
func readEPub(
	d Deps,
	file string,
) (string, error) {
	data, err := d.FS.ReadFile(file)
	if err != nil {
		return "", err
	}
	key, err := pki.ParseEncryptionPublicKeyFile(data)
	if err != nil {
		return "", fmt.Errorf("%s: %w", file, err)
	}

	return key, nil
}

// readJetStream reads the JetStream key in file, and is its ID.
func readJetStream(
	d Deps,
	file string,
	k *Key,
) error {
	data, err := d.FS.ReadFile(file)
	if err != nil {
		return err
	}
	key := strings.TrimSpace(string(data))
	if key == "" {
		return fmt.Errorf("%s is empty", file)
	}
	k.KeyID = storekey.ID(key)

	return nil
}

// readVault reads the keyring of a vault, and is the ID of its current key
// and the number of its keys.
func readVault(
	d Deps,
	s source,
	k *Key,
) error {
	var data []byte
	switch {
	case s.file != "":
		b, err := d.FS.ReadFile(s.file)
		if err != nil {
			return err
		}
		data = b
	case s.env != "":
		v, ok := d.LookupEnv(s.env)
		if !ok {
			return fmt.Errorf("%w: %s is not set", fs.ErrNotExist, s.env)
		}
		data = []byte(v)
	default:
		return fmt.Errorf("%w: the vault sets no key_file and no key_env", fs.ErrNotExist)
	}
	ring, err := natsvault.ParseKeyring(data)
	if err != nil {
		return err
	}
	k.KeyID, k.Keys = ring.ID(), ring.Len()

	return nil
}

// state is why a key could not be read: not made when its file is not
// there, no access when this user cannot read it, or unreadable with the
// reason.
func state(
	err error,
) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return StateNotMade
	case errors.Is(err, fs.ErrPermission):
		return StateNoAccess
	}

	return "unreadable: " + err.Error()
}
