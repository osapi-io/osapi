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
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sigstore/sigstore-go/pkg/verify"
	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/initsys"
	"github.com/osapi-io/osapi/internal/natsauth"
	"github.com/osapi-io/osapi/internal/sshexec"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
	"github.com/osapi-io/osapi/pkg/sdk/client"
)

// sudoProgram is the program that runs each command of a host as root,
// with -n so that it never asks for a password.
const sudoProgram = "sudo"

// tracerName names the spans of the cluster commands.
const tracerName = "osapi-cluster"

// binary is where the command puts osapi on a host.
const binary = "/usr/local/bin/osapi"

// adminSubject is the subject of the admin token that the command makes.
const adminSubject = "osapi-cluster-apply"

// Apply installs osapi on each host of the cluster file, over SSH: osapi
// install --url on the host of the controller, and osapi install --agent
// with a join token of one use on each other host. A host that has the
// config of an agent gets the install again, with no join token: the build
// of this run, and the values of the file. It gives the URL and an admin
// token, and writes them to the config of the CLI beside the cluster file,
// unless that is the config of an agent that the run installed here. A host
// with remove gets no connection: the Cluster reconciler removes it. At the end
// it waits until the Cluster reconciler gave each other host its config.
func Apply(
	ctx context.Context,
	d Deps,
	in ApplyInput,
) (out ApplyOutput, err error) {
	stop, err := d.Tracer(ctx, tracerName)
	if err != nil {
		return ApplyOutput{}, err
	}
	//nolint:errcheck // the apply is done: a flush that fails loses only its spans
	defer func() { _ = stop(context.WithoutCancel(ctx)) }()
	ctx, span := opspan.Root(ctx, tracerName, "cluster.apply")
	defer func() { err = opspan.End(span, err) }()

	path := cmp.Or(in.File, filepath.Join(filepath.Dir(d.File()), defaultFile))
	f, err := Load(ctx, d.FS, path)
	if err != nil {
		return ApplyOutput{}, err
	}
	cli := filepath.Join(filepath.Dir(path), clientFile)
	if err := checkClient(d.FS, path, cli); err != nil {
		return ApplyOutput{}, err
	}
	key, via, err := keys(d, f.SSH)
	if err != nil {
		return ApplyOutput{}, err
	}

	out = ApplyOutput{URL: f.URL, Hosts: []HostResult{}}
	st := newStore(d, f)
	// The host of the controller is first: each other host joins it.
	var controller *host
	var updated, hosts []joined
	var c *client.Client
	var m members
	for _, h := range f.ordered() {
		if h.Remove {
			out.Hosts = append(out.Hosts,
				HostResult{Address: h.Address, Roles: h.Roles, State: HostLeaving})

			continue
		}
		sh, err := dial(ctx, d, h.Address, f.SSH.User, key, via)
		if err != nil {
			return out, err
		}
		defer func() { _ = sh.Close() }()
		state, err := apply(ctx, f, st, h, sh, controller)
		if err != nil {
			return out, err
		}
		if controller == nil {
			controller = &host{address: h.Address, sh: sh}
			token, err := adminToken(ctx, d, f.URL, cli, controller)
			if err != nil {
				return out, err
			}
			out.Token = token
			if c, err = controllerClient(ctx, d, f.URL, token, controller); err != nil {
				return out, err
			}
			if m, err = readMembers(ctx, c, f); err != nil {
				return out, err
			}
		}
		if state == HostUpdated {
			updated = append(updated, joined{Host: h, sh: sh})
		}
		hosts = append(hosts, joined{Host: h, sh: sh})
		out.Hosts = append(out.Hosts, HostResult{Address: h.Address, Roles: h.Roles, State: state})
	}
	if err := setLabels(ctx, c, updated); err != nil {
		return out, err
	}
	if out.Revision, out.Dropped, err = writeSpec(ctx, d, c, f, st, hosts, m); err != nil {
		return out, err
	}
	out.Binaries = st.results()
	// This computer is a host of the file, and the run installed its agent: cli
	// is the config of that agent now, and the output has the token.
	if !agentIn(d.FS, filepath.Dir(cli)) {
		if err := writeClient(ctx, d.FS, cli, f.URL, controller.pin, out.Token); err != nil {
			return out, err
		}
		out.Config = cli
	}
	err = waitHosts(ctx, c, &out)

	return out, err
}

