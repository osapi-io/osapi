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

// Package natsauth makes the authentication of a NATS setup for osapi: a
// credential for each osapi role, with the least permissions of the role,
// and the server's part. osapi makes each secret, and writes each one to a
// file of mode 0600. Nothing takes a secret on the command line.
package natsauth

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	iofs "io/fs"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/avfs/avfs"
	"github.com/nats-io/jwt/v2"
	"github.com/nats-io/nkeys"

	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/natsjwt"
	"github.com/osapi-io/osapi/internal/natsrevoke"
	"github.com/osapi-io/osapi/internal/pattern"
	"github.com/osapi-io/osapi/internal/pki"
)

// OsapiConfig is the file of the osapi config that a create writes: the
// part of the config that uses the credentials, to merge into osapi.yaml.
const OsapiConfig = "osapi-nats.yaml"

// File is a file that a create wrote.
type File struct {
	Role string
	Path string
}

// Result is what a create wrote, and the server's part: the config that a
// NATS server that osapi does not run needs.
type Result struct {
	Files  []File
	Server string
}

// AccountPubFile is the file of the account's public key (A...), beside
// the signing keys, that Operator writes.
const AccountPubFile = "account.pub"

// AccountJWTFile is the file of the account's JWT, as the resolver file
// preloads it, that Operator writes: the controller adds the revocations
// of the NATS users of the machines that it removes to it.
const AccountJWTFile = "account.jwt"

// The files of the revocation of an agent's NATS user, beside the others
// of Operator: the operator signing key, which signs the account again
// with its revocations, the system account's signing key, and the system
// account user that sends the account to the server.
const (
	OperatorSigningKeyFile = "operator-signing.nk"
	SystemSigningKeyFile   = "system-signing.nk"
	SystemCredsFile        = "system.creds"
)

// The seeds of the operator and of its account, and the signing keys of
// the agents and of the joins.
const (
	operatorSeedFile = "operator.nk"
	accountSeedFile  = "account.nk"
	agentSigningFile = "agent-signing.nk"
	joinSigningFile  = "join-signing.nk"
)

// The operator and the controller: the names of their keys, and the owners
// of the files that a create writes.
const (
	nameOperator   = "operator"
	nameController = "controller"
)

// ControllerKeySigningKeyFile is the scoped signing key of the credential
// for one use with which a controller on a different host from NATS sends
// its key to NATS: its template is bus.ControllerKeyPermissions of the
// user that it signs.
const ControllerKeySigningKeyFile = "controller-key-signing.nk"

// The names of the files that Password, NKey and Operator write to their
// directory. A create of the CLI refuses a directory that has one of them,
// because the files of a setup that agents use would be replaced.
var (
	PasswordFiles = []string{OsapiConfig, "nats-server.conf"}
	NKeyFiles     = []string{
		"setup.nk",
		"controller.nk",
		"agent.nk",
		OsapiConfig,
		"nats-server.conf",
	}
	OperatorFiles = []string{
		"setup.creds", "controller.creds", "agent.creds", SystemCredsFile, "resolver.conf",
		operatorSeedFile, accountSeedFile, AccountPubFile, agentSigningFile, joinSigningFile,
		ControllerKeySigningKeyFile, AccountJWTFile, OperatorSigningKeyFile,
		SystemSigningKeyFile, OsapiConfig,
	}
)

// staticRoles are the roles of a user or a credential that osapi keeps:
// the join's bootstrap user is static only with passwords.
var staticRoles = []bus.Role{bus.RoleSetup, bus.RoleController, bus.RoleAgent}

// randomRead reads random bytes. Tests swap it.
var randomRead = rand.Read

// password is a new random password.
func password() (string, error) {
	b := make([]byte, 24)
	if _, err := randomRead(b); err != nil {
		return "", fmt.Errorf("make a password: %w", err)
	}

	return base64.RawURLEncoding.EncodeToString(b), nil
}

// write writes data to name in dir, 0600, and adds it to r.
func (r *Result) write(
	ctx context.Context,
	fs avfs.VFS,
	dir string,
	role string,
	name string,
	data []byte,
) error {
	path := filepath.Join(dir, name)
	if err := atomicfile.Write(ctx, fs, path, data, 0o600); err != nil {
		return err
	}
	r.Files = append(r.Files, File{Role: role, Path: path})

	return nil
}

