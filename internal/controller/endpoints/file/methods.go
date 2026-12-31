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

package file

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"slices"
	"strings"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/bus/storefull"
	"github.com/osapi-io/osapi/internal/validation"
	"github.com/osapi-io/osapi/pkg/sdk/extension/behaviors/managedfile"
	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The sources of a file: one that a user uploaded, and one that osapi
// keeps.
const (
	sourceUser  = "user"
	sourceOsapi = "osapi"
)

// ContentTypeHeader is the header of an object that holds how a deploy
// treats it.
const ContentTypeHeader = "Osapi-Content-Type"

// List is each stored file.
func List(
	ctx context.Context,
	d Deps,
	_ ListInput,
) (ListResponse, error) {
	if d.Objects == nil {
		return ListResponse{}, noStore()
	}
	objects, err := d.Objects.List(ctx)
	if err != nil {
		return ListResponse{}, endpoint.Internal("failed to list files", err)
	}

	files := make([]Info, 0, len(objects))
	for _, obj := range objects {
		if obj.Deleted {
			continue
		}
		source := sourceUser
		if protected(obj.Name) {
			source = sourceOsapi
		}
		files = append(files, Info{
			Name:        obj.Name,
			Sha256:      hexDigest(obj.Digest),
			Size:        int(obj.Size),
			ContentType: contentType(obj),
			Source:      source,
		})
	}

	return ListResponse{Items: files, TotalItems: len(files)}, nil
}

// Get is the metadata of a file.
func Get(
	ctx context.Context,
	d Deps,
	in GetInput,
) (InfoResponse, error) {
	if d.Objects == nil {
		return InfoResponse{}, noStore()
	}
	info, err := d.Objects.Info(ctx, in.Name)
	if errors.Is(err, jetstream.ErrObjectNotFound) {
		return InfoResponse{}, endpoint.Errorf(ErrNotFound, "file %s not found", in.Name)
	}
	if err != nil {
		return InfoResponse{}, endpoint.Internal("failed to get file info", err)
	}

	return InfoResponse{
		Name:        info.Name,
		Sha256:      hexDigest(info.Digest),
		Size:        int(info.Size),
		ContentType: contentType(info),
	}, nil
}

// Upload creates a file. A name that exists is ErrExists before the
// controller reads the body, and update replaces it, but a stored file with
// the SHA-256 of the query answers 200 and writes nothing.
func Upload(
	ctx context.Context,
	d Deps,
	in UploadInput,
) (UploadResponse, error) {
	if d.Objects == nil {
		return UploadResponse{}, noStore()
	}
	if protected(in.Name) {
		return UploadResponse{}, endpoint.Errorf(ErrProtected,
			"cannot write osapi file %s", in.Name)
	}
	w := write{name: in.Name, contentType: in.ContentType, sha256: in.Sha256, file: in.File}

	existing, err := d.Objects.Info(ctx, in.Name)
	if err != nil && !errors.Is(err, jetstream.ErrObjectNotFound) {
		return UploadResponse{}, endpoint.Internal("failed to get file info", err)
	}
	if err == nil && existing != nil {
		if w.unchanged(existing) {
			return w.result(existing, false), endpoint.Answer(200)
		}

		return UploadResponse{}, endpoint.Errorf(ErrExists,
			"file %s exists with other content; replace it with file update", in.Name)
	}

	return w.store(ctx, d, nil)
}

// Update replaces a file that exists. A name that is not there is
// ErrNotFound: upload creates it. A stored file with the SHA-256 of the
// query answers with changed false, and the controller does not read the
// body.
func Update(
	ctx context.Context,
	d Deps,
	in UpdateInput,
) (UploadResponse, error) {
	if d.Objects == nil {
		return UploadResponse{}, noStore()
	}
	if protected(in.Name) {
		return UploadResponse{}, endpoint.Errorf(ErrProtected,
			"cannot write osapi file %s", in.Name)
	}
	w := write{name: in.Name, contentType: in.ContentType, sha256: in.Sha256, file: in.File}

	existing, err := d.Objects.Info(ctx, in.Name)
	if errors.Is(err, jetstream.ErrObjectNotFound) || (err == nil && existing == nil) {
		return UploadResponse{}, endpoint.Errorf(ErrNotFound,
			"no file %s; upload it with file upload", in.Name)
	}
	if err != nil {
		return UploadResponse{}, endpoint.Internal("failed to get file info", err)
	}
	if w.unchanged(existing) {
		return w.result(existing, false), nil
	}

	return w.store(ctx, d, existing)
}

