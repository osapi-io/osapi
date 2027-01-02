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

package cluster_test

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/avfs/avfs"
	"github.com/avfs/avfs/vfs/failfs"
	"github.com/avfs/avfs/vfs/memfs"
	"github.com/golang-jwt/jwt/v4"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/suite"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/mock/gomock"
	"golang.org/x/crypto/ssh/agent"
	"gopkg.in/yaml.v3"

	"github.com/osapi-io/osapi/internal/audit"
	"github.com/osapi-io/osapi/internal/audit/audittest"
	auditmocks "github.com/osapi-io/osapi/internal/audit/mocks"
	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/behaviors/install"
	"github.com/osapi-io/osapi/internal/cli"
	"github.com/osapi-io/osapi/internal/cli/command"
	// The groups own the defaults of the config, which config.Load checks.
	_ "github.com/osapi-io/osapi/internal/cli/commands/all"
	"github.com/osapi-io/osapi/internal/cli/commands/cluster"
	"github.com/osapi-io/osapi/internal/cli/commands/cluster/mocks"
	"github.com/osapi-io/osapi/internal/clusterspec"
	"github.com/osapi-io/osapi/internal/config"
	"github.com/osapi-io/osapi/internal/extensions"
	"github.com/osapi-io/osapi/internal/job"
	reconciler "github.com/osapi-io/osapi/internal/reconcilers/cluster"
	"github.com/osapi-io/osapi/internal/sshexec"
	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type MethodsPublicTestSuite struct {
	suite.Suite

	recorder *tracetest.SpanRecorder
	previous trace.TracerProvider
	// logger is the default logger, which a subtest restores.
	logger *slog.Logger
	api    *controllerAPI
	// sigstore signs the release, and attestations is its attestations.jsonl.
	sigstore     *virtualSigstore
	attestations string
	// saved is the token that a row gives the config of the CLI.
	saved string
}

// controllerAPI is the API of the controller of a test, over TLS and over
// plain HTTP: the config of each agent, by its name, and each config that
// a write set.
type controllerAPI struct {
	tls, plain *httptest.Server
	// fingerprint is the fingerprint of the certificate of tls.
	fingerprint string
	configs     map[string]client.AgentConfigResponse
	puts        map[string]client.AgentSetconfigInput
	// agents are the agents that the controller has, by name; an agent
	// that is not here has its name and no interface.
	agents map[string]client.AgentInfo
	// status, when set, is the answer of each request, by its method and
	// "agent" or "config", such as "GET config".
	status map[string]int
	// unavailable is how many reads of an agent the controller answers
	// with 503 first, as it does while NATS restarts.
	unavailable int
	// missing is how many reads of an agent the controller answers with 404
	// first, as it does while the agent restarts.
	missing int
	// reads counts the reads of an agent.
	reads int
	// rev is the revision of the Cluster spec, 0 for none, and spec the
	// spec that the last write wrote.
	rev  int
	spec clusterspec.Spec
	// specs are the specs of each write.
	specs []clusterspec.Spec
	// admission is the state of the admission record of each machine ID.
	admission map[string]types.AdmissionState
	// previous is the state of the earlier record of a machine that asked
	// again, by its machine ID.
	previous map[string]types.AdmissionState
	// conflicts is how many writes of the spec answer 409 first.
	conflicts int
	// unavailableSpec is how many requests of the spec the controller
	// answers with 503 first, as it does while NATS restarts, and
	// unavailableWrite how many writes of the spec.
	unavailableSpec  int
	unavailableWrite int
	// files are the files of the object store, by name.
	files map[string]string
	// late is the answer of the Cluster reconciler for a host that is not at
	// the revision of the spec, by its machine ID. Each other host is done.
	late map[string]client.ReconcilerKeyResult
	// got is each request of the spec and of the object store, as its
	// method and its kind, such as "PUT cluster".
	got []string
	// refused is a token that the controller does not accept.
	refused string
	// signs is each request of a signature of a build.
	signs []client.BuildSignInput
	// posted is the action and the target of each entry that the controller
	// took from POST /api/audit/local.
	posted []string
}

// newControllerAPI starts the API of a test.
func newControllerAPI() *controllerAPI {
	a := &controllerAPI{}
	a.reset()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kind, name := "config", strings.TrimPrefix(r.URL.Path, "/api/agent/config/")
		switch {
		case r.URL.Path == "/api/cluster":
			kind = "cluster"
		case r.URL.Path == "/api/reconciler/cluster":
			kind = "reconciler"
		case strings.HasPrefix(r.URL.Path, "/api/file"):
			kind, name = "file", strings.TrimPrefix(
				strings.TrimPrefix(r.URL.Path, "/api/file"),
				"/",
			)
		case strings.HasPrefix(r.URL.Path, "/api/admission/"):
			kind, name = "admission", strings.TrimPrefix(r.URL.Path, "/api/admission/")
		case r.URL.Path == "/api/agent":
			kind = "agents"
		case r.URL.Path == "/api/build/signature":
			kind = "build"
		case r.URL.Path == "/api/audit/local":
			kind = "audit"
		case !strings.HasPrefix(r.URL.Path, "/api/agent/config/"):
			kind, name = "agent", strings.TrimPrefix(r.URL.Path, "/api/agent/")
		}
		w.Header().Set("Content-Type", "application/json")
		// op is the method of the request, and LIST for the list of the files.
		op := r.Method
		if kind == "file" && name == "" && r.Method == http.MethodGet {
			op = "LIST"
		}
		if kind == "cluster" || kind == "file" || kind == "audit" {
			a.got = append(a.got, op+" "+kind)
		}
		code := a.status[op+" "+kind]
		if a.refused != "" && r.Header.Get("Authorization") == "Bearer "+a.refused {
			code = http.StatusUnauthorized
		}
		if kind == "agent" {
			a.reads++
			if a.reads <= a.unavailable {
				code = http.StatusServiceUnavailable
			}
			if a.reads <= a.missing {
				code = http.StatusNotFound
			}
		}
		if code != 0 {
			w.WriteHeader(code)
			_, _ = w.Write([]byte(`{"error":"refused"}`))

			return
		}
		if kind == "audit" {
			var in client.AuditLocalInput
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				w.WriteHeader(http.StatusBadRequest)

				return
			}
			a.posted = append(a.posted, string(in.Action)+" "+in.Target)
			w.WriteHeader(http.StatusNoContent)

			return
		}
		if kind == "cluster" || kind == "file" {
			code, body := a.store(r, op, kind, name)
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(body)

			return
		}
		if kind == "build" {
			var in client.BuildSignInput
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				w.WriteHeader(http.StatusBadRequest)

				return
			}
			a.signs = append(a.signs, in)
			_ = json.NewEncoder(w).Encode(types.BuildSignature{
				Key: 3, SHA256: in.SHA256, Release: in.Release, Extensions: in.Extensions,
			})

			return
		}
		if kind == "reconciler" {
			var d client.ReconcilerDetail
			for _, h := range a.spec.Hosts {
				res, ok := a.late[h.MachineID]
				if !ok {
					res = client.ReconcilerKeyResult{Outcome: "done", Revision: a.rev}
				}
				res.Key = h.MachineID
				d.Results = append(d.Results, res)
			}
			_ = json.NewEncoder(w).Encode(d)

			return
		}
		if kind == "agents" {
			items := make([]client.AgentInfo, 0, len(a.agents))
			for _, info := range a.agents {
				items = append(items, info)
			}
			_ = json.NewEncoder(w).Encode(client.ListAgentsResponse{Items: items})

			return
		}
		if kind == "admission" {
			state, ok := a.admission[name]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":"no admission record"}`))

				return
			}
			_ = json.NewEncoder(w).Encode(client.Admission{
				MachineID: name, State: state, Previous: a.previous[name],
			})

			return
		}
		if kind == "agent" {
			info, ok := a.agents[name]
			if !ok {
				info = client.AgentInfo{Hostname: name}
			}
			if info.Labels == nil {
				// With no join token, the labels that count are of the config.
				info.Labels = a.configs[name].Labels
			}
			_ = json.NewEncoder(w).Encode(info)

			return
		}
		if r.Method == http.MethodPut {
			var in client.AgentSetconfigInput
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				w.WriteHeader(http.StatusBadRequest)

				return
			}
			a.puts[name] = in
		}
		_ = json.NewEncoder(w).Encode(a.configs[name])
	})
	a.tls, a.plain = httptest.NewTLSServer(h), httptest.NewServer(h)
	sum := sha256.Sum256(a.tls.Certificate().Raw)
	a.fingerprint = "SHA256:" + hex.EncodeToString(sum[:])

	return a
}

// store answers a request of the Cluster spec or of the object store, by
// op, the method of the request or LIST, as the controller does, and keeps
// what it writes.
func (a *controllerAPI) store(
	r *http.Request,
	op string,
	kind string,
	name string,
) (int, any) {
	if kind == "cluster" && a.unavailableSpec > 0 {
		a.unavailableSpec--

		return http.StatusServiceUnavailable, map[string]string{"error": "NATS restarts"}
	}
	if r.Method == http.MethodPut && kind == "cluster" && a.unavailableWrite > 0 {
		a.unavailableWrite--

		return http.StatusServiceUnavailable, map[string]string{"error": "NATS restarts"}
	}
	switch op + " " + kind {
	case "LIST file":
		list := client.FileListResponse{Items: []client.FileInfo{}}
		for _, n := range slices.Sorted(maps.Keys(a.files)) {
			list.Items = append(list.Items, client.FileInfo{Name: n, SHA256: sha256Hex(a.files[n])})
		}

		return http.StatusOK, list
	case "DELETE file":
		delete(a.files, name)

		return http.StatusNoContent, nil
	case "GET cluster":
		if a.rev == 0 {
			return http.StatusOK, map[string]int{"revision": 0}
		}

		return http.StatusOK, map[string]any{"revision": a.rev, "spec": a.spec}
	case "PUT cluster":
		rev, err := strconv.Atoi(r.FormValue("revision"))
		if err != nil {
			return refused(err)
		}
		if a.conflicts > 0 || rev != a.rev {
			a.conflicts--

			return http.StatusConflict, map[string]string{"error": "the spec changed"}
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			return refused(err)
		}
		a.spec = clusterspec.Spec{}
		if err := json.NewDecoder(f).Decode(&a.spec); err != nil {
			return refused(err)
		}
		a.specs = append(a.specs, a.spec)
		a.rev++

		return http.StatusOK, map[string]int{"revision": a.rev}
	case "GET file":
		data, ok := a.files[name]
		if !ok {
			return http.StatusNotFound, map[string]string{"error": "no file"}
		}

		return http.StatusOK, map[string]string{"name": name, "sha256": sha256Hex(data)}
	}
	// An upload or an update streams the file as the body, with its
	// SHA-256 in the query.
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return refused(err)
	}
	if sum := r.URL.Query().Get("sha256"); sum != sha256Hex(string(data)) {
		return refused(fmt.Errorf("the SHA-256 of the file is not %s", sum))
	}
	a.files[name] = string(data)

	return http.StatusOK, map[string]any{
		"name":    name,
		"sha256":  sha256Hex(string(data)),
		"changed": true,
	}
}

// refused is the answer to a request that the controller cannot read.
func refused(
	err error,
) (int, any) {
	return http.StatusBadRequest, map[string]string{"error": err.Error()}
}

// reset forgets the configs, the writes and the answers of a row.
func (a *controllerAPI) reset() {
	a.configs = map[string]client.AgentConfigResponse{}
	a.puts = map[string]client.AgentSetconfigInput{}
	a.agents = map[string]client.AgentInfo{}
	a.status = map[string]int{}
	a.unavailable, a.missing, a.reads = 0, 0, 0
	a.rev, a.spec, a.conflicts = 0, clusterspec.Spec{}, 0
	a.unavailableSpec, a.unavailableWrite = 0, 0
	a.specs, a.admission, a.previous = nil, map[string]types.AdmissionState{}, nil
	a.files = map[string]string{}
	a.got, a.late = nil, nil
	a.refused = ""
	a.signs, a.posted = nil, nil
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}

func (s *MethodsPublicTestSuite) SetupTest() {
	s.previous, s.logger = otel.GetTracerProvider(), slog.Default()
	s.recorder = tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(s.recorder)))
	s.api = newControllerAPI()
	s.sigstore = newVirtualSigstore(s.T())
	// As the release workflow does: one for the files that checksums.txt
	// lists, and one for checksums.txt.
	s.attestations = s.sigstore.attest(s.T(), attestation{
		name: releaseWorkflow, issuer: actionsIssuer, files: []string{"amd binary", "arm binary"},
	}) + s.sigstore.attest(s.T(), attestation{
		name:   releaseWorkflow,
		issuer: actionsIssuer,
		files:  []string{release[releaseURL+"checksums.txt"]},
	})
	cluster.SetWait(3, time.Millisecond)
	cluster.SetLookupHost(func(_ context.Context, host string) ([]string, error) {
		if host == "node-7.example.com" {
			return []string{"192.0.2.12"}, nil
		}

		return nil, errors.New("no such host")
	})
}

func (s *MethodsPublicTestSuite) TearDownTest() {
	cluster.ResetWait()
	cluster.ResetLookupHost()
	otel.SetTracerProvider(s.previous)
	s.api.tls.Close()
	s.api.plain.Close()
}

func (s *MethodsPublicTestSuite) TearDownSubTest() {
	slog.SetDefault(s.logger)
	s.saved = ""
}

// clusterFile has the host of the controller and one agent with a label.
const clusterFile = `url: https://ops.example.com
ssh: {user: alice, key: ~/.ssh/id_ed25519}
hosts:
  - {address: 192.0.2.10, roles: [nats, controller, agent]}
  - {address: 192.0.2.11, roles: [agent], labels: {group: web}}
`

// leavingFile is clusterFile with a host that leaves, with the keys of its
// line after its address.
func leavingFile(
	keys string,
) string {
	return clusterFile + "  - {address: 192.0.2.12, roles: [agent], remove: true" + keys + "}\n"
}

// leavingID is the machine ID of the host that leaves.
const leavingID = "6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46"

// askedAgainID is the machine ID of an admitted host whose agent asked again.
const askedAgainID = "8f14e45fceea167a5a36dedd4bea2543"

// backupPart is the extension of "my arm build", with the powers that its
// definition declares.
var backupPart = types.ExtensionPart{
	Name: "acme.backup", Kind: types.ExtensionBehavior, Module: "github.com/acme/osapi-backup",
	Powers: types.ExtensionPowers{Runs: []string{"tar"}},
}

// adminToken is the admin token that the controller of a test makes.
const adminToken = "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJhIn0.c2lnbmF0dXJl"

// oldToken is the token of a config of the CLI that an earlier run wrote.
const oldToken = "old"

// probe is in the command that looks for files on a host.
const probe = `if [ -e "$f" ]`

// cliConfig is the config of the CLI that apply writes beside the cluster
// file of a test.
const cliConfig = "/home/alice/osapi.yaml"

// failing is vfs, with each call of fn an error.
func failing(
	vfs avfs.VFS,
	fn avfs.FnVFS,
) avfs.VFS {
	out := failfs.New(vfs)
	_ = out.SetFailFunc(func(_ avfs.VFSBase, f avfs.FnVFS, _ *failfs.FailParam) error {
		if f == fn {
			return errors.New("permission denied")
		}

		return nil
	})

	return out
}

// natsAuth is the directory of the keys of NATS on a host that osapi install
// installed.
const natsAuth = "/var/lib/osapi/nats/pki/nats-auth"

// splitFile has NATS and the controller on two hosts, and one agent. The
// order of its lines is not that of the install.
const splitFile = `url: https://ops.example.com
ssh: {user: alice, key: ~/.ssh/id_ed25519}
hosts:
  - {address: 192.0.2.12, roles: [agent]}
  - {address: 192.0.2.11, roles: [controller, agent], labels: {group: web}}
  - {address: 192.0.2.10, roles: [nats, agent]}
`

// The keys of NATS and of the controller on their hosts, and the commands of
// splitFile that carry them.
const (
	natsCert      = "/var/lib/osapi/nats/pki/tls/nats.crt"
	natsNext      = "/var/lib/osapi/nats/pki/tls/nats.next.crt"
	natsTrusts    = "/var/lib/osapi/nats/pki/controller.pub"
	controllerPub = "/var/lib/osapi/signer/controller.pub"
	controllerKey = "/var/lib/osapi/signer/controller.skey"

	installNATS = "sudo -n /usr/local/bin/osapi install --json --nats " +
		"--nats-url tls://192.0.2.10:4222"
	installController = "sudo -n /usr/local/bin/osapi install --json --controller " +
		"--url https://ops.example.com --nats-url tls://192.0.2.10:4222 --nats-auth -"
	copyKey = `sudo -n -u osapi-nats sh -c 'umask 022 && cat > "$1.new" && ` +
		`mv -f "$1.new" "$1"' sh ` + natsTrusts
)

// tlsFiles are the TLS files of the API and of NATS of a cluster file, and
// dropInHead the start of each drop-in that has them.
const (
	tlsFiles = "tls:\n" +
		"  api: {cert_file: /etc/tls/api.crt, key_file: /etc/tls/api.key}\n" +
		"  nats: {cert_file: /etc/tls/nats.crt, key_file: /etc/tls/nats.key}\n"
	dropInHead = "# Written by osapi cluster apply: the TLS files of the cluster file.\n[Service]\n"
)

// dropInOf is the command that wrote the drop-in of the unit of role on h, or
// "" for none.
func dropInOf(
	h *fakeHost,
	role string,
) string {
	for _, cmd := range h.got {
		if strings.Contains(cmd, "/osapi-"+role+".service.d/osapi-cluster.conf") {
			return cmd
		}
	}

	return ""
}

// natsSecret starts each file of nats-auth of a test.
const natsSecret = "SecretOfNATSWithMoreThanOnePieceOfSixteen"

// splitHosts are the hosts of splitFile after the first install: NATS has its
// keys, its certificate and each file that the controller takes, and the
// controller has its key. files replace the files of NATS, none for "".
func splitHosts(
	files map[string]string,
) map[string]*fakeHost {
	nats := map[string]string{
		natsAuth + "/operator.nk": natsSecret, natsCert: "nats.crt\n",
	}
	for _, name := range install.Credentials() {
		nats[natsAuth+"/"+name] = natsSecret + " " + name
	}
	for path, data := range files {
		nats[path] = data
		if data == "" {
			delete(nats, path)
		}
	}

	return map[string]*fakeHost{
		"192.0.2.10": {files: nats},
		"192.0.2.11": {files: map[string]string{
			controllerKey: "the key", controllerPub: "controller.pub\n",
		}},
		"192.0.2.12": {},
	}
}

// splitFails are splitHosts, where each command of the host at address that
// has part in it fails.
func splitFails(
	address string,
	part string,
) map[string]*fakeHost {
	hosts := splitHosts(nil)
	hosts[address].fail = map[string]error{part: errBoom}

	return hosts
}

// storedSpec gives the controller a spec with the roles on the hosts at nats
// and at controller.
func storedSpec(
	nats string,
	controller string,
) func(a *controllerAPI) {
	return func(a *controllerAPI) {
		a.rev, a.spec = 4, clusterspec.Spec{Hosts: []clusterspec.Host{
			{
				Address: nats, MachineID: machineID(nats),
				Roles: []clusterspec.HostRole{clusterspec.RoleNATS, clusterspec.RoleAgent},
			},
			{
				Address: controller, MachineID: machineID(controller),
				Roles: []clusterspec.HostRole{clusterspec.RoleController, clusterspec.RoleAgent},
			},
		}}
	}
}

// changes are the commands of hosts that change a host.
func changes(
	hosts map[string]*fakeHost,
) []string {
	var out []string
	for _, h := range hosts {
		for _, cmd := range h.got {
			if strings.Contains(cmd, "osapi install") || strings.Contains(cmd, "cat >") {
				out = append(out, cmd)
			}
		}
	}

	return out
}

// releaseURL is the release v1.0.0.
const releaseURL = "https://github.com/osapi-io/osapi/releases/download/v1.0.0/"

// release are the files of the release v1.0.0, by URL: its checksums and
// its binaries. The binary of a release has the version v1.0.0, and the
// name of each asset has the version with no v.
var release = map[string]string{
	releaseURL + "checksums.txt": "" +
		"0000000000000000000000000000000000000000000000000000000000000000  osapi_1.0.0_linux_amd64\n" +
		sha256Hex("arm binary") + "  osapi_1.0.0_linux_arm64\n" +
		sha256Hex("not this") + "  osapi_1.0.0_linux_s390x\n",
	releaseURL + "osapi_1.0.0_linux_arm64": "arm binary",
	releaseURL + "osapi_1.0.0_linux_s390x": "changed",
}

// sha256Hex is the SHA-256 of s, as hex.
func sha256Hex(
	s string,
) string {
	sum := sha256.Sum256([]byte(s))

	return hex.EncodeToString(sum[:])
}

// copySig is the command that copies the signature of a binary to a host.
const copySig = "sudo -n sh -c 'umask 022 && cat > /usr/local/bin/osapi.sig.new && " +
	"mv -f /usr/local/bin/osapi.sig.new /usr/local/bin/osapi.sig'"

// upload is the command that copies a binary to a host.
const upload = "sudo -n sh -c 'umask 022 && cat > /usr/local/bin/osapi.new && " +
	"chmod 0755 /usr/local/bin/osapi.new && mv -f /usr/local/bin/osapi.new " +
	"/usr/local/bin/osapi'"

// thisSum is what sha256sum prints for the binary of the tests on a host.
var thisSum = sha256Hex("osapi binary") + "  /usr/local/bin/osapi\n"

// fakeHost is a host of the test: what each command answers, and each
// command that it got, with its standard input.
type fakeHost struct {
	// agent is a host with the config of an agent.
	agent bool
	// sum is what sha256sum prints for the binary of osapi, or "" for no
	// binary.
	sum string
	// answers replace the answer of a command that has the key in it.
	answers map[string]sshexec.Result
	// fail is the error of the run of a command that has the key in it.
	fail map[string]error
	got  []string
	// stdin is the standard input of each command, by its command.
	stdin map[string]string
	// via are the jump hosts that the connection went through.
	via []sshexec.Hop
	// key is the private key of the connection.
	key string
	// sshAgent is the SSH agent of the connection.
	sshAgent agent.Agent
	// address is the address of the host, which hostname prints.
	address string
	// cert is the fingerprint of the certificate of the API, which pki
	// cert get prints.
	cert string
	// late is how many times pki key get exits 1 before the agent has its
	// key.
	late int
	// files are the keys and the certificates on the host, by path.
	files map[string]string
	// on, when set, gets each command before its answer.
	on func(cmd string)
	// same is a host whose install changes nothing.
	same bool
}

// ownLabels gives the agent of 192.0.2.11, the agent host of clusterFile,
// its machine ID and the labels of its config, and gives the spec of the
// controller that host with before, the labels of the earlier run.
func ownLabels(
	a *controllerAPI,
	before map[string]string,
	config map[string]string,
) {
	id := machineID("192.0.2.11")
	a.agents["192.0.2.11"] = client.AgentInfo{Hostname: "192.0.2.11", MachineID: id}
	a.configs["192.0.2.11"] = client.AgentConfigResponse{Version: 3, Labels: config}
	a.rev, a.spec = 4, clusterspec.Spec{Hosts: []clusterspec.Host{
		{
			Address:   "192.0.2.11",
			MachineID: id,
			Roles:     []clusterspec.HostRole{clusterspec.RoleAgent},
			Labels:    before,
		},
	}}
}

// machineID is the machine ID of the agent of the host at address.
func machineID(
	address string,
) string {
	return sha256Hex(address)[:32]
}

// oldRow is a row of the ledger of an earlier run, whose entry that run
// kept.
const oldRow = `{"name":"move-audit-log","number":5,"module":"m","build":"v0.9.0",` +
	`"result":"old disk"}`

// twoMigrations are the migrations 5 and 6 of a build.
func twoMigrations() []*migration.Migration {
	return []*migration.Migration{
		migration.Define(5, "move-audit-log", "v1.0.0", "Move the log", nil, nil),
		migration.Define(6, "move-keys", "v1.0.0", "Move the keys", nil, nil),
	}
}

// ranAt is h, whose ledger is before until osapi install runs on it, and
// after from then.
func ranAt(
	h *fakeHost,
	before string,
	after string,
) *fakeHost {
	h.answers["migrations.json"] = sshexec.Result{Stdout: []byte(before)}
	h.on = func(cmd string) {
		if strings.Contains(cmd, "osapi install --json") {
			h.answers["migrations.json"] = sshexec.Result{Stdout: []byte(after)}
		}
	}

	return h
}