// Password makes a user and a random password for each osapi role, with
// the join's bootstrap user: the users of osapi's embedded server, and the
// authorization block of a server that osapi does not run.
func Password(
	ctx context.Context,
	fs avfs.VFS,
	dir string,
	namespace string,
	cfg config.NATS,
) (Result, error) {
	roles := append(append([]bus.Role{}, staticRoles...), bus.RoleJoin)
	perms, err := rolePermissions(roles, namespace, cfg)
	if err != nil {
		return Result{}, err
	}
	passwords := map[bus.Role]string{}
	for _, role := range roles {
		pw, err := password()
		if err != nil {
			return Result{}, err
		}
		passwords[role] = pw
	}

	var y strings.Builder
	y.WriteString("# The NATS users of osapi, one for each role. Merge it into osapi.yaml.\n")
	y.WriteString("nats:\n  server:\n    auth:\n      type: user_pass\n      users:\n")
	for _, role := range roles {
		fmt.Fprintf(&y, "        - username: %s\n          password: %s\n          role: %s\n",
			role, passwords[role], role)
	}
	fmt.Fprintf(
		&y,
		"controller:\n  nats:\n    auth:\n      type: user_pass\n      username: %s\n      password: %s\n",
		bus.RoleController,
		passwords[bus.RoleController],
	)
	fmt.Fprintf(
		&y,
		"agent:\n  nats:\n    auth:\n      type: user_pass\n      username: %s\n      password: %s\n",
		bus.RoleAgent,
		passwords[bus.RoleAgent],
	)

	var srv strings.Builder
	srv.WriteString(
		"# The users of osapi, for the config of a NATS server that osapi does not run.\n",
	)
	srv.WriteString("authorization {\n  users = [\n")
	for _, role := range roles {
		fmt.Fprintf(&srv, "    { user: %q, password: %q, permissions: %s }\n",
			string(role), passwords[role], serverPermissions(perms[role]))
	}
	srv.WriteString("  ]\n}\n")

	var r Result
	if err := r.write(ctx, fs, dir, "osapi", OsapiConfig, []byte(y.String())); err != nil {
		return Result{}, err
	}
	if err := r.write(
		ctx,
		fs,
		dir,
		"server",
		"nats-server.conf",
		[]byte(srv.String()),
	); err != nil {
		return Result{}, err
	}
	r.Server = srv.String()

	return r, nil
}

// serverPermissions is p in the config of a NATS server, for a user that the
// agents of a role share.
func serverPermissions(
	p bus.Permissions,
) string {
	p = p.ForAnyMachine()
	list := func(subjects []string) string {
		q := make([]string, 0, len(subjects))
		for _, s := range subjects {
			q = append(q, fmt.Sprintf("%q", s))
		}

		return "[" + strings.Join(q, ", ") + "]"
	}
	out := fmt.Sprintf("{ publish: { allow: %s }, subscribe: { allow: %s }",
		list(p.Publish), list(p.Subscribe))
	if p.Responses {
		out += ", allow_responses: { max: 1 }"
	}

	return out + " }"
}

// Operator makes an operator, its system account, and an account for
// osapi with JetStream and a signing key: the resolver file of the server,
// a credentials file for each osapi role, and the signing key that the
// controller mints the users of a join with.
func Operator(
	ctx context.Context,
	fs avfs.VFS,
	dir string,
	namespace string,
	cfg config.NATS,
) (Result, error) {
	keys, err := newKeys(6)
	if err != nil {
		return Result{}, err
	}
	opSigning, err := createOperator()
	if err != nil {
		return Result{}, err
	}
	ckSigning, err := createAccount()
	if err != nil {
		return Result{}, err
	}
	sysPub, err := keys[1].PublicKey()
	if err != nil {
		return Result{}, fmt.Errorf("the public key of the system account: %w", err)
	}

	signed, err := signOperator(dir, namespace, cfg, operatorKeys{
		operator: keys[0], systemPub: sysPub, account: keys[2], agent: keys[3], join: keys[4],
		systemSigning: keys[5], operatorSigning: opSigning, controllerKey: ckSigning,
	})
	if err != nil {
		return Result{}, err
	}

	return signed.Write(ctx, fs, dir)
}