// Reset removes osapi from each host of the cluster file over SSH, with
// osapi uninstall --purge: the agents first, and the host of the
// controller last. It needs no controller. A host with no osapi is skipped,
// and a host with remove that it cannot connect to is unreachable.
func Reset(
	ctx context.Context,
	d Deps,
	in ResetInput,
) (out ResetOutput, err error) {
	stop, err := d.Tracer(ctx, tracerName)
	if err != nil {
		return ResetOutput{}, err
	}
	//nolint:errcheck // the reset is done: a flush that fails loses only its spans
	defer func() { _ = stop(context.WithoutCancel(ctx)) }()
	ctx, span := opspan.Root(ctx, tracerName, "cluster.reset")
	defer func() { err = opspan.End(span, err) }()

	f, err := Load(ctx, d.FS, in.File)
	if err != nil {
		return ResetOutput{}, err
	}
	key, via, err := keys(d, f.SSH)
	if err != nil {
		return ResetOutput{}, err
	}

	out = ResetOutput{Hosts: []HostResult{}}
	hosts := f.ordered()
	slices.Reverse(hosts)
	for _, h := range hosts {
		state, err := reset(ctx, d, f, h, key, via)
		res := HostResult{Address: h.Address, Roles: h.Roles, State: state}
		if h.Remove && state == HostUnreachable {
			// A host that leaves can be gone.
			res.Error, err = err.Error(), nil
		}
		if err != nil {
			return out, err
		}
		out.Hosts = append(out.Hosts, res)
	}

	return out, nil
}

// reset removes osapi from h, with its configs and its state. With an error,
// the state is HostUnreachable when it cannot connect to h.
func reset(
	ctx context.Context,
	d Deps,
	f File,
	h Host,
	key []byte,
	via []sshexec.Hop,
) (HostState, error) {
	sh, err := dial(ctx, d, h.Address, f.SSH.User, key, via)
	if err != nil {
		return HostUnreachable, err
	}
	defer func() { _ = sh.Close() }()
	if err := checkSudo(ctx, sh, h.Address); err != nil {
		return "", err
	}
	res, err := try(ctx, sh, h.Address, []string{sudoProgram, "-n", "test", "-x", binary}, nil)
	if err != nil {
		return "", err
	}
	if res.Code != 0 {
		return HostSkipped, nil
	}
	if _, err := run(ctx, sh, h.Address,
		[]string{sudoProgram, "-n", binary, "uninstall", "--purge"}, nil); err != nil {
		return "", err
	}

	return HostRemoved, nil
}

// checkSudo fails when the user of the file needs a password for sudo on
// the host at address.
func checkSudo(
	ctx context.Context,
	sh Shell,
	address string,
) error {
	if _, err := run(ctx, sh, address, []string{sudoProgram, "-n", "true"}, nil); err != nil {
		return fmt.Errorf("%w: the user of the file needs sudo with no password", err)
	}

	return nil
}

// dial connects to the host at address, through each jump host of via, with
// key and the keys of the SSH agent. Its span has the host, the jump hosts,
// whether the SSH agent gave keys, and why not, and never a key.
func dial(
	ctx context.Context,
	d Deps,
	address string,
	user string,
	key []byte,
	via []sshexec.Hop,
) (sh Shell, err error) {
	jumps := make([]string, 0, len(via))
	for _, h := range via {
		jumps = append(jumps, h.Address)
	}
	ctx, span := opspan.Start(ctx, tracerName, "cluster.dial",
		attribute.String("osapi.host", address),
		attribute.StringSlice("osapi.jump_hosts", jumps))
	defer func() { err = opspan.End(span, err) }()
	ag, closeAgent := d.Agent()
	//nolint:errcheck // the dial is done with the agent, and its close drops no key
	defer func() { _ = closeAgent() }()
	// An SSH agent that gives no keys, such as a locked one or one at a
	// socket that nothing listens at, is not used.
	used := ag != nil
	if used {
		if _, err := ag.Signers(); err != nil {
			used = false
			span.SetAttributes(attribute.String("osapi.ssh_agent_error", err.Error()))
		}
	}
	span.SetAttributes(attribute.Bool("osapi.ssh_agent", used))

	return d.Dial(ctx, address, user, key, ag, via...)
}