// Delete removes a file.
func Delete(
	ctx context.Context,
	d Deps,
	in DeleteInput,
) (struct{}, error) {
	if d.Objects == nil {
		return struct{}{}, noStore()
	}
	if protected(in.Name) {
		return struct{}{}, endpoint.Errorf(ErrProtected, "cannot delete osapi file %s", in.Name)
	}

	_, err := d.Objects.Info(ctx, in.Name)
	if errors.Is(err, jetstream.ErrObjectNotFound) {
		return struct{}{}, endpoint.Errorf(ErrNotFound, "file %s not found", in.Name)
	}
	if err != nil {
		return struct{}{}, endpoint.Internal("failed to get file info", err)
	}
	if err := d.Objects.Delete(ctx, in.Name); err != nil {
		return struct{}{}, endpoint.Internal("failed to delete file", err)
	}

	return struct{}{}, nil
}

// Stale is each deploy whose object changed after the deploy, or went: the
// state KV's SHA-256 of the object that an agent deployed against the
// object's now. A record that names no object, such as a sysctl file, is
// never stale, and a record without the object's SHA-256 is stale until the
// next deploy writes it. A record is keyed by the machine ID of its host,
// which a rename does not change, and the registry gives the hostname of
// each machine now. A scoped token gets only the deploys on its hosts.
func Stale(
	ctx context.Context,
	d Deps,
	_ StaleInput,
) (StaleDeploymentsResponse, error) {
	if d.Objects == nil {
		return StaleDeploymentsResponse{}, noStore()
	}
	if d.States == nil {
		return StaleDeploymentsResponse{}, endpoint.Errorf(ErrNoState,
			"the file state KV is not configured: set nats.file_state.bucket on the controller")
	}
	keys, err := d.States.Keys(ctx)
	if err != nil {
		return StaleDeploymentsResponse{}, endpoint.Internal("failed to list file state keys", err)
	}

	stale := []StaleDeployment{}
	for _, key := range keys {
		entry, err := d.States.Get(ctx, key)
		if err != nil {
			continue
		}
		var state managedfile.State
		if json.Unmarshal(entry.Value(), &state) != nil || state.UndeployedAt != "" ||
			state.ObjectName == "" {
			continue
		}

		// The object's checksum, not the file's: the file of a template is
		// the object rendered, and its checksum is never the object's. The
		// Object Store keeps the SHA-256 of each object in its info, so the
		// check reads no content. An object that is gone is stale with no
		// current checksum. A store that cannot be read is the error, not a
		// stale deploy.
		current := ""
		obj, err := d.Objects.Info(ctx, state.ObjectName)
		if err != nil && !errors.Is(err, jetstream.ErrObjectNotFound) {
			return StaleDeploymentsResponse{}, endpoint.Internal("failed to get file info", err)
		}
		if err == nil {
			current = hexDigest(obj.Digest)
			if current == state.ObjectSHA256 {
				continue
			}
		}
		stale = append(stale, StaleDeployment{
			ObjectName:  state.ObjectName,
			Hostname:    machineOf(key),
			Provider:    providerOf(state.Path),
			Path:        state.Path,
			DeployedSha: state.ObjectSHA256,
			CurrentSha:  current,
			DeployedAt:  state.DeployedAt,
		})
	}
	if err := nameHosts(ctx, d.Agents, stale); err != nil {
		return StaleDeploymentsResponse{}, err
	}
	stale = slices.DeleteFunc(stale, func(s StaleDeployment) bool {
		return !authtoken.Sees(ctx, s.Hostname)
	})

	return StaleDeploymentsResponse{Items: stale, TotalItems: len(stale)}, nil
}

// write is a file that upload or update writes, with the SHA-256 that the
// query gives, or "".
type write struct {
	name        string
	contentType types.ContentType
	sha256      string
	file        io.Reader
}

// maxTemplate is the most bytes of a template: the limit of inline content,
// because the check of a template reads the whole template.
const maxTemplate = 1 << 20

// unchanged is whether the stored file has the SHA-256 of the query.
func (w write) unchanged(
	existing *jetstream.ObjectInfo,
) bool {
	return w.sha256 != "" && hexDigest(existing.Digest) == w.sha256
}

// kind is how a deploy treats the file: raw unless the caller says.
func (w write) kind() types.ContentType {
	if w.contentType == "" {
		return types.ContentRaw
	}

	return w.contentType
}

func (w write) result(
	info *jetstream.ObjectInfo,
	changed bool,
) UploadResponse {
	// On a 64-bit host, the size of an object always fits an int.
	size := math.MaxInt
	if info.Size <= math.MaxInt {
		size = int(info.Size)
	}

	return UploadResponse{
		Name:        w.name,
		Sha256:      hexDigest(info.Digest),
		Size:        size,
		Changed:     changed,
		ContentType: w.kind(),
	}
}