// operatorKeys are the keys of an operator setup: the operator, the public
// key of its system account, the account of osapi, the two scoped signing
// keys of a join, the scoped signing key of the credential of a controller
// key, and the signing keys of the operator and of the system account that
// the revocation of an agent's NATS user needs.
type operatorKeys struct {
	operator        nkeys.KeyPair
	systemPub       string
	account         nkeys.KeyPair
	agent           nkeys.KeyPair
	join            nkeys.KeyPair
	operatorSigning nkeys.KeyPair
	systemSigning   nkeys.KeyPair
	controllerKey   nkeys.KeyPair
}

// UpdateOperator signs the account of osapi and the credentials of each
// osapi role again, in dir, with the permissions that each role has now and
// with the keys that Operator made there. A version of osapi that adds a
// permission to a role needs it: the account's JWT holds the agent's
// permissions as the template of its scoped signing key, and each
// credentials file holds the permissions of its role. The keys do not
// change, so each agent keeps its user and no agent joins again. A setup
// with no operator signing key or no signing key of the system account,
// from before the revocation of an agent's NATS user, gets them. The NATS
// server reads the new resolver file at its next start.
func UpdateOperator(
	ctx context.Context,
	fs avfs.VFS,
	dir string,
	namespace string,
	cfg config.NATS,
) (Result, error) {
	signed, err := SignUpdate(fs, dir, namespace, cfg)
	if err != nil {
		return Result{}, err
	}

	return signed.Write(ctx, fs, dir)
}

// SignUpdate is the files that UpdateOperator writes, signed and not yet
// written, so a caller can take the fingerprint of the new account JWT
// before the write.
func SignUpdate(
	fs avfs.VFS,
	dir string,
	namespace string,
	cfg config.NATS,
) (Signed, error) {
	var k operatorKeys
	for _, f := range []struct {
		name string
		to   *nkeys.KeyPair
	}{
		{operatorSeedFile, &k.operator},
		{accountSeedFile, &k.account},
		{agentSigningFile, &k.agent},
		{joinSigningFile, &k.join},
	} {
		seed, err := fs.ReadFile(filepath.Join(dir, f.name))
		if err != nil {
			return Signed{}, fmt.Errorf(
				"read %s: %w; update needs the keys that operator create made",
				f.name,
				err,
			)
		}
		kp, err := nkeys.FromSeed(bytes.TrimSpace(seed))
		if err != nil {
			return Signed{}, fmt.Errorf("%s: %w", f.name, err)
		}
		*f.to = kp
	}
	for _, f := range []struct {
		name string
		to   *nkeys.KeyPair
		make func() (nkeys.KeyPair, error)
	}{
		{OperatorSigningKeyFile, &k.operatorSigning, createOperator},
		{SystemSigningKeyFile, &k.systemSigning, createAccount},
		{ControllerKeySigningKeyFile, &k.controllerKey, createAccount},
	} {
		kp, err := readOrMake(fs, filepath.Join(dir, f.name), f.make)
		if err != nil {
			return Signed{}, fmt.Errorf("%s: %w", f.name, err)
		}
		*f.to = kp
	}
	resolver, err := fs.ReadFile(filepath.Join(dir, "resolver.conf"))
	if err != nil {
		return Signed{}, fmt.Errorf("read resolver.conf: %w", err)
	}
	m := systemAccount.FindSubmatch(resolver)
	if m == nil {
		return Signed{}, errors.New("resolver.conf names no system_account")
	}
	k.systemPub = string(m[1])

	return signOperator(dir, namespace, cfg, k)
}

// readOrMake is the key of the seed in path, or a new key from newKey when
// path does not exist.
func readOrMake(
	fs avfs.VFS,
	path string,
	newKey func() (nkeys.KeyPair, error),
) (nkeys.KeyPair, error) {
	seed, err := fs.ReadFile(path)
	if errors.Is(err, iofs.ErrNotExist) {
		return newKey()
	}
	if err != nil {
		return nil, err
	}

	return nkeys.FromSeed(bytes.TrimSpace(seed))
}

// systemAccount is the system account's line of a resolver file.
var systemAccount = pattern.New(`(?m)^system_account: (A[A-Z0-9]+)$`)

// Signed is the files of an operator setup, signed and not yet written:
// Write writes them.
type Signed struct {
	files   []signedFile
	server  string
	account []byte
}

// signedFile is a file of Signed: the role that reads it, its name in the
// directory, and its content.
type signedFile struct {
	role string
	name string
	data []byte
}

