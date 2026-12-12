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
	"slices"
	"strings"

	"go.opentelemetry.io/otel/attribute"

	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/sshexec"
	"github.com/osapi-io/osapi/internal/telemetry/opspan"
)

// tracerName names the spans of the cluster commands.
const tracerName = "osapi-cluster"

// binary is where the command puts osapi on a host.
const binary = "/usr/local/bin/osapi"

// adminSubject is the subject of the admin token that the command makes.
const adminSubject = "osapi-cluster-apply"

// Apply puts an agent on each host of the cluster file that has none, over
// SSH: osapi install --url on the host of the controller, and osapi install
// --agent with a join token of one use on each other host. A host that has
// the config of an agent is skipped, so a second run installs only a new
// host. It gives the URL and a new admin token.
func Apply(
	ctx context.Context,
	d Deps,
	in ApplyInput,
) (out ApplyOutput, err error) {
	stop, err := d.Tracer(ctx, tracerName)
	if err != nil {
		return ApplyOutput{}, err
	}
	defer func() { _ = stop(context.WithoutCancel(ctx)) }()
	ctx, span := opspan.Root(ctx, tracerName, "cluster.apply")
	defer func() { _ = opspan.End(span, err) }()

	f, err := Load(ctx, d.FS, in.File)
	if err != nil {
		return ApplyOutput{}, err
	}
	key, via, err := keys(d, f.SSH)
	if err != nil {
		return ApplyOutput{}, err
	}

	out = ApplyOutput{URL: f.URL, Hosts: []HostResult{}}
	// The host of the controller is first: each other host joins it.
	var controller *host
	for _, h := range f.ordered() {
		sh, err := dial(ctx, d, h.Address, f.SSH.User, key, via)
		if err != nil {
			return out, err
		}
		defer func() { _ = sh.Close() }()
		state, err := apply(ctx, d, f, h, sh, controller)
		if err != nil {
			return out, err
		}
		if controller == nil {
			controller = &host{address: h.Address, sh: sh}
			token, err := adminToken(ctx, sh, h.Address)
			if err != nil {
				return out, err
			}
			out.Token = token
		}
		out.Hosts = append(out.Hosts, HostResult{Address: h.Address, Roles: h.Roles, State: state})
	}

	return out, nil
}

// Reset removes osapi from each host of the cluster file over SSH, with
// osapi uninstall --purge: the agents first, and the host of the
// controller last. It needs no controller. A host with no osapi is
// skipped.
func Reset(
	ctx context.Context,
	d Deps,
	in ResetInput,
) (out ResetOutput, err error) {
	stop, err := d.Tracer(ctx, tracerName)
	if err != nil {
		return ResetOutput{}, err
	}
	defer func() { _ = stop(context.WithoutCancel(ctx)) }()
	ctx, span := opspan.Root(ctx, tracerName, "cluster.reset")
	defer func() { _ = opspan.End(span, err) }()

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
		if err != nil {
			return out, err
		}
		out.Hosts = append(out.Hosts, HostResult{Address: h.Address, Roles: h.Roles, State: state})
	}

	return out, nil
}

// reset removes osapi from h, with its configs and its state.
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
		return "", err
	}
	defer func() { _ = sh.Close() }()
	if _, err := run(ctx, sh, h.Address, []string{"sudo", "-n", "true"}, nil); err != nil {
		return "", fmt.Errorf("%w: the user of the file needs sudo with no password", err)
	}
	res, err := try(ctx, sh, h.Address, []string{"sudo", "-n", "test", "-x", binary}, nil)
	if err != nil {
		return "", err
	}
	if res.Code != 0 {
		return HostSkipped, nil
	}
	if _, err := run(ctx, sh, h.Address,
		[]string{"sudo", "-n", binary, "uninstall", "--purge"}, nil); err != nil {
		return "", err
	}

	return HostRemoved, nil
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
	defer func() { _ = opspan.End(span, err) }()
	ag, closeAgent := d.Agent()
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