// keys are the private key of ssh, or none, and the jump host of ssh as a
// hop, or none: its user and its key are those of ssh when the file gives
// none. With no key, a connection uses the keys of the SSH agent.
func keys(
	d Deps,
	s SSH,
) ([]byte, []sshexec.Hop, error) {
	var key []byte
	if s.Key != "" {
		var err error
		if key, err = d.FS.ReadFile(expand(s.Key, d.Home)); err != nil {
			return nil, nil, fmt.Errorf("read the private key: %w", err)
		}
	}
	if s.Jump == nil {
		return key, nil, nil
	}
	hop := sshexec.Hop{Address: s.Jump.Address, User: cmp.Or(s.Jump.User, s.User), Key: key}
	if s.Jump.Key != "" {
		var err error
		if hop.Key, err = d.FS.ReadFile(expand(s.Jump.Key, d.Home)); err != nil {
			return nil, nil, fmt.Errorf("read the private key of the jump host: %w", err)
		}
	}

	return key, []sshexec.Hop{hop}, nil
}

// apply puts osapi of this build on h, through sh, and runs its install:
// on the host of the controller, with --url, and on another host, as an
// agent, with a join token from controller, nil for the host of the
// controller. A host that has the config of an agent gets no join token.
func apply(
	ctx context.Context,
	f File,
	st *store,
	h Host,
	sh Shell,
	controller *host,
) (HostState, error) {
	if err := checkSudo(ctx, sh, h.Address); err != nil {
		return "", err
	}
	res, err := try(
		ctx,
		sh,
		h.Address,
		[]string{sudoProgram, "-n", "test", "-e", install.AgentConfig},
		nil,
	)
	if err != nil {
		return "", err
	}
	joined := res.Code == 0
	sum, err := put(ctx, st, sh, h.Address)
	if err != nil {
		return "", err
	}
	// The host of the controller signs the permissions of the roles of
	// NATS again for a new build, before its install restarts NATS.
	signed := sum
	if controller == nil {
		if signed, err = sign(ctx, sh, h.Address, sum); err != nil {
			return "", err
		}
	}
	args := []string{sudoProgram, "-n", binary, "install"}
	var stdin []byte
	switch {
	case controller == nil:
		args = append(args, "--url", f.URL)
	case joined:
		// The agent has its keys: the install refuses a join string.
		args = append(args, "--agent")
	default:
		join, err := joinToken(ctx, controller, h.Labels)
		if err != nil {
			return "", err
		}
		args = append(args, "--agent", "--join", "-")
		stdin = []byte(join)
	}
	if len(h.Labels) > 0 {
		args = append(args, "--labels", labels(h.Labels))
	}
	if len(h.Privileged) > 0 {
		args = append(args, "--privileged", strings.Join(h.Privileged, ","))
	}
	if t := f.Tracing; t != nil {
		args = append(args, "--tracing", t.OTLPEndpoint)
		if t.TLS.Enabled {
			args = append(args, "--tracing-tls")
		}
		if t.TLS.ServerName != "" {
			args = append(args, "--tracing-server-name", t.TLS.ServerName)
		}
		if t.TLS.CAFile != "" {
			args = append(args, "--tracing-ca-file", t.TLS.CAFile)
		}
	}
	if _, err := run(ctx, sh, h.Address, args, stdin); err != nil {
		return "", err
	}
	if signed != sum {
		// NATS signed them with this build at its first start, or sign did.
		if _, err := run(ctx, sh, h.Address, writeFile(asNATS(), signedWith),
			[]byte(sum+"\n")); err != nil {
			return "", err
		}
	}
	if joined {
		return HostUpdated, nil
	}

	return HostInstalled, nil
}