// AccountJWT is the account JWT of s, which Write writes to AccountJWTFile.
func (s Signed) AccountJWT() []byte {
	return s.account
}

// Write writes the files of s to dir, each with mode 0600.
func (s Signed) Write(
	ctx context.Context,
	fs avfs.VFS,
	dir string,
) (Result, error) {
	var r Result
	for _, f := range s.files {
		if err := r.write(ctx, fs, dir, f.role, f.name, f.data); err != nil {
			return Result{}, err
		}
	}
	sort.SliceStable(r.Files, func(i, j int) bool { return r.Files[i].Path < r.Files[j].Path })
	r.Server = s.server

	return r, nil
}

// signOperator signs the files of an operator setup with k, for dir.
func signOperator(
	dir string,
	namespace string,
	cfg config.NATS,
	k operatorKeys,
) (Signed, error) {
	operator, account, agentKey, joinKey := k.operator, k.account, k.agent, k.join
	pubs, err := publicKeys(map[string]nkeys.KeyPair{
		nameOperator: operator, "account": account, "agent signing": agentKey,
		"join signing": joinKey, "operator signing": k.operatorSigning,
		"system signing": k.systemSigning, "controller key signing": k.controllerKey,
	})
	if err != nil {
		return Signed{}, err
	}
	opPub, acctPub := pubs[nameOperator], pubs["account"]
	sysPub := k.systemPub
	perms, err := rolePermissions(
		append([]bus.Role{bus.RoleJoin}, staticRoles...), namespace, cfg)
	if err != nil {
		return Signed{}, err
	}

	oc := jwt.NewOperatorClaims(opPub)
	oc.Name = "osapi"
	oc.SystemAccount = sysPub
	// The controller signs osapi's account again with this key, to add the
	// revocation of an agent's NATS user: the operator's own key stays with
	// the administrator.
	oc.SigningKeys.Add(pubs["operator signing"])

	sc := jwt.NewAccountClaims(sysPub)
	sc.Name = "SYS"
	sc.SigningKeys.Add(pubs["system signing"])

	ac := jwt.NewAccountClaims(acctPub)
	ac.Name = "osapi"
	ac.Limits.JetStreamLimits = jwt.JetStreamLimits{
		MemoryStorage: jwt.NoLimit, DiskStorage: jwt.NoLimit,
		Streams: jwt.NoLimit, Consumer: jwt.NoLimit,
	}
	// The controller keeps only scoped signing keys: the template of each
	// is the permissions of its role, so the controller cannot mint a user
	// with more than an agent, a join user or the credential of a
	// controller key has.
	scopes := scopeTemplates(namespace, perms)
	for _, k := range []struct {
		key  string
		role bus.Role
	}{
		{pubs["agent signing"], bus.RoleAgent},
		{pubs["join signing"], bus.RoleJoin},
		{pubs["controller key signing"], bus.Role(pki.ControllerKeyUser)},
	} {
		p := scopes[k.role]
		scope := jwt.NewUserScope()
		scope.Key = k.key
		scope.Role = string(k.role)
		scope.Template.Pub.Allow = p.Publish
		scope.Template.Sub.Allow = p.Subscribe
		ac.SigningKeys.AddScopedSigner(scope)
	}
	jwts := map[string]string{}
	for _, c := range []struct {
		name   string
		claims jwt.Claims
	}{{nameOperator, oc}, {"system account", sc}, {"account", ac}} {
		token, err := c.claims.Encode(operator)
		if err != nil {
			return Signed{}, fmt.Errorf("sign the JWT of the %s: %w", c.name, err)
		}
		jwts[c.name] = token
	}
	opJWT, sysJWT, acctJWT := jwts[nameOperator], jwts["system account"], jwts["account"]

	resolver := fmt.Sprintf(
		"# The operator of osapi, for a NATS server in operator mode.\n"+
			"operator: %s\nsystem_account: %s\nresolver: MEMORY\nresolver_preload: {\n  %s: %s\n  %s: %s\n}\n",
		opJWT, sysPub, sysPub, sysJWT, acctPub, acctJWT,
	)

	var out Signed
	add := func(role string, name string, data []byte) {
		out.files = append(out.files, signedFile{role: role, name: name, data: data})
	}
	// The static users are signed with the account's own key, which the
	// controller does not get.
	signer := natsjwt.NewSigner(account, acctPub)
	for _, role := range staticRoles {
		// A static user is shared, so it has each machine.
		creds, err := newCreds(
			signer, "osapi-"+string(role), perms[role].ForAnyMachine(), time.Time{},
		)
		if err != nil {
			return Signed{}, err
		}
		add(string(role), string(role)+".creds", creds)
	}
	// The system account's user of the controller can send only the new
	// JWT of osapi's account, and take the reply.
	sysCreds, err := newCreds(
		natsjwt.NewSigner(k.systemSigning, sysPub),
		"osapi-revocation",
		bus.Permissions{
			Publish:   []string{natsrevoke.ClaimsUpdateSubject(acctPub)},
			Subscribe: []string{"_INBOX.>"},
		},
		time.Time{},
	)
	if err != nil {
		return Signed{}, err
	}
	add(nameController, SystemCredsFile, sysCreds)
	seeds, err := seedsOf(map[string]nkeys.KeyPair{
		operatorSeedFile: operator, accountSeedFile: account, agentSigningFile: agentKey,
		joinSigningFile: joinKey, OperatorSigningKeyFile: k.operatorSigning,
		SystemSigningKeyFile: k.systemSigning, ControllerKeySigningKeyFile: k.controllerKey,
	})
	if err != nil {
		return Signed{}, err
	}
	for _, f := range []struct {
		role, name string
		data       []byte
	}{
		{"server", "resolver.conf", []byte(resolver)},
		{nameOperator, operatorSeedFile, seeds[operatorSeedFile]},
		{nameOperator, accountSeedFile, seeds[accountSeedFile]},
		// The account's public key, which the controller reads when
		// controller.join.account is empty: it is not secret.
		{nameController, AccountPubFile, []byte(acctPub)},
		{nameController, agentSigningFile, seeds[agentSigningFile]},
		{nameController, joinSigningFile, seeds[joinSigningFile]},
		{nameController, ControllerKeySigningKeyFile, seeds[ControllerKeySigningKeyFile]},
		{nameController, AccountJWTFile, []byte(acctJWT)},
		{nameController, OperatorSigningKeyFile, seeds[OperatorSigningKeyFile]},
		{nameOperator, SystemSigningKeyFile, seeds[SystemSigningKeyFile]},
	} {
		add(f.role, f.name, f.data)
	}

	y := fmt.Sprintf(
		"# The NATS auth of osapi in operator mode. Merge it into osapi.yaml.\n"+
			"nats:\n  server:\n    auth:\n      type: operator\n      resolver_file: %s\n      creds_file: %s\n"+
			"controller:\n  nats:\n    auth:\n      type: creds\n      creds_file: %s\n"+
			"  join:\n    scoped: true\n    signing_key_file: %s\n    join_signing_key_file: %s\n"+
			"    controller_key_signing_key_file: %s\n    account: %s\n"+
			"    revocation:\n      account_jwt_file: %s\n      operator_signing_key_file: %s\n      system_creds_file: %s\n"+
			"agent:\n  nats:\n    auth:\n      type: creds\n      creds_file: %s\n",
		filepath.Join(dir, "resolver.conf"), filepath.Join(dir, "setup.creds"),
		filepath.Join(dir, "controller.creds"), filepath.Join(dir, agentSigningFile),
		filepath.Join(dir, joinSigningFile), filepath.Join(dir, ControllerKeySigningKeyFile),
		acctPub,
		filepath.Join(dir, AccountJWTFile), filepath.Join(dir, OperatorSigningKeyFile),
		filepath.Join(dir, SystemCredsFile),
		filepath.Join(dir, "agent.creds"),
	)
	add("osapi", OsapiConfig, []byte(y))
	out.server, out.account = resolver, []byte(acctJWT)

	return out, nil
}