// apply puts osapi on h, through sh, when h has no config of an agent: on
// the host of the controller, with --url, and on another host, as an agent
// with a join token from controller, nil for the host of the controller.
func apply(
	ctx context.Context,
	d Deps,
	f File,
	h Host,
	sh Shell,
	controller *host,
) (HostState, error) {
	if _, err := run(ctx, sh, h.Address, []string{"sudo", "-n", "true"}, nil); err != nil {
		return "", fmt.Errorf("%w: the user of the file needs sudo with no password", err)
	}
	res, err := try(ctx, sh, h.Address, []string{"sudo", "-n", "test", "-e", install.AgentConfig},
		nil)
	if err != nil {
		return "", err
	}
	if res.Code == 0 {
		return HostSkipped, nil
	}
	if err := put(ctx, d, f, sh, h.Address); err != nil {
		return "", err
	}
	args := []string{"sudo", "-n", binary, "install"}
	var stdin []byte
	if controller == nil {
		args = append(args, "--url", f.URL)
	} else {
		join, err := joinToken(ctx, controller.sh, controller.address)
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

	return HostInstalled, nil
}

// put copies osapi of this build to h, through sh, when the host does not
// have it: this binary, or for a host of another OS or CPU the binary of
// binaries in the file, or of the release of this binary.
func put(
	ctx context.Context,
	d Deps,
	f File,
	sh Shell,
	host string,
) error {
	have, err := hostBuild(ctx, sh, host)
	if err != nil {
		return err
	}
	if have.Version == d.Version && have.Commit == d.Commit {
		return nil
	}
	data, err := binaryFor(ctx, d, f, have.Platform)
	if err != nil {
		return fmt.Errorf("the host %s, %s: %w", host, have.Platform, err)
	}
	_, err = run(ctx, sh, host, []string{
		"sudo", "-n", "sh", "-c",
		"umask 022 && cat > " + binary + ".new && chmod 0755 " + binary + ".new && " +
			"mv -f " + binary + ".new " + binary,
	}, data)

	return err
}

// binaryFor is the binary of osapi of this build for platform: the path of
// binaries in the file, this binary on its own platform, or else the
// binary of the release of this binary, with the checksum of the release.
func binaryFor(
	ctx context.Context,
	d Deps,
	f File,
	platform string,
) ([]byte, error) {
	if path, ok := f.Binaries[platform]; ok {
		data, err := d.FS.ReadFile(expand(path, d.Home))
		if err != nil {
			return nil, fmt.Errorf("read the binary of binaries: %w", err)
		}

		return data, nil
	}
	if platform == d.Platform {
		path, err := d.Binary()
		if err != nil {
			return nil, fmt.Errorf("find this binary: %w", err)
		}
		data, err := d.FS.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read this binary: %w", err)
		}

		return data, nil
	}

	return download(ctx, d, platform)
}

// releases is where the binaries of each release of osapi are.
const releases = "https://github.com/osapi-io/osapi/releases/download/"

// download is the binary of platform from the release of this binary, when
// its SHA-256 is the one that checksums.txt of the release gives. The check
// finds a damaged or a cut download. It does not prove who made the release:
// checksums.txt comes from the same release, with no signature.
func download(
	ctx context.Context,
	d Deps,
	platform string,
) ([]byte, error) {
	// The tag of a release has a v, and the version of its binary has none.
	version := strings.TrimPrefix(d.Version, "v")
	name := "osapi_" + version + "_" + strings.ReplaceAll(platform, "/", "_")
	base := releases + "v" + version + "/"
	sums, err := d.Get(ctx, base+"checksums.txt")
	if err != nil {
		return nil, fmt.Errorf("download the checksums of the release %s: %w: "+
			"give the binary of %s in binaries of the cluster file", d.Version, err, platform)
	}
	want := ""
	for line := range strings.SplitSeq(string(sums), "\n") {
		if sum, file, ok := strings.Cut(strings.TrimSpace(line), "  "); ok && file == name {
			want = sum
		}
	}
	if want == "" {
		return nil, fmt.Errorf("the release %s has no %s: give the binary of %s in binaries "+
			"of the cluster file", d.Version, name, platform)
	}
	data, err := d.Get(ctx, base+name)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", name, err)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != want {
		return nil, fmt.Errorf("%s does not have the SHA-256 of checksums.txt of the release %s",
			name, d.Version)
	}

	return data, nil
}

// hostBuild is the build of osapi on the host, or only its platform, from
// uname, when the host has no osapi.
func hostBuild(
	ctx context.Context,
	sh Shell,
	host string,
) (build, error) {
	res, err := try(ctx, sh, host, []string{binary, "version", "--json"}, nil)
	if err != nil {
		return build{}, err
	}
	var b build
	if res.Code == 0 && json.Unmarshal(res.Stdout, &b) == nil {
		return b, nil
	}
	res, err = run(ctx, sh, host, []string{"uname", "-sm"}, nil)
	if err != nil {
		return build{}, err
	}

	return build{Platform: platform(string(res.Stdout))}, nil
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

// adminToken makes an admin token with the keys of the controller, on its
// host.
func adminToken(
	ctx context.Context,
	sh Shell,
	host string,
) (string, error) {
	res, err := run(ctx, sh, host, []string{
		"sudo", "-n", binary, "-f", install.ControllerConfig, "controller", "token", "generate",
		"--roles", "admin", "--subject", adminSubject, "--json",
	}, nil)
	if err != nil {
		return "", err
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(res.Stdout, &out); err != nil || out.Token == "" {
		return "", fmt.Errorf("on %s, the admin token: %w", host, errOutput)
	}

	return out.Token, nil
}

// joinToken makes a join token of one use with the config of the
// controller, on its host, and gives its join string.
func joinToken(
	ctx context.Context,
	sh Shell,
	host string,
) (string, error) {
	res, err := run(ctx, sh, host, []string{
		"sudo", "-n", binary, "-f", install.ControllerConfig, "controller", "join", "token",
		"create", "--uses", "1", "--expires", "10m", "--json",
	}, nil)
	if err != nil {
		return "", err
	}
	var out struct {
		Join string `json:"join"`
	}
	if err := json.Unmarshal(res.Stdout, &out); err != nil || out.Join == "" {
		return "", fmt.Errorf("on %s, the join token: %w", host, errOutput)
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
		_ = opspan.End(span, err)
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