// run answers cmd as the host does.
func (h *fakeHost) run(
	_ context.Context,
	cmd string,
	stdin []byte,
) (sshexec.Result, error) {
	h.got = append(h.got, cmd)
	if h.on != nil {
		h.on(cmd)
	}
	if stdin != nil {
		h.stdin[cmd] = string(stdin)
	}
	for k, err := range h.fail {
		if strings.Contains(cmd, k) {
			return sshexec.Result{}, err
		}
	}
	for k, res := range h.answers {
		if strings.Contains(cmd, k) {
			return res, nil
		}
	}
	last := cmd[strings.LastIndex(cmd, " ")+1:]
	switch {
	case strings.Contains(cmd, probe):
		var out string
		for _, p := range strings.Fields(cmd[strings.Index(cmd, " sh /"):]) {
			if _, ok := h.files[p]; ok {
				out += p + "\n"
			}
		}

		return sshexec.Result{Stdout: []byte(out)}, nil
	case strings.Contains(cmd, " head -c 1048576 "):
		data, ok := h.files[last]
		if !ok {
			return sshexec.Result{Code: 1, Stderr: []byte("no such file")}, nil
		}

		return sshexec.Result{Stdout: []byte(data)}, nil
	case strings.Contains(cmd, "test -e /etc/osapi/osapi.yaml"):
		if h.agent {
			return sshexec.Result{}, nil
		}

		return sshexec.Result{Code: 1}, nil
	case strings.HasPrefix(cmd, "sha256sum "):
		if h.sum == "" {
			return sshexec.Result{Code: 1}, nil
		}

		return sshexec.Result{Stdout: []byte(h.sum)}, nil
	case cmd == "uname -sm":
		return sshexec.Result{Stdout: []byte("Linux x86_64\n")}, nil
	case cmd == "hostname":
		return sshexec.Result{Stdout: []byte(h.address + "\n")}, nil
	case strings.Contains(cmd, "pki cert get --name api"):
		return sshexec.Result{Stdout: []byte(`{"fingerprint":"` + h.cert + `"}`)}, nil
	case strings.Contains(cmd, "pki key get --name agent"):
		if h.late > 0 {
			h.late--

			return sshexec.Result{Code: 1, Stderr: []byte("agent is not on this host")}, nil
		}

		return sshexec.Result{
			Stdout: []byte(`{"name":"agent","machine_id":"` + machineID(h.address) + `"}`),
		}, nil
	case strings.Contains(cmd, "token generate"):
		return sshexec.Result{Stdout: []byte(`{"token":"` + adminToken + `"}`)}, nil
	case strings.Contains(cmd, "join token create"):
		return sshexec.Result{Stdout: []byte(`{"join":"tls://nats.example.com:4222?token=t"}`)}, nil
	case strings.Contains(cmd, "/usr/local/bin/osapi install --json "):
		return sshexec.Result{
			Stdout: []byte(`{"changed":` + strconv.FormatBool(!h.same) + `}`),
		}, nil
	}

	return sshexec.Result{}, nil
}