// put copies osapi of this build to h, through sh, when the binary of the
// host does not have its SHA-256: this binary, or for a host of another OS
// or CPU the binary of binaries in the file, or of the release of this
// binary. The SHA-256, not the version, tells them apart: two builds of one
// commit with changes have the same version. It gives the SHA-256.
func put(
	ctx context.Context,
	st *store,
	sh Shell,
	host string,
) (string, error) {
	res, err := run(ctx, sh, host, []string{"uname", "-sm"}, nil)
	if err != nil {
		return "", err
	}
	p := platform(string(res.Stdout))
	want, err := st.sum(ctx, p)
	if err != nil {
		return "", fmt.Errorf("the host %s, %s: %w", host, p, err)
	}
	res, err = try(ctx, sh, host, []string{"sha256sum", binary}, nil)
	if err != nil {
		return "", err
	}
	if have, _, _ := strings.Cut(string(res.Stdout), " "); res.Code == 0 && have == want {
		return want, nil
	}
	data, err := st.binary(ctx, p)
	if err != nil {
		return "", fmt.Errorf("the host %s, %s: %w", host, p, err)
	}
	_, err = run(ctx, sh, host, []string{
		sudoProgram, "-n", "sh", "-c",
		"umask 022 && cat > " + binary + ".new && chmod 0755 " + binary + ".new && " +
			"mv -f " + binary + ".new " + binary,
	}, data)

	return want, err
}

// natsAuth is where NATS keeps its keys and the credentials of each role,
// which it makes at its first start.
var natsAuth = config.NATSAuthDir(install.NATSKeyDir)

// signedWith is the file in natsAuth of the SHA-256 of the build that
// signed the permissions of the roles.
var signedWith = filepath.Join(natsAuth, "signed-with")

// keyFiles are the files in natsAuth that operator update reads. A file of
// the second half that is not there, the update makes.
var keyFiles = []string{
	"operator.nk", "account.nk", "agent-signing.nk", "join-signing.nk", "resolver.conf",
	natsauth.OperatorSigningKeyFile, natsauth.SystemSigningKeyFile,
	natsauth.ControllerKeySigningKeyFile,
}

// asNATS are words that run as the user of NATS, which owns natsAuth.
func asNATS(
	words ...string,
) []string {
	return append([]string{sudoProgram, "-n", "-u", initsys.NATSUser}, words...)
}

// writeFile are the words that write their standard input to path, mode
// 0600 when the file is new, as the user of who.
func writeFile(
	who []string,
	path string,
) []string {
	return append(who, "sh", "-c", `umask 077 && cat > "$1"`, "sh", path)
}

// maxKeyFile is the most bytes of a file that the sign reads from
// natsAuth: a key, a credential and resolver.conf are a few KiB.
const maxKeyFile = 1 << 20

// copyIn is the script that root runs to copy each file of natsAuth that
// it names into the directory of the sign: the user of NATS reads it, at
// most maxKeyFile bytes, and a larger file is the error. A file that is
// not there is not copied. Its arguments are the directory, natsAuth and
// the names.
var copyIn = fmt.Sprintf(`set -e
umask 077
t=$1 d=$2
shift 2
for f in "$@"; do
  sudo -n -u %[1]s test -e "$d/$f" || continue
  sudo -n -u %[1]s head -c %[2]d "$d/$f" > "$t/$f"
  n=$(wc -c < "$t/$f")
  if [ $n -gt %[3]d ]; then
    echo "$d/$f has more than %[3]d bytes" >&2
    exit 1
  fi
done`, initsys.NATSUser, maxKeyFile+1, maxKeyFile)

// copyOut is the script that root runs to copy each file of the directory
// of the sign that it names into natsAuth, which the user of NATS writes,
// mode 0600 when the file is new. Its arguments are the directory, natsAuth
// and the names.
var copyOut = fmt.Sprintf(`set -e
t=$1 d=$2
shift 2
for f in "$@"; do
  sudo -n -u %s sh -c 'umask 077 && cat > "$1"' sh "$d/$f" < "$t/$f"
done`, initsys.NATSUser)

