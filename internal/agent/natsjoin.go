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

package agent

import (
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	iofs "io/fs"
	"log/slog"
	"maps"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/avfs/avfs"
	natsclient "github.com/osapi-io/nats-client/pkg/client"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/agent/identity"
	"github.com/osapi-io/osapi/internal/atomicfile"
	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/bus"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/controllerkey"
	"github.com/osapi-io/osapi/internal/natsjwt"
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/secret/seal"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/internal/tlspolicy"
)

// NATSJoinFile is the file in agent.pki.key_dir where an agent keeps what a
// join over NATS gave it: the server, its NATS user, and the certificate of
// the server. It is 0600: it holds the user's password.
const NATSJoinFile = "nats-join.json"

// natsCreds is the file in key_dir of the agent's NATS credentials, in
// operator mode: the JWT that the join gave it, and the seed of its user,
// which never left the host. It is 0600.
const natsCreds = "nats.creds"

// natsUserSeed is the file in key_dir of the seed of the agent's own NATS
// user, with a NATS server's auth callout. It is 0600.
const natsUserSeed = "nats-user.nk"

// natsJoinCA is the file in key_dir of the certificate that the NATS server
// showed at the join, which the agent trusts after it. followNATSCert keeps
// the certificate of a rotation in it, so a start does not write it again.
const natsJoinCA = "nats-join-ca.pem"

// errNATSJoinString is a join string that is not nats:// or tls:// with a token.
var errNATSJoinString = errors.New(
	"the join string is not nats://<host>:<port>[,<host>:<port>...] or " +
		"tls://<host>:<port>[,<host>:<port>...] with a token",
)

// natsJoinString is a join string for NATS, parsed.
type natsJoinString struct {
	scheme string
	// urls are the servers of the string, each scheme://host:port.
	urls        []string
	token       string
	user        string
	password    string
	fingerprint string
	// ca and serverName are the controller's trust of the servers: the
	// certificates of its ca_file and its server_name, when a CA issued the
	// servers' certificates. With them, the string pins no leaf.
	ca         []*x509.Certificate
	serverName string
	namespace  string
	// hasNamespace is whether the string has ns, also an empty one: a
	// controller with no namespace gives ns=.
	hasNamespace bool
	// creds is, in operator mode, the bootstrap user's credentials.
	creds []byte
	// sha256 is the SHA-256 of the string, as hex.
	sha256 string
}

// savedJoin is what NATSJoinFile holds.
type savedJoin struct {
	// URLs are the servers of the join, each scheme://host:port.
	URLs      []string `json:"urls"`
	Namespace string   `json:"namespace"`
	Username  string   `json:"username,omitempty"`
	Password  string   `json:"password,omitempty"`
	CredsFile string   `json:"creds_file,omitempty"`
	// NKeyFile is, with auth callout, the seed of the agent's own NATS user.
	NKeyFile string `json:"nkey_file,omitempty"`
	// Labels are the labels of the join token.
	Labels map[string]string `json:"labels,omitempty"`
	// CA is the certificate that the agent trusts for NATS after the join:
	// the leaf that it pinned, when no root of the system issued it.
	CA string `json:"ca,omitempty"`
	// ServerName is the name of the server's certificate, which a root of
	// the system issued. The agent checks that name and those roots, so a
	// renewal of the certificate changes nothing, also when the agent dials
	// an address that the certificate does not name.
	ServerName string `json:"server_name,omitempty"`
	// JoinSHA256 is the SHA-256 of the join string of the join, as hex, never
	// the string. A different agent.join is a new join.
	JoinSHA256 string `json:"join_sha256,omitempty"`
}

// joinRoots are the roots that joinTrust checks the server's chain against:
// nil is the system's. Tests swap it.
var joinRoots *x509.CertPool

// joinTrust is how the agent verifies the NATS server after the join, from the
// chain that it showed at the join, whose leaf the join string pinned. When a
// root of the system issued the leaf for one of its DNS names, it is that name
// and no CA: a renewal of the leaf by its CA changes nothing (osapi#1491).
// Else it is the leaf, which the agent trusts alone, as for osapi's own
// self-signed certificate.
func joinTrust(
	chain []*x509.Certificate,
) (string, string) {
	if len(chain) == 0 {
		return "", ""
	}
	leaf := chain[0]
	intermediates := x509.NewCertPool()
	for _, c := range chain[1:] {
		intermediates.AddCert(c)
	}
	for _, name := range leaf.DNSNames {
		if _, err := leaf.Verify(x509.VerifyOptions{
			DNSName: name, Roots: joinRoots, Intermediates: intermediates,
		}); err == nil {
			return "", name
		}
	}

	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw})), ""
}