// newCreds mints a user's credentials. Tests swap it.
var newCreds = (*natsjwt.Signer).NewCreds

// createOperator and createAccount make keys. Tests swap them.
var (
	createOperator = nkeys.CreateOperator
	createAccount  = nkeys.CreateAccount
)

// newKeys makes n keys: an operator key, then account keys. Tests swap it.
var newKeys = func(
	n int,
) ([]nkeys.KeyPair, error) {
	out := make([]nkeys.KeyPair, 0, n)
	op, err := createOperator()
	if err != nil {
		return nil, err
	}
	out = append(out, op)
	for len(out) < n {
		kp, err := createAccount()
		if err != nil {
			return nil, err
		}
		out = append(out, kp)
	}

	return out, nil
}

// publicKeys is the public key of each key pair, by its name.
func publicKeys(
	keys map[string]nkeys.KeyPair,
) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for name, kp := range keys {
		pub, err := kp.PublicKey()
		if err != nil {
			return nil, fmt.Errorf("the public key of the %s key: %w", name, err)
		}
		out[name] = pub
	}

	return out, nil
}

// seedsOf is the seed of each key pair, by the name of its file.
func seedsOf(
	keys map[string]nkeys.KeyPair,
) (map[string][]byte, error) {
	out := make(map[string][]byte, len(keys))
	for name, kp := range keys {
		seed, err := kp.Seed()
		if err != nil {
			return nil, fmt.Errorf("the seed of %s: %w", name, err)
		}
		out[name] = seed
	}

	return out, nil
}