// store streams the body to the Object Store through a checked reader, so
// a body over the limit, an empty body or a body with another SHA-256 stops
// Put before it writes the new object, and the file before stays. A
// template is read whole first, for its check. The file changed when it is
// new or its SHA-256 is not the one of before.
func (w write) store(
	ctx context.Context,
	d Deps,
	before *jetstream.ObjectInfo,
) (UploadResponse, error) {
	limit := d.MaxUpload
	if w.kind() == types.ContentTemplate {
		limit = min(limit, maxTemplate)
	}
	b := newBody(w.file, limit, w.sha256)
	var r io.Reader = b
	if w.kind() == types.ContentTemplate {
		data, err := io.ReadAll(b)
		switch {
		case b.err != nil:
			return UploadResponse{}, b.err
		case err != nil:
			return UploadResponse{}, endpoint.Internal("failed to read file", err)
		}
		check := templateFile{ContentType: types.ContentTemplate, File: data}
		if msg, ok := validation.Struct(ctx, &check); !ok {
			return UploadResponse{}, endpoint.Errorf(ErrBody, "%s", msg)
		}
		r = bytes.NewReader(data)
	}

	meta := jetstream.ObjectMeta{
		Name:    w.name,
		Headers: nats.Header{ContentTypeHeader: []string{string(w.kind())}},
	}
	info, err := d.Objects.Put(ctx, meta, r)
	switch {
	case b.err != nil:
		return UploadResponse{}, b.err
	case storefull.Is(err):
		return UploadResponse{}, endpoint.Errorf(ErrStoreFull, "the Object Store is full: list "+
			"its files with osapi client file list, and delete each that no deploy needs with "+
			"osapi client file delete --name <name>. osapi cluster apply removes each binary of "+
			"osapi that no host uses")
	case err != nil:
		return UploadResponse{}, endpoint.Internal("failed to store file", err)
	}

	return w.result(info, before == nil || before.Digest != info.Digest), nil
}

// templateFile is a template that an upload stores, for the check of the
// rule template.
type templateFile struct {
	ContentType types.ContentType `json:"content_type"`
	File        []byte            `json:"file"         validate:"template"`
}

func noStore() error {
	return endpoint.Errorf(ErrNoStore,
		"the Object Store is not configured: set nats.objects.bucket on the controller")
}

// protected is a name that osapi owns.
func protected(
	name string,
) bool {
	return strings.HasPrefix(name, "osapi/")
}

// hexDigest is an Object Store digest, SHA-256= and base64, as hex.
func hexDigest(
	digest string,
) string {
	b64 := strings.TrimPrefix(digest, "SHA-256=")
	raw, err := base64.URLEncoding.DecodeString(b64)
	if err != nil {
		return b64
	}

	return hex.EncodeToString(raw)
}

func contentType(
	info *jetstream.ObjectInfo,
) types.ContentType {
	if info.Headers == nil {
		return ""
	}

	return types.ContentType(info.Headers.Get(ContentTypeHeader))
}

// nameHosts gives each stale deploy, whose Hostname is the machine ID of
// its host, the hostname of that machine in the registry now. A machine
// with no agent in the registry keeps its machine ID.
func nameHosts(
	ctx context.Context,
	agents Agents,
	stale []StaleDeployment,
) error {
	if len(stale) == 0 {
		return nil
	}
	list, err := agents.ListAgents(ctx)
	if err != nil {
		return endpoint.Internal("failed to list agents", err)
	}
	names := make(map[string]string, len(list))
	for _, a := range list {
		names[a.MachineID] = a.Hostname
	}
	for i := range stale {
		if name := names[stale[i].Hostname]; name != "" {
			stale[i].Hostname = name
		}
	}

	return nil
}

// machineOf is the machine ID of a state key, <machine ID>.<sha256 of path>:
// the key without its dot and 64 hex characters.
func machineOf(
	key string,
) string {
	if len(key) > 65 {
		return key[:len(key)-65]
	}

	return key
}

// providerOf is the provider that deploys to a path.
func providerOf(
	path string,
) string {
	switch {
	case strings.HasPrefix(path, "/etc/systemd/system/"):
		return "service"
	case strings.HasPrefix(path, "/usr/local/share/ca-certificates/"):
		return "certificate"
	case strings.HasPrefix(path, "/etc/cron.d/"),
		strings.HasPrefix(path, "/etc/cron.hourly/"),
		strings.HasPrefix(path, "/etc/cron.daily/"),
		strings.HasPrefix(path, "/etc/cron.weekly/"),
		strings.HasPrefix(path, "/etc/cron.monthly/"):
		return "cron"
	default:
		return "file"
	}
}