// parseNATSJoin parses s: nats|tls://<host>:<port>,<host>:<port>?token=<t>
// &user=<u>&pass=<p>&fp=SHA256:<hex>&ca=<der>&sn=<name>&ns=<ns>. The servers
// are in the authority, with a comma between them, and each has its port. A
// tls:// string pins a leaf with fp, or trusts a CA: ca, or else the system's
// roots, and sn, or else the host that the agent dials.
func parseNATSJoin(
	s string,
) (natsJoinString, error) {
	// joinNATS calls it only with a string that config.IsNATSJoin parsed.
	scheme, servers, q, _ := config.SplitNATSJoin(s)
	j := natsJoinString{
		scheme: scheme,
		token:  q.Get("token"), user: q.Get("user"), password: q.Get("pass"),
		fingerprint: q.Get("fp"), namespace: q.Get("ns"), hasNamespace: q.Has("ns"),
		serverName: q.Get("sn"), sha256: joinSHA256(s),
	}
	valid := true
	for _, hostPort := range servers {
		host, port, err := net.SplitHostPort(hostPort)
		if _, portErr := strconv.Atoi(port); err != nil || portErr != nil || host == "" {
			valid = false
		}
		j.urls = append(j.urls, scheme+"://"+hostPort)
	}
	creds, credsErr := base64.RawURLEncoding.DecodeString(q.Get("creds"))
	j.creds = creds
	der, caErr := base64.RawURLEncoding.DecodeString(q.Get("ca"))
	if caErr == nil {
		j.ca, caErr = x509.ParseCertificates(der)
	}
	if !valid || credsErr != nil || caErr != nil || j.token == "" {
		return natsJoinString{}, errNATSJoinString
	}

	return j, nil
}

// newNATSUser makes the agent's own NATS user nkey. Tests swap it.
var newNATSUser = natsjwt.NewUser

// getIdentity is the machine ID and hostname of the host. Tests swap it.
var getIdentity = identity.GetIdentity

// natsDialTimeout is the longest that natsRequest waits for the connection.
const natsDialTimeout = 10 * time.Second

// natsRequestTimeout is the longest that natsRequest waits for a reply.
const natsRequestTimeout = 15 * time.Second

// natsRequest connects to NATS with opts, sends data to subject as a
// request, and returns the reply. It ends when ctx ends, so a Stop does not
// wait for a reply, or after natsRequestTimeout. The request is a span of
// nats-client. Tests swap it.
var natsRequest = func(
	ctx context.Context,
	log *slog.Logger,
	opts *natsclient.Options,
	subject string,
	data []byte,
) ([]byte, error) {
	dialCtx, cancelDial := context.WithTimeout(ctx, natsDialTimeout)
	defer cancelDial()
	nc, err := bus.Dial(dialCtx, log, bus.Telemetry(opts, nil))
	if err != nil {
		return nil, err
	}
	defer bus.Close(nc)
	ctx, cancel := context.WithTimeout(ctx, natsRequestTimeout)
	defer cancel()
	msg, err := nc.Request(ctx, subject, data)
	if err != nil {
		return nil, err
	}

	return msg.Data, nil
}

// joinNATS gives cfg the NATS settings of a join over NATS, when
// agent.join is a join string for NATS: the ones that an earlier join with
// that string saved in key_dir, or else the ones that a join now gives, with
// the keys that the agent has. The agent then connects with its own user, and
// agent.join is spent. A config whose agent.join is not for NATS is cfg.
func joinNATS(
	ctx context.Context,
	log *slog.Logger,
	fs avfs.VFS,
	cfg config.Config,
) (config.Config, error) {
	if !config.IsNATSJoin(cfg.Agent.Join) {
		return cfg, nil
	}
	keyDir := cfg.Agent.PKI.KeyDir
	sum := joinSHA256(cfg.Agent.Join)
	saved, err := readJoin(fs, keyDir)
	switch {
	case err == nil && saved.JoinSHA256 == "":
		// An older build saved the join with no hash, and spent the token of
		// the string. A write that fails is tried again at the next start.
		saved.JoinSHA256 = sum
		if err := writeJoin(ctx, fs, keyDir, saved); err != nil {
			log.Warn("the hash of agent.join is not saved",
				slog.String("error", err.Error()))
		}
	case err == nil && saved.JoinSHA256 != sum:
		log.Info("agent.join changed: joining again with the keys of the agent")
	}
	if err != nil || saved.JoinSHA256 != sum {
		// The span names the server, never the token or the users.
		spanCtx, span := opspan.Root(ctx, "osapi-agent", "agent.join",
			attribute.String("osapi.join.transport", "nats"),
		)
		saved, err = joinNow(spanCtx, log, fs, cfg)
		if err := opspan.End(span, err); err != nil {
			return cfg, fmt.Errorf("join over NATS: %w", err)
		}
	}

	return applyJoin(ctx, fs, cfg, saved)
}