// permissionsOf is the permissions of a role. Tests swap it.
var permissionsOf = bus.RolePermissions

// rolePermissions is the permissions of each role.
func rolePermissions(
	roles []bus.Role,
	namespace string,
	cfg config.NATS,
) (map[bus.Role]bus.Permissions, error) {
	out := make(map[bus.Role]bus.Permissions, len(roles))
	for _, role := range roles {
		p, err := permissionsOf(role, namespace, cfg)
		if err != nil {
			return nil, fmt.Errorf("the permissions of %s: %w", role, err)
		}
		out[role] = p
	}

	return out, nil
}

// scopeTemplates are the templates of the scoped signing keys of the
// account, by role: the permissions of the agent and the join in perms, and
// those of the credential of a controller key. Each user of those keys
// reads only its own inbox, which the template names by the public key of
// the user.
func scopeTemplates(
	namespace string,
	perms map[bus.Role]bus.Permissions,
) map[bus.Role]bus.Permissions {
	return map[bus.Role]bus.Permissions{
		bus.RoleAgent: perms[bus.RoleAgent],
		bus.RoleJoin:  perms[bus.RoleJoin],
		bus.Role(pki.ControllerKeyUser): bus.ControllerKeyPermissions(
			namespace,
			bus.UserTemplate,
		),
	}
}

// Current is whether the account JWT in dir has a scoped signing key for
// each role of scopeTemplates, with the template that this version gives
// for namespace and cfg, and whether the credentials of each role of
// staticRoles are what newCreds makes in this version (credsCurrent): the
// permissions of the role, the account key as the signer, no expiry, no
// bearer token, and the seed of the user. The account key signs those users
// with their own permissions, and no template: a version that adds a
// subject only to the setup or the controller role changes no template. A
// file that does not read or decode is not current. UpdateOperator signs a
// setup that is not current again.
func Current(
	fs avfs.VFS,
	dir string,
	namespace string,
	cfg config.NATS,
) bool {
	data, err := fs.ReadFile(filepath.Join(dir, AccountJWTFile))
	if err != nil {
		return false
	}
	ac, err := jwt.DecodeAccountClaims(string(bytes.TrimSpace(data)))
	if err != nil {
		return false
	}
	perms, err := rolePermissions(append([]bus.Role{bus.RoleJoin}, staticRoles...), namespace, cfg)
	if err != nil {
		return false
	}
	want := scopeTemplates(namespace, perms)
	got := map[string]*jwt.UserScope{}
	for _, scope := range ac.SigningKeys {
		if us, ok := scope.(*jwt.UserScope); ok {
			got[us.Role] = us
		}
	}
	for role, p := range want {
		us, ok := got[string(role)]
		if !ok || !same(us.Template.Pub.Allow, p.Publish) ||
			!same(us.Template.Sub.Allow, p.Subscribe) {
			return false
		}
	}
	for _, role := range staticRoles {
		path := filepath.Join(dir, string(role)+".creds")
		if !credsCurrent(fs, path, ac.Subject, perms[role].ForAnyMachine()) {
			return false
		}
	}

	return true
}