// deps are the deps of a run on hosts, with the cluster file file, or
// clusterFile for "".
func (s *MethodsPublicTestSuite) deps(
	hosts map[string]*fakeHost,
	file string,
) cluster.Deps {
	ctrl := gomock.NewController(s.T())
	fs := memfs.New()
	s.Require().NoError(fs.MkdirAll("/home/alice/.ssh", 0o700))
	s.Require().NoError(fs.WriteFile("/home/alice/.ssh/id_ed25519", []byte("key"), 0o600))
	s.Require().NoError(fs.WriteFile("/home/alice/.ssh/hub", []byte("hub key"), 0o600))
	s.Require().NoError(fs.MkdirAll("/usr/local/bin", 0o755))
	s.Require().NoError(fs.WriteFile("/usr/local/bin/osapi", []byte("osapi binary"), 0o755))
	s.Require().NoError(fs.WriteFile("/home/alice/osapi-arm64", []byte("my arm build"), 0o755))
	if file == "" {
		file = clusterFile
	}
	s.Require().NoError(fs.WriteFile("/home/alice/cluster.yaml", []byte(file), 0o600))

	return cluster.Deps{
		FS:   fs,
		File: func() string { return "/home/alice/osapi.yaml" },
		Home: func() (string, error) { return "/home/alice", nil },
		Dial: func(
			_ context.Context,
			address string,
			user string,
			key []byte,
			ag agent.Agent,
			via ...sshexec.Hop,
		) (cluster.Shell, error) {
			s.Equal("alice", user)
			h := hosts[address]
			h.stdin = map[string]string{}
			h.via, h.key, h.sshAgent = via, string(key), ag
			h.address, h.cert = address, s.api.fingerprint
			sh := mocks.NewMockShell(ctrl)
			sh.EXPECT().Run(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(h.run).AnyTimes()
			sh.EXPECT().Close().Return(nil).AnyTimes()

			return sh, nil
		},
		Binary: func() (string, error) { return "/usr/local/bin/osapi", nil },
		Get: func(_ context.Context, url string) ([]byte, error) {
			if data, ok := release[url]; ok {
				return []byte(data), nil
			}
			if url == releaseURL+"attestations.jsonl" {
				return []byte(s.attestations), nil
			}

			return nil, errors.New("404 Not Found")
		},
		TrustedRoot: func(_ context.Context, url string) (root.TrustedMaterial, error) {
			s.Equal("https://tuf-repo-cdn.sigstore.dev", url)

			return s.sigstore, nil
		},
		Version:    "v1.0.0",
		Extensions: func() []string { return nil },
		Platform:   "linux/amd64",
		// A binary of the test that osapi xbuild built names its module in
		// main.with: "my arm build" is one.
		BuildInfo: func(r io.ReaderAt) (*debug.BuildInfo, error) {
			head := make([]byte, 8)
			_, _ = r.ReadAt(head, 0)
			if string(head) != "my arm b" {
				return &debug.BuildInfo{}, nil
			}

			return &debug.BuildInfo{
				Deps: []*debug.Module{{
					Path: "github.com/acme/osapi-backup", Version: "v0.4.0", Sum: "h1:backup=",
				}},
				Settings: []debug.BuildSetting{{
					Key: "-ldflags",
					Value: "-s -w -X main.with=github.com/acme/osapi-backup " +
						extensions.PartsFlag([]types.ExtensionPart{backupPart}),
				}},
			}, nil
		},
		Agent: func() (agent.Agent, func() error) {
			return nil, func() error { return nil }
		},
		// The API of the test answers in the place of the URL of the file.
		Client: func(url string, token string, t http.RoundTripper) *client.Client {
			s.Contains([]string{adminToken, oldToken, s.saved}, token)
			srv := s.api.tls
			if strings.HasPrefix(url, "http://") {
				srv = s.api.plain
			}

			return client.New(srv.URL, token, client.WithHTTPTransport(t))
		},
		Tracer: func(context.Context, string) (func(context.Context) error, error) {
			return func(context.Context) error { return nil }, nil
		},
	}
}

// serve makes the file at url data for d.
func serve(
	d *cluster.Deps,
	url string,
	data string,
) {
	get := d.Get
	d.Get = func(ctx context.Context, u string) ([]byte, error) {
		if u == url {
			return []byte(data), nil
		}

		return get(ctx, u)
	}
}

// etc gives d the default config file of osapi, and a cluster file beside it.
func (s *MethodsPublicTestSuite) etc(
	d *cluster.Deps,
) {
	d.File = func() string { return config.DefaultFile }
	s.Require().NoError(d.FS.MkdirAll("/etc/osapi", 0o755))
	s.Require().NoError(d.FS.WriteFile("/etc/osapi/osapi-cluster.yaml", []byte(clusterFile), 0o600))
}

// errBoom is the error of a step that fails.
var errBoom = errors.New("boom")

func (s *MethodsPublicTestSuite) TestApply() {
	// stored is a computer whose config of the CLI reaches the controller of the
	// test, as an earlier run wrote it.
	stored := func(d *cluster.Deps) {
		s.Require().NoError(d.FS.WriteFile(cliConfig, []byte("controller: {client: {"+
			"url: https://ops.example.com, tls: {fingerprint: \""+s.api.fingerprint+"\"}, "+
			"security: {bearer_token: "+oldToken+"}}}\n"), 0o600))
	}
	// apply are the deps of a row that reads the files after the run, and
	// logs what a row that sets the default logger logged.
	var apply cluster.Deps
	var logs bytes.Buffer
	// gets are the URLs that a row that records them downloaded.
	var gets []string
	// opened and closed count the SSH agents of a row that counts them.
	var opened, closed int
	// lines are the plain lines of the live view of a row that shows it.
	var lines bytes.Buffer
	live := func(d *cluster.Deps) {
		lines.Reset()
		d.Live = func(title string) *cli.Live { return cli.NewLive(&lines, title, false) }
	}
	record := func(d *cluster.Deps) {
		gets = nil
		get := d.Get
		d.Get = func(ctx context.Context, url string) ([]byte, error) {
			gets = append(gets, url)

			return get(ctx, url)
		}
	}
	arm := sshexec.Result{Stdout: []byte("Linux aarch64\n")}
	// armHost is a run whose second host needs the binary of the release.
	armHost := func() map[string]*fakeHost {
		return map[string]*fakeHost{
			"192.0.2.11": {answers: map[string]sshexec.Result{"uname -sm": arm}},
		}
	}
	// saved gives the run a config of the CLI for url, with a token that has
	// claims and lives for life more.
	saved := func(
		url string,
		life time.Duration,
		claims authtoken.CustomClaims,
	) func(d *cluster.Deps) {
		return func(d *cluster.Deps) {
			claims.ExpiresAt = jwt.NewNumericDate(time.Now().Add(life))
			var err error
			s.saved, err = jwt.NewWithClaims(jwt.SigningMethodHS256, claims).
				SignedString([]byte("key"))
			s.Require().NoError(err)
			s.Require().
				NoError(d.FS.WriteFile(cliConfig, []byte("controller:\n  client:\n    url: "+
					url+"\n    security: {bearer_token: "+s.saved+"}\n"), 0o600))
		}
	}
	const life = 40 * 24 * time.Hour
	admin := authtoken.CustomClaims{Roles: []types.Role{types.RoleAdmin}}
	// made checks that the run made a new token on the host of the controller.
	made := func(out cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
		s.Require().NoError(err)
		s.Equal(adminToken, out.Token)
		s.Contains(strings.Join(hosts["192.0.2.10"].got, "\n"), "token generate")
	}
	// attested gives the release the attestations that lines makes.
	attested := func(lines ...attestation) func(d *cluster.Deps) {
		return func(d *cluster.Deps) {
			out := ""
			for _, a := range lines {
				out += s.sigstore.attest(s.T(), a)
			}
			serve(d, releaseURL+"attestations.jsonl", out)
		}
	}
	// refused checks that the run stopped with each part of want in its
	// error, and that the second host got no binary.
	refused := func(want ...string) func(cluster.ApplyOutput, map[string]*fakeHost, error) {
		return func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
			for _, w := range append(want, "give the binary of linux/arm64 in binaries") {
				s.ErrorContains(err, w)
			}
			s.Empty(hosts["192.0.2.11"].stdin[upload])
		}
	}
	sums := release[releaseURL+"checksums.txt"]
	tests := []struct {
		name  string
		hosts map[string]*fakeHost
		file  string
		// noFlag is a run with no --file.
		noFlag bool
		// wait, when set, is the --wait-timeout of a run with --wait.
		wait string
		// interval, when set, is the --interval of the run.
		interval string
		// unsigned is a run with --allow-unsigned.
		unsigned bool
		// dryRun is a run with --dry-run.
		dryRun bool
		edit   func(d *cluster.Deps)
		// api, when set, sets the configs and the answers of the API.
		api func(a *controllerAPI)
		// validateFunc gets the hosts after the run.
		validateFunc func(out cluster.ApplyOutput, hosts map[string]*fakeHost, err error)
	}{
		{
			name: "when the run is done, the controller gets the entry of the run, and no entry stays",
			edit: func(d *cluster.Deps) {
				d.Audit = cluster.Keep(d.FS)
				d.Hostname = func() (string, error) { return "laptop", nil }
				apply = *d
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Contains(s.api.got, "POST audit")
				_, serr := apply.FS.Stat("/home/alice/osapi-cluster.audit")
				s.Error(serr)
			},
		},
		{
			name: "when the controller does not take the entry of the run, it stays in the file",
			api:  func(a *controllerAPI) { a.status["POST audit"] = http.StatusServiceUnavailable },
			edit: func(d *cluster.Deps) {
				d.Audit = cluster.Keep(d.FS)
				d.Hostname = func() (string, error) { return "laptop", nil }
				apply = *d
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				data, rerr := apply.FS.ReadFile("/home/alice/osapi-cluster.audit")
				s.Require().NoError(rerr)
				s.Contains(string(data), `"action":"cluster.apply"`)
				s.Contains(string(data), `"target":"https://ops.example.com"`)
				s.Contains(string(data), "machine=laptop")
			},
		},
		{
			name: "when the osapi config file is in /etc/osapi, the entry stays beside the cluster file",
			api:  func(a *controllerAPI) { a.status["POST audit"] = http.StatusServiceUnavailable },
			edit: func(d *cluster.Deps) {
				// A user that is not root cannot write /etc/osapi: this one has no
				// such directory.
				d.File = func() string { return config.DefaultFile }
				d.Audit = cluster.Keep(d.FS)
				d.Hostname = func() (string, error) { return "laptop", nil }
				apply = *d
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				data, rerr := apply.FS.ReadFile("/home/alice/osapi-cluster.audit")
				s.Require().NoError(rerr)
				s.Contains(string(data), `"action":"cluster.apply"`)
				_, serr := apply.FS.Stat("/etc/osapi/osapi-cluster.audit")
				s.Error(serr)
			},
		},
		{
			name: "when the join of an agent fails after the run made its tokens, the kept entry has no token",
			hosts: map[string]*fakeHost{"192.0.2.11": {answers: map[string]sshexec.Result{
				"--join -": {Code: 1, Stderr: []byte("the join failed")},
			}}},
			api: func(a *controllerAPI) { a.status["POST audit"] = http.StatusServiceUnavailable },
			edit: func(d *cluster.Deps) {
				d.Audit = cluster.Keep(d.FS)
				d.Hostname = func() (string, error) { return "laptop", nil }
				apply = *d
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(err, "the join failed")
				s.Contains(slices.Collect(maps.Values(hosts["192.0.2.11"].stdin)),
					"tls://nats.example.com:4222?token=t")
				data, rerr := apply.FS.ReadFile("/home/alice/osapi-cluster.audit")
				s.Require().NoError(rerr)
				s.Contains(string(data), `"response_code":500`)
				s.Contains(string(data), "the join failed")
				s.NotContains(string(data), adminToken)
				s.NotContains(string(data), "token=t")
			},
		},
		{
			name: "the live view shows each phase of the run, and each host in it",
			edit: live,
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal("check: running\n"+
					"check: done\n"+
					"connect: running, 2 hosts\n"+
					"connect: 192.0.2.10 connected\n"+
					"connect: 192.0.2.11 connected\n"+
					"connect: done\n"+
					"install: running, 2 hosts\n"+
					"install: 192.0.2.10 running, restarts nats and controller at once\n"+
					"install: 192.0.2.10 installed\n"+
					"install: 192.0.2.11 running\n"+
					"install: 192.0.2.11 installed\n"+
					"install: done\n"+
					"spec: running\n"+
					"spec: done\n"+
					"wait: running, 2 hosts\n"+
					"wait: 192.0.2.10 done\n"+
					"wait: 192.0.2.11 done\n"+
					"wait: done\n", lines.String())
			},
		},
		{
			name: "when a phase fails, the live view shows it failed with the error",
			hosts: map[string]*fakeHost{"192.0.2.11": {answers: map[string]sshexec.Result{
				"--join -": {Code: 1, Stderr: []byte("the join failed")},
			}}},
			edit: live,
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "the join failed")
				s.Contains(lines.String(), "install: 192.0.2.11 running\ninstall: failed: ")
				s.Contains(lines.String(), "the join failed")
			},
		},
		{
			name: "the output counts the hosts in each state, and names only those that need attention",
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(map[cluster.HostState]int{cluster.HostInstalled: 2}, out.StateCounts)
				s.Empty(out.Attention)
				s.Len(out.Hosts, 2)
			},
		},
		{
			name: "when the hosts are new, it installs the controller, then the agent with a join token",
			validateFunc: func(out cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal("https://ops.example.com", out.URL)
				s.Equal(adminToken, out.Token)
				s.Equal([]cluster.HostResult{
					{
						Address: "192.0.2.10",
						State:   cluster.HostInstalled,
						Roles: []cluster.Role{
							cluster.RoleNATS,
							cluster.RoleController,
							cluster.RoleAgent,
						},
					},
					{
						Address: "192.0.2.11",
						State:   cluster.HostInstalled,
						Roles:   []cluster.Role{cluster.RoleAgent},
					},
				}, out.Hosts)
				ctrl, agent := hosts["192.0.2.10"], hosts["192.0.2.11"]
				s.Contains(
					ctrl.got,
					"sudo -n /usr/local/bin/osapi install --json --url https://ops.example.com",
				)
				s.Contains(ctrl.got, "sudo -n /usr/local/bin/osapi -f /etc/osapi/controller.yaml "+
					"controller join token create --uses 1 --expires 10m --json --labels group=web")
				s.Empty(s.api.puts)
				install := "sudo -n /usr/local/bin/osapi install --json --agent --join -"
				s.Contains(agent.got, install)
				s.Equal("tls://nats.example.com:4222?token=t", agent.stdin[install])
				s.Equal("osapi binary", ctrl.stdin[upload])
				s.Equal("osapi binary", agent.stdin[upload])
				// The controller signs the binary after it starts: each host gets
				// the signature after its install, for the step install.
				for _, h := range []*fakeHost{ctrl, agent} {
					var got types.BuildSignature
					s.Require().NoError(json.Unmarshal([]byte(h.stdin[copySig]), &got))
					s.Equal(sha256Hex("osapi binary"), got.SHA256)
					s.Greater(slices.Index(h.got, copySig), slices.Index(h.got, upload))
				}
				s.Equal("key", ctrl.key)
				s.Equal("key", agent.key)

				var root sdktrace.ReadOnlySpan
				var attrs []string
				for _, sp := range s.recorder.Ended() {
					if sp.Name() == "cluster.apply" {
						root = sp
					}
					for _, a := range sp.Attributes() {
						attrs = append(attrs, string(a.Key)+"="+a.Value.String())
					}
				}
				s.Require().NotNil(root)
				s.Contains(attrs, "osapi.command=sudo -n true")
				s.Contains(attrs, "osapi.host=192.0.2.11")
				s.Contains(attrs, "osapi.exit_code=1")
				s.NotContains(strings.Join(attrs, " "), "token=t")
				s.NotContains(strings.Join(attrs, " "), adminToken)
			},
		},
		{
			name: "when the file has TLS files, the units of NATS and the controller load them, " +
				"and the install and the spec name them",
			file: clusterFile + tlsFiles,
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				ctrl := hosts["192.0.2.10"]
				s.Equal(dropInHead+
					"LoadCredential=nats.crt:/etc/tls/nats.crt\n"+
					"LoadCredential=nats.key:/etc/tls/nats.key\n",
					ctrl.stdin[dropInOf(ctrl, "nats")])
				s.Equal(dropInHead+
					"LoadCredential=api.crt:/etc/tls/api.crt\n"+
					"LoadCredential=api.key:/etc/tls/api.key\n"+
					"LoadCredential=nats.crt:/etc/tls/nats.crt\n"+
					"LoadCredential=nats.key:/etc/tls/nats.key\n",
					ctrl.stdin[dropInOf(ctrl, "controller")])
				// The host compares each file with the copy of the unit that runs.
				s.True(strings.HasSuffix(dropInOf(ctrl, "nats"), " osapi-nats.service "+
					"/run/credentials/osapi-nats.service "+
					"nats.crt=/etc/tls/nats.crt nats.key=/etc/tls/nats.key"))
				s.Contains(ctrl.got, "sudo -n /usr/local/bin/osapi install --json "+
					"--tls-credentials api,nats --url https://ops.example.com")
				s.NotContains(strings.Join(ctrl.got, "\n"), "try-restart")
				s.NotContains(strings.Join(hosts["192.0.2.11"].got, "\n"), "osapi-cluster.conf")
				s.Equal("/run/credentials/osapi-controller.service/api.crt",
					s.api.spec.Config.Controller["controller.api.tls.cert_file"])
				s.Equal("/run/credentials/osapi-controller.service/api.key",
					s.api.spec.Config.Controller["controller.api.tls.key_file"])
			},
		},
		{
			name: "when a unit runs with an older drop-in, it starts again after the install",
			file: clusterFile + tlsFiles,
			hosts: map[string]*fakeHost{"192.0.2.10": {answers: map[string]sshexec.Result{
				"osapi-nats.service.d": {Stdout: []byte("again\n")},
			}}},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				got := hosts["192.0.2.10"].got
				restart := slices.Index(got, "sudo -n systemctl try-restart osapi-nats.service")
				s.Positive(restart)
				s.Greater(restart, slices.Index(got, "sudo -n /usr/local/bin/osapi install --json "+
					"--tls-credentials api,nats --url https://ops.example.com"))
				s.NotContains(got, "sudo -n systemctl try-restart osapi-controller.service")
			},
		},
		{
			name: "when a drop-in cannot be written, it is the error, and no install runs",
			file: clusterFile + tlsFiles,
			hosts: map[string]*fakeHost{"192.0.2.10": {fail: map[string]error{
				"osapi-cluster.conf": errBoom,
			}}},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
				s.NotContains(strings.Join(hosts["192.0.2.10"].got, "\n"), "osapi install")
			},
		},
		{
			name: "when a unit does not start again, it is the error",
			file: clusterFile + tlsFiles,
			hosts: map[string]*fakeHost{"192.0.2.10": {
				answers: map[string]sshexec.Result{
					"osapi-nats.service.d": {Stdout: []byte("again\n")},
				},
				fail: map[string]error{"try-restart": errBoom},
			}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name:  "when the drop-in of NATS on a host of its own cannot be written, it is the error",
			file:  splitFile + tlsFiles,
			hosts: splitFails("192.0.2.10", "osapi-cluster.conf"),
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name:  "when the drop-in of a controller on a host of its own cannot be written, it is the error",
			file:  splitFile + tlsFiles,
			hosts: splitFails("192.0.2.11", "osapi-cluster.conf"),
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name:  "when NATS and the controller are on two hosts, each unit loads the files of its server",
			file:  splitFile + tlsFiles,
			hosts: splitHosts(nil),
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				nats, ctrl := hosts["192.0.2.10"], hosts["192.0.2.11"]
				s.Equal(dropInHead+
					"LoadCredential=nats.crt:/etc/tls/nats.crt\n"+
					"LoadCredential=nats.key:/etc/tls/nats.key\n",
					nats.stdin[dropInOf(nats, "nats")])
				s.Equal(dropInHead+
					"LoadCredential=api.crt:/etc/tls/api.crt\n"+
					"LoadCredential=api.key:/etc/tls/api.key\n",
					ctrl.stdin[dropInOf(ctrl, "controller")])
				s.Empty(dropInOf(nats, "controller"))
				s.Empty(dropInOf(ctrl, "nats"))
				s.Contains(
					nats.got,
					"sudo -n /usr/local/bin/osapi install --json --tls-credentials nats "+
						"--nats --nats-url tls://192.0.2.10:4222",
				)
				s.Contains(
					ctrl.got,
					strings.Replace(installController, "install --json --controller",
						"install --json --tls-credentials api --controller", 1),
				)
			},
		},
		{
			name: "when the hosts are installed, it enables install on each and writes the Cluster spec",
			validateFunc: func(out cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(1, out.Revision)
				for _, h := range hosts {
					s.Contains(
						h.got,
						"sudo -n /usr/local/bin/osapi agent privileged enable --name install",
					)
					s.Contains(
						h.got,
						"sudo -n /usr/local/bin/osapi pki key get --name agent --json",
					)
				}
				s.Equal(clusterspec.Spec{
					URL:     "https://ops.example.com",
					Version: "v1.0.0",
					Binaries: []clusterspec.Binary{{
						Platform: clusterspec.PlatformLinuxAMD64,
						Object:   "osapi-v1.0.0-linux-amd64",
						SHA256:   sha256Hex("osapi binary"),
					}},
					Hosts: []clusterspec.Host{
						{
							Address:   "192.0.2.10",
							MachineID: machineID("192.0.2.10"),
							Roles: []clusterspec.HostRole{
								clusterspec.RoleNATS,
								clusterspec.RoleController,
								clusterspec.RoleAgent,
							},
							Enabled: []string{"install"},
						},
						{
							Address:   "192.0.2.11",
							MachineID: machineID("192.0.2.11"),
							Roles:     []clusterspec.HostRole{clusterspec.RoleAgent},
							Labels:    map[string]string{"group": "web"},
							Enabled:   []string{"install"},
						},
					},
				}, s.api.spec)
				s.Equal("osapi binary", s.api.files["osapi-v1.0.0-linux-amd64"])

				var root, write sdktrace.ReadOnlySpan
				for _, sp := range s.recorder.Ended() {
					switch sp.Name() {
					case "cluster.apply":
						root = sp
					case "cluster.spec.write":
						write = sp
					}
				}
				s.Require().NotNil(write)
				s.Equal(root.SpanContext().SpanID(), write.Parent().SpanID())
				s.Contains(write.Attributes(), attribute.Int("osapi.cluster.revision", 1))
			},
		},
		{
			name: "when a host does not get its config, the output has its reason and the CLI its config",
			edit: func(d *cluster.Deps) { apply = *d },
			api: func(a *controllerAPI) {
				a.late = map[string]client.ReconcilerKeyResult{
					machineID("192.0.2.11"): {
						Outcome:  "ended",
						Revision: 1,
						Error:    "install is not enabled",
					},
				}
			},
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, command.Fail())
				s.Equal(adminToken, out.Token)
				s.Equal(1, out.Revision)
				s.Equal(cliConfig, out.Config)
				s.Require().Len(out.Hosts, 2)
				s.Empty(out.Hosts[0].Error)
				s.Equal("install is not enabled", out.Hosts[1].Error)
				_, err = apply.FS.Stat(cliConfig)
				s.NoError(err)
			},
		},
		{
			name: "when the run is done, the config of the CLI has the URL, the pin and the token, and loads",
			edit: func(d *cluster.Deps) { apply = *d },
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(cliConfig, out.Config)
				data, err := apply.FS.ReadFile(cliConfig)
				s.Require().NoError(err)
				s.Equal("controller:\n  client:\n    url: https://ops.example.com\n"+
					"    tls:\n      fingerprint: "+s.api.fingerprint+"\n"+
					"    security:\n      bearer_token: "+adminToken+"\n", string(data))
				info, err := apply.FS.Stat(cliConfig)
				s.Require().NoError(err)
				s.Equal(os.FileMode(0o600), info.Mode().Perm())
				entries, err := apply.FS.ReadDir("/home/alice")
				s.Require().NoError(err)
				for _, e := range entries {
					s.NotContains(e.Name(), "osapi.yaml.")
				}

				path := s.T().TempDir() + "/osapi.yaml"
				s.Require().NoError(os.WriteFile(path, data, 0o600))
				var c config.Config
				s.Require().NoError(config.Load(viper.New(), path, &c))
				s.Equal("https://ops.example.com", c.Controller.Client.URL)
				s.Equal(adminToken, c.Controller.Client.Security.BearerToken)
				// The CLI connects to the controller with the pin of the file.
				pin, err := c.Controller.Client.TLS.Config()
				s.Require().NoError(err)
				conn, err := tls.Dial("tcp", s.api.tls.Listener.Addr().String(), pin)
				s.Require().NoError(err)
				s.NoError(conn.Close())
			},
		},
		{
			name: "when the config of the CLI is written, the token is in no span, no log and no audit summary",
			edit: func(d *cluster.Deps) {
				apply = *d
				slog.SetDefault(slog.New(slog.NewTextHandler(&logs,
					&slog.HandlerOptions{Level: slog.LevelDebug})))
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				data, err := apply.FS.ReadFile(cliConfig)
				s.Require().NoError(err)
				s.Contains(string(data), adminToken)
				var doc map[string]any
				s.Require().NoError(yaml.Unmarshal(data, &doc))
				body, err := json.Marshal(doc)
				s.Require().NoError(err)
				s.Empty(audittest.Leaks(adminToken, []audit.Entry{
					{RequestSummary: audit.Summarize(body, "application/json", nil)},
				}, s.recorder.Ended()))
				s.NotContains(logs.String(), adminToken)
				var got []attribute.KeyValue
				for _, sp := range s.recorder.Ended() {
					if sp.Name() == "cluster.client.write" {
						got = sp.Attributes()
					}
				}
				s.Equal([]attribute.KeyValue{attribute.String("osapi.path", cliConfig)}, got)
			},
		},
		{
			name: "when there is a config of the CLI, only its three keys change, and its mode is 0600",
			edit: func(d *cluster.Deps) {
				s.Require().NoError(d.FS.WriteFile(cliConfig, []byte(`# The config of Alice.
controller:
  # The production controller.
  client:
    url: https://old.example.com # moved
    tls:
      fingerprint: "SHA256:00"
      server_name: ops
    security:
      bearer_token: old
  ui: {enabled: false}
telemetry:
  tracing: {enabled: true, exporter: otlp, otlp_endpoint: "hub.example.com:4317"}
# The end.
`), 0o644))
				apply = *d
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				data, err := apply.FS.ReadFile(cliConfig)
				s.Require().NoError(err)
				s.Equal(`# The config of Alice.
controller:
  # The production controller.
  client:
    url: https://ops.example.com # moved
    tls:
      fingerprint: `+s.api.fingerprint+`
      server_name: ops
    security:
      bearer_token: `+adminToken+`
  ui: {enabled: false}
telemetry:
  tracing: {enabled: true, exporter: otlp, otlp_endpoint: "hub.example.com:4317"}
# The end.
`, string(data))
				info, err := apply.FS.Stat(cliConfig)
				s.Require().NoError(err)
				s.Equal(os.FileMode(0o600), info.Mode().Perm())
			},
		},
		{
			name: "when the config of the CLI has only a comment and the URL is http, it keeps the comment and has no pin",
			file: strings.Replace(clusterFile, "https://", "http://", 1),
			edit: func(d *cluster.Deps) {
				s.Require().NoError(d.FS.WriteFile(cliConfig, []byte("# Mine."), 0o600))
				apply = *d
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				data, err := apply.FS.ReadFile(cliConfig)
				s.Require().NoError(err)
				s.Equal("# Mine.\n\ncontroller:\n  client:\n    url: http://ops.example.com\n"+
					"    security:\n      bearer_token: "+adminToken+"\n", string(data))
			},
		},
		{
			name: "when a map of the config of the CLI is empty or has capitals, its keys are set in it",
			edit: func(d *cluster.Deps) {
				s.Require().NoError(d.FS.WriteFile(cliConfig,
					[]byte("Controller:\n  client:\n"), 0o600))
				apply = *d
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				data, err := apply.FS.ReadFile(cliConfig)
				s.Require().NoError(err)
				s.True(strings.HasPrefix(string(data),
					"Controller:\n  client:\n    url: https://ops.example.com\n"))
			},
		},
		{
			name: "when the config of a host breaks a rule, apply changes no host, and the check is a span of the apply",
			file: clusterFile + "config: {controller: {controller.api.tls.cert_file: /etc/tls/api.crt}}\n",
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(
					err,
					"hosts: 192.0.2.10: config.controller: controller.api.tls.key_file",
				)
				s.Empty(hosts["192.0.2.10"].got)
				s.Empty(hosts["192.0.2.11"].got)
				spans := map[string]sdktrace.ReadOnlySpan{}
				for _, sp := range s.recorder.Ended() {
					spans[sp.Name()] = sp
				}
				s.Require().Contains(spans, "cluster.validate")
				s.Equal(spans["cluster.apply"].SpanContext().SpanID(),
					spans["cluster.validate"].Parent().SpanID())
			},
		},
		{
			name: "when the config of the CLI is not YAML, it fails before it connects",
			edit: func(d *cluster.Deps) {
				s.Require().NoError(d.FS.WriteFile(cliConfig, []byte("controller: ["), 0o600))
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(err, "parse "+cliConfig)
				s.Empty(hosts["192.0.2.10"].got)
			},
		},
		{
			name: "when a key of the config of the CLI is not a map, it fails before it connects",
			edit: func(d *cluster.Deps) {
				s.Require().NoError(d.FS.WriteFile(cliConfig,
					[]byte("controller:\n  client: {tls: true}\n"), 0o600))
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(err, "line 2 is not a map, so apply cannot set fingerprint in it")
				s.Empty(hosts["192.0.2.10"].got)
			},
		},
		{
			name: "when the config of the CLI cannot be read, it fails before it connects",
			edit: func(d *cluster.Deps) {
				s.Require().NoError(d.FS.Mkdir(cliConfig, 0o700))
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(err, "read the config of the CLI")
				s.Empty(hosts["192.0.2.10"].got)
			},
		},
		{
			name: "when the directory of the cluster file cannot be written, it fails before it connects",
			edit: func(d *cluster.Deps) { d.FS = failing(d.FS, avfs.FnCreateTemp) },
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(err, "give --file a cluster file in a directory that you can write")
				s.Empty(hosts["192.0.2.10"].got)
			},
		},
		{
			name: "when the config of the CLI cannot be written at the end, it is the error",
			edit: func(d *cluster.Deps) { d.FS = failing(d.FS, avfs.FnRename) },
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "write the config of the CLI")
				s.Empty(out.Config)
			},
		},
		{
			name: "when the config of the CLI breaks during the run, it is the error, and the file stays",
			edit: func(d *cluster.Deps) {
				apply = *d
				dial := d.Dial
				d.Dial = func(
					ctx context.Context,
					address string,
					user string,
					key []byte,
					ag agent.Agent,
					via ...sshexec.Hop,
				) (cluster.Shell, error) {
					s.Require().NoError(apply.FS.WriteFile(cliConfig, []byte("a: ["), 0o600))

					return dial(ctx, address, user, key, ag, via...)
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "parse "+cliConfig)
				data, err := apply.FS.ReadFile(cliConfig)
				s.Require().NoError(err)
				s.Equal("a: [", string(data))
			},
		},
		{
			name: "when the cluster file is osapi.yaml, it is refused, as the config of the CLI would go in it",
			edit: func(d *cluster.Deps) {
				s.Require().NoError(d.FS.Rename("/home/alice/cluster.yaml", cliConfig))
				s.Require().NoError(d.FS.Symlink(cliConfig, "/home/alice/cluster.yaml"))
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(err, "give the cluster file another name")
				s.Empty(hosts["192.0.2.10"].got)
			},
		},
		{
			name:   "when this computer has an agent, the directory of its config is refused before it connects",
			noFlag: true,
			edit: func(d *cluster.Deps) {
				s.etc(d)
				s.Require().NoError(d.FS.MkdirAll("/etc/systemd/system", 0o755))
				s.Require().NoError(d.FS.WriteFile(install.AgentUnit, nil, 0o644))
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(
					err,
					"/etc/osapi/osapi.yaml is the config of the agent of this computer",
				)
				s.ErrorContains(err, "give --file a cluster file in another directory")
				s.Empty(hosts["192.0.2.10"].got)
			},
		},
		{
			name:   "when this computer has no agent, the config of the CLI goes in the default directory",
			noFlag: true,
			edit:   s.etc,
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal("/etc/osapi/osapi.yaml", out.Config)
			},
		},
		{
			name:   "when the run installs the agent of this computer, its config stays, and the output has the token",
			noFlag: true,
			edit: func(d *cluster.Deps) {
				s.etc(d)
				s.Require().NoError(d.FS.MkdirAll("/etc/systemd/system", 0o755))
				apply = *d
				dial := d.Dial
				d.Dial = func(
					ctx context.Context,
					address string,
					user string,
					key []byte,
					ag agent.Agent,
					via ...sshexec.Hop,
				) (cluster.Shell, error) {
					s.Require().NoError(apply.FS.WriteFile(install.AgentUnit, nil, 0o644))
					s.Require().NoError(apply.FS.WriteFile(install.AgentConfig,
						[]byte("agent: {join: x}\n"), 0o640))

					return dial(ctx, address, user, key, ag, via...)
				}
			},
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(adminToken, out.Token)
				s.Equal(1, out.Revision)
				s.Empty(out.Config)
				data, err := apply.FS.ReadFile(install.AgentConfig)
				s.Require().NoError(err)
				s.Equal("agent: {join: x}\n", string(data))
				info, err := apply.FS.Stat(install.AgentConfig)
				s.Require().NoError(err)
				s.Equal(os.FileMode(0o640), info.Mode().Perm())
			},
		},
		{
			name:   "when there is no --file, it reads osapi-cluster.yaml in the directory of the config file",
			noFlag: true,
			edit: func(d *cluster.Deps) {
				s.Require().NoError(d.FS.WriteFile("/home/alice/osapi-cluster.yaml",
					[]byte(strings.Replace(clusterFile, "ops.", "default.", 1)), 0o600))
			},
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal("https://default.example.com", out.URL)
			},
		},
		{
			name:   "when there is no --file and no default file, the error has the path of the default",
			noFlag: true,
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "read the cluster file: open /home/alice/osapi-cluster.yaml")
			},
		},
		{
			name: "when the file has no url, the install, the spec and the output have the address of the controller",
			file: strings.Replace(clusterFile, "url: https://ops.example.com\n", "", 1),
			validateFunc: func(out cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Contains(hosts["192.0.2.10"].got,
					"sudo -n /usr/local/bin/osapi install --json --url https://192.0.2.10:8080")
				s.Equal("https://192.0.2.10:8080", s.api.spec.URL)
				s.Equal("https://192.0.2.10:8080", out.URL)
			},
		},
		{
			name: "when the controller has a spec, it writes on its revision",
			api:  func(a *controllerAPI) { a.rev = 4 },
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(5, out.Revision)
			},
		},
		{
			name: "when another writer changes the spec after the read, it reads it again",
			api:  func(a *controllerAPI) { a.conflicts = 1 },
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(1, out.Revision)
				s.Equal(2, strings.Count(strings.Join(s.api.got, "\n"), "PUT cluster"))
			},
		},
		{
			name: "when another writer changes the spec two times, it fails",
			api:  func(a *controllerAPI) { a.conflicts = 2 },
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "another writer changed it two times")
			},
		},
		{
			name: "when a host leaves, it opens no connection to it, and the spec has its machine ID and remove",
			file: leavingFile(", machine_id: " + leavingID),
			validateFunc: func(out cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.NotContains(hosts, "192.0.2.12")
				s.Equal(cluster.HostResult{
					Address: "192.0.2.12", Roles: []cluster.Role{cluster.RoleAgent},
					State: cluster.HostLeaving,
				}, out.Hosts[2])
				s.Equal(clusterspec.Host{
					Address: "192.0.2.12", MachineID: leavingID,
					Roles: []clusterspec.HostRole{clusterspec.RoleAgent}, Remove: true,
				}, s.api.spec.Hosts[2])
				s.Empty(out.Dropped)
			},
		},
		{
			name: "when the spec has the address of a host that leaves, its machine ID is that of the spec",
			file: leavingFile(""),
			api: func(a *controllerAPI) {
				a.rev, a.spec = 4, clusterspec.Spec{Hosts: []clusterspec.Host{
					{Address: "192.0.2.12", MachineID: leavingID},
				}}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(leavingID, s.api.spec.Hosts[2].MachineID)
				s.Len(s.api.specs, 1)
			},
		},
		{
			name: "when an agent has the address of a host that leaves, its machine ID is that of the agent",
			file: leavingFile(""),
			api: func(a *controllerAPI) {
				a.agents["web-01"] = client.AgentInfo{Hostname: "web-01", MachineID: "other"}
				a.agents["web-02"] = client.AgentInfo{
					Hostname: "web-02", MachineID: leavingID,
					Interfaces: []client.NetworkInterfaceResponse{{IPv4: "192.0.2.12"}},
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(leavingID, s.api.spec.Hosts[2].MachineID)
			},
		},
		{
			name: "when the name of a host that leaves does not resolve, its machine ID is that of the agent of the name",
			file: strings.Replace(leavingFile(""), "192.0.2.12", "web-02.example.com", 1),
			api: func(a *controllerAPI) {
				a.agents["web-02"] = client.AgentInfo{
					Hostname: "web-02", FQDN: "web-02.example.com", MachineID: leavingID,
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(leavingID, s.api.spec.Hosts[2].MachineID)
			},
		},
		{
			name: "when nothing has the machine ID of a host that leaves, it stops before it writes the spec",
			file: leavingFile(""),
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "the host 192.0.2.12 has remove")
				s.ErrorContains(err, "give its line machine_id, or delete the line and run osapi "+
					"client admission delete")
				s.Empty(s.api.specs)
			},
		},
		{
			name: "when the agents cannot be read to find a host that leaves, it is the error",
			file: leavingFile(""),
			api:  func(a *controllerAPI) { a.status["GET agents"] = http.StatusForbidden },
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "read the agents, to find the machine ID of 192.0.2.12")
			},
		},
		{
			name: "when a host comes back, the stored spec has no remove for it and no binary before its install",
			api: func(a *controllerAPI) {
				a.rev, a.spec = 4, clusterspec.Spec{Version: "0.9.0", Hosts: []clusterspec.Host{
					{Address: "192.0.2.10", MachineID: machineID("192.0.2.10")},
					{
						Address: "192.0.2.11", MachineID: machineID("192.0.2.11"), Remove: true,
						Labels: map[string]string{"group": "web"},
					},
				}, Binaries: []clusterspec.Binary{{
					Platform: clusterspec.PlatformLinuxAMD64,
					Object:   "osapi-0.9.0-linux-amd64", SHA256: "earlier",
				}}}
			},
			hosts: map[string]*fakeHost{"192.0.2.11": {on: func(cmd string) {
				if strings.Contains(cmd, "osapi install") {
					s.Equal(clusterspec.Spec{Version: "0.9.0", Hosts: []clusterspec.Host{
						{Address: "192.0.2.10", MachineID: machineID("192.0.2.10")},
						{
							Address: "192.0.2.11", MachineID: machineID("192.0.2.11"),
							Labels: map[string]string{"group": "web"},
						},
					}}, s.api.spec)
				}
			}}},
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Len(s.api.specs, 2)
				s.Equal(6, out.Revision)
			},
		},
		{
			name: "when the stored spec cannot be written for a host that comes back, it stops before its install",
			api: func(a *controllerAPI) {
				a.rev, a.spec = 4, clusterspec.Spec{Hosts: []clusterspec.Host{
					{Address: "192.0.2.11", MachineID: machineID("192.0.2.11"), Remove: true},
				}}
				a.status["PUT cluster"] = http.StatusBadRequest
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(err, "write the Cluster spec")
				s.NotContains(strings.Join(hosts["192.0.2.11"].got, "\n"), "osapi install")
			},
		},
		{
			name: "when the file no longer has an admitted host, it names the host and the line that removes it",
			api: func(a *controllerAPI) {
				a.rev, a.spec = 4, clusterspec.Spec{Hosts: []clusterspec.Host{
					{Address: "192.0.2.10", MachineID: machineID("192.0.2.10")},
					{Address: "node-1.example.com", MachineID: machineID("192.0.2.11")},
					{Address: "192.0.2.12", MachineID: leavingID},
					{Address: "192.0.2.13", MachineID: "d530664edc1c431eb5ef1e9dfd6617a5"},
					{Address: "192.0.2.14", MachineID: "c4ca4238a0b923820dcc509a6f75849b"},
					{Address: "192.0.2.15", MachineID: askedAgainID},
				}}
				for _, h := range a.spec.Hosts[:3] {
					a.admission[h.MachineID] = types.AdmissionAdmitted
				}
				a.admission["d530664edc1c431eb5ef1e9dfd6617a5"] = types.AdmissionRevoked
				a.admission[askedAgainID] = types.AdmissionPending
				a.previous = map[string]types.AdmissionState{askedAgainID: types.AdmissionAdmitted}
			},
			edit: func(d *cluster.Deps) { apply = *d },
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Len(s.api.spec.Hosts, 2)
				const line = "- {address: 192.0.2.12, machine_id: " + leavingID +
					", roles: [agent], remove: true}"
				s.Equal([]cluster.DroppedHost{
					{Address: "192.0.2.12", MachineID: leavingID, Line: line},
					{
						Address: "192.0.2.15", MachineID: askedAgainID,
						Line: "- {address: 192.0.2.15, machine_id: " + askedAgainID +
							", roles: [agent], remove: true}",
					},
				}, out.Dropped)
				// The file takes the line as it is.
				s.Require().NoError(apply.FS.WriteFile("/home/alice/next.yaml",
					[]byte(clusterFile+"  "+line+"\n"), 0o600))
				f, err := cluster.Load(s.T().Context(), apply.FS, "/home/alice/next.yaml")
				s.Require().NoError(err)
				s.True(f.Hosts[2].Remove)
			},
		},
		{
			name: "when the admission of a host that the file no longer has cannot be read, it is the error",
			api: func(a *controllerAPI) {
				a.rev, a.spec = 4, clusterspec.Spec{Hosts: []clusterspec.Host{
					{Address: "192.0.2.12", MachineID: leavingID},
				}}
				a.status["GET admission"] = http.StatusForbidden
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "read the admission of 192.0.2.12")
				s.Empty(s.api.specs)
			},
		},
		{
			name: "when the controller answers the spec with 503 at first, it waits for it",
			api:  func(a *controllerAPI) { a.unavailableSpec = 2 },
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(1, out.Revision)
				s.Equal([]string{
					"GET cluster", "GET cluster", "GET cluster", "GET cluster", "PUT cluster",
					// The wait for the hosts reads the hosts of the spec.
					"GET cluster",
				},
					slices.DeleteFunc(slices.Clone(s.api.got), func(g string) bool {
						return strings.HasSuffix(g, " file")
					}))
			},
		},
		{
			name: "when the controller answers the write of the spec with 503 at first, it waits for it",
			api:  func(a *controllerAPI) { a.unavailableWrite = 2 },
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(1, out.Revision)
				s.Equal([]string{
					"GET cluster", "GET cluster", "PUT cluster", "PUT cluster", "PUT cluster",
					// The wait for the hosts reads the hosts of the spec.
					"GET cluster",
				},
					slices.DeleteFunc(slices.Clone(s.api.got), func(g string) bool {
						return strings.HasSuffix(g, " file")
					}))
			},
		},
		{
			name: "when the controller cannot read the spec, it fails",
			api:  func(a *controllerAPI) { a.status["GET cluster"] = http.StatusServiceUnavailable },
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "read the Cluster spec")
			},
		},
		{
			name: "when the controller cannot read the spec again before the write, it fails",
			hosts: map[string]*fakeHost{"192.0.2.11": {on: func(cmd string) {
				if strings.Contains(cmd, "osapi install") {
					s.api.status["GET cluster"] = http.StatusServiceUnavailable
				}
			}}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "read the Cluster spec")
			},
		},
		{
			name: "when the controller does not sign a binary, it writes no spec, and the " +
				"error names the platform",
			api: func(a *controllerAPI) { a.status["POST build"] = http.StatusForbidden },
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "sign the binary of linux/amd64: ")
				s.NotContains(s.api.got, "PUT cluster")
			},
		},
		{
			name: "when the build information of a binary does not read, it asks for no signature",
			edit: func(d *cluster.Deps) {
				d.BuildInfo = func(io.ReaderAt) (*debug.BuildInfo, error) {
					return nil, errors.New("not a Go binary")
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.EqualError(err, "read the build information of the binary of linux/amd64: not "+
					"a Go binary")
				s.Empty(s.api.signs)
			},
		},
		{
			name: "when the declared powers of a binary do not decode, it asks for no signature",
			edit: func(d *cluster.Deps) {
				d.BuildInfo = func(io.ReaderAt) (*debug.BuildInfo, error) {
					return &debug.BuildInfo{Settings: []debug.BuildSetting{
						{Key: "-ldflags", Value: "-X main.parts=a+b"},
					}}, nil
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "the binary of linux/amd64: the declared powers of the "+
					"extensions: ")
				s.Empty(s.api.signs)
			},
		},
		{
			name: "when the controller signs a binary, the span has the platform, the SHA-256 " +
				"and the key",
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				var got [][]attribute.KeyValue
				for _, sp := range s.recorder.Ended() {
					if sp.Name() == "cluster.sign" {
						got = append(got, sp.Attributes())
					}
				}
				s.Equal([][]attribute.KeyValue{{
					attribute.String("osapi.platform", "linux/amd64"),
					attribute.String("osapi.sha256", sha256Hex("osapi binary")),
					attribute.Int("osapi.build.key", 3),
				}}, got)
			},
		},
		{
			name: "when the controller of the config of the CLI answers, it signs each binary " +
				"before the copy, one time, and copies the signature beside the binary",
			hosts: map[string]*fakeHost{"192.0.2.10": {agent: true}, "192.0.2.11": {agent: true}},
			edit:  stored,
			api:   storedSpec("192.0.2.10", "192.0.2.10"),
			validateFunc: func(out cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Len(s.api.signs, 1)
				for _, addr := range []string{"192.0.2.10", "192.0.2.11"} {
					var got types.BuildSignature
					s.Require().NoError(json.Unmarshal([]byte(hosts[addr].stdin[copySig]), &got))
					s.Equal(3, got.Key)
					s.Equal(sha256Hex("osapi binary"), got.SHA256)
					// The signature goes after the binary.
					s.Less(slices.Index(hosts[addr].got, upload),
						slices.Index(hosts[addr].got, copySig))
				}
				s.Equal(3, out.Binaries[0].Key)
				s.False(s.api.spec.AllowUnsigned)
			},
		},
		{
			name:  "when the controller of the config of the CLI does not sign, it copies no binary",
			hosts: map[string]*fakeHost{"192.0.2.10": {agent: true}, "192.0.2.11": {agent: true}},
			edit:  stored,
			api: func(a *controllerAPI) {
				storedSpec("192.0.2.10", "192.0.2.10")(a)
				a.status["POST build"] = http.StatusForbidden
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(err, "the host 192.0.2.10: sign the binary of linux/amd64: ")
				s.NotContains(hosts["192.0.2.10"].got, upload)
			},
		},
		{
			name: "when the binary does not copy, it copies no signature, and it is the error",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, fail: map[string]error{"osapi.new": errBoom}},
			},
			edit: stored,
			api:  storedSpec("192.0.2.10", "192.0.2.10"),
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
				s.NotContains(hosts["192.0.2.10"].got, copySig)
			},
		},
		{
			name: "when the signature does not copy, it is the error",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, fail: map[string]error{"osapi.sig.new": errBoom}},
			},
			edit: stored,
			api:  storedSpec("192.0.2.10", "192.0.2.10"),
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the run installs a development build, it signs nothing, each install " +
				"allows it, and so does the spec",
			unsigned: true,
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true},
				"192.0.2.11": {agent: true},
			},
			edit: stored,
			api:  storedSpec("192.0.2.10", "192.0.2.10"),
			validateFunc: func(out cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Empty(s.api.signs)
				s.True(s.api.spec.AllowUnsigned)
				s.Zero(out.Binaries[0].Key)
				for _, addr := range []string{"192.0.2.10", "192.0.2.11"} {
					s.NotContains(hosts[addr].got, copySig)
					installs := 0
					for _, cmd := range hosts[addr].got {
						if strings.Contains(cmd, "osapi install --json") {
							s.Contains(cmd, " --allow-unsigned")
							installs++
						}
					}
					s.Equal(1, installs)
				}
			},
		},
		{
			name: "when the controller refuses the spec, it fails",
			api:  func(a *controllerAPI) { a.status["PUT cluster"] = http.StatusBadRequest },
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "write the Cluster spec")
			},
		},
		{
			name: "when the store has another build with the name, it is replaced",
			api:  func(a *controllerAPI) { a.files["osapi-v1.0.0-linux-amd64"] = "older build" },
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal("osapi binary", s.api.files["osapi-v1.0.0-linux-amd64"])
				s.Contains(s.api.got, "PUT file")
			},
		},
		{
			name: "when the store has a binary of osapi that no host uses, it removes it " +
				"before the upload, in a span, and names it",
			api: func(a *controllerAPI) {
				a.files["osapi-v0.8.0-linux-amd64"] = "old build"
				a.files["osapi-v0.8.0-linux-arm64"] = "old arm build"
			},
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(
					[]string{"osapi-v0.8.0-linux-amd64", "osapi-v0.8.0-linux-arm64"},
					out.Removed,
				)
				s.Equal(map[string]string{"osapi-v1.0.0-linux-amd64": "osapi binary"}, s.api.files)
				s.Equal([]string{
					"LIST file", "DELETE file", "DELETE file", "GET file", "POST file",
				}, slices.DeleteFunc(slices.Clone(s.api.got), func(g string) bool {
					return strings.HasSuffix(g, " cluster")
				}))
				var root trace.SpanID
				for _, sp := range s.recorder.Ended() {
					if sp.Name() == "cluster.apply" {
						root = sp.SpanContext().SpanID()
					}
				}
				var got [][]attribute.KeyValue
				for _, sp := range s.recorder.Ended() {
					if sp.Name() == "cluster.binary.delete" {
						s.Equal(root, sp.Parent().SpanID())
						got = append(got, sp.Attributes())
					}
				}
				s.Equal([][]attribute.KeyValue{
					{attribute.String("osapi.object", "osapi-v0.8.0-linux-amd64")},
					{attribute.String("osapi.object", "osapi-v0.8.0-linux-arm64")},
				}, got)
			},
		},
		{
			name: "when the store has the binary of the spec that the run writes, it keeps it",
			api:  func(a *controllerAPI) { a.files["osapi-v1.0.0-linux-amd64"] = "osapi binary" },
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Empty(out.Removed)
				s.NotContains(s.api.got, "DELETE file")
				s.NotContains(s.api.got, "POST file")
			},
		},
		{
			name: "when the Cluster spec on the controller names a binary, it keeps it, " +
				"because the hosts move to it",
			api: func(a *controllerAPI) {
				a.rev, a.spec = 1, clusterspec.Spec{Binaries: []clusterspec.Binary{{
					Platform: clusterspec.PlatformLinuxARM64,
					Object:   "osapi-v0.9.0-linux-arm64",
					SHA256:   sha256Hex("arm build"),
				}}}
				a.files["osapi-v0.9.0-linux-arm64"] = "arm build"
			},
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Empty(out.Removed)
				s.Equal("arm build", s.api.files["osapi-v0.9.0-linux-arm64"])
				s.NotContains(s.api.got, "DELETE file")
			},
		},
		{
			name: "when a person uploaded a file with another name, it keeps it",
			api: func(a *controllerAPI) {
				a.files["osapi-1.1.0"] = "a build of a person"
				a.files["osapi--linux-amd64"] = "a build with no version"
				a.files["app.conf"] = "a config of a person"
			},
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Empty(out.Removed)
				s.Equal("a build of a person", s.api.files["osapi-1.1.0"])
				s.Equal("a build with no version", s.api.files["osapi--linux-amd64"])
				s.Equal("a config of a person", s.api.files["app.conf"])
				s.NotContains(s.api.got, "DELETE file")
			},
		},
		{
			name: "when the controller does not list the store, it writes no spec",
			api:  func(a *controllerAPI) { a.status["LIST file"] = http.StatusForbidden },
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "list the files of the object store: ")
				s.NotContains(s.api.got, "PUT cluster")
			},
		},
		{
			name: "when the controller refuses the removal of a binary, it writes no spec",
			api: func(a *controllerAPI) {
				a.files["osapi-v0.8.0-linux-amd64"] = "old build"
				a.status["DELETE file"] = http.StatusForbidden
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "remove osapi-v0.8.0-linux-amd64 from the object store: ")
				s.Equal("old build", s.api.files["osapi-v0.8.0-linux-amd64"])
				s.NotContains(s.api.got, "PUT cluster")
			},
		},
		{
			name: "when another run removed a binary after the list, it counts as removed",
			api: func(a *controllerAPI) {
				a.files["osapi-v0.8.0-linux-amd64"] = "old build"
				a.status["DELETE file"] = http.StatusNotFound
			},
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"osapi-v0.8.0-linux-amd64"}, out.Removed)
				s.Contains(s.api.got, "PUT cluster")
			},
		},
		{
			name: "when the controller refuses the upload, it fails at once",
			api:  func(a *controllerAPI) { a.status["POST file"] = http.StatusForbidden },
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "upload osapi-v1.0.0-linux-amd64")
				s.Equal(1, strings.Count(strings.Join(s.api.got, "\n"), "POST file"))
			},
		},
		{
			name: "when the object store is full, the upload fails at once, with the 507",
			api:  func(a *controllerAPI) { a.status["POST file"] = http.StatusInsufficientStorage },
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "upload osapi-v1.0.0-linux-amd64: api error (status 507): ")
				s.Equal(1, strings.Count(strings.Join(s.api.got, "\n"), "POST file"))
				s.NotContains(s.api.got, "PUT cluster")
			},
		},
		{
			name: "when the controller answers the read of the store with 503, it asks again until the last try",
			api:  func(a *controllerAPI) { a.status["GET file"] = http.StatusServiceUnavailable },
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "upload osapi-v1.0.0-linux-amd64")
				s.Equal(3, strings.Count(strings.Join(s.api.got, "\n"), "GET file"))
			},
		},
		{
			name:  "when the agent makes its key after the install, it asks again",
			hosts: map[string]*fakeHost{"192.0.2.11": {late: 2}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(machineID("192.0.2.11"), s.api.spec.Hosts[1].MachineID)
			},
		},
		{
			name:  "when the agent does not make its key, it fails",
			hosts: map[string]*fakeHost{"192.0.2.11": {late: 3}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(
					err,
					"pki key get --name agent --json exited 1: agent is not on this host",
				)
			},
		},
		{
			name: "when the key of the agent has no machine ID, it fails",
			hosts: map[string]*fakeHost{"192.0.2.11": {
				answers: map[string]sshexec.Result{
					"pki key get": {Stdout: []byte(`{"name":"agent"}`)},
				},
			}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "on 192.0.2.11, the machine ID")
			},
		},
		{
			name: "when the enable of install fails, it fails",
			hosts: map[string]*fakeHost{
				"192.0.2.11": {fail: map[string]error{"privileged enable": errBoom}},
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the hosts are new and the host of the controller cannot report the certificate of the API, no spec is written",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {fail: map[string]error{"pki cert get": errBoom}},
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
				s.Empty(s.api.got)
			},
		},
		{
			name: "when a host lists install in privileged, the spec has it one time, first",
			file: "url: https://ops.example.com\n" +
				"ssh: {user: alice, key: ~/.ssh/id_ed25519}\n" +
				"hosts:\n" +
				"  - {address: 192.0.2.10, roles: [nats, controller, agent]}\n" +
				"  - {address: 192.0.2.11, roles: [agent], privileged: [sysctl, install]}\n",
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"install", "sysctl"}, s.api.spec.Hosts[1].Enabled)
			},
		},
		{
			name: "when a host lists a behavior of an extension in privileged, the spec has it",
			file: "url: https://ops.example.com\n" +
				"ssh: {user: alice, key: ~/.ssh/id_ed25519}\n" +
				"hosts:\n" +
				"  - {address: 192.0.2.10, roles: [nats, controller, agent]}\n" +
				"  - {address: 192.0.2.11, roles: [agent], privileged: [acme.hello]}\n",
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"install", "acme.hello"}, s.api.spec.Hosts[1].Enabled)
			},
		},
		{
			name: "when the hosts have two platforms, the spec has the binary of each",
			hosts: map[string]*fakeHost{"192.0.2.11": {
				answers: map[string]sshexec.Result{"uname -sm": arm},
			}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal([]clusterspec.Binary{
					{
						Platform: clusterspec.PlatformLinuxAMD64,
						Object:   "osapi-v1.0.0-linux-amd64",
						SHA256:   sha256Hex("osapi binary"),
					},
					{
						Platform: clusterspec.PlatformLinuxARM64,
						Object:   "osapi-v1.0.0-linux-arm64",
						SHA256:   sha256Hex("arm binary"),
					},
				}, s.api.spec.Binaries)
				s.Equal("arm binary", s.api.files["osapi-v1.0.0-linux-arm64"])
			},
		},
		{
			name: "when the release binary that a host has does not match its checksum, nothing is uploaded",
			hosts: map[string]*fakeHost{"192.0.2.11": {
				answers: map[string]sshexec.Result{"uname -sm": {Stdout: []byte("Linux s390x\n")}},
				sum:     sha256Hex("not this") + "  /usr/local/bin/osapi\n",
			}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "the binary of linux/s390x")
				s.NotContains(s.api.files, "osapi-v1.0.0-linux-s390x")
			},
		},
		{
			name: "when the file has a tracing endpoint and a host has privileged behaviors, its install gets them",
			file: "url: https://ops.example.com\n" +
				"ssh: {user: alice, key: ~/.ssh/id_ed25519}\n" +
				"tracing: {otlp_endpoint: hub.example.com:4317}\n" +
				"hosts:\n" +
				"  - {address: 192.0.2.10, roles: [nats, controller, agent]}\n" +
				"  - {address: 192.0.2.11, roles: [agent], privileged: [sysctl, hostname]}\n",
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Contains(hosts["192.0.2.10"].got, "sudo -n /usr/local/bin/osapi install --json "+
					"--url https://ops.example.com --tracing hub.example.com:4317")
				s.Contains(hosts["192.0.2.11"].got, "sudo -n /usr/local/bin/osapi install --json "+
					"--agent --join - --privileged install,sysctl,hostname --tracing hub.example.com:4317")
				keys := map[string]any{
					"telemetry.tracing.enabled":       true,
					"telemetry.tracing.exporter":      "otlp",
					"telemetry.tracing.otlp_endpoint": "hub.example.com:4317",
				}
				s.Equal(clusterspec.Config{NATS: keys, Controller: keys, Agent: keys},
					s.api.spec.Config)
			},
		},
		{
			name: "when the collector takes TLS, each install gets its TLS",
			file: clusterFile + "tracing:\n  otlp_endpoint: hub.example.com:4317\n" +
				"  tls: {enabled: true, server_name: hub.example.com, ca_file: /etc/ssl/collector.pem}\n",
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				for _, h := range hosts {
					s.Contains(
						strings.Join(h.got, "\n"),
						" --tracing hub.example.com:4317 --tracing-tls "+
							"--tracing-server-name hub.example.com --tracing-ca-file /etc/ssl/collector.pem",
					)
				}
			},
		},
		{
			name: "when the file has tracing, a reconcile of the spec gives each component the keys that its install wrote",
			file: clusterFile + "tracing:\n  otlp_endpoint: hub.example.com:4317\n" +
				"  tls: {enabled: true, server_name: hub.example.com, ca_file: /etc/ssl/collector.pem}\n",
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Require().NoError(clusterspec.Check(context.Background(), s.api.spec))
				in := reconciler.Input(s.api.spec, s.api.spec.Hosts[0], job.AgentInfo{})
				for _, got := range []map[string]any{in.NATSKeys, in.ControllerKeys, in.AgentKeys} {
					s.Equal(map[string]any{
						"telemetry.tracing.enabled":         true,
						"telemetry.tracing.exporter":        "otlp",
						"telemetry.tracing.otlp_endpoint":   "hub.example.com:4317",
						"telemetry.tracing.tls.enabled":     true,
						"telemetry.tracing.tls.server_name": "hub.example.com",
						"telemetry.tracing.tls.ca_file":     "/etc/ssl/collector.pem",
					}, got)
				}
			},
		},
		{
			name: "when the file has a config and tracing, the spec has both, and no install gets the config",
			file: clusterFile + "tracing: {otlp_endpoint: hub.example.com:4317}\n" +
				"config: {controller: {controller.pki.delete_after: 24h}, agent: {agent.max_jobs: 8}}\n",
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Require().NoError(clusterspec.Check(context.Background(), s.api.spec))
				with := func(kv ...any) map[string]any {
					keys := map[string]any{
						"telemetry.tracing.enabled":       true,
						"telemetry.tracing.exporter":      "otlp",
						"telemetry.tracing.otlp_endpoint": "hub.example.com:4317",
					}
					for i := 0; i < len(kv); i += 2 {
						keys[kv[i].(string)] = kv[i+1]
					}

					return keys
				}
				s.Equal(clusterspec.Config{
					NATS:       with(),
					Controller: with("controller.pki.delete_after", "24h"),
					Agent:      with("agent.max_jobs", 8.0),
				}, s.api.spec.Config)
				for _, h := range hosts {
					s.NotContains(strings.Join(h.got, "\n"), "delete_after")
				}
			},
		},
		{
			name: "when the tracing has the URL of the traces, only the config of the controller has it",
			file: clusterFile + "tracing: {otlp_endpoint: hub.example.com:4317, " +
				"url: https://traces.example.com}\n",
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Require().NoError(clusterspec.Check(context.Background(), s.api.spec))
				const key = "telemetry.tracing.url"
				s.Equal("https://traces.example.com", s.api.spec.Config.Controller[key])
				s.NotContains(s.api.spec.Config.NATS, key)
				s.NotContains(s.api.spec.Config.Agent, key)
			},
		},
		{
			name: "when the config of the file breaks a rule of the spec, it fails before it connects",
			file: clusterFile + "config: {agent: {agent.no_such_key: 8}}\n",
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(err, "agent.no_such_key is no key of osapi")
				s.Empty(hosts["192.0.2.10"].got)
			},
		},
		{
			name: "when the CA file of the collector is not absolute, the file is not valid",
			file: clusterFile + "tracing: {otlp_endpoint: hub.example.com:4317, tls: {ca_file: ca.pem}}\n",
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "/home/alice/cluster.yaml: ")
			},
		},
		{
			name: "when the tracing endpoint is not host:port, the file is not valid",
			file: clusterFile + "tracing: {otlp_endpoint: hub.example.com}\n",
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "/home/alice/cluster.yaml: ")
			},
		},
		{
			name: "when each host has the config of an agent, a second run installs it again " +
				"with no join token",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true},
				"192.0.2.11": {agent: true},
			},
			validateFunc: func(out cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(adminToken, out.Token)
				s.Equal(cluster.HostUpdated, out.Hosts[0].State)
				s.Equal(cluster.HostUpdated, out.Hosts[1].State)
				ctrl, agent := hosts["192.0.2.10"], hosts["192.0.2.11"]
				s.Contains(
					ctrl.got,
					"sudo -n /usr/local/bin/osapi install --json --url https://ops.example.com",
				)
				s.Contains(
					agent.got,
					"sudo -n /usr/local/bin/osapi install --json --agent",
				)
				for _, cmd := range ctrl.got {
					s.NotContains(cmd, "join token create")
				}
			},
		},
		{
			name: "when the file has a rollout, a host of the plan with an agent gets no build " +
				"and no install, and the spec has the plan",
			file: clusterFile + "rollout:\n  max_failures: 0\n" +
				"  batches: [{size: 1, gates: [{kind: approval}]}]\n",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {
					agent: true,
					sum:   sha256Hex("an older build") + "  /usr/local/bin/osapi\n",
				},
			},
			validateFunc: func(out cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(cluster.HostPlanned, out.Hosts[1].State)
				agent := hosts["192.0.2.11"]
				s.Contains(agent.got, "uname -sm")
				s.NotContains(agent.got, upload)
				for _, cmd := range agent.got {
					s.NotContains(cmd, "osapi install")
				}
				// The Cluster reconciler upgrades it through the step install,
				// which checks the signature beside the binary.
				s.Contains(agent.got, copySig)
				s.Contains(agent.got, "sudo -n rm -f "+install.UnsignedSetting)
				s.Contains(hosts["192.0.2.10"].got,
					"sudo -n /usr/local/bin/osapi install --json --url https://ops.example.com")
				s.Equal(&clusterspec.Rollout{Batches: []clusterspec.Batch{{
					Gates: []clusterspec.Gate{{Kind: clusterspec.GateApproval}},
					Hosts: []string{machineID("192.0.2.11")},
				}}}, s.api.spec.Rollout)
				s.NotEmpty(s.api.spec.Binaries)
			},
		},
		{
			name: "when a run with --allow-unsigned has a rollout, a host of the plan gets " +
				"the setting of a development build and no signature",
			unsigned: true,
			file: clusterFile + "rollout:\n  max_failures: 0\n" +
				"  batches: [{size: 1, gates: [{kind: approval}]}]\n",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			validateFunc: func(out cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(cluster.HostPlanned, out.Hosts[1].State)
				agent := hosts["192.0.2.11"]
				s.Contains(agent.got, "sudo -n touch "+install.UnsignedSetting)
				s.NotContains(agent.got, copySig)
			},
		},
		{
			name: "when the signature of a host of the plan does not copy, it is the error",
			file: clusterFile + "rollout:\n  max_failures: 0\n" +
				"  batches: [{size: 1, gates: [{kind: approval}]}]\n",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {
					agent: true, sum: thisSum, fail: map[string]error{"osapi.sig.new": errBoom},
				},
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
				s.NotContains(strings.Join(s.api.got, "\n"), "PUT cluster")
			},
		},
		{
			name: "when the setting of a host of the plan does not change, it is the error",
			file: clusterFile + "rollout:\n  max_failures: 0\n" +
				"  batches: [{size: 1, gates: [{kind: approval}]}]\n",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {
					agent: true, sum: thisSum, fail: map[string]error{"rm -f": errBoom},
				},
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when a host with an agent has an older build, it gets this build, its " +
				"signature and the install",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {
					agent: true,
					sum:   sha256Hex("an older build") + "  /usr/local/bin/osapi\n",
				},
			},
			edit: stored,
			api:  storedSpec("192.0.2.10", "192.0.2.10"),
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				agent := hosts["192.0.2.11"]
				s.Equal("osapi binary", agent.stdin[upload])
				install := "sudo -n /usr/local/bin/osapi install --json --agent"
				s.Contains(agent.got, install)
				s.Less(slices.Index(agent.got, upload), slices.Index(agent.got, copySig))
				s.Less(slices.Index(agent.got, copySig), slices.Index(agent.got, install))
			},
		},
		{
			name: "when the controller of the config of the CLI does not answer, a host with " +
				"osapi gets no build, before the copy",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {
					agent: true,
					sum:   sha256Hex("an older build") + "  /usr/local/bin/osapi\n",
				},
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(err, "the host 192.0.2.10, linux/amd64: the host has osapi")
				s.ErrorContains(err, "give --allow-unsigned")
				s.NotContains(hosts["192.0.2.10"].got, upload)
				s.Empty(s.api.signs)
			},
		},
		{
			name: "when the controller of the config of the CLI does not answer, a host with " +
				"osapi gets a release whose attestation verifies",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {
					agent:   true,
					sum:     sha256Hex("an older build") + "  /usr/local/bin/osapi\n",
					answers: map[string]sshexec.Result{"uname -sm": arm},
				},
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				agent := hosts["192.0.2.11"]
				s.Equal("arm binary", agent.stdin[upload])
				// The controller signs the release after its install.
				s.Greater(slices.Index(agent.got, copySig),
					slices.Index(agent.got, "sudo -n /usr/local/bin/osapi install --json --agent"))
			},
		},
		{
			name: "when a host has this build, the run that signs copies the signature and not " +
				"the binary, and the host is unchanged",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum, same: true},
				"192.0.2.11": {agent: true, sum: thisSum, same: true},
			},
			edit: stored,
			api: func(a *controllerAPI) {
				storedSpec("192.0.2.10", "192.0.2.10")(a)
				a.configs["192.0.2.11"] = client.AgentConfigResponse{
					Labels: map[string]string{"group": "web"},
				}
			},
			validateFunc: func(out cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Len(s.api.signs, 1)
				for _, addr := range []string{"192.0.2.10", "192.0.2.11"} {
					s.NotContains(hosts[addr].got, upload)
					var got types.BuildSignature
					s.Require().NoError(json.Unmarshal([]byte(hosts[addr].stdin[copySig]), &got))
					s.Equal(sha256Hex("osapi binary"), got.SHA256)
				}
				for _, h := range out.Hosts {
					s.Equal(cluster.HostUnchanged, h.State)
				}
			},
		},
		{
			name: "when nothing changed, a second run copies, installs, restarts, joins and " +
				"writes nothing, and says so for each host",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum, same: true},
				"192.0.2.11": {agent: true, sum: thisSum, same: true},
			},
			api: func(a *controllerAPI) {
				a.configs["192.0.2.11"] = client.AgentConfigResponse{
					Labels: map[string]string{"group": "web"},
				}
			},
			edit: func(d *cluster.Deps) { apply = *d },
			validateFunc: func(out cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(cluster.HostUnchanged, out.Hosts[0].State)
				s.Equal(cluster.HostUnchanged, out.Hosts[1].State)
				for _, h := range hosts {
					s.Empty(h.stdin[upload])
					s.NotContains(strings.Join(h.got, "\n"), "join token create")
					s.NotContains(strings.Join(h.got, "\n"), "restart")
				}
				s.Empty(s.api.puts)
				s.Equal(1, out.Revision)

				again, err := cluster.Apply(s.T().Context(), apply,
					cluster.ApplyInput{File: "/home/alice/cluster.yaml", Interval: "1ms"})
				s.Require().NoError(err)
				s.Equal(1, again.Revision)
				s.Len(s.api.specs, 1)
				s.Equal(cluster.HostUnchanged, again.Hosts[1].State)
				var write sdktrace.ReadOnlySpan
				for _, sp := range s.recorder.Ended() {
					if sp.Name() == "cluster.spec.write" {
						write = sp
					}
				}
				s.Require().NotNil(write)
				s.Contains(write.Attributes(), attribute.Bool("osapi.changed", false))
			},
		},
		{
			name: "when the install of a host with an agent changes it, the host is updated",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum, same: true},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			api: func(a *controllerAPI) {
				a.configs["192.0.2.11"] = client.AgentConfigResponse{
					Labels: map[string]string{"group": "web"},
				}
			},
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(cluster.HostUnchanged, out.Hosts[0].State)
				s.Equal(cluster.HostUpdated, out.Hosts[1].State)
			},
		},
		{
			name: "when only the labels of an agent changed, its host is updated",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum, same: true},
				"192.0.2.11": {agent: true, sum: thisSum, same: true},
			},
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(cluster.HostUnchanged, out.Hosts[0].State)
				s.Equal(cluster.HostUpdated, out.Hosts[1].State)
				s.Contains(s.api.puts, "192.0.2.11")
			},
		},
		{
			name: "when only a drop-in changed, its host is updated",
			file: clusterFile + tlsFiles,
			hosts: map[string]*fakeHost{
				"192.0.2.10": {
					agent: true,
					sum:   thisSum,
					same:  true,
					answers: map[string]sshexec.Result{
						"osapi-controller.service.d": {Stdout: []byte("changed\n")},
					},
				},
				"192.0.2.11": {agent: true, sum: thisSum, same: true},
			},
			validateFunc: func(out cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(cluster.HostUpdated, out.Hosts[0].State)
				s.NotContains(strings.Join(hosts["192.0.2.10"].got, "\n"), "try-restart")
			},
		},
		{
			name: "with --wait, when the agent of each host is Ready, it returns",
			wait: "1m",
			api: func(a *controllerAPI) {
				for _, addr := range []string{"192.0.2.10", "192.0.2.11"} {
					a.agents[addr] = client.AgentInfo{
						Hostname: addr, MachineID: machineID(addr), State: types.AgentReady,
					}
				}
			},
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				for _, h := range out.Hosts {
					s.Empty(h.Error)
				}
				ended := s.recorder.Ended()
				names := make([]string, 0, len(ended))
				for _, sp := range ended {
					names = append(names, sp.Name())
				}
				s.Contains(names, "cluster.wait.ready")
			},
		},
		{
			name: "with --wait, when an agent is not Ready after the timeout, it exits 1 with " +
				"the state of that agent",
			wait: "20ms",
			api: func(a *controllerAPI) {
				a.agents["192.0.2.10"] = client.AgentInfo{
					Hostname: "192.0.2.10", MachineID: machineID("192.0.2.10"),
					State: types.AgentReady,
				}
				a.agents["192.0.2.11"] = client.AgentInfo{
					Hostname: "192.0.2.11", MachineID: machineID("192.0.2.11"),
					State: types.AgentCordoned,
				}
			},
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, command.Fail())
				s.Empty(out.Hosts[0].Error)
				s.Equal("its agent is Cordoned, not Ready", out.Hosts[1].Error)
			},
		},
		{
			name: "with no --wait, an agent that is not Ready does not end the run",
			api: func(a *controllerAPI) {
				a.agents["192.0.2.11"] = client.AgentInfo{
					Hostname: "192.0.2.11", MachineID: machineID("192.0.2.11"),
					State: types.AgentCordoned,
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when the install prints no result that this binary reads, it is the error",
			hosts: map[string]*fakeHost{"192.0.2.10": {answers: map[string]sshexec.Result{
				"osapi install": {Stdout: []byte("installed\n")},
			}}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "on 192.0.2.10, the result of the install")
			},
		},
		{
			name: "when a host with an agent has other labels, apply sets the labels of the file " +
				"in the config of its agent, and keeps its other keys",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			api: func(a *controllerAPI) {
				a.configs["192.0.2.11"] = client.AgentConfigResponse{
					Version: 3, Labels: map[string]string{"group": "db"}, MaxJobs: 4,
					LogLevel: types.LogDebug, FactsInterval: "5m",
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				// The key of the file is not in the write: the controller adds
				// the labels of the spec that the run wrote.
				s.Equal(map[string]client.AgentSetconfigInput{"192.0.2.11": {
					MaxJobs: 4, LogLevel: types.LogDebug, FactsInterval: "5m",
				}}, s.api.puts)
				s.Equal(map[string]string{"group": "web"}, s.api.spec.Hosts[1].Labels)
				var attrs []string
				for _, sp := range s.recorder.Ended() {
					if sp.Name() != "cluster.agent.labels" {
						continue
					}
					for _, a := range sp.Attributes() {
						attrs = append(attrs, string(a.Key)+"="+a.Value.String())
					}
				}
				s.Contains(attrs, "osapi.agent=192.0.2.11")
				s.Contains(attrs, "osapi.changed=true")
				s.Contains(attrs, "osapi.changed=false")
				s.NotContains(strings.Join(attrs, " "), adminToken)
			},
		},
		{
			name: "when the file adds a key, apply writes the config with the key of a person, which stays",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			api: func(a *controllerAPI) {
				ownLabels(a, nil, map[string]string{"team": "a"})
			},
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(map[string]string{"team": "a"}, s.api.puts["192.0.2.11"].Labels)
				s.Equal(cluster.HostUpdated, out.Hosts[1].State)
			},
		},
		{
			name: "when the file changes a key, apply writes the config with the keys of a person",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			api: func(a *controllerAPI) {
				ownLabels(a, map[string]string{"group": "db"},
					map[string]string{"group": "db", "team": "a"})
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(map[string]string{"team": "a"}, s.api.puts["192.0.2.11"].Labels)
			},
		},
		{
			name: "when the earlier spec had a key that the file does not have, apply removes it",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			api: func(a *controllerAPI) {
				ownLabels(a, map[string]string{"group": "web", "rack": "r1"},
					map[string]string{"group": "web", "rack": "r1", "team": "a"})
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(map[string]string{"team": "a"}, s.api.puts["192.0.2.11"].Labels)
			},
		},
		{
			name: "when the host joined with a key that the file no longer has, apply writes the config, " +
				"and the controller removes the key",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			api: func(a *controllerAPI) {
				ownLabels(a, map[string]string{"group": "web", "rack": "r1"},
					map[string]string{"group": "web"})
				info := a.agents["192.0.2.11"]
				// The join token had rack, and the config has the labels of the file.
				info.Labels = map[string]string{"group": "web", "rack": "r1"}
				a.agents["192.0.2.11"] = info
			},
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Contains(s.api.puts, "192.0.2.11")
				s.Empty(s.api.puts["192.0.2.11"].Labels)
				s.Equal(cluster.HostUpdated, out.Hosts[1].State)
			},
		},
		{
			name: "when the host joined with a key of a person, apply keeps it and writes no config",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			api: func(a *controllerAPI) {
				ownLabels(a, map[string]string{"group": "web"}, map[string]string{"group": "web"})
				info := a.agents["192.0.2.11"]
				info.Labels = map[string]string{"group": "web", "env": "prod"}
				a.agents["192.0.2.11"] = info
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Empty(s.api.puts)
			},
		},
		{
			name: "when the file changes a key and the host joined with a key of a person, apply keeps the key",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			api: func(a *controllerAPI) {
				ownLabels(a, map[string]string{"group": "db"}, map[string]string{"group": "db"})
				info := a.agents["192.0.2.11"]
				info.Labels = map[string]string{"group": "db", "env": "prod"}
				a.agents["192.0.2.11"] = info
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(map[string]string{"env": "prod"}, s.api.puts["192.0.2.11"].Labels)
			},
		},
		{
			name: "when the config has the labels of the file and a key of a person, apply writes no config",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			api: func(a *controllerAPI) {
				ownLabels(a, map[string]string{"group": "web"},
					map[string]string{"group": "web", "team": "a"})
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Empty(s.api.puts)
			},
		},
		{
			name: "when the agent of each host has the labels of the file, apply writes no config",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			api: func(a *controllerAPI) {
				a.configs["192.0.2.11"] = client.AgentConfigResponse{
					Labels: map[string]string{"group": "web"},
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Empty(s.api.puts)
			},
		},
		{
			name: "when the URL of the file is http, apply reads the config with no pin",
			file: strings.Replace(
				clusterFile,
				"https://ops.example.com",
				"http://ops.example.com",
				1,
			),
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Contains(s.api.puts, "192.0.2.11")
				for _, cmd := range hosts["192.0.2.10"].got {
					s.NotContains(cmd, "pki cert get")
				}
			},
		},
		{
			name: "when the controller shows another certificate than its host reports, it is the error",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum, answers: map[string]sshexec.Result{
					"pki cert get": {Stdout: []byte(`{"fingerprint":"SHA256:00"}`)},
				}},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(
					err,
					"the certificate of the controller is not the one that its host reports",
				)
				s.Empty(s.api.puts)
			},
		},
		{
			name: "when the certificate of the API is not in the output, it is the error",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum, answers: map[string]sshexec.Result{
					"pki cert get": {Stdout: []byte(`{}`)},
				}},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "on 192.0.2.10, the certificate of the API")
			},
		},
		{
			name: "when the host of the controller cannot report the certificate, it is the error",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {
					agent: true,
					sum:   thisSum,
					fail:  map[string]error{"pki cert get": errBoom},
				},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the name of a host cannot be read, it is the error",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {
					agent: true,
					sum:   thisSum,
					fail:  map[string]error{"hostname": errBoom},
				},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the controller refuses the read of a config, it is the error",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			api: func(a *controllerAPI) { a.status["GET config"] = http.StatusNotFound },
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "read the config of the agent 192.0.2.10")
			},
		},
		{
			name: "when the controller never knows the agent, it is the error",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			api: func(a *controllerAPI) { a.status["GET agent"] = http.StatusNotFound },
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "read the agent 192.0.2.10")
				s.Equal(3, s.api.reads)
			},
		},
		{
			name: "when an agent restarts, it waits until the controller knows the agent",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			api: func(a *controllerAPI) { a.missing = 2 },
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(4, s.api.reads)
			},
		},
		{
			name: "when the controller refuses the write of a config, it is the error",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			api: func(a *controllerAPI) { a.status["PUT config"] = http.StatusForbidden },
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "set the labels of the agent 192.0.2.11")
			},
		},
		{
			name: "when the controller answers 503 while NATS restarts, apply asks again",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {agent: true, sum: thisSum},
			},
			api: func(a *controllerAPI) { a.unavailable = 2 },
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Contains(s.api.puts, "192.0.2.11")
			},
		},
		{
			name: "when two hosts name their agent the same, it is the error and no config is read",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum, answers: map[string]sshexec.Result{
					"hostname": {Stdout: []byte("web-01\n")},
				}},
				"192.0.2.11": {agent: true, sum: thisSum, answers: map[string]sshexec.Result{
					"hostname": {Stdout: []byte("web-01\n")},
				}},
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.EqualError(
					err,
					"the hosts 192.0.2.10 and 192.0.2.11 each name their agent web-01",
				)
				s.Zero(s.api.reads)
			},
		},
		{
			name: "when the agent that a host names does not have the address of the host, it is " +
				"the error and no config is written",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {agent: true, sum: thisSum, answers: map[string]sshexec.Result{
					"hostname": {Stdout: []byte("web-02\n")},
				}},
			},
			api: func(a *controllerAPI) {
				a.agents["web-02"] = client.AgentInfo{
					Hostname: "web-02",
					Interfaces: []client.NetworkInterfaceResponse{
						{Name: "eth0", IPv4: "192.0.2.99"},
					},
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "the agent web-02 does not have the address of the host "+
					"192.0.2.11, which names it")
				s.Empty(s.api.puts)
			},
		},
		{
			name: "when an interface of the agent has the address of its host, apply sets its labels",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"192.0.2.11": {agent: true, sum: thisSum, answers: map[string]sshexec.Result{
					"hostname": {Stdout: []byte("web-02\n")},
				}},
			},
			api: func(a *controllerAPI) {
				a.agents["web-02"] = client.AgentInfo{
					Hostname: "web-02",
					Interfaces: []client.NetworkInterfaceResponse{
						{Name: "lo", IPv4: "127.0.0.1"}, {Name: "eth0", IPv6: "192.0.2.11"},
					},
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Contains(s.api.puts, "web-02")
			},
		},
		{
			name: "when the host is an IPv6 address in another form than its agent has, apply " +
				"sets its labels",
			file: "url: https://ops.example.com\nssh: {user: alice, key: ~/.ssh/id_ed25519}\n" +
				"hosts:\n  - {address: 192.0.2.10, roles: [nats, controller, agent]}\n" +
				"  - {address: '[2001:DB8:0::5]:22', roles: [agent], labels: {group: web}}\n" +
				"  - {address: '2001:DB8::6', roles: [agent], labels: {group: db}}\n" +
				"  - {address: '[2001:DB8::7]', roles: [agent], labels: {group: db}}\n",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"[2001:DB8:0::5]:22": {
					agent: true,
					sum:   thisSum,
					answers: map[string]sshexec.Result{
						"hostname": {Stdout: []byte("web-05\n")},
					},
				},
				"2001:DB8::6": {agent: true, sum: thisSum, answers: map[string]sshexec.Result{
					"hostname": {Stdout: []byte("web-06\n")},
				}},
				"[2001:DB8::7]": {agent: true, sum: thisSum, answers: map[string]sshexec.Result{
					"hostname": {Stdout: []byte("web-07\n")},
				}},
			},
			api: func(a *controllerAPI) {
				a.agents["web-05"] = client.AgentInfo{
					Hostname: "web-05",
					Interfaces: []client.NetworkInterfaceResponse{
						{Name: "eth0", IPv6: "2001:db8::5"},
					},
				}
				a.agents["web-06"] = client.AgentInfo{
					Hostname: "web-06",
					Interfaces: []client.NetworkInterfaceResponse{
						{Name: "eth0", IPv6: "2001:db8::6"},
					},
				}
				a.agents["web-07"] = client.AgentInfo{
					Hostname: "web-07",
					Interfaces: []client.NetworkInterfaceResponse{
						{Name: "eth0", IPv6: "2001:db8::7"},
					},
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Contains(s.api.puts, "web-05")
				s.Contains(s.api.puts, "web-06")
				s.Contains(s.api.puts, "web-07")
			},
		},
		{
			name: "when the host is a name that is the FQDN of its agent, apply sets its labels",
			file: "url: https://ops.example.com\nssh: {user: alice, key: ~/.ssh/id_ed25519}\n" +
				"hosts:\n  - {address: 192.0.2.10, roles: [nats, controller, agent]}\n" +
				"  - {address: 'web-02.example.com:2222', roles: [agent], labels: {group: web}}\n",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"web-02.example.com:2222": {
					agent: true,
					sum:   thisSum,
					answers: map[string]sshexec.Result{
						"hostname": {Stdout: []byte("web-02\n")},
					},
				},
			},
			api: func(a *controllerAPI) {
				a.agents["web-02"] = client.AgentInfo{
					Hostname: "web-02",
					FQDN:     "web-02.example.com",
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Contains(s.api.puts, "web-02")
			},
		},
		{
			name: "when the host is a name that resolves to an address of its agent, apply sets its labels",
			file: "url: https://ops.example.com\nssh: {user: alice, key: ~/.ssh/id_ed25519}\n" +
				"hosts:\n  - {address: 192.0.2.10, roles: [nats, controller, agent]}\n" +
				"  - {address: node-7.example.com, roles: [agent], labels: {group: web}}\n",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"node-7.example.com": {
					agent: true,
					sum:   thisSum,
					answers: map[string]sshexec.Result{
						"hostname": {Stdout: []byte("web-02\n")},
					},
				},
			},
			api: func(a *controllerAPI) {
				a.agents["web-02"] = client.AgentInfo{
					Hostname: "web-02",
					Interfaces: []client.NetworkInterfaceResponse{
						{Name: "eth0", IPv4: "192.0.2.12"},
					},
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Contains(s.api.puts, "web-02")
			},
		},
		{
			name: "when the name of a host does not resolve, it is the error",
			file: "url: https://ops.example.com\nssh: {user: alice, key: ~/.ssh/id_ed25519}\n" +
				"hosts:\n  - {address: 192.0.2.10, roles: [nats, controller, agent]}\n" +
				"  - {address: nowhere.example.com, roles: [agent], labels: {group: web}}\n",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {agent: true, sum: thisSum},
				"nowhere.example.com": {
					agent: true,
					sum:   thisSum,
					answers: map[string]sshexec.Result{
						"hostname": {Stdout: []byte("web-02\n")},
					},
				},
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "resolve the host nowhere.example.com")
				s.Empty(s.api.puts)
			},
		},
		{
			// Two builds of one commit with changes have the same version.
			name: "when the binary of a host has another SHA-256, it gets the copy, also of the same version",
			// A run with no controller copies a build to a host that has osapi
			// only with --allow-unsigned.
			unsigned: true,
			hosts: map[string]*fakeHost{
				"192.0.2.10": {
					sum: sha256Hex("an older build of v1.0.0") + "  /usr/local/bin/osapi\n",
				},
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal("osapi binary", hosts["192.0.2.10"].stdin[upload])
			},
		},
		{
			name: "when the SHA-256 of the binary of a host cannot be read, it is the error",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {fail: map[string]error{"sha256sum": errBoom}},
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the binary of a host has the SHA-256 of this build, it gets no copy",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {sum: thisSum},
				"192.0.2.11": {sum: thisSum},
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				for _, h := range hosts {
					s.Empty(h.stdin[`sudo -n sh -c`])
					for _, cmd := range h.got {
						s.NotContains(cmd, "osapi.new")
					}
				}
			},
		},
		{
			name: "when the user needs a password for sudo, it is the error",
			hosts: map[string]*fakeHost{"192.0.2.10": {answers: map[string]sshexec.Result{
				"sudo -n true": {Code: 1, Stderr: []byte("sudo: a password is required")},
			}}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(
					err,
					"on 192.0.2.10, sudo -n true exited 1: sudo: a password is required",
				)
				s.ErrorContains(err, "needs sudo with no password")
			},
		},
		{
			name: "when a host and the object store have the SHA-256 of the release binary, the run does not download it",
			hosts: map[string]*fakeHost{"192.0.2.11": {
				answers: map[string]sshexec.Result{"uname -sm": arm},
				sum:     sha256Hex("arm binary") + "  /usr/local/bin/osapi\n",
			}},
			edit: record,
			api:  func(a *controllerAPI) { a.files["osapi-v1.0.0-linux-arm64"] = "arm binary" },
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal([]string{
					releaseURL + "checksums.txt", releaseURL + "attestations.jsonl",
				}, gets)
				s.Empty(hosts["192.0.2.11"].stdin[upload])
			},
		},
		{
			name: "when the run downloads, each download has a span with its URL and its size",
			hosts: map[string]*fakeHost{
				"192.0.2.11": {answers: map[string]sshexec.Result{"uname -sm": arm}},
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				var downloads [][]attribute.KeyValue
				for _, sp := range s.recorder.Ended() {
					if sp.Name() == "cluster.download" {
						downloads = append(downloads, sp.Attributes())
					}
				}
				bin := releaseURL + "osapi_1.0.0_linux_arm64"
				s.Equal([][]attribute.KeyValue{
					{
						attribute.String("osapi.url", releaseURL+"checksums.txt"),
						attribute.Int("osapi.size", len(sums)),
					},
					{
						attribute.String("osapi.url", releaseURL+"attestations.jsonl"),
						attribute.Int("osapi.size", len(s.attestations)),
					},
					{
						attribute.String("osapi.url", bin),
						attribute.Int("osapi.size", len("arm binary")),
					},
				}, downloads)
			},
		},
		{
			name: "when two hosts of one platform need the release binary, the run downloads it once",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {answers: map[string]sshexec.Result{"uname -sm": arm}},
				"192.0.2.11": {answers: map[string]sshexec.Result{"uname -sm": arm}},
			},
			edit: record,
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal([]string{
					releaseURL + "checksums.txt",
					releaseURL + "attestations.jsonl",
					releaseURL + "osapi_1.0.0_linux_arm64",
				}, gets)
				s.Equal("arm binary", hosts["192.0.2.10"].stdin[upload])
				s.Equal("arm binary", hosts["192.0.2.11"].stdin[upload])
			},
		},
		{
			name: "when a host has another CPU, it gets the binary of the release of this build",
			hosts: map[string]*fakeHost{"192.0.2.11": {answers: map[string]sshexec.Result{
				"uname -sm": {Stdout: []byte("Linux aarch64\n")},
			}}},
			validateFunc: func(out cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal("arm binary", hosts["192.0.2.11"].stdin[upload])
				s.Equal("osapi binary", hosts["192.0.2.10"].stdin[upload])
				s.Equal([]cluster.BinaryResult{
					{Platform: "linux/amd64", Source: "/usr/local/bin/osapi", Key: 3},
					{Platform: "linux/arm64", Source: "release v1.0.0", Verified: true, Key: 3},
				}, out.Binaries)
				// The binary of the release is signed with its release, after its
				// attestation passed.
				s.Equal(client.BuildSignInput{SHA256: sha256Hex("arm binary"), Release: "v1.0.0"},
					s.api.signs[1])
			},
		},
		{
			name: "when the file has a binary of the platform, the host gets it, with no check of a release",
			file: clusterFile + "binaries: {linux/arm64: ~/osapi-arm64}\n",
			hosts: map[string]*fakeHost{"192.0.2.11": {answers: map[string]sshexec.Result{
				"uname -sm": {Stdout: []byte("Linux aarch64\n")},
			}}},
			edit: record,
			validateFunc: func(out cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal("my arm build", hosts["192.0.2.11"].stdin[upload])
				s.Empty(gets)
				s.Equal([]cluster.BinaryResult{
					{Platform: "linux/amd64", Source: "/usr/local/bin/osapi", Key: 3},
					{Platform: "linux/arm64", Source: "/home/alice/osapi-arm64", Key: 3},
				}, out.Binaries)
				// Each binary is signed one time, after its upload: a build of
				// osapi xbuild with the module of each extension.
				s.Equal([]client.BuildSignInput{
					{SHA256: sha256Hex("osapi binary"), Extensions: []types.BuildModule{}},
					{SHA256: sha256Hex("my arm build"), Extensions: []types.BuildModule{{
						Module: "github.com/acme/osapi-backup", ModuleVersion: "v0.4.0",
						Sum: "h1:backup=",
					}}, Parts: []types.ExtensionPart{backupPart}},
				}, s.api.signs)
			},
		},
		{
			name:  "when the run verifies a release, each check has a span, and the trusted root one",
			hosts: armHost(),
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				got := map[string][][]attribute.KeyValue{}
				for _, sp := range s.recorder.Ended() {
					got[sp.Name()] = append(got[sp.Name()], sp.Attributes())
				}
				tag := attribute.String("osapi.release", "v1.0.0")
				s.Equal([][]attribute.KeyValue{
					{attribute.String("osapi.file", "checksums.txt"), tag},
					{attribute.String("osapi.file", "osapi_1.0.0_linux_arm64"), tag},
				}, got["cluster.verify"])
				s.Equal([][]attribute.KeyValue{
					{attribute.String("osapi.url", "https://tuf-repo-cdn.sigstore.dev")},
				}, got["cluster.trusted_root"])
			},
		},
		{
			name:  "when another workflow of osapi signed the release, it is refused, and its span has the error",
			hosts: armHost(),
			edit: attested(attestation{
				name:   "https://github.com/osapi-io/osapi/.github/workflows/go.yml@refs/tags/v1.0.0",
				issuer: actionsIssuer,
				files:  []string{sums},
			}),
			validateFunc: func(out cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				refused("checksums.txt of the release v1.0.0 has no attestation that passes",
					"workflows/go.yml")(out, hosts, err)
				var events []string
				for _, sp := range s.recorder.Ended() {
					if sp.Name() == "cluster.verify" {
						events = append(events, sp.Status().Description)
					}
				}
				s.Require().Len(events, 1)
				s.Contains(events[0], "workflows/go.yml")
			},
		},
		{
			name:  "when the attestation is of another tag, it is refused",
			hosts: armHost(),
			edit: attested(attestation{
				name:   strings.Replace(releaseWorkflow, "v1.0.0", "v0.9.0", 1),
				issuer: actionsIssuer, files: []string{sums},
			}),
			validateFunc: refused("checksums.txt of the release v1.0.0", "refs/tags/v0.9.0"),
		},
		{
			name:  "when the attestation is of another repository, it is refused",
			hosts: armHost(),
			edit: attested(attestation{
				name:   strings.Replace(releaseWorkflow, "osapi-io/", "example/", 1),
				issuer: actionsIssuer, files: []string{sums},
			}),
			validateFunc: refused(
				"checksums.txt of the release v1.0.0",
				"github.com/example/osapi",
			),
		},
		{
			name:  "when the attestation is of another issuer, it is refused",
			hosts: armHost(),
			edit: attested(attestation{
				name: releaseWorkflow, issuer: "https://issuer.example.com", files: []string{sums},
			}),
			validateFunc: refused("checksums.txt of the release v1.0.0", "issuer.example.com"),
		},
		{
			name:  "when the attestation is of another file, it is refused",
			hosts: armHost(),
			edit: attested(attestation{
				name: releaseWorkflow, issuer: actionsIssuer, files: []string{"another file"},
			}),
			validateFunc: refused("checksums.txt of the release v1.0.0", "digest"),
		},
		{
			name:  "when the transparency log does not have the attestation, it is refused",
			hosts: armHost(),
			edit: attested(attestation{
				name: releaseWorkflow, issuer: actionsIssuer, files: []string{sums}, noLog: true,
			}),
			validateFunc: refused("checksums.txt of the release v1.0.0", "log entries"),
		},
		{
			name:  "when the certificate log does not have the certificate, it is refused",
			hosts: armHost(),
			edit: attested(attestation{
				name:      releaseWorkflow,
				issuer:    actionsIssuer,
				files:     []string{sums},
				noCertLog: true,
			}),
			validateFunc: refused(
				"checksums.txt of the release v1.0.0",
				"signed certificate timestamp",
			),
		},
		{
			name:  "when only checksums.txt has an attestation, the binary is refused",
			hosts: armHost(),
			edit: attested(attestation{
				name: releaseWorkflow, issuer: actionsIssuer, files: []string{sums},
			}),
			validateFunc: refused(
				"osapi_1.0.0_linux_arm64 of the release v1.0.0 has no attestation that passes"),
		},
		{
			// The attestation of the binary passes: it is of this release.
			name:  "when the binary is the one of another CPU, it is refused",
			hosts: armHost(),
			edit: func(d *cluster.Deps) {
				serve(d, releaseURL+"osapi_1.0.0_linux_arm64", "amd binary")
			},
			validateFunc: refused(
				"osapi_1.0.0_linux_arm64 does not have the SHA-256 of checksums.txt",
			),
		},
		{
			name:  "when the release has an empty list of attestations, it is refused",
			hosts: armHost(),
			edit:  attested(),
			validateFunc: refused(
				"checksums.txt of the release v1.0.0",
				"attestations.jsonl has no line",
			),
		},
		{
			name:  "when the release has no list of attestations, it is refused",
			hosts: armHost(),
			edit: func(d *cluster.Deps) {
				get := d.Get
				d.Get = func(ctx context.Context, url string) ([]byte, error) {
					if strings.HasSuffix(url, ".jsonl") {
						return nil, errBoom
					}

					return get(ctx, url)
				}
			},
			validateFunc: refused("download attestations.jsonl of the release v1.0.0: boom"),
		},
		{
			name:  "when a line is not an attestation, it is refused",
			hosts: armHost(),
			edit: func(d *cluster.Deps) {
				serve(d, releaseURL+"attestations.jsonl", "not json\n")
			},
			validateFunc: refused("checksums.txt of the release v1.0.0", "syntax error"),
		},
		{
			name:  "when the trusted root does not read, the release is refused",
			hosts: armHost(),
			edit: func(d *cluster.Deps) {
				d.TrustedRoot = func(context.Context, string) (root.TrustedMaterial, error) {
					return nil, errBoom
				}
			},
			validateFunc: refused("read the trusted root of Sigstore: boom"),
		},
		{
			name: "when the binary of the file cannot be read, it is the error",
			file: clusterFile + "binaries: {linux/arm64: /no/such/osapi}\n",
			hosts: map[string]*fakeHost{"192.0.2.11": {answers: map[string]sshexec.Result{
				"uname -sm": {Stdout: []byte("Linux aarch64\n")},
			}}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(
					err,
					"the host 192.0.2.11, linux/arm64: read the binary of binaries",
				)
			},
		},
		{
			name: "when this binary has extensions, a host of another CPU with no binary is refused",
			edit: func(d *cluster.Deps) {
				record(d)
				d.Extensions = func() []string { return []string{"acme.raid", "acme.ups"} }
			},
			hosts: map[string]*fakeHost{"192.0.2.11": {answers: map[string]sshexec.Result{
				"uname -sm": {Stdout: []byte("Linux aarch64\n")},
			}}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "this binary has the extensions acme.raid, acme.ups, which "+
					"a release does not have: give the binary of linux/arm64 that osapi xbuild "+
					"built in binaries of the cluster file")
				s.Empty(gets)
			},
		},
		{
			name: "when the release has no binary of the platform, it is the error",
			hosts: map[string]*fakeHost{"192.0.2.10": {answers: map[string]sshexec.Result{
				"uname -sm": {Stdout: []byte("Linux riscv64\n")},
			}}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "the release v1.0.0 has no osapi_1.0.0_linux_riscv64: "+
					"give the binary of linux/riscv64 in binaries")
			},
		},
		{
			name: "when the binary of the release does not have its checksum, it is the error",
			hosts: map[string]*fakeHost{"192.0.2.10": {answers: map[string]sshexec.Result{
				"uname -sm": {Stdout: []byte("Linux s390x\n")},
			}}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(
					err,
					"osapi_1.0.0_linux_s390x does not have the SHA-256 of checksums.txt",
				)
			},
		},
		{
			name: "when the release has no checksums, it is the error",
			edit: func(d *cluster.Deps) { d.Version = "v9.9.9" },
			hosts: map[string]*fakeHost{"192.0.2.10": {answers: map[string]sshexec.Result{
				"uname -sm": {Stdout: []byte("Linux aarch64\n")},
			}}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(
					err,
					"download checksums.txt of the release v9.9.9: 404 Not Found: "+
						"give the binary of linux/arm64 in binaries",
				)
			},
		},
		{
			name: "when the binary of the release does not download, it is the error",
			edit: func(d *cluster.Deps) {
				get := d.Get
				d.Get = func(ctx context.Context, url string) ([]byte, error) {
					if strings.HasSuffix(url, "_linux_arm64") {
						return nil, errBoom
					}

					return get(ctx, url)
				}
			},
			hosts: map[string]*fakeHost{"192.0.2.10": {answers: map[string]sshexec.Result{
				"uname -sm": {Stdout: []byte("Linux aarch64\n")},
			}}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the controller accepts the token of the config of the CLI, the run makes none",
			edit: func(d *cluster.Deps) {
				saved("https://ops.example.com", life, admin)(d)
				apply = *d
			},
			validateFunc: func(out cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(s.saved, out.Token)
				for _, h := range hosts {
					s.NotContains(strings.Join(h.got, "\n"), "token generate")
					s.NotContains(strings.Join(h.got, "\n"), s.saved)
				}
				data, err := apply.FS.ReadFile(cliConfig)
				s.Require().NoError(err)
				s.Contains(string(data), s.saved)
				for _, sp := range s.recorder.Ended() {
					for _, a := range sp.Attributes() {
						s.NotContains(a.Value.String(), s.saved)
					}
				}
			},
		},
		{
			name: "when the controller refuses the token of the config of the CLI, the run makes one",
			edit: func(d *cluster.Deps) {
				saved("https://ops.example.com", life, admin)(d)
				s.api.refused = s.saved
			},
			validateFunc: made,
		},
		{
			name:         "when the config of the CLI is for another URL, the run makes a token",
			edit:         saved("https://other.example.com", life, admin),
			validateFunc: made,
		},
		{
			name:         "when the token of the config of the CLI ends soon, the run makes one",
			edit:         saved("https://ops.example.com", 29*24*time.Hour, admin),
			validateFunc: made,
		},
		{
			name: "when the token of the config of the CLI is not for an admin, the run makes one",
			edit: saved("https://ops.example.com", life,
				authtoken.CustomClaims{Roles: []types.Role{types.RoleRead}}),
			validateFunc: made,
		},
		{
			name: "when the token of the config of the CLI has some permissions, the run makes one",
			edit: saved("https://ops.example.com", life, authtoken.CustomClaims{
				Roles: admin.Roles, Permissions: []string{"cluster:read"},
			}),
			validateFunc: made,
		},
		{
			name: "when the token of the config of the CLI is for some hosts, the run makes one",
			edit: saved("https://ops.example.com", life, authtoken.CustomClaims{
				Roles: admin.Roles, Targets: []string{"group:web"},
			}),
			validateFunc: made,
		},
		{
			name: "when the controller does not answer the check of a token, it is the error",
			edit: saved("https://ops.example.com", life, admin),
			api: func(a *controllerAPI) {
				a.status["GET cluster"] = http.StatusServiceUnavailable
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(err, "read the Cluster spec")
				s.NotContains(strings.Join(hosts["192.0.2.10"].got, "\n"), "token generate")
			},
		},
		{
			name: "when the certificate for the check of a token does not read, it is the error",
			edit: saved("https://ops.example.com", life, admin),
			hosts: map[string]*fakeHost{
				"192.0.2.10": {answers: map[string]sshexec.Result{
					"pki cert get": {Stdout: []byte("not json")},
				}},
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "the certificate of the API")
			},
		},
		{
			name: "when the admin token is not in the output, it is the error",
			hosts: map[string]*fakeHost{"192.0.2.10": {answers: map[string]sshexec.Result{
				"token generate": {Stdout: []byte("not json")},
			}}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "on 192.0.2.10, the admin token: the output of osapi is not")
			},
		},
		{
			name: "when the join token is not in the output, it is the error",
			hosts: map[string]*fakeHost{"192.0.2.10": {answers: map[string]sshexec.Result{
				"join token create": {Stdout: []byte(`{}`)},
			}}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "on 192.0.2.10, the join token: the output of osapi is not")
			},
		},
		{
			name: "when the install fails on the host, it is the error with its standard error",
			hosts: map[string]*fakeHost{"192.0.2.11": {answers: map[string]sshexec.Result{
				"install --json --agent": {Code: 1, Stderr: []byte("the agent has no config\n")},
			}}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "exited 1: the agent has no config")
			},
		},
		{
			name: "when a token command fails, it is the error",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {fail: map[string]error{"token generate": errBoom}},
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when a join token command fails, it is the error",
			hosts: map[string]*fakeHost{
				"192.0.2.10": {fail: map[string]error{"join token": errBoom}},
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name:  "when the check of the config of the agent fails, it is the error",
			hosts: map[string]*fakeHost{"192.0.2.10": {fail: map[string]error{"test -e": errBoom}}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name:  "when uname fails, it is the error",
			hosts: map[string]*fakeHost{"192.0.2.10": {fail: map[string]error{"uname": errBoom}}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when this binary cannot be found, it is the error",
			edit: func(d *cluster.Deps) {
				d.Binary = func() (string, error) { return "", errBoom }
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when this binary cannot be read, it is the error",
			edit: func(d *cluster.Deps) {
				d.Binary = func() (string, error) { return "/no/such/osapi", nil }
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "read this binary")
			},
		},
		{
			name: "when a host does not connect, it is the error",
			edit: func(d *cluster.Deps) {
				d.Dial = func(
					context.Context, string, string, []byte, agent.Agent, ...sshexec.Hop,
				) (cluster.Shell, error) {
					return nil, errBoom
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the file has a jump host, each host is reached through it, with its user and its key",
			file: strings.Replace(
				clusterFile,
				"key: ~/.ssh/id_ed25519}",
				"key: ~/.ssh/id_ed25519, jump: {address: hub.example.com, user: ops, key: ~/.ssh/hub}}",
				1,
			),
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				for _, h := range hosts {
					s.Equal(
						[]sshexec.Hop{
							{Address: "hub.example.com", User: "ops", Key: []byte("hub key")},
						},
						h.via,
					)
				}
			},
		},
		{
			name: "when the file names no key, the connection to each host has none, for the SSH agent",
			file: strings.Replace(clusterFile, "ssh: {user: alice, key: ~/.ssh/id_ed25519}",
				"ssh: {user: alice}", 1),
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				for _, h := range hosts {
					s.Empty(h.key)
				}
			},
		},
		{
			name: "when the SSH agent is there, each connection has it, and its span says so with no key",
			file: strings.Replace(clusterFile, "key: ~/.ssh/id_ed25519}",
				"key: ~/.ssh/id_ed25519, jump: {address: hub.example.com}}", 1),
			edit: func(d *cluster.Deps) {
				d.Agent = func() (agent.Agent, func() error) {
					return agent.NewKeyring(), func() error { return nil }
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.NotNil(hosts["192.0.2.11"].sshAgent)
				var dials []string
				for _, sp := range s.recorder.Ended() {
					if sp.Name() != "cluster.dial" {
						continue
					}
					var attrs []string
					for _, a := range sp.Attributes() {
						attrs = append(attrs, string(a.Key)+"="+a.Value.String())
					}
					dials = append(dials, strings.Join(attrs, " "))
				}
				s.Equal([]string{
					"osapi.host=192.0.2.10 osapi.jump_hosts=[\"hub.example.com\"] osapi.ssh_agent=true",
					"osapi.host=192.0.2.11 osapi.jump_hosts=[\"hub.example.com\"] osapi.ssh_agent=true",
				}, dials)
			},
		},
		{
			name: "when the SSH agent gives no keys, the span of each connection says why",
			edit: func(d *cluster.Deps) {
				d.Agent = func() (agent.Agent, func() error) {
					ring := agent.NewKeyring()
					s.Require().NoError(ring.Lock([]byte("secret")))

					return ring, func() error { return nil }
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				var dials int
				for _, sp := range s.recorder.Ended() {
					if sp.Name() == "cluster.dial" {
						dials++
						s.Contains(sp.Attributes(), attribute.Bool("osapi.ssh_agent", false))
						s.Contains(sp.Attributes(),
							attribute.String("osapi.ssh_agent_error", "agent: locked"))
					}
				}
				s.Equal(2, dials)
			},
		},
		{
			name: "when the SSH agent is there, the connection to each host closes it",
			edit: func(d *cluster.Deps) {
				d.Agent = func() (agent.Agent, func() error) {
					opened++

					return agent.NewKeyring(), func() error {
						closed++

						return nil
					}
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(2, opened)
				s.Equal(opened, closed)
			},
		},
		{
			name: "when no SSH agent is there, the span of each connection says so",
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Nil(hosts["192.0.2.11"].sshAgent)
				for _, sp := range s.recorder.Ended() {
					if sp.Name() == "cluster.dial" {
						s.Contains(sp.Attributes(), attribute.Bool("osapi.ssh_agent", false))
					}
				}
			},
		},
		{
			name: "when the jump host has no user and no key, they are those of ssh",
			file: strings.Replace(clusterFile, "key: ~/.ssh/id_ed25519}",
				"key: ~/.ssh/id_ed25519, jump: {address: hub.example.com}}", 1),
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(
					[]sshexec.Hop{{Address: "hub.example.com", User: "alice", Key: []byte("key")}},
					hosts["192.0.2.11"].via,
				)
			},
		},
		{
			name: "when NATS and the controller are on two hosts, it installs NATS, then the " +
				"controller with the files of NATS, then each agent, and NATS trusts the controller",
			file:  splitFile + "tracing: {otlp_endpoint: \"hub.example.com:4317\"}\n",
			hosts: splitHosts(nil),
			edit: func(d *cluster.Deps) {
				apply = *d
				logs.Reset()
				slog.SetDefault(slog.New(slog.NewTextHandler(&logs,
					&slog.HandlerOptions{Level: slog.LevelDebug})))
			},
			validateFunc: func(out cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				addresses := make([]string, 0, len(out.Hosts))
				for _, h := range out.Hosts {
					addresses = append(addresses, h.Address)
				}
				s.Equal([]string{"192.0.2.11", "192.0.2.10", "192.0.2.12"}, addresses)
				var installs []string
				for _, sp := range s.recorder.Ended() {
					for _, a := range sp.Attributes() {
						if cmd := a.Value.String(); strings.Contains(cmd, "osapi install") ||
							cmd == strings.ReplaceAll(copyKey, "'", "") {
							installs = append(installs, cmd)
						}
					}
				}
				const tracing = " --tracing hub.example.com:4317"
				const agent = "sudo -n /usr/local/bin/osapi install --json --agent --join -"
				s.Equal([]string{
					installNATS + tracing,
					installController + tracing,
					strings.ReplaceAll(copyKey, "'", ""),
					agent + tracing,
					agent + tracing,
				}, installs)
				want := map[string]string{"nats.crt": "nats.crt\n"}
				for _, name := range install.Credentials() {
					want[name] = natsSecret + " " + name
				}
				var got map[string]string
				s.Require().NoError(json.Unmarshal(
					[]byte(hosts["192.0.2.11"].stdin[installController+tracing]), &got))
				s.Equal(want, got)
				s.Equal("controller.pub\n", hosts["192.0.2.10"].stdin[copyKey])
				s.Equal([]string{"nats", "agent"}, []string{
					string(s.api.spec.Hosts[1].Roles[0]), string(s.api.spec.Hosts[1].Roles[1]),
				})

				// A file of NATS is only in the standard input of the install: in no
				// span, no log, no command and no file of this computer.
				var all []string
				for _, h := range hosts {
					all = append(all, h.got...)
				}
				s.NotContains(strings.Join(all, "\n"), natsSecret)
				s.NotContains(logs.String(), natsSecret)
				s.Empty(audittest.Leaks(natsSecret, nil, s.recorder.Ended()))
				s.NoError(
					apply.FS.WalkDir("/home", func(path string, e os.DirEntry, err error) error {
						if err != nil || e.IsDir() {
							return err
						}
						data, err := apply.FS.ReadFile(path)
						s.NotContains(string(data), natsSecret)

						return err
					}),
				)
			},
		},
		{
			name: "when the hosts of the two roles have the agent and NATS has the key of the " +
				"controller, a second run does the same installs with no join token and no copy",
			file: splitFile,
			hosts: func() map[string]*fakeHost {
				hosts := splitHosts(map[string]string{natsTrusts: "controller.pub\n"})
				for _, h := range hosts {
					h.agent, h.sum = true, thisSum
				}

				return hosts
			}(),
			edit: stored, api: storedSpec("192.0.2.10", "192.0.2.11"),
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				const agent = "sudo -n /usr/local/bin/osapi install --json --agent"
				s.Contains(hosts["192.0.2.10"].got, installNATS)
				s.Contains(hosts["192.0.2.10"].got, agent)
				s.Contains(hosts["192.0.2.11"].got, installController)
				s.Contains(hosts["192.0.2.12"].got, agent)
				s.NotContains(hosts["192.0.2.10"].got, copyKey)
				for _, h := range hosts {
					s.NotContains(strings.Join(h.got, "\n"), "join token create")
				}
			},
		},
		{
			name:     "when NATS is on a host of its own, its install allows a development build too",
			file:     splitFile,
			unsigned: true,
			hosts: func() map[string]*fakeHost {
				hosts := splitHosts(map[string]string{natsTrusts: "controller.pub\n"})
				for _, h := range hosts {
					h.agent, h.sum = true, thisSum
				}

				return hosts
			}(),
			edit: stored,
			api:  storedSpec("192.0.2.10", "192.0.2.11"),
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Contains(hosts["192.0.2.10"].got, installNATS+" --allow-unsigned")
			},
		},
		{
			name: "when only the install of NATS on a host of its own changed it, that host is updated",
			file: splitFile,
			hosts: func() map[string]*fakeHost {
				hosts := splitHosts(map[string]string{natsTrusts: "controller.pub\n"})
				for _, h := range hosts {
					h.agent, h.sum, h.same = true, thisSum, true
				}
				hosts["192.0.2.10"].answers = map[string]sshexec.Result{
					"--nats --nats-url": {Stdout: []byte(`{"changed":true}`)},
				}

				return hosts
			}(),
			edit: stored,
			api:  storedSpec("192.0.2.10", "192.0.2.11"),
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				states := map[string]cluster.HostState{}
				for _, h := range out.Hosts {
					states[h.Address] = h.State
				}
				s.Equal(cluster.HostUpdated, states["192.0.2.10"])
				s.Equal(cluster.HostUnchanged, states["192.0.2.12"])
			},
		},
		{
			name: "when a run stopped after the install of NATS, the next run continues",
			file: splitFile,
			hosts: func() map[string]*fakeHost {
				hosts := splitHosts(nil)
				made := hosts["192.0.2.11"].files
				hosts["192.0.2.11"].files = nil
				// The controller makes its key at its first start.
				hosts["192.0.2.11"].on = func(cmd string) {
					if strings.Contains(cmd, "osapi install") {
						hosts["192.0.2.11"].files = made
					}
				}

				return hosts
			}(),
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Contains(hosts["192.0.2.10"].got, installNATS)
				s.Contains(hosts["192.0.2.11"].got, installController)
				s.Equal("controller.pub\n", hosts["192.0.2.10"].stdin[copyKey])
			},
		},
		{
			name: "when NATS trusts an older key of the controller, such as after a run that " +
				"stopped after the install of the controller, it gets the key",
			file:  splitFile,
			hosts: splitHosts(map[string]string{natsTrusts: "older\n"}),
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal("controller.pub\n", hosts["192.0.2.10"].stdin[copyKey])
			},
		},
		{
			name: "when the certificate of NATS rotates, the controller gets the two",
			file: splitFile, hosts: splitHosts(map[string]string{natsNext: "nats.next.crt\n"}),
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Contains(hosts["192.0.2.11"].stdin[installController],
					`"nats.crt":"nats.crt\nnats.next.crt\n"`)
			},
		},
		{
			name: "when NATS has a certificate of the operator, the controller gets none",
			file: splitFile, hosts: splitHosts(map[string]string{natsCert: ""}),
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Contains(hosts["192.0.2.11"].stdin[installController], "controller.creds")
				s.NotContains(hosts["192.0.2.11"].stdin[installController], "nats.crt")
			},
		},
		{
			name: "when NATS on its own host gets a new build, the controller takes its files " +
				"after its install, which starts NATS on the build that signs them",
			file: splitFile, hosts: splitHosts(nil),
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				got := hosts["192.0.2.10"].got
				s.Less(slices.Index(got, installNATS), slices.Index(got,
					"sudo -n -u osapi-nats head -c 1048576 "+natsAuth+"/controller.creds"))
				s.NotContains(strings.Join(got, "\n"), "operator update")
			},
		},
		{
			name:  "when NATS has no nats-auth, it stops before the install of the controller",
			file:  splitFile,
			hosts: splitHosts(map[string]string{natsAuth + "/controller.creds": ""}),
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(err, "on 192.0.2.10: NATS has no nats-auth")
				s.NotContains(hosts["192.0.2.11"].got, installController)
			},
		},
		{
			name:  "when a credential of NATS cannot be read, it is the error",
			file:  splitFile,
			hosts: splitHosts(map[string]string{natsAuth + "/account.jwt": ""}),
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(err, "account.jwt exited 1: no such file")
				s.NotContains(hosts["192.0.2.11"].got, installController)
			},
		},
		{
			name: "when the check of the keys fails, it is the error",
			file: splitFile, hosts: splitFails("192.0.2.10", probe),
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the copy of osapi to the host of NATS fails, it is the error",
			file: splitFile, hosts: splitFails("192.0.2.10", "uname"),
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the install of NATS fails, it is the error",
			file: splitFile, hosts: splitFails("192.0.2.10", installNATS),
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the look for the credentials of NATS fails, it is the error",
			file: splitFile, hosts: splitFails("192.0.2.10", "sh "+natsAuth+"/controller.creds"),
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the read of the certificate of NATS fails, it is the error",
			file: splitFile, hosts: splitFails("192.0.2.10", "1048576 "+natsCert),
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the read of the key that NATS trusts fails, it is the error",
			file: splitFile, hosts: splitFails("192.0.2.10", "1048576 "+natsTrusts),
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the copy of the key of the controller fails, it is the error",
			file: splitFile, hosts: splitFails("192.0.2.10", `mv -f "$1.new"`),
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the install of the controller fails, it is the error",
			file: splitFile, hosts: splitFails("192.0.2.11", installController),
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the read of the key of the controller fails, it is the error",
			file: splitFile, hosts: splitFails("192.0.2.11", "1048576 "+controllerPub),
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the stored spec has the controller on another host, such as with the two roles " +
				"swapped, it is refused before a connection",
			file: splitFile,
			edit: stored,
			api:  storedSpec("192.0.2.11", "192.0.2.10"),
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(
					err,
					cliConfig+": the host 192.0.2.10 has the role controller, and "+
						"the file gives it to 192.0.2.11",
				)
				s.ErrorContains(
					err,
					"run osapi cluster reset --yes with the old file, then osapi cluster apply",
				)
				s.ErrorContains(err, "osapi client cluster update")
				s.Empty(hosts["192.0.2.10"].got)
				s.Empty(hosts["192.0.2.11"].got)
			},
		},
		{
			name: "when the stored spec has NATS at another address, it is refused before a connection",
			file: splitFile,
			edit: stored,
			api:  storedSpec("192.0.2.13", "192.0.2.11"),
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(
					err,
					"the host 192.0.2.13 has the role nats, and the file gives it to "+
						"192.0.2.10",
				)
				s.NotContains(err.Error(), "osapi client cluster update")
				s.Empty(hosts["192.0.2.10"].got)
			},
		},
		{
			name: "when an agent of the file has the keys of NATS, it is refused before a change",
			file: splitFile,
			hosts: map[string]*fakeHost{
				"192.0.2.12": {files: map[string]string{natsAuth + "/operator.nk": "k"}},
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(
					err,
					"the host 192.0.2.12 has the role nats, and the file gives it to "+
						"192.0.2.10",
				)
				s.Empty(changes(hosts))
			},
		},
		{
			name: "when the host of NATS has the key of the controller, it is refused before a change",
			file: splitFile,
			hosts: map[string]*fakeHost{
				"192.0.2.10": {files: map[string]string{
					natsAuth + "/operator.nk": "k", controllerKey: "k",
				}},
				"192.0.2.12": {},
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(
					err,
					"the host 192.0.2.10 has the role controller, and the file gives "+
						"it to 192.0.2.11",
				)
				s.Empty(changes(hosts))
			},
		},
		{
			name: "when only the controller has its key, it is refused before a change",
			file: splitFile,
			hosts: map[string]*fakeHost{
				"192.0.2.11": {files: map[string]string{controllerKey: "k"}},
				"192.0.2.12": {},
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(
					err,
					"the host 192.0.2.11 has the role controller, and its NATS is not "+
						"on 192.0.2.10",
				)
				s.Empty(changes(hosts))
			},
		},
		{
			name: "when NATS trusts a controller and the host of the controller has no key, it is " +
				"refused before a change",
			file: splitFile,
			hosts: map[string]*fakeHost{
				"192.0.2.10": {files: map[string]string{
					natsAuth + "/operator.nk": "k", natsTrusts: "k",
				}},
				"192.0.2.12": {},
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(
					err,
					"the host 192.0.2.10 has the role nats, and its controller is not "+
						"on 192.0.2.11",
				)
				s.Empty(changes(hosts))
			},
		},
		{
			name: "when the controller has its key of the format before the suite, it is " +
				"refused as an older format before a change",
			file: splitFile,
			hosts: map[string]*fakeHost{
				"192.0.2.10": {files: map[string]string{
					natsAuth + "/operator.nk": "k", natsTrusts: "k",
				}},
				"192.0.2.11": {files: map[string]string{
					"/var/lib/osapi/controller/pki/controller.key": "k",
				}},
				"192.0.2.12": {},
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(
					err,
					"the host 192.0.2.11 has /var/lib/osapi/controller/pki/controller.key, "+
						"a key of an older format",
				)
				s.ErrorContains(err, "run osapi cluster reset --yes with this file")
				s.NotContains(err.Error(), "do not move")
				s.Empty(changes(hosts))
			},
		},
		{
			name: "when the private key of the jump host cannot be read, it is the error",
			file: strings.Replace(clusterFile, "key: ~/.ssh/id_ed25519}",
				"key: ~/.ssh/id_ed25519, jump: {address: hub.example.com, key: /no/such/key}}", 1),
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "read the private key of the jump host")
			},
		},
		{
			name: "when the jump host has no address, the file is not valid",
			file: strings.Replace(clusterFile, "key: ~/.ssh/id_ed25519}",
				"key: ~/.ssh/id_ed25519, jump: {user: ops}}", 1),
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "/home/alice/cluster.yaml: ")
			},
		},
		{
			name:     "when the interval is not a duration, it is the error",
			interval: "often",
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "parse the interval")
			},
		},
		{
			name: "when the wait timeout is not a duration, it is the error",
			wait: "long",
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "parse the wait timeout")
			},
		},
		{
			name: "when the home directory cannot be read, it is the error",
			edit: func(d *cluster.Deps) {
				d.Home = func() (string, error) { return "", errBoom }
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
				s.ErrorContains(err, "read the home directory")
			},
		},
		{
			name: "when the private key cannot be read, it is the error",
			file: strings.Replace(clusterFile, "~/.ssh/id_ed25519", "/no/such/key", 1),
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "read the private key")
			},
		},
		{
			name: "when the cluster file is not valid, it is the error",
			file: "url: https://ops.example.com\n",
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "/home/alice/cluster.yaml: ")
			},
		},
		{
			name: "when the install of a host with no controller runs a migration, the run " +
				"keeps its entry install.migrate for the controller",
			hosts: map[string]*fakeHost{"192.0.2.11": {answers: map[string]sshexec.Result{
				"/usr/local/bin/osapi install --json --agent": {Stdout: []byte(`{"changed":true,` +
					`"migrations":[{"number":5,"name":"move-audit-log","module":"m","state":"ran",` +
					`"build":"v1.0.0","changes":["/a: move to /b"]},{"number":6,"name":"move-keys",` +
					`"module":"m","state":"failed","build":"v1.0.0","why":"no disk"}]}`)},
			}}},
			api: func(a *controllerAPI) { a.status["POST audit"] = http.StatusServiceUnavailable },
			edit: func(d *cluster.Deps) {
				d.Audit = cluster.Keep(d.FS)
				d.Hostname = func() (string, error) { return "laptop", nil }
				apply = *d
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				data, rerr := apply.FS.ReadFile("/home/alice/osapi-cluster.audit")
				s.Require().NoError(rerr)
				s.Contains(string(data), `"action":"install.migrate"`)
				s.Contains(string(data), `"target":"move-audit-log"`)
				s.Contains(
					string(data),
					"cluster=https://ops.example.com host=192.0.2.11 number=5 "+
						"module=m build=v1.0.0 changes=1",
				)
				s.Contains(string(data), `"target":"move-keys"`)
				s.Contains(string(data), "no disk")
			},
		},
		{
			name: "when the install of a host with no controller runs a migration and the " +
				"controller answers, it gets the entry install.migrate of each migration once, " +
				"and no entry stays",
			hosts: map[string]*fakeHost{"192.0.2.11": {answers: map[string]sshexec.Result{
				"/usr/local/bin/osapi install --json --agent": {Stdout: []byte(`{"changed":true,` +
					`"migrations":[{"number":5,"name":"move-audit-log","module":"m","state":"ran",` +
					`"build":"v1.0.0"},{"number":6,"name":"move-keys","module":"m",` +
					`"state":"failed","build":"v1.0.0","why":"no disk"}]}`)},
			}}},
			edit: func(d *cluster.Deps) {
				d.Audit = cluster.Keep(d.FS)
				d.Hostname = func() (string, error) { return "laptop", nil }
				apply = *d
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal([]string{
					"cluster.apply https://ops.example.com",
					"install.migrate move-audit-log",
					"install.migrate move-keys",
				}, s.api.posted)
				_, serr := apply.FS.Stat("/home/alice/osapi-cluster.audit")
				s.Error(serr)
			},
		},
		{
			name: "when the install of the host of the controller runs a migration, the run " +
				"keeps no entry of it, because that install writes it",
			hosts: map[string]*fakeHost{"192.0.2.10": {answers: map[string]sshexec.Result{
				"/usr/local/bin/osapi install --json --url": {Stdout: []byte(`{"changed":true,` +
					`"migrations":[{"number":5,"name":"move-audit-log","module":"m","state":"ran",` +
					`"build":"v1.0.0"}]}`)},
			}}},
			api: func(a *controllerAPI) { a.status["POST audit"] = http.StatusServiceUnavailable },
			edit: func(d *cluster.Deps) {
				d.Audit = cluster.Keep(d.FS)
				d.Hostname = func() (string, error) { return "laptop", nil }
				apply = *d
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				data, rerr := apply.FS.ReadFile("/home/alice/osapi-cluster.audit")
				s.Require().NoError(rerr)
				s.Contains(string(data), `"action":"cluster.apply"`)
				s.NotContains(string(data), `"action":"install.migrate"`)
			},
		},
		{
			name: "when the install of a host with no controller runs a migration, the " +
				"recorder gets its entry install.migrate after the entry cluster.apply",
			hosts: map[string]*fakeHost{"192.0.2.11": {answers: map[string]sshexec.Result{
				"/usr/local/bin/osapi install --json --agent": {Stdout: []byte(`{"changed":true,` +
					`"migrations":[{"number":5,"name":"move-audit-log","module":"m","state":"ran",` +
					`"build":"v1.0.0"}]}`)},
			}}},
			edit: func(d *cluster.Deps) {
				w := auditmocks.NewMockWriter(gomock.NewController(s.T()))
				gomock.InOrder(
					w.EXPECT().Write(gomock.Any(), audittest.Action("cluster.apply")).Return(nil),
					w.EXPECT().Write(gomock.Any(), audittest.Action("install.migrate")).Return(nil),
				)
				d.Audit = w.Write
				d.Hostname = func() (string, error) { return "laptop", nil }
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
			},
		},
		{
			name: "when the install of a host runs a migration, the live view shows it",
			hosts: map[string]*fakeHost{"192.0.2.10": {answers: map[string]sshexec.Result{
				"/usr/local/bin/osapi install --json --url": {Stdout: []byte(`{"changed":true,` +
					`"migrations":[{"number":5,"name":"move-audit-log","module":"m","state":"ran",` +
					`"build":"v1.0.0"}]}`)},
			}}},
			edit: live,
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Contains(lines.String(), "install: 192.0.2.10 running, restarts nats and "+
					"controller at once\ninstall: 192.0.2.10 migration 0005 move-audit-log ran\n"+
					"install: 192.0.2.10 installed\n")
			},
		},
		{
			name: "when a migration of the install of a host fails, the live view shows it " +
				"and each one that waits, from the ledger of the host",
			hosts: map[string]*fakeHost{"192.0.2.10": {answers: map[string]sshexec.Result{
				"/usr/local/bin/osapi install --json --url": {
					Code: 1, Stderr: []byte("the migration 0005 move-audit-log: no disk"),
				},
				"migrations.json": {Stdout: []byte(`{"rows":[{"name":"move-audit-log",` +
					`"number":5,"result":"no disk"}]}`)},
			}}},
			edit: func(d *cluster.Deps) {
				live(d)
				d.Migrations = func() []*migration.Migration {
					return []*migration.Migration{
						migration.Define(5, "move-audit-log", "v1.0.0", "Move the log", nil, nil),
						migration.Define(6, "move-keys", "v1.0.0", "Move the keys", nil, nil),
					}
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "no disk")
				s.Contains(lines.String(),
					"install: 192.0.2.10 migration 0005 move-audit-log failed: no disk\n"+
						"install: 192.0.2.10 migration 0006 move-keys pending: "+
						"waits for 0005 move-audit-log, which failed\n")
			},
		},
		{
			name: "when the install of a host fails and its ledger does not read, " +
				"the error has the two errors, and the live view shows no migration",
			hosts: map[string]*fakeHost{"192.0.2.10": {
				answers: map[string]sshexec.Result{
					"/usr/local/bin/osapi install --json --url": {Code: 1},
				},
				fail: map[string]error{"migrations.json": errors.New("the connection closed")},
			}},
			edit: func(d *cluster.Deps) {
				live(d)
				d.Migrations = func() []*migration.Migration {
					return []*migration.Migration{
						migration.Define(5, "move-audit-log", "v1.0.0", "Move the log", nil, nil),
					}
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "exited 1")
				s.ErrorContains(err, "the connection closed")
				s.NotContains(lines.String(), "migration")
			},
		},
		{
			name: "when the install of a host of a build with no migration fails, " +
				"the live view shows no migration",
			hosts: map[string]*fakeHost{"192.0.2.10": {answers: map[string]sshexec.Result{
				"/usr/local/bin/osapi install --json --url": {Code: 1},
			}}},
			edit: func(d *cluster.Deps) {
				live(d)
				d.Migrations = func() []*migration.Migration { return nil }
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().Error(err)
				s.NotContains(lines.String(), "migration")
			},
		},
		{
			name: "when NATS and the controller are on two hosts, the live view shows the " +
				"install of NATS, which restarts it at once, before the other hosts",
			file:  splitFile + tlsFiles,
			hosts: splitHosts(nil),
			edit:  live,
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Contains(lines.String(), "install: running, 3 hosts\n"+
					"install: 192.0.2.10 running, restarts nats at once\n"+
					"install: 192.0.2.11 running, restarts controller at once\n")
				s.Contains(lines.String(), "install: 192.0.2.10 running\n")
			},
		},
		{
			name: "when a migration of the install of NATS on its own host fails, " +
				"the live view shows it",
			file: splitFile + tlsFiles,
			hosts: func() map[string]*fakeHost {
				hosts := splitHosts(nil)
				hosts["192.0.2.10"].answers = map[string]sshexec.Result{
					"--nats --nats-url": {
						Code: 1, Stderr: []byte("the migration 0005 move-audit-log: no disk"),
					},
					"migrations.json": {Stdout: []byte(`{"rows":[{"name":"move-audit-log",` +
						`"number":5,"result":"no disk"}]}`)},
				}

				return hosts
			}(),
			edit: func(d *cluster.Deps) {
				live(d)
				d.Migrations = func() []*migration.Migration {
					return []*migration.Migration{
						migration.Define(5, "move-audit-log", "v1.0.0", "Move the log", nil, nil),
					}
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "no disk")
				s.Contains(lines.String(), "install: 192.0.2.10 running, restarts nats at once\n"+
					"install: 192.0.2.10 migration 0005 move-audit-log failed: no disk\n")
			},
		},
		{
			name: "when the install of a host with no controller fails at a migration, the run " +
				"keeps the entry install.migrate of each row that the install added to the ledger",
			hosts: func() map[string]*fakeHost {
				agent := &fakeHost{answers: map[string]sshexec.Result{
					"/usr/local/bin/osapi install --json --agent": {
						Code: 1, Stderr: []byte("the migration 0006 move-keys: no disk"),
					},
				}}
				ranAt(agent, `{"rows":[`+oldRow+`]}`, `{"rows":[`+oldRow+`,`+
					`{"name":"move-audit-log","number":5,"module":"m","build":"v1.0.0","result":"ok"},`+
					`{"name":"move-keys","number":6,"module":"m","build":"v1.0.0","result":"no disk"}]}`)

				return map[string]*fakeHost{"192.0.2.11": agent}
			}(),
			api: func(a *controllerAPI) { a.status["POST audit"] = http.StatusServiceUnavailable },
			edit: func(d *cluster.Deps) {
				d.Audit = cluster.Keep(d.FS)
				d.Hostname = func() (string, error) { return "laptop", nil }
				d.Migrations = twoMigrations
				apply = *d
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "no disk")
				data, rerr := apply.FS.ReadFile("/home/alice/osapi-cluster.audit")
				s.Require().NoError(rerr)
				s.Equal(2, strings.Count(string(data), `"action":"install.migrate"`))
				s.Contains(string(data), "host=192.0.2.11 number=5 module= build=v1.0.0")
				s.Contains(string(data), `"target":"move-keys"`)
				s.Contains(string(data), "no disk")
				s.NotContains(string(data), "old disk")
			},
		},
		{
			name: "when the install of a host with no controller fails at a migration and the " +
				"controller answers, it gets the entry install.migrate of each row that the " +
				"install added once, and no entry stays",
			hosts: func() map[string]*fakeHost {
				agent := &fakeHost{answers: map[string]sshexec.Result{
					"/usr/local/bin/osapi install --json --agent": {
						Code: 1, Stderr: []byte("the migration 0006 move-keys: no disk"),
					},
				}}
				ranAt(agent, `{"rows":[`+oldRow+`]}`, `{"rows":[`+oldRow+`,`+
					`{"name":"move-audit-log","number":5,"module":"m","build":"v1.0.0","result":"ok"},`+
					`{"name":"move-keys","number":6,"module":"m","build":"v1.0.0","result":"no disk"}]}`)

				return map[string]*fakeHost{"192.0.2.11": agent}
			}(),
			edit: func(d *cluster.Deps) {
				d.Audit = cluster.Keep(d.FS)
				d.Hostname = func() (string, error) { return "laptop", nil }
				d.Migrations = twoMigrations
				apply = *d
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "no disk")
				s.Equal([]string{
					"cluster.apply https://ops.example.com",
					"install.migrate move-audit-log",
					"install.migrate move-keys",
				}, s.api.posted)
				_, serr := apply.FS.Stat("/home/alice/osapi-cluster.audit")
				s.Error(serr)
			},
		},
		{
			name: "when the install of NATS on its own host fails at a migration, the run keeps " +
				"the entry install.migrate of the migration that failed",
			file: splitFile + tlsFiles,
			hosts: func() map[string]*fakeHost {
				hosts := splitHosts(nil)
				hosts["192.0.2.10"].answers = map[string]sshexec.Result{
					"--nats --nats-url": {
						Code: 1, Stderr: []byte("the migration 0005 move-audit-log: no disk"),
					},
				}
				ranAt(hosts["192.0.2.10"], "", `{"rows":[{"name":"move-audit-log","number":5,`+
					`"module":"m","build":"v1.0.0","result":"no disk"}]}`)

				return hosts
			}(),
			api: func(a *controllerAPI) { a.status["POST audit"] = http.StatusServiceUnavailable },
			edit: func(d *cluster.Deps) {
				d.Audit = cluster.Keep(d.FS)
				d.Hostname = func() (string, error) { return "laptop", nil }
				d.Migrations = twoMigrations
				apply = *d
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "no disk")
				data, rerr := apply.FS.ReadFile("/home/alice/osapi-cluster.audit")
				s.Require().NoError(rerr)
				s.Equal(1, strings.Count(string(data), `"action":"install.migrate"`))
				s.Contains(string(data), "host=192.0.2.10 number=5 module= build=v1.0.0")
				s.Contains(string(data), "error=no disk")
			},
		},
		{
			name: "when the install of NATS on its own host ran a migration and a unit does not " +
				"start again, the run keeps one entry install.migrate of it",
			file: splitFile + tlsFiles,
			hosts: func() map[string]*fakeHost {
				hosts := splitHosts(nil)
				hosts["192.0.2.10"].answers = map[string]sshexec.Result{
					"osapi-nats.service.d": {Stdout: []byte("again\n")},
					"--nats --nats-url": {Stdout: []byte(`{"changed":true,"migrations":[` +
						`{"number":5,"name":"move-audit-log","module":"m","state":"ran",` +
						`"build":"v1.0.0"}]}`)},
				}
				hosts["192.0.2.10"].fail = map[string]error{"try-restart": errBoom}
				ranAt(hosts["192.0.2.10"], "", `{"rows":[{"name":"move-audit-log","number":5,`+
					`"module":"m","build":"v1.0.0","result":"ok"}]}`)

				return hosts
			}(),
			api: func(a *controllerAPI) { a.status["POST audit"] = http.StatusServiceUnavailable },
			edit: func(d *cluster.Deps) {
				d.Audit = cluster.Keep(d.FS)
				d.Hostname = func() (string, error) { return "laptop", nil }
				d.Migrations = twoMigrations
				apply = *d
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
				data, rerr := apply.FS.ReadFile("/home/alice/osapi-cluster.audit")
				s.Require().NoError(rerr)
				s.Equal(1, strings.Count(string(data), `"action":"install.migrate"`))
			},
		},
		{
			name: "when the ledger of a host with no controller does not read before its " +
				"install, it is the error, and no install runs",
			hosts: map[string]*fakeHost{"192.0.2.11": {
				fail: map[string]error{"migrations.json": errors.New("the connection closed")},
			}},
			edit: func(d *cluster.Deps) { d.Migrations = twoMigrations },
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(err, "the connection closed")
				s.NotContains(strings.Join(hosts["192.0.2.11"].got, "\n"), "osapi install --json")
			},
		},
		{
			name: "when the run is a dry run, it plans each host from a copy of this build that " +
				"only root can write, removes the copy, and changes no host",
			dryRun: true,
			hosts: map[string]*fakeHost{
				"192.0.2.10": {answers: planned(true)},
				"192.0.2.11": {answers: planned(false)},
			},
			validateFunc: func(out cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Require().Len(out.Hosts, 2)
				s.Equal(cluster.HostChanges, out.Hosts[0].State)
				s.Equal([]string{"service create nats"}, out.Hosts[0].Changes)
				s.Equal("move-audit-log", out.Hosts[0].Migrations[0].Name)
				s.Equal(cluster.HostUnchanged, out.Hosts[1].State)
				for _, h := range hosts {
					got := strings.Join(h.got, "\n")
					s.Contains(got, "sudo -n rm -rf /run/osapi-plan")
					s.Contains(got, "mkdir -m 0700 /run/osapi-plan")
					s.NotContains(got, "/usr/local/bin/osapi install --json")
					s.NotContains(got, "/usr/local/bin/osapi.new")
				}
				s.Contains(
					hosts["192.0.2.10"].got,
					"sudo -n /run/osapi-plan/osapi install --json --dry-run --url https://ops.example.com",
				)
				s.Contains(hosts["192.0.2.11"].got,
					"sudo -n /run/osapi-plan/osapi install --json --dry-run --agent")
				s.NotContains(s.api.got, "POST audit")
			},
		},
		{
			name:   "when the copy of a dry run has another SHA-256, it is the error",
			dryRun: true,
			hosts: map[string]*fakeHost{"192.0.2.10": {answers: map[string]sshexec.Result{
				"sha256sum /run/osapi-plan/osapi": {
					Stdout: []byte(strings.Repeat("0", 64) + "  x"),
				},
			}}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "on 192.0.2.10, the copy of this build has the SHA-256 "+
					strings.Repeat("0", 64))
			},
		},
		{
			name:   "when a host has another osapi and no key of the fleet signs the build, the dry run refuses it",
			dryRun: true,
			hosts: map[string]*fakeHost{
				"192.0.2.10": {sum: strings.Repeat("1", 64) + "  /usr/local/bin/osapi"},
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.ErrorContains(err, "the controller of the config of the CLI did not answer")
				s.NotContains(
					strings.Join(hosts["192.0.2.10"].got, "\n"),
					"/run/osapi-plan/osapi install",
				)
			},
		},
		{
			name:     "when the dry run of a host fails, it is the error",
			dryRun:   true,
			unsigned: true,
			hosts: map[string]*fakeHost{"192.0.2.10": {
				answers: map[string]sshexec.Result{
					"sha256sum /run/osapi-plan/osapi": {
						Stdout: []byte(sha256Hex("osapi binary") + "  x"),
					},
					"/run/osapi-plan/osapi install": {Stdout: []byte("not json")},
				},
			}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "on 192.0.2.10, the plan of the install")
			},
		},
		{
			name:     "when a host of a dry run leaves, it is leaving and the run plans no install on it",
			dryRun:   true,
			unsigned: true,
			file:     leavingFile(""),
			hosts: map[string]*fakeHost{
				"192.0.2.10": {answers: planned(true)},
				"192.0.2.11": {answers: planned(false)},
			},
			validateFunc: func(out cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Require().Len(out.Hosts, 3)
				s.Equal(cluster.HostLeaving, out.Hosts[2].State)
				s.Equal("192.0.2.12", out.Hosts[2].Address)
			},
		},
		{
			name: "when the cluster splits NATS and the controller, each host of a dry run " +
				"plans with its flags",
			dryRun:   true,
			unsigned: true,
			file: strings.Replace(splitFile, "{address: 192.0.2.12, roles: [agent]}",
				"{address: 192.0.2.12, roles: [agent], privileged: [sysctl]}", 1),
			hosts: map[string]*fakeHost{
				"192.0.2.10": {answers: planned(false)},
				"192.0.2.11": {answers: planned(false)},
				"192.0.2.12": {answers: planned(false)},
			},
			validateFunc: func(_ cluster.ApplyOutput, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				dry := "sudo -n /run/osapi-plan/osapi install --json --dry-run "
				s.Contains(strings.Join(hosts["192.0.2.10"].got, "\n"), dry+"--nats --nats-url ")
				s.Contains(strings.Join(hosts["192.0.2.11"].got, "\n"),
					dry+"--controller --url https://ops.example.com --nats-url ")
				s.Contains(slices.Collect(maps.Values(hosts["192.0.2.11"].stdin)), "{}")
				s.Contains(strings.Join(hosts["192.0.2.12"].got, "\n"),
					dry+"--agent --privileged install,sysctl")
			},
		},
		{
			name:   "when the private key of a dry run cannot be read, it is the error",
			dryRun: true,
			file:   strings.Replace(clusterFile, "~/.ssh/id_ed25519", "/no/such/key", 1),
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "read the private key")
			},
		},
		{
			name:   "when sudo of a host of a dry run asks for a password, it is the error",
			dryRun: true,
			hosts: map[string]*fakeHost{"192.0.2.10": {answers: map[string]sshexec.Result{
				"sudo -n true": {Code: 1, Stderr: []byte("sudo: a password is required")},
			}}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "sudo -n true exited 1")
			},
		},
		{
			name: "when the release binary of a host of a dry run does not match its checksum, " +
				"it is the error",
			dryRun:   true,
			unsigned: true,
			hosts: map[string]*fakeHost{"192.0.2.10": {answers: map[string]sshexec.Result{
				"uname -sm": {Stdout: []byte("Linux s390x\n")},
			}}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "the host 192.0.2.10, linux/s390x: ")
			},
		},
		{
			name:     "when uname -sm does not answer in a dry run, it is the error",
			dryRun:   true,
			unsigned: true,
			hosts: map[string]*fakeHost{"192.0.2.10": {
				answers: planned(true), fail: map[string]error{"uname -sm": errBoom},
			}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name:     "when sha256sum /usr/local/bin/osapi does not answer in a dry run, it is the error",
			dryRun:   true,
			unsigned: true,
			hosts: map[string]*fakeHost{"192.0.2.10": {
				answers: planned(
					true,
				),
				fail: map[string]error{"sha256sum /usr/local/bin/osapi": errBoom},
			}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name:     "when umask 077 does not answer in a dry run, it is the error",
			dryRun:   true,
			unsigned: true,
			hosts: map[string]*fakeHost{"192.0.2.10": {
				answers: planned(true), fail: map[string]error{"umask 077": errBoom},
			}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name:     "when sha256sum /run/osapi-plan/osapi does not answer in a dry run, it is the error",
			dryRun:   true,
			unsigned: true,
			hosts: map[string]*fakeHost{"192.0.2.10": {
				answers: planned(
					true,
				),
				fail: map[string]error{"sha256sum /run/osapi-plan/osapi": errBoom},
			}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name:     "when /run/osapi-plan/osapi install does not answer in a dry run, it is the error",
			dryRun:   true,
			unsigned: true,
			hosts: map[string]*fakeHost{"192.0.2.10": {
				answers: planned(
					true,
				),
				fail: map[string]error{"/run/osapi-plan/osapi install": errBoom},
			}},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the ledger of a host with no controller is not JSON before its " +
				"install, it is the error",
			hosts: map[string]*fakeHost{"192.0.2.11": {answers: map[string]sshexec.Result{
				"migrations.json": {Stdout: []byte("not json")},
			}}},
			edit: func(d *cluster.Deps) { d.Migrations = twoMigrations },
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "on 192.0.2.11, the ledger of the migrations: ")
			},
		},
		{
			name:   "when a dry run cannot reach a host, it is the error",
			dryRun: true,
			edit: func(d *cluster.Deps) {
				d.Dial = func(
					context.Context,
					string,
					string,
					[]byte,
					agent.Agent,
					...sshexec.Hop,
				) (cluster.Shell, error) {
					return nil, errBoom
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when the tracer does not start, it is the error",
			edit: func(d *cluster.Deps) {
				d.Tracer = func(context.Context, string) (func(context.Context) error, error) {
					return nil, errBoom
				}
			},
			validateFunc: func(_ cluster.ApplyOutput, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.recorder.Reset()
			s.api.reset()
			if tc.api != nil {
				tc.api(s.api)
			}
			hosts := map[string]*fakeHost{"192.0.2.10": {}, "192.0.2.11": {}}
			for addr, h := range tc.hosts {
				hosts[addr] = h
			}
			d := s.deps(hosts, tc.file)
			if tc.edit != nil {
				tc.edit(&d)
			}
			in := cluster.ApplyInput{
				File:     "/home/alice/cluster.yaml",
				Interval: cmp.Or(tc.interval, "1ms"),
			}
			if tc.noFlag {
				in.File = ""
			}
			in.Wait, in.WaitTimeout = tc.wait != "", tc.wait
			in.AllowUnsigned, in.DryRun = tc.unsigned, tc.dryRun
			out, err := cluster.Apply(s.T().Context(), d, in)
			tc.validateFunc(out, hosts, err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestValidate() {
	const badHost = "url: https://ops.example.com\nssh: {user: alice, key: /k}\nhosts:\n" +
		"  - {address: 192.0.2.10, roles: [nats, controller, agent]}\n" +
		"  - address: 192.0.2.11\n    roles: [agent]\n" +
		"    config: {agent: {agent.max_jobs: many}}\n" +
		"config: {controller: {controller.api.tls.cert_file: /etc/tls/api.crt}}\n"
	tests := []struct {
		name         string
		file         string
		in           cluster.ValidateInput
		edit         func(d *cluster.Deps)
		validateFunc func(out cluster.ValidateOutput, err error)
	}{
		{
			name: "when the file obeys each rule, it is valid and connects to no host",
			in:   cluster.ValidateInput{File: "/home/alice/cluster.yaml"},
			validateFunc: func(out cluster.ValidateOutput, err error) {
				s.Require().NoError(err)
				s.Equal(cluster.ValidateOutput{
					File:     "/home/alice/cluster.yaml",
					Valid:    true,
					Problems: []clusterspec.Problem{},
				}, out)
			},
		},
		{
			name: "when the config of a host breaks rules, each problem has its host, its component, " +
				"its rule, its key and its fix, and the command fails",
			file: badHost,
			in:   cluster.ValidateInput{File: "/home/alice/cluster.yaml"},
			validateFunc: func(out cluster.ValidateOutput, err error) {
				s.ErrorIs(err, command.FailedError{})
				s.False(out.Valid)
				s.Require().Len(out.Problems, 2)
				s.Equal("192.0.2.10", out.Problems[0].Host)
				s.Equal(clusterspec.RoleController, out.Problems[0].Component)
				s.Equal(config.RuleValue, out.Problems[0].Rule)
				s.Equal("controller.api.tls.key_file", out.Problems[0].Key)
				s.Equal(config.Checks.Fix(config.RuleValue), out.Problems[0].Fix)
				s.Equal(clusterspec.Problem{
					Host: "192.0.2.11", Component: clusterspec.RoleAgent,
					Rule: clusterspec.RuleSpec, Key: "agent.max_jobs",
					Message: "is not of the type int",
					Fix:     clusterspec.Checks.Fix(clusterspec.RuleSpec),
				}, out.Problems[1])
				s.Equal(map[string]any{
					config.RuleValue:     config.Checks.Fix(config.RuleValue),
					clusterspec.RuleSpec: clusterspec.Checks.Fix(clusterspec.RuleSpec),
				}, out.Fixes)
				spans := 0
				for _, sp := range s.recorder.Ended() {
					if sp.Name() == "cluster.validate" {
						spans++
						s.Contains(sp.Attributes(), attribute.Int("osapi.cluster.problems", 2))
						for _, a := range sp.Attributes() {
							s.NotContains(a.Value.String(), "/etc/tls/api.crt")
						}
					}
				}
				s.Equal(1, spans)
			},
		},
		{
			name: "when the map of resources of a host has a directive that is not a resource directive, " +
				"it is a problem of its key, and a map of resource directives is not",
			file: "url: https://ops.example.com\nssh: {user: alice, key: /k}\nhosts:\n" +
				"  - address: 192.0.2.10\n    roles: [nats, controller, agent]\n" +
				"    config: {nats: {nats.resources.systemd: {MemoryHigh: 1G, CPUWeight: 100}}}\n" +
				"  - address: 192.0.2.11\n    roles: [agent]\n" +
				"    config: {agent: {agent.broker.resources.systemd: {ExecStart: /bin/sh}}}\n",
			in: cluster.ValidateInput{File: "/home/alice/cluster.yaml"},
			validateFunc: func(out cluster.ValidateOutput, err error) {
				s.ErrorIs(err, command.FailedError{})
				s.Require().Len(out.Problems, 1)
				s.Equal("192.0.2.11", out.Problems[0].Host)
				s.Equal(clusterspec.RoleAgent, out.Problems[0].Component)
				s.Equal(clusterspec.RuleSpec, out.Problems[0].Rule)
				s.Equal("agent.broker.resources.systemd", out.Problems[0].Key)
				s.Contains(out.Problems[0].Message,
					"ExecStart is not a resource directive that osapi takes")
			},
		},
		{
			name: "when a host has config of a component that it does not run, it is a problem",
			file: "url: https://ops.example.com\nssh: {user: alice, key: /k}\nhosts:\n" +
				"  - {address: 192.0.2.10, roles: [nats, controller, agent]}\n" +
				"  - address: 192.0.2.11\n    roles: [agent]\n" +
				"    config: {nats: {nats.server.metrics.port: 9093}}\n",
			in: cluster.ValidateInput{File: "/home/alice/cluster.yaml"},
			validateFunc: func(out cluster.ValidateOutput, err error) {
				s.ErrorIs(err, command.FailedError{})
				s.Equal([]clusterspec.Problem{{
					Host: "192.0.2.11", Component: clusterspec.RoleNATS,
					Rule:    clusterspec.RuleSpec,
					Message: "the host does not run nats, so these keys have no effect",
					Fix:     clusterspec.Checks.Fix(clusterspec.RuleSpec),
				}}, out.Problems)
			},
		},
		{
			name: "when there is no file at the path, it is one problem of the rule cluster",
			validateFunc: func(out cluster.ValidateOutput, err error) {
				s.ErrorIs(err, command.FailedError{})
				s.Equal("/home/alice/osapi-cluster.yaml", out.File)
				s.Require().Len(out.Problems, 1)
				s.Equal(clusterspec.RuleCluster, out.Problems[0].Rule)
				s.Contains(out.Problems[0].Message, "read the cluster file")
				s.Equal(
					clusterspec.Checks.Fix(clusterspec.RuleCluster),
					out.Fixes[clusterspec.RuleCluster],
				)
			},
		},
		{
			name: "when the tracer does not start, it is the error",
			in:   cluster.ValidateInput{File: "/home/alice/cluster.yaml"},
			edit: func(d *cluster.Deps) {
				d.Tracer = func(context.Context, string) (func(context.Context) error, error) {
					return nil, errBoom
				}
			},
			validateFunc: func(_ cluster.ValidateOutput, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.recorder.Reset()
			hosts := map[string]*fakeHost{"192.0.2.10": {}, "192.0.2.11": {}}
			d := s.deps(hosts, tc.file)
			if tc.edit != nil {
				tc.edit(&d)
			}

			out, err := cluster.Validate(s.T().Context(), d, tc.in)

			tc.validateFunc(out, err)
			for _, h := range hosts {
				s.Empty(h.got)
			}
		})
	}
}

func (s *MethodsPublicTestSuite) TestReset() {
	// resetFS is the file system of a row that reads it after the run.
	var resetFS avfs.VFS
	tests := []struct {
		name         string
		hosts        map[string]*fakeHost
		file         string
		edit         func(d *cluster.Deps)
		validateFunc func(out cluster.ResetOutput, dialed []string, hosts map[string]*fakeHost, err error)
	}{
		{
			name: "when each host has osapi, it removes the agents, then the host of the controller",
			validateFunc: func(out cluster.ResetOutput, dialed []string, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"192.0.2.11", "192.0.2.10"}, dialed)
				s.Equal(cluster.HostRemoved, out.Hosts[0].State)
				s.Equal("192.0.2.10", out.Hosts[1].Address)
				for _, h := range hosts {
					s.Contains(h.got, "sudo -n /usr/local/bin/osapi uninstall --purge")
				}
				ended := s.recorder.Ended()
				names := make([]string, 0, len(ended))
				for _, sp := range ended {
					names = append(names, sp.Name())
				}
				s.Contains(names, "cluster.reset")
				s.Contains(names, "cluster.ssh")
			},
		},
		{
			name: "when the controller of the CLI answers, it gets the entry of the reset before a host is removed",
			edit: func(d *cluster.Deps) {
				s.Require().NoError(d.FS.WriteFile(cliConfig, []byte("controller: {client: {"+
					"url: https://ops.example.com, tls: {fingerprint: \""+s.api.fingerprint+"\"}, "+
					"security: {bearer_token: "+oldToken+"}}}\n"), 0o600))
				d.Audit = cluster.Keep(d.FS)
				d.Hostname = func() (string, error) { return "laptop", nil }
				dial := d.Dial
				d.Dial = func(
					ctx context.Context,
					address string,
					user string,
					key []byte,
					ag agent.Agent,
					via ...sshexec.Hop,
				) (cluster.Shell, error) {
					s.Contains(s.api.got, "POST audit")

					return dial(ctx, address, user, key, ag, via...)
				}
			},
			validateFunc: func(_ cluster.ResetOutput, _ []string, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"POST audit"}, s.api.got)
			},
		},
		{
			name: "when no controller answers, the entry of the reset stays in the file",
			edit: func(d *cluster.Deps) {
				d.Audit = cluster.Keep(d.FS)
				d.Hostname = func() (string, error) { return "laptop", nil }
				resetFS = d.FS
			},
			validateFunc: func(_ cluster.ResetOutput, _ []string, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				data, rerr := resetFS.ReadFile("/home/alice/osapi-cluster.audit")
				s.Require().NoError(rerr)
				s.Contains(string(data), `"action":"cluster.reset"`)
			},
		},
		{
			name: "when the reset of an agent fails and the controller answers, it gets the entry of the failure",
			hosts: map[string]*fakeHost{"192.0.2.11": {answers: map[string]sshexec.Result{
				"uninstall": {Code: 1, Stderr: []byte("run it as root")},
			}}},
			edit: func(d *cluster.Deps) {
				s.Require().NoError(d.FS.WriteFile(cliConfig, []byte("controller: {client: {"+
					"url: https://ops.example.com, tls: {fingerprint: \""+s.api.fingerprint+"\"}, "+
					"security: {bearer_token: "+oldToken+"}}}\n"), 0o600))
				d.Audit = cluster.Keep(d.FS)
				d.Hostname = func() (string, error) { return "laptop", nil }
				resetFS = d.FS
			},
			validateFunc: func(_ cluster.ResetOutput, _ []string, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "exited 1: run it as root")
				s.Equal([]string{"POST audit", "POST audit"}, s.api.got)
				_, rerr := resetFS.Stat("/home/alice/osapi-cluster.audit")
				s.ErrorIs(rerr, fs.ErrNotExist)
			},
		},
		{
			name: "when the reset of an agent fails and no controller answers, the file keeps the entry of the failure",
			hosts: map[string]*fakeHost{"192.0.2.11": {answers: map[string]sshexec.Result{
				"uninstall": {Code: 1, Stderr: []byte("run it as root")},
			}}},
			edit: func(d *cluster.Deps) {
				d.Audit = cluster.Keep(d.FS)
				d.Hostname = func() (string, error) { return "laptop", nil }
				resetFS = d.FS
			},
			validateFunc: func(_ cluster.ResetOutput, _ []string, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "exited 1: run it as root")
				data, rerr := resetFS.ReadFile("/home/alice/osapi-cluster.audit")
				s.Require().NoError(rerr)
				var kept []audit.Entry
				s.Require().NoError(json.Unmarshal(data, &kept))
				s.Require().Len(kept, 2)
				s.Equal(http.StatusOK, kept[0].ResponseCode)
				s.Equal("cluster.reset", kept[1].Action)
				s.Equal(http.StatusInternalServerError, kept[1].ResponseCode)
				s.Contains(kept[1].RequestSummary, "error=")
				s.Contains(kept[1].RequestSummary, "run it as root")
			},
		},
		{
			name: "when a host has the drop-ins of apply, it removes them after the purge",
			validateFunc: func(_ cluster.ResetOutput, _ []string, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				got := hosts["192.0.2.10"].got
				drop := slices.IndexFunc(got, func(cmd string) bool {
					return strings.Contains(cmd, "rm -f") && strings.HasSuffix(cmd,
						" sh /etc/systemd/system/osapi-nats.service.d/osapi-cluster.conf "+
							"/etc/systemd/system/osapi-controller.service.d/osapi-cluster.conf")
				})
				s.Greater(drop, slices.Index(got, "sudo -n /usr/local/bin/osapi uninstall --purge"))
			},
		},
		{
			name: "when the drop-ins cannot be removed, it is the error",
			hosts: map[string]*fakeHost{"192.0.2.11": {fail: map[string]error{
				"osapi-cluster.conf": errBoom,
			}}},
			validateFunc: func(_ cluster.ResetOutput, _ []string, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when NATS and the controller are on two hosts, it removes the agents, then the " +
				"controller, and NATS last",
			file:  splitFile,
			hosts: splitHosts(nil),
			validateFunc: func(_ cluster.ResetOutput, dialed []string, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal([]string{"192.0.2.12", "192.0.2.11", "192.0.2.10"}, dialed)
			},
		},
		{
			name: "when a host has no osapi, it is skipped",
			hosts: map[string]*fakeHost{"192.0.2.11": {answers: map[string]sshexec.Result{
				"test -x": {Code: 1},
			}}},
			validateFunc: func(out cluster.ResetOutput, _ []string, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(cluster.HostSkipped, out.Hosts[0].State)
				s.NotContains(
					hosts["192.0.2.11"].got,
					"sudo -n /usr/local/bin/osapi uninstall --purge",
				)
			},
		},
		{
			name: "when the user needs a password for sudo, it is the error",
			hosts: map[string]*fakeHost{"192.0.2.11": {answers: map[string]sshexec.Result{
				"sudo -n true": {Code: 1},
			}}},
			validateFunc: func(_ cluster.ResetOutput, _ []string, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "needs sudo with no password")
			},
		},
		{
			name: "when the uninstall fails, it is the error",
			hosts: map[string]*fakeHost{"192.0.2.11": {answers: map[string]sshexec.Result{
				"uninstall": {Code: 1, Stderr: []byte("run it as root")},
			}}},
			validateFunc: func(_ cluster.ResetOutput, _ []string, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "exited 1: run it as root")
			},
		},
		{
			name:  "when the check of the binary fails, it is the error",
			hosts: map[string]*fakeHost{"192.0.2.11": {fail: map[string]error{"test -x": errBoom}}},
			validateFunc: func(_ cluster.ResetOutput, _ []string, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name: "when a host does not connect, it is the error",
			edit: func(d *cluster.Deps) {
				d.Dial = func(
					context.Context, string, string, []byte, agent.Agent, ...sshexec.Hop,
				) (cluster.Shell, error) {
					return nil, errBoom
				}
			},
			validateFunc: func(_ cluster.ResetOutput, _ []string, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
		{
			name:  "when a host that leaves connects, it removes osapi from it as from each other host",
			file:  leavingFile(""),
			hosts: map[string]*fakeHost{"192.0.2.12": {}},
			validateFunc: func(out cluster.ResetOutput, _ []string, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(cluster.HostRemoved, out.Hosts[0].State)
				s.Contains(
					hosts["192.0.2.12"].got,
					"sudo -n /usr/local/bin/osapi uninstall --purge",
				)
			},
		},
		{
			name: "when a host that leaves does not connect, it reports it and continues",
			file: leavingFile(""),
			edit: func(d *cluster.Deps) {
				dial := d.Dial
				d.Dial = func(
					ctx context.Context, address string, user string, key []byte, ag agent.Agent,
					via ...sshexec.Hop,
				) (cluster.Shell, error) {
					if address == "192.0.2.12" {
						return nil, errBoom
					}

					return dial(ctx, address, user, key, ag, via...)
				}
			},
			validateFunc: func(out cluster.ResetOutput, dialed []string, _ map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				s.Equal(cluster.HostResult{
					Address: "192.0.2.12", Roles: []cluster.Role{cluster.RoleAgent},
					State: cluster.HostUnreachable, Error: "boom",
				}, out.Hosts[0])
				s.Equal([]string{"192.0.2.11", "192.0.2.10"}, dialed)
			},
		},
		{
			name: "when the file has a jump host, each host is reached through it",
			file: strings.Replace(clusterFile, "key: ~/.ssh/id_ed25519}",
				"key: ~/.ssh/id_ed25519, jump: {address: hub.example.com}}", 1),
			validateFunc: func(_ cluster.ResetOutput, _ []string, hosts map[string]*fakeHost, err error) {
				s.Require().NoError(err)
				for _, h := range hosts {
					s.Equal(
						[]sshexec.Hop{
							{Address: "hub.example.com", User: "alice", Key: []byte("key")},
						},
						h.via,
					)
				}
			},
		},
		{
			name: "when the private key of the jump host cannot be read, it is the error",
			file: strings.Replace(clusterFile, "key: ~/.ssh/id_ed25519}",
				"key: ~/.ssh/id_ed25519, jump: {address: hub.example.com, key: /no/such/key}}", 1),
			validateFunc: func(_ cluster.ResetOutput, _ []string, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "read the private key of the jump host")
			},
		},
		{
			name: "when the private key cannot be read, it is the error",
			file: strings.Replace(clusterFile, "~/.ssh/id_ed25519", "/no/such/key", 1),
			validateFunc: func(_ cluster.ResetOutput, _ []string, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "read the private key")
			},
		},
		{
			name: "when the cluster file is not valid, it is the error",
			file: "url: https://ops.example.com\n",
			validateFunc: func(_ cluster.ResetOutput, _ []string, _ map[string]*fakeHost, err error) {
				s.ErrorContains(err, "/home/alice/cluster.yaml: ")
			},
		},
		{
			name: "when the tracer does not start, it is the error",
			edit: func(d *cluster.Deps) {
				d.Tracer = func(context.Context, string) (func(context.Context) error, error) {
					return nil, errBoom
				}
			},
			validateFunc: func(_ cluster.ResetOutput, _ []string, _ map[string]*fakeHost, err error) {
				s.ErrorIs(err, errBoom)
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.recorder.Reset()
			s.api.reset()
			hosts := map[string]*fakeHost{"192.0.2.10": {}, "192.0.2.11": {}}
			for addr, h := range tc.hosts {
				hosts[addr] = h
			}
			var dialed []string
			d := s.deps(hosts, tc.file)
			dial := d.Dial
			d.Dial = func(
				ctx context.Context,
				address string,
				user string,
				key []byte,
				ag agent.Agent,
				via ...sshexec.Hop,
			) (cluster.Shell, error) {
				dialed = append(dialed, address)

				return dial(ctx, address, user, key, ag, via...)
			}
			if tc.edit != nil {
				tc.edit(&d)
			}
			out, err := cluster.Reset(
				s.T().Context(),
				d,
				cluster.ResetInput{File: "/home/alice/cluster.yaml"},
			)
			tc.validateFunc(out, dialed, hosts, err)
		})
	}
}

// TestQuote runs the command line of quote through the shell of this
// computer: each word reaches the program as it is, and no word runs.
func (s *MethodsPublicTestSuite) TestQuote() {
	dir := s.T().TempDir()
	keep := dir + "/y"
	tests := []struct {
		name  string
		words []string
	}{
		{
			name: "when words have spaces, quotes, a substitution, a semicolon, a backquote, " +
				"a tilde or an assignment, each reaches the program as it is",
			words: []string{
				"a b", "it's", "$(touch " + dir + "/x)", "x;rm " + keep,
				"`touch " + dir + "/z`", "", "--name=a'b", "~/x", "A=1", "'", "''",
			},
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Require().NoError(os.WriteFile(keep, nil, 0o600))
			out, err := exec.CommandContext(s.T().Context(), "sh", "-c",
				cluster.Quote(append([]string{"printf", `%s\n`}, tc.words...))).Output()
			s.Require().NoError(err)
			s.Equal(strings.Join(tc.words, "\n")+"\n", string(out))
			for _, name := range []string{"x", "z"} {
				s.NoFileExists(dir + "/" + name)
			}
			s.FileExists(keep)
		})
	}
}

// planned are the answers of a host to the dry run of a copy of this build:
// its SHA-256, and a plan that changes the host when changed, with a
// pending migration.
func planned(
	changed bool,
) map[string]sshexec.Result {
	plan := `{"changed":false,"steps":[],"migrations":[]}`
	if changed {
		plan = `{"changed":true,"steps":[{"behavior":"service","method":"create","item":"nats",` +
			`"changed":true}],"migrations":[{"number":5,"name":"move-audit-log","state":"pending"}]}`
	}

	return map[string]sshexec.Result{
		"sha256sum /run/osapi-plan/osapi": {
			Stdout: []byte(sha256Hex("osapi binary") + "  x"),
		},
		"/run/osapi-plan/osapi install --json --": {Stdout: []byte(plan)},
	}
}