// joinSHA256 is the SHA-256 of the join string join, as hex.
func joinSHA256(
	join string,
) string {
	sum := sha256.Sum256([]byte(join))

	return hex.EncodeToString(sum[:])
}

// writeJoin writes s as the join that keyDir keeps.
func writeJoin(
	ctx context.Context,
	fs avfs.VFS,
	keyDir string,
	s savedJoin,
) error {
	//nolint:errcheck // a saved join of strings always marshals
	out, _ := json.Marshal(s)

	return atomicfile.Write(ctx, fs, filepath.Join(keyDir, NATSJoinFile), out, 0o600)
}

// readJoin is the join that key_dir keeps.
func readJoin(
	fs avfs.VFS,
	keyDir string,
) (savedJoin, error) {
	data, err := avfs.ReadFile(fs, filepath.Join(keyDir, NATSJoinFile))
	if err != nil {
		return savedJoin{}, err
	}
	var s savedJoin
	if err := json.Unmarshal(data, &s); err != nil {
		return savedJoin{}, fmt.Errorf("%s: %w", NATSJoinFile, err)
	}
	// A join of an earlier version kept one host and one port.
	if len(s.URLs) == 0 {
		return savedJoin{}, fmt.Errorf(
			"%s has no urls: join again with a new join string",
			NATSJoinFile,
		)
	}

	return s, nil
}