// sign signs the account and the credentials of each role of NATS again,
// with the same keys and the permissions of the build of SHA-256 sum, when
// natsAuth has keys and signedWith names another build. operator create
// keeps the permissions of the build that made it, so a build that adds a
// subject or a bucket to a role needs it. The update runs as root with the
// config of the controller, so the command writes its audit entry, in a
// directory of its own that mktemp makes. The files go in and out of it on
// the host, with copyIn and copyOut, so no key crosses the connection. It
// gives the SHA-256 in signedWith before the run: sum when it was there.
func sign(
	ctx context.Context,
	sh Shell,
	host string,
	sum string,
) (signed string, err error) {
	res, err := try(ctx, sh, host, asNATS("cat", signedWith), nil)
	if err != nil {
		return "", err
	}
	if res.Code == 0 {
		signed = strings.TrimSpace(string(res.Stdout))
	}
	if signed == sum {
		return signed, nil
	}
	res, err = try(ctx, sh, host, asNATS("test", "-e", filepath.Join(natsAuth, "operator.nk")),
		nil)
	if err != nil || res.Code != 0 {
		// With no keys, NATS makes them with this build at its first start.
		return signed, err
	}
	res, err = run(ctx, sh, host, []string{sudoProgram, "-n", "mktemp", "-d"}, nil)
	if err != nil {
		return "", err
	}
	dir := strings.TrimSpace(string(res.Stdout))
	defer func() {
		if _, rmErr := run(
			ctx,
			sh,
			host,
			[]string{sudoProgram, "-n", "rm", "-rf", dir},
			nil,
		); err == nil {
			err = rmErr
		}
	}()
	if _, err := run(ctx, sh, host, append([]string{
		sudoProgram, "-n", "sh", "-c", copyIn, "sh", dir,
		natsAuth,
	}, keyFiles...), nil); err != nil {
		return "", err
	}
	res, err = run(ctx, sh, host, controllerWords(
		"nats", "auth", "operator", "update", "--out", dir, "--json"), nil)
	if err != nil {
		return "", err
	}
	var out struct {
		Files []struct {
			Path string `json:"path"`
		} `json:"files"`
	}
	if err := json.Unmarshal(res.Stdout, &out); err != nil || len(out.Files) == 0 {
		return "", fmt.Errorf("on %s, the files of the update: %w", host, errOutput)
	}
	names := make([]string, 0, len(out.Files))
	for _, f := range out.Files {
		// It names the paths of dir, and NATS does not read it.
		if name := filepath.Base(f.Path); name != natsauth.OsapiConfig {
			names = append(names, name)
		}
	}
	if _, err := run(ctx, sh, host, append([]string{
		sudoProgram, "-n", "sh", "-c", copyOut, "sh", dir,
		natsAuth,
	}, names...), nil); err != nil {
		return "", err
	}

	return signed, nil
}

// store is the binary of osapi of this build for each platform of a run,
// and its SHA-256: the path of binaries in the file, this binary on its own
// platform, or else the binary of the release of this binary. It reads or
// downloads each binary, and checksums.txt of the release, at most one
// time in a run, and verifies each file that it downloads. A host whose
// binary has the SHA-256 of checksums.txt needs no download of the binary.
type store struct {
	d Deps
	f File
	// from are where the binary of each platform is from, by platform.
	from map[string]BinaryResult
	// sums are the SHA-256 of the binary of each platform, as hex.
	sums map[string]string
	// data are the binaries that the run read or downloaded, by platform.
	data map[string][]byte
	// checksums is checksums.txt of the release, when the run got it.
	checksums []byte
	// attestations is attestations.jsonl of the release, when the run got it,
	// and verifier checks each one of them.
	attestations []byte
	verifier     *verify.Verifier
}

// newStore is the store of a run with the deps d and the file f.
func newStore(
	d Deps,
	f File,
) *store {
	return &store{
		d: d, f: f, from: map[string]BinaryResult{}, sums: map[string]string{},
		data: map[string][]byte{},
	}
}

// results are where the binary of each platform of the run is from, in the
// order of the platforms.
func (s *store) results() []BinaryResult {
	return slices.SortedFunc(maps.Values(s.from), func(a, b BinaryResult) int {
		return cmp.Compare(a.Platform, b.Platform)
	})
}

// local is the path of the binary of platform on this computer, what it
// is, and whether there is one: the path of binaries, or this binary.
func (s *store) local(
	platform string,
) (path string, what string, ok bool, err error) {
	if path, ok := s.f.Binaries[platform]; ok {
		return expand(path, s.d.Home), "the binary of binaries", true, nil
	}
	if platform != s.d.Platform {
		return "", "", false, nil
	}
	if path, err = s.d.Binary(); err != nil {
		return "", "", false, fmt.Errorf("find this binary: %w", err)
	}

	return path, "this binary", true, nil
}