// credsCurrent is whether the credentials in path are what newCreds makes
// for a role with the permissions p in this version: a user that the
// account key signed, with no expiry and no bearer token, the seed of that
// user, and p with its own key in place of bus.UserTemplate.
func credsCurrent(
	fs avfs.VFS,
	path string,
	account string,
	p bus.Permissions,
) bool {
	data, err := fs.ReadFile(path)
	if err != nil {
		return false
	}
	token, err := jwt.ParseDecoratedJWT(data)
	if err != nil {
		return false
	}
	uc, err := jwt.DecodeUserClaims(token)
	if err != nil || uc.Issuer != account || uc.Expires != 0 || uc.BearerToken {
		return false
	}
	kp, err := jwt.ParseDecoratedNKey(data)
	if err != nil {
		return false
	}
	if pub, err := kp.PublicKey(); err != nil || pub != uc.Subject {
		return false
	}
	p = p.ForUser(uc.Subject)
	resp := uc.Resp == nil
	if p.Responses {
		resp = uc.Resp != nil && *uc.Resp == natsjwt.Response
	}

	return same(uc.Pub.Allow, p.Publish) && same(uc.Sub.Allow, p.Subscribe) && resp
}

// same is whether a and b have the same subjects, in any order.
func same(
	a jwt.StringList,
	b []string,
) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

// createUser makes an nkey of a user. Tests swap it.
var createUser = nkeys.CreateUser

// NKey makes an nkey for each osapi role that keeps a credential: setup,
// controller and agent. It writes the seed of each, osapi-nats.yaml with the
// nkeys of the embedded server and their roles, and the authorization block
// of a NATS server that osapi does not run. The join's bootstrap user is not
// an nkey: a join string carries a password or a JWT.
func NKey(
	ctx context.Context,
	fs avfs.VFS,
	dir string,
	namespace string,
	cfg config.NATS,
) (Result, error) {
	perms, err := rolePermissions(staticRoles, namespace, cfg)
	if err != nil {
		return Result{}, err
	}
	var r Result
	pubs := map[bus.Role]string{}
	for _, role := range staticRoles {
		kp, err := createUser()
		if err != nil {
			return Result{}, fmt.Errorf("make the nkey of %s: %w", role, err)
		}
		name := string(role) + ".nk"
		pub, err := publicKeys(map[string]nkeys.KeyPair{string(role): kp})
		if err != nil {
			return Result{}, err
		}
		seeds, err := seedsOf(map[string]nkeys.KeyPair{name: kp})
		if err != nil {
			return Result{}, err
		}
		pubs[role] = pub[string(role)]
		if err := r.write(ctx, fs, dir, string(role), name, seeds[name]); err != nil {
			return Result{}, err
		}
	}

	var y strings.Builder
	y.WriteString("# The nkeys of osapi, one for each role. Merge it into osapi.yaml.\n")
	fmt.Fprintf(
		&y,
		"nats:\n  server:\n    auth:\n      type: nkey\n      nkey_file: %s\n      nkeys:\n",
		filepath.Join(dir, "setup.nk"),
	)
	for _, role := range staticRoles {
		fmt.Fprintf(&y, "        - %s\n", pubs[role])
	}
	y.WriteString("      nkey_roles:\n")
	for _, role := range staticRoles {
		fmt.Fprintf(&y, "        %s: %s\n", pubs[role], role)
	}
	fmt.Fprintf(&y, "controller:\n  nats:\n    auth:\n      type: nkey\n      nkey_file: %s\n",
		filepath.Join(dir, "controller.nk"))
	fmt.Fprintf(&y, "agent:\n  nats:\n    auth:\n      type: nkey\n      nkey_file: %s\n",
		filepath.Join(dir, "agent.nk"))

	var srv strings.Builder
	srv.WriteString(
		"# The nkeys of osapi, for the config of a NATS server that osapi does not run.\n",
	)
	srv.WriteString("authorization {\n  users = [\n")
	for _, role := range staticRoles {
		fmt.Fprintf(
			&srv,
			"    { nkey: %q, permissions: %s }\n",
			pubs[role],
			serverPermissions(perms[role]),
		)
	}
	srv.WriteString("  ]\n}\n")

	if err := r.write(ctx, fs, dir, "osapi", OsapiConfig, []byte(y.String())); err != nil {
		return Result{}, err
	}
	if err := r.write(
		ctx,
		fs,
		dir,
		"server",
		"nats-server.conf",
		[]byte(srv.String()),
	); err != nil {
		return Result{}, err
	}
	r.Server = srv.String()

	return r, nil
}