// joinNow sends the signed join request with the bootstrap user of the join
// string, and keeps what the controller replies: its key, as the agent's
// admission, and the agent's NATS user, in NATSJoinFile.
func joinNow(
	ctx context.Context,
	log *slog.Logger,
	fs avfs.VFS,
	cfg config.Config,
) (savedJoin, error) {
	j, err := parseNATSJoin(cfg.Agent.Join)
	if err != nil {
		return savedJoin{}, err
	}
	if !j.hasNamespace {
		j.namespace = cfg.Agent.NATS.Namespace
	}
	id, err := getIdentity(fs, cfg.Agent.Hostname)
	if err != nil {
		return savedJoin{}, err
	}
	keyDir := cfg.Agent.PKI.KeyDir
	keys := pki.New(fs, keyDir, "agent", pki.WithEncryptionKey(),
		pki.WithMaker(audit.Pending{Log: log}.Make))
	if err := loadAgentKeys(
		ctx,
		log,
		keys,
		func() error { return keys.LoadOrGenerate(ctx) },
	); err != nil {
		return savedJoin{}, fmt.Errorf("load or make the agent's keys: %w", err)
	}
	// The agent's own NATS user, for operator mode: the controller mints a
	// JWT for its public key, and the seed stays here.
	userSeed, userKey, err := newNATSUser()
	if err != nil {
		return savedJoin{}, err
	}
	req := pki.JoinRequest{
		Token:         j.token,
		MachineID:     id.MachineID,
		Hostname:      id.Hostname,
		PublicKey:     keys.PublicKey(),
		EncryptionKey: keys.EncryptionPublicKey(),
		NATSUserKey:   userKey,
	}
	req.Sign(keys.PrivateKey())
	//nolint:errcheck // a request of strings and keys always marshals
	data, _ := json.Marshal(req)

	var seen []*x509.Certificate
	opts := &natsclient.Options{URLs: j.urls, Name: "osapi-agent-join"}
	switch {
	// Creds win over a user: token create never writes both.
	case len(j.creds) > 0:
		opts.Auth = natsclient.AuthOptions{AuthType: natsclient.CredsAuth, Creds: j.creds}
	case j.user != "":
		opts.Auth = natsclient.AuthOptions{
			AuthType: natsclient.UserPassAuth,
			Username: j.user,
			Password: j.password,
		}
	default:
		// A string with no user is for a server whose auth callout checks
		// the token itself, or one with no auth, which ignores it.
		opts.Auth = natsclient.AuthOptions{AuthType: natsclient.TokenAuth, Token: j.token}
	}
	if err := bus.SetInbox(fs, opts, bus.RoleJoin); err != nil {
		return savedJoin{}, err
	}
	switch {
	case j.scheme == "tls" && j.fingerprint != "":
		c := tlspolicy.Pinned(j.fingerprint, errFingerprint)
		verify := c.VerifyConnection
		c.VerifyConnection = func(cs tls.ConnectionState) error {
			seen = cs.PeerCertificates

			return verify(cs)
		}
		opts.TLS = c
	case j.scheme == "tls":
		// The controller's trust: its CA, or else the system's roots, and
		// its server_name, or else the host of each server that nats.go
		// dials.
		c := tlspolicy.Client()
		c.RootCAs = joinRoots
		if len(j.ca) > 0 {
			c.RootCAs = x509.NewCertPool()
			for _, ca := range j.ca {
				c.RootCAs.AddCert(ca)
			}
		}
		c.ServerName = j.serverName
		opts.TLS = c
	}
	subject := pki.JoinRequestSuffix
	if j.namespace != "" {
		subject = j.namespace + "." + subject
	}
	addr := strings.Join(j.urls, ",")
	log.Info(
		"joining over NATS",
		slog.String("server", addr),
		slog.String("machine_id", id.MachineID),
	)
	raw, err := natsRequest(ctx, log, opts, subject, data)
	if err != nil {
		return savedJoin{}, fmt.Errorf("%s: %w", addr, err)
	}
	var reply pki.JoinReply
	if err := json.Unmarshal(raw, &reply); err != nil {
		return savedJoin{}, fmt.Errorf("the reply of the join: %w", err)
	}
	if reply.Error != "" {
		return savedJoin{}, errors.New(reply.Error)
	}
	// The controller seals the password of the agent's user to the
	// encryption key of the request.
	if n := reply.NATS; n.Password != "" {
		password, err := seal.OpenOne(pki.JoinPasswordID(id.MachineID), n.Password,
			n.PasswordKey, keys.EncryptionKey())
		if err != nil {
			return savedJoin{}, fmt.Errorf("the password of the join: %w", err)
		}
		reply.NATS.Password = password.Reveal()
	}

	s, err := keepJoin(ctx, fs, keyDir, j, reply, userSeed, seen)
	if err != nil {
		return savedJoin{}, fmt.Errorf(
			"keep the join: %w; the controller spent the token, so join again with a new one",
			err,
		)
	}
	log.Info("joined over NATS, agent admitted", slog.String("machine_id", id.MachineID))

	return s, nil
}