// sum is the SHA-256 of the binary of platform, as hex: of a binary on
// this computer, or from checksums.txt of the release, which it verifies.
func (s *store) sum(
	ctx context.Context,
	platform string,
) (string, error) {
	if sum, ok := s.sums[platform]; ok {
		return sum, nil
	}
	path, what, ok, err := s.local(platform)
	if err != nil {
		return "", err
	}
	if ok {
		data, err := s.d.FS.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("read %s: %w", what, err)
		}
		s.data[platform] = data
		sum := sha256.Sum256(data)
		s.sums[platform] = hex.EncodeToString(sum[:])
		s.from[platform] = BinaryResult{Platform: platform, Source: path}

		return s.sums[platform], nil
	}
	if s.checksums == nil {
		sums, err := s.get(ctx, checksumsFile)
		if err == nil {
			err = s.verify(ctx, checksumsFile, sums)
		}
		if err != nil {
			return "", giveBinary(err, platform)
		}
		s.checksums = sums
	}
	name := s.name(platform)
	for line := range strings.SplitSeq(string(s.checksums), "\n") {
		if sum, file, ok := strings.Cut(strings.TrimSpace(line), "  "); ok && file == name {
			s.sums[platform] = sum
			s.from[platform] = BinaryResult{
				Platform: platform, Source: "release " + s.tag(), Verified: true,
			}

			return sum, nil
		}
	}

	return "", giveBinary(fmt.Errorf("the release %s has no %s", s.tag(), name), platform)
}

// giveBinary is err, a release that the run cannot use, with what to do.
func giveBinary(
	err error,
	platform string,
) error {
	return fmt.Errorf("%w: give the binary of %s in binaries of the cluster file", err, platform)
}

// binary is the binary of platform, after sum of it: read from this
// computer, or downloaded from the release. A download must have the SHA-256
// of its name in checksums.txt, as an attestation alone also passes for the
// binary of another CPU, and an attestation of its own.
func (s *store) binary(
	ctx context.Context,
	platform string,
) ([]byte, error) {
	if data, ok := s.data[platform]; ok {
		return data, nil
	}
	name := s.name(platform)
	data, err := s.get(ctx, name)
	if err != nil {
		return nil, giveBinary(err, platform)
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != s.sums[platform] {
		return nil, giveBinary(fmt.Errorf("%s does not have the SHA-256 of %s of the release %s",
			name, checksumsFile, s.tag()), platform)
	}
	if err := s.verify(ctx, name, data); err != nil {
		return nil, giveBinary(err, platform)
	}
	s.data[platform] = data

	return data, nil
}

// get downloads the file name of the release. Its span has the URL and the
// size of the file.
func (s *store) get(
	ctx context.Context,
	name string,
) (data []byte, err error) {
	url := s.release() + name
	ctx, span := opspan.Start(
		ctx,
		tracerName,
		"cluster.download",
		attribute.String("osapi.url", url),
	)
	defer func() {
		span.SetAttributes(attribute.Int("osapi.size", len(data)))
		err = opspan.End(span, err)
	}()

	if data, err = s.d.Get(ctx, url); err != nil {
		return nil, fmt.Errorf("download %s of the release %s: %w", name, s.tag(), err)
	}

	return data, nil
}

// releases is where the binaries of each release of osapi are.
const releases = "https://github.com/osapi-io/osapi/releases/download/"

// release is the URL of the release of this binary.
func (s *store) release() string {
	return releases + s.tag() + "/"
}

// tag is the tag of the release of this binary. It has a v, and the version
// of the binary has none.
func (s *store) tag() string {
	return "v" + strings.TrimPrefix(s.d.Version, "v")
}

// name is the name of the binary of platform in the release.
func (s *store) name(
	platform string,
) string {
	return "osapi_" + strings.TrimPrefix(s.d.Version, "v") + "_" +
		strings.ReplaceAll(platform, "/", "_")
}

// platform is the OS and the CPU of uname -sm, such as linux/amd64.
func platform(
	uname string,
) string {
	os, cpu, _ := strings.Cut(strings.TrimSpace(uname), " ")
	switch cpu {
	case "x86_64":
		cpu = "amd64"
	case "aarch64":
		cpu = "arm64"
	}

	return strings.ToLower(os) + "/" + cpu
}

// controllerWords are the words that run osapi with words as root, with the
// config of the controller that the install wrote.
func controllerWords(
	words ...string,
) []string {
	return append([]string{sudoProgram, "-n", binary, "-f", install.ControllerConfig}, words...)
}

// adminToken is the admin token of the config of the CLI at path, when the
// controller at url accepts it. Else it makes one with the keys of the
// controller, on its host.
func adminToken(
	ctx context.Context,
	d Deps,
	url string,
	path string,
	c *host,
) (string, error) {
	if token := savedToken(d.FS, path, url); token != "" {
		saved, err := controllerClient(ctx, d, url, token, c)
		if err != nil {
			return "", err
		}
		_, _, err = readSpec(ctx, saved)
		if refused := new(client.AuthError); !errors.As(err, &refused) {
			return token, err
		}
	}
	res, err := run(ctx, c.sh, c.address, controllerWords(
		"controller", "token", "generate", "--roles", "admin", "--subject", adminSubject,
		"--json"), nil)
	if err != nil {
		return "", err
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(res.Stdout, &out); err != nil || out.Token == "" {
		return "", fmt.Errorf("on %s, the admin token: %w", c.address, errOutput)
	}

	return out.Token, nil
}

// joinToken makes a join token of one use with the config of the
// controller, on its host, and gives its join string.
func joinToken(
	ctx context.Context,
	c *host,
	l map[string]string,
) (string, error) {
	words := controllerWords(
		"controller", "join", "token", "create", "--uses", "1", "--expires", "10m", "--json")
	if len(l) > 0 {
		// The agent that joins with the token gets its labels.
		words = append(words, "--labels", labels(l))
	}
	res, err := run(ctx, c.sh, c.address, words, nil)
	if err != nil {
		return "", err
	}
	var out struct {
		Join string `json:"join"`
	}
	if err := json.Unmarshal(res.Stdout, &out); err != nil || out.Join == "" {
		return "", fmt.Errorf("on %s, the join token: %w", c.address, errOutput)
	}

	return out.Join, nil
}

// errOutput is the output of a command that the command cannot read.
var errOutput = errors.New("the output of osapi is not what this binary reads: " +
	"run osapi cluster apply with the same version as the host")

// run runs the words of a command on host through sh, and fails on a code
// that is not zero, with its standard error.
func run(
	ctx context.Context,
	sh Shell,
	host string,
	words []string,
	stdin []byte,
) (sshexec.Result, error) {
	res, err := try(ctx, sh, host, words, stdin)
	if err != nil {
		return res, err
	}
	if res.Code != 0 {
		return res, fmt.Errorf("on %s, %s exited %d: %s", host, strings.Join(words, " "),
			res.Code, strings.TrimSpace(string(res.Stderr)))
	}

	return res, nil
}

// try runs the words of a command on host through sh, with stdin when it
// is not nil, and gives its exit code. Its span has the host, the words and
// the exit code, and never the standard input.
func try(
	ctx context.Context,
	sh Shell,
	host string,
	words []string,
	stdin []byte,
) (res sshexec.Result, err error) {
	ctx, span := opspan.Start(ctx, tracerName, "cluster.ssh",
		attribute.String("osapi.host", host),
		attribute.String("osapi.command", strings.Join(words, " ")))
	defer func() {
		span.SetAttributes(attribute.Int("osapi.exit_code", res.Code))
		err = opspan.End(span, err)
	}()

	return sh.Run(ctx, quote(words), stdin)
}

// quote is words as one command line of a POSIX shell: each word in single
// quotes, when it has more than letters, digits and -_./:=,@.
func quote(
	words []string,
) string {
	out := make([]string, 0, len(words))
	for _, w := range words {
		if w != "" && strings.Trim(w, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"+
			"0123456789-_./:=,@") == "" {
			out = append(out, w)

			continue
		}
		out = append(out, "'"+strings.ReplaceAll(w, "'", `'\''`)+"'")
	}

	return strings.Join(out, " ")
}

// labels are the labels of a host as the --labels flag of osapi install
// takes them: key=value, in the order of the keys.
func labels(
	m map[string]string,
) string {
	keys := slices.Sorted(maps.Keys(m))
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+m[k])
	}

	return strings.Join(out, ",")
}

// expand is path with ~/ as the home directory.
func expand(
	path string,
	home string,
) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return home + "/" + rest
	}

	return path
}