// keepJoin writes what the reply of a join gives the agent: the controller's
// key, the NATS user seed or creds, and last the saved join, which the next
// start reads. When a write fails, it puts back each file as it was, so no
// file stays from a join that the agent did not keep, and the join string of
// an earlier join still works.
func keepJoin(
	ctx context.Context,
	fs avfs.VFS,
	keyDir string,
	j natsJoinString,
	reply pki.JoinReply,
	userSeed []byte,
	seen []*x509.Certificate,
) (savedJoin, error) {
	// The creds are made before the first write, so a JWT that is not one
	// leaves no file.
	var creds []byte
	if reply.NATS.JWT != "" {
		var err error
		if creds, err = natsjwt.Creds(reply.NATS.JWT, userSeed); err != nil {
			return savedJoin{}, fmt.Errorf("the JWT of the join: %w", err)
		}
	}
	// undo puts back each file that the join changed.
	var undo []func() error
	// change runs fn, which changes the file at path, of mode mode. When fn
	// fails, it puts back each file.
	change := func(
		path string,
		mode os.FileMode,
		fn func() error,
	) error {
		old, err := avfs.ReadFile(fs, path)
		missing := errors.Is(err, iofs.ErrNotExist)
		if err == nil || missing {
			err = fn()
		}
		if err != nil {
			for _, u := range undo {
				//nolint:errcheck // best effort: the error of fn is returned
				_ = u()
			}

			return err
		}
		undo = append(undo, func() error {
			if missing {
				return fs.Remove(path)
			}

			return atomicfile.Write(ctx, fs, path, old, mode)
		})

		return nil
	}
	write := func(
		path string,
		data []byte,
		mode os.FileMode,
	) error {
		return change(path, mode, func() error {
			return atomicfile.Write(ctx, fs, path, data, mode)
		})
	}

	keyPEM := pki.PublicKeyPEM(reply.ControllerPublicKey)
	if err := write(filepath.Join(keyDir, EnrolledControllerKey), keyPEM, 0o640); err != nil {
		return savedJoin{}, err
	}
	s := savedJoin{
		URLs: j.urls, Namespace: j.namespace,
		Username: reply.NATS.Username, Password: reply.NATS.Password,
		Labels: reply.Labels, JoinSHA256: j.sha256,
	}
	// With auth callout, the agent connects with its own user key, which
	// the callout admits as this machine.
	if reply.NATS.Callout {
		s.NKeyFile = filepath.Join(keyDir, natsUserSeed)
		if err := write(s.NKeyFile, userSeed, 0o600); err != nil {
			return savedJoin{}, err
		}
	}
	if creds != nil {
		s.CredsFile = filepath.Join(keyDir, natsCreds)
		if err := write(s.CredsFile, creds, 0o600); err != nil {
			return savedJoin{}, err
		}
	}
	s.CA, s.ServerName = joinTrust(seen)
	if j.fingerprint == "" {
		s.CA, s.ServerName = "", j.serverName
		for _, ca := range j.ca {
			s.CA += string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.Raw}))
		}
	}
	// These are of an earlier join, whose controller can be a different one:
	// the certificate, which applyJoin keeps when it is there, the next
	// controller key, and the serial, which starts again at each controller.
	next := controllerkey.Follower{NextFile: filepath.Join(keyDir, EnrolledControllerNextKey)}
	for _, file := range append(next.NextFiles(),
		filepath.Join(keyDir, natsJoinCA), filepath.Join(keyDir, natsCertSerial)) {
		if err := change(file, 0o640, func() error { return fs.RemoveAll(file) }); err != nil {
			return savedJoin{}, err
		}
	}
	if err := change(filepath.Join(keyDir, NATSJoinFile), 0o600, func() error {
		return writeJoin(ctx, fs, keyDir, s)
	}); err != nil {
		return savedJoin{}, err
	}

	return s, nil
}

// applyJoin is cfg with the NATS settings of s.
func applyJoin(
	ctx context.Context,
	fs avfs.VFS,
	cfg config.Config,
	s savedJoin,
) (config.Config, error) {
	n := &cfg.Agent.NATS
	n.URLs, n.Namespace = s.URLs, s.Namespace
	n.Auth = config.NATSAuth{Type: "none"}
	switch {
	case s.CredsFile != "":
		n.Auth = config.NATSAuth{Type: "creds", CredsFile: s.CredsFile}
	case s.NKeyFile != "":
		n.Auth = config.NATSAuth{Type: "nkey", NKeyFile: s.NKeyFile}
	case s.Username != "":
		n.Auth = config.NATSAuth{Type: "user_pass", Username: s.Username, Password: s.Password}
	}
	// A server_name, a ca_file or a fingerprint of the agent's own config
	// wins over what the join saved.
	own := n.TLS
	n.TLS = config.ClientTLS{}
	if strings.HasPrefix(s.URLs[0], "tls://") {
		n.TLS.Enabled = true
		n.TLS.ServerName = cmp.Or(own.ServerName, s.ServerName)
		n.TLS.CAFile, n.TLS.Fingerprint = own.CAFile, own.Fingerprint
		// With a fingerprint, the connection does not read a ca_file.
		if n.TLS.CAFile == "" && n.TLS.Fingerprint == "" && s.CA != "" {
			ca := filepath.Join(cfg.Agent.PKI.KeyDir, natsJoinCA)
			// The file can hold the certificate of a rotation, which is later
			// than the one of the join.
			_, err := avfs.ReadFile(fs, ca)
			if errors.Is(err, iofs.ErrNotExist) {
				err = atomicfile.Write(ctx, fs, ca, []byte(s.CA), 0o640)
			}
			if err != nil {
				return cfg, err
			}
			n.TLS.CAFile = ca
		}
	}
	// The labels of the token win over the agent's own config for each key
	// that the token sets, as the controller counts them, so the agent takes
	// the jobs of the labels that select it. The map is a copy, so the
	// caller's config keeps its own.
	labels := maps.Clone(cfg.Agent.Labels)
	if labels == nil && len(s.Labels) > 0 {
		labels = map[string]string{}
	}
	maps.Copy(labels, s.Labels)
	cfg.Agent.Labels = labels
	cfg.Agent.Join = ""

	return cfg, nil
}
