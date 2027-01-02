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
package file_test

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"

	"github.com/labstack/echo/v5"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/internal/controller/endpoint"
	"github.com/osapi-io/osapi/internal/controller/endpoint/server"
	"github.com/osapi-io/osapi/internal/controller/endpoints/file"
	"github.com/osapi-io/osapi/internal/controller/endpoints/file/gen"
	"github.com/osapi-io/osapi/internal/controller/endpoints/file/mocks"
	"github.com/osapi-io/osapi/internal/job"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

var signingKey = authtoken.Key{ID: "test", Secret: "test-signing-key-for-the-file-group"}

var (
	content = []byte("server { listen 80; }")
	errBoom = errors.New("nats: timeout")
)

// digest is the Object Store digest of data.
func digest(
	data []byte,
) string {
	sum := sha256.Sum256(data)

	return "SHA-256=" + base64.URLEncoding.EncodeToString(sum[:])
}

func hexOf(
	data []byte,
) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

// entry is a KV entry with a value.
type entry struct {
	jetstream.KeyValueEntry
	value []byte
}

func (e entry) Value() []byte { return e.value }

type MethodsPublicTestSuite struct {
	suite.Suite

	ctrl    *gomock.Controller
	objects *mocks.MockObjects
	states  *mocks.MockStates
	agents  *mocks.MockAgents
}

func (s *MethodsPublicTestSuite) SetupSubTest() {
	s.ctrl = gomock.NewController(s.T())
	s.objects = mocks.NewMockObjects(s.ctrl)
	s.states = mocks.NewMockStates(s.ctrl)
	s.agents = mocks.NewMockAgents(s.ctrl)
}

func (s *MethodsPublicTestSuite) TearDownSubTest() {
	s.ctrl.Finish()
}

func (s *MethodsPublicTestSuite) deps() file.Deps {
	return file.Deps{Objects: s.objects, States: s.states, Agents: s.agents}
}

// answered is the status an Answer error names, or 0.
func answered(
	err error,
) int {
	var a *endpoint.AnswerError
	if errors.As(err, &a) {
		return a.Code
	}

	return 0
}

// put is a Put of the store that reads r as nats.go does, a chunk of 128
// KiB at a time, and adds each chunk to took, or stops at the first error
// of r, as nats.go does before it writes the object.
func put(
	took *atomic.Int64,
) func(context.Context, jetstream.ObjectMeta, io.Reader) (*jetstream.ObjectInfo, error) {
	return func(
		_ context.Context,
		meta jetstream.ObjectMeta,
		r io.Reader,
	) (*jetstream.ObjectInfo, error) {
		sum := sha256.New()
		chunk := make([]byte, 128<<10)
		var size uint64
		for {
			n, err := r.Read(chunk)
			if err != nil && !errors.Is(err, io.EOF) {
				return nil, err
			}
			read := chunk[:n]
			sum.Write(read)
			size += uint64(len(read))
			if took != nil {
				took.Add(int64(n))
			}
			if err != nil {
				break
			}
		}

		return &jetstream.ObjectInfo{
			ObjectMeta: meta,
			Size:       size,
			Digest:     "SHA-256=" + base64.URLEncoding.EncodeToString(sum.Sum(nil)),
		}, nil
	}
}

// large is a body of size bytes that fails the test when a read gets more
// than window bytes ahead of what the store took: a hop that holds the
// whole body reads all of it before the store takes any.
type large struct {
	s      *MethodsPublicTestSuite
	size   int64
	window int64
	read   int64
	took   *atomic.Int64
}

func (l *large) Read(
	p []byte,
) (int, error) {
	if l.read == l.size {
		return 0, io.EOF
	}
	if ahead := l.read - l.took.Load(); ahead > l.window {
		l.s.Failf("the body was read into memory", "%d bytes ahead of the store", ahead)

		return 0, errBoom
	}
	n := int(min(int64(len(p)), l.size-l.read))
	clear(p[:n])
	l.read += int64(n)

	return n, nil
}

// unread is a body that fails the test when a read gets any of it.
type unread struct {
	s *MethodsPublicTestSuite
}

func (u unread) Read(
	_ []byte,
) (int, error) {
	u.s.Fail("the body was read")

	return 0, io.EOF
}

// TestSpecContentType: the spec's ContentType has each content type, so a
// client checks a value when it compiles.
func (s *MethodsPublicTestSuite) TestSpecContentType() {
	doc, err := endpoint.OpenAPI(endpoint.Lookup(file.Group.Name()))
	s.Require().NoError(err)

	s.Equal(
		[]any{string(types.ContentRaw), string(types.ContentTemplate)},
		doc.Components.Schemas["ContentType"].Value.Enum,
	)
}

func (s *MethodsPublicTestSuite) TestNoStore() {
	ctx := context.Background()
	d := file.Deps{}
	for name, call := range map[string]func() error{
		"list":   func() error { _, err := file.List(ctx, d, file.ListInput{}); return err },
		"get":    func() error { _, err := file.Get(ctx, d, file.GetInput{Name: "a"}); return err },
		"upload": func() error { _, err := file.Upload(ctx, d, file.UploadInput{Name: "a"}); return err },
		"update": func() error { _, err := file.Update(ctx, d, file.UpdateInput{Name: "a"}); return err },
		"delete": func() error { _, err := file.Delete(ctx, d, file.DeleteInput{Name: "a"}); return err },
		"stale":  func() error { _, err := file.Stale(ctx, d, file.StaleInput{}); return err },
	} {
		s.Run("when there is no Object Store, "+name+" is ErrNoStore", func() {
			err := call()
			s.ErrorIs(err, file.ErrNoStore)
			s.ErrorContains(err, "nats.objects.bucket")
		})
	}
}

func (s *MethodsPublicTestSuite) TestList() {
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(file.ListResponse, error)
	}{
		{
			name: "when the store has files, each one but a deleted one is in the list",
			setup: func() {
				s.objects.EXPECT().List(gomock.Any()).Return([]*jetstream.ObjectInfo{
					{
						ObjectMeta: jetstream.ObjectMeta{
							Name:    "nginx.conf",
							Headers: nats.Header{"Osapi-Content-Type": []string{"template"}},
						},
						Size: 21, Digest: digest(content),
					},
					{
						ObjectMeta: jetstream.ObjectMeta{Name: "osapi/cron.tmpl"},
						Digest:     "SHA-256=!!",
					},
					{ObjectMeta: jetstream.ObjectMeta{Name: "gone"}, Deleted: true},
				}, nil)
			},
			validateFunc: func(got file.ListResponse, err error) {
				s.Require().NoError(err)
				s.Equal(2, got.TotalItems)
				s.Equal(file.Info{
					Name: "nginx.conf", Sha256: hexOf(content), Size: 21,
					ContentType: "template", Source: "user",
				}, got.Items[0])
				s.Equal("osapi", got.Items[1].Source)
				s.Equal("!!", got.Items[1].Sha256)
				s.Empty(got.Items[1].ContentType)
			},
		},
		{
			name:  "when the store fails, the caller gets a message without its error",
			setup: func() { s.objects.EXPECT().List(gomock.Any()).Return(nil, errBoom) },
			validateFunc: func(_ file.ListResponse, err error) {
				s.EqualError(err, "failed to list files")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			tc.validateFunc(file.List(context.Background(), s.deps(), file.ListInput{}))
		})
	}
}

func (s *MethodsPublicTestSuite) TestGet() {
	tests := []struct {
		name         string
		setup        func()
		validateFunc func(file.InfoResponse, error)
	}{
		{
			name: "when the file is there, it answers its metadata",
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(&jetstream.ObjectInfo{
					ObjectMeta: jetstream.ObjectMeta{
						Name: "nginx.conf",
					}, Size: 21, Digest: digest(content),
				}, nil)
			},
			validateFunc: func(got file.InfoResponse, err error) {
				s.Require().NoError(err)
				s.Equal(
					file.InfoResponse{Name: "nginx.conf", Sha256: hexOf(content), Size: 21},
					got,
				)
			},
		},
		{
			name: "when the file is not there, it is ErrNotFound",
			setup: func() {
				s.objects.EXPECT().
					Info(gomock.Any(), "nginx.conf").
					Return(nil, jetstream.ErrObjectNotFound)
			},
			validateFunc: func(_ file.InfoResponse, err error) { s.ErrorIs(err, file.ErrNotFound) },
		},
		{
			name: "when the store fails, it is a 500",
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(nil, errBoom)
			},
			validateFunc: func(_ file.InfoResponse, err error) {
				s.EqualError(err, "failed to get file info")
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			tc.validateFunc(
				file.Get(context.Background(), s.deps(), file.GetInput{Name: "nginx.conf"}),
			)
		})
	}
}

func (s *MethodsPublicTestSuite) TestUpload() {
	exists := &jetstream.ObjectInfo{Digest: digest(content), Size: uint64(len(content))}
	other := &jetstream.ObjectInfo{Digest: "SHA-256=old"}
	// stored checks an upload that answered with the file, with the status
	// code and whether it changed.
	stored := func(code int, changed bool) func(file.UploadResponse, error) {
		return func(got file.UploadResponse, err error) {
			s.Equal(code, answered(err))
			s.Equal(changed, got.Changed)
			s.Equal(types.ContentRaw, got.ContentType)
			s.Equal(hexOf(content), got.Sha256)
			s.Equal(len(content), got.Size)
		}
	}
	refused := func(want string) func(file.UploadResponse, error) {
		return func(_ file.UploadResponse, err error) {
			s.ErrorIs(err, file.ErrBody)
			s.ErrorContains(err, want)
		}
	}
	notFound := func(name string) {
		s.objects.EXPECT().Info(gomock.Any(), name).Return(nil, jetstream.ErrObjectNotFound)
	}
	took := &atomic.Int64{}
	big := &large{s: s, size: 256 << 20, window: 1 << 20, took: took}

	tests := []struct {
		name         string
		in           file.UploadInput
		maxUpload    int64
		setup        func()
		validateFunc func(got file.UploadResponse, err error)
	}{
		{
			name: "when an upload names a new file, it streams to the store: 201",
			in:   file.UploadInput{Name: "nginx.conf", File: bytes.NewReader(content)},
			setup: func() {
				notFound("nginx.conf")
				s.objects.EXPECT().Put(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
					func(ctx context.Context, meta jetstream.ObjectMeta, r io.Reader) (*jetstream.ObjectInfo, error) {
						s.Equal("nginx.conf", meta.Name)
						s.Equal("raw", meta.Headers.Get(file.ContentTypeHeader))

						return put(nil)(ctx, meta, r)
					})
			},
			validateFunc: stored(0, true),
		},
		{
			name: "when an upload names a new file with its SHA-256, it is stored: 201",
			in: file.UploadInput{
				Name: "nginx.conf", Sha256: hexOf(content), File: bytes.NewReader(content),
			},
			setup: func() {
				notFound("nginx.conf")
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(put(nil))
			},
			validateFunc: stored(0, true),
		},
		{
			name:      "when a file is larger than memory, it streams: no hop reads it whole first",
			in:        file.UploadInput{Name: "firmware.bin", File: big},
			maxUpload: 1 << 30,
			setup: func() {
				notFound("firmware.bin")
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(put(took))
			},
			validateFunc: func(got file.UploadResponse, err error) {
				s.Require().NoError(err)
				s.Equal(256<<20, got.Size)
				s.Equal(big.size, took.Load())
			},
		},
		{
			name: "when an upload has the SHA-256 of the stored file, nothing is read or written: 200",
			in:   file.UploadInput{Name: "nginx.conf", Sha256: hexOf(content), File: unread{s}},
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(exists, nil)
			},
			validateFunc: stored(http.StatusOK, false),
		},
		{
			name: "when an upload names a file that exists with no SHA-256, it is ErrExists " +
				"before the body is read",
			in: file.UploadInput{Name: "nginx.conf", File: unread{s}},
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(exists, nil)
			},
			validateFunc: func(_ file.UploadResponse, err error) { s.ErrorIs(err, file.ErrExists) },
		},
		{
			name: "when an upload has other content, it is ErrExists",
			in:   file.UploadInput{Name: "nginx.conf", Sha256: hexOf(content), File: unread{s}},
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(other, nil)
			},
			validateFunc: func(_ file.UploadResponse, err error) { s.ErrorIs(err, file.ErrExists) },
		},
		{
			name:  "when an upload names an osapi file, it is ErrProtected",
			in:    file.UploadInput{Name: "osapi/x", File: unread{s}},
			setup: func() {},
			validateFunc: func(_ file.UploadResponse, err error) {
				s.ErrorIs(err, file.ErrProtected)
			},
		},
		{
			name:      "when a body is over the limit, Put stops at the first byte over it",
			in:        file.UploadInput{Name: "nginx.conf", File: bytes.NewReader(content)},
			maxUpload: 4,
			setup: func() {
				notFound("nginx.conf")
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(put(nil))
			},
			validateFunc: refused("the file is larger than 4 bytes"),
		},
		{
			name:      "when the limit is the largest int64, a body is stored",
			in:        file.UploadInput{Name: "nginx.conf", File: bytes.NewReader(content)},
			maxUpload: math.MaxInt64,
			setup: func() {
				notFound("nginx.conf")
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(put(nil))
			},
			validateFunc: stored(0, true),
		},
		{
			name: "when a body is empty, Put stops at its end",
			in:   file.UploadInput{Name: "nginx.conf", File: bytes.NewReader(nil)},
			setup: func() {
				notFound("nginx.conf")
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(put(nil))
			},
			validateFunc: refused("the file is empty"),
		},
		{
			name: "when a body has another SHA-256 than the query, Put stops at its end",
			in: file.UploadInput{
				Name: "nginx.conf", Sha256: hexOf([]byte("other")), File: bytes.NewReader(content),
			},
			setup: func() {
				notFound("nginx.conf")
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(put(nil))
			},
			validateFunc: refused("the SHA-256 of the file is " + hexOf(content) +
				", not " + hexOf([]byte("other"))),
		},
		{
			name: "when a template is over the limit of inline content, it is refused " +
				"before Put",
			in: file.UploadInput{
				Name: "app.conf.tmpl", ContentType: types.ContentTemplate,
				File: strings.NewReader(strings.Repeat("a", 1<<20+1)),
			},
			maxUpload:    2 << 20,
			setup:        func() { notFound("app.conf.tmpl") },
			validateFunc: refused("the file is larger than 1048576 bytes"),
		},
		{
			name: "when the body of a template does not read, it fails before Put",
			in: file.UploadInput{
				Name: "app.conf.tmpl", ContentType: types.ContentTemplate,
				File: iotest.ErrReader(errors.New("connection reset")),
			},
			setup: func() { notFound("app.conf.tmpl") },
			validateFunc: func(_ file.UploadResponse, err error) {
				s.NotErrorIs(err, file.ErrBody)
				s.ErrorContains(err, "failed to read file")
			},
		},
		{
			name: "when the store reads the body again after its refusal, it gets the refusal again",
			in: file.UploadInput{
				Name: "nginx.conf", File: bytes.NewReader(content), Sha256: hexOf([]byte("other")),
			},
			setup: func() {
				notFound("nginx.conf")
				s.objects.EXPECT().Put(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ context.Context, _ jetstream.ObjectMeta, r io.Reader) (*jetstream.ObjectInfo, error) {
						_, err := io.ReadAll(r)
						_, again := r.Read(make([]byte, 1))
						s.Equal(err, again)

						return nil, err
					})
			},
			validateFunc: refused("the SHA-256 of the file is"),
		},
		{
			name: "when a template does not check, it is refused before Put",
			in: file.UploadInput{
				Name: "app.conf.tmpl", ContentType: types.ContentTemplate,
				File: strings.NewReader("{{ .Facts.architecture }}"),
			},
			setup:        func() { notFound("app.conf.tmpl") },
			validateFunc: refused("a template reads only .Fact"),
		},
		{
			name: "when a template checks, it is stored",
			in: file.UploadInput{
				Name: "app.conf.tmpl", ContentType: types.ContentTemplate,
				File: strings.NewReader(`{{ .Fact "hostname" }}`),
			},
			setup: func() {
				notFound("app.conf.tmpl")
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(put(nil))
			},
			validateFunc: func(got file.UploadResponse, err error) {
				s.Require().NoError(err)
				s.Equal(types.ContentTemplate, got.ContentType)
				s.Equal(hexOf([]byte(`{{ .Fact "hostname" }}`)), got.Sha256)
			},
		},
		{
			name: "when the store fails, the upload is a 500",
			in:   file.UploadInput{Name: "nginx.conf", File: bytes.NewReader(content)},
			setup: func() {
				notFound("nginx.conf")
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil, errBoom)
			},
			validateFunc: func(_ file.UploadResponse, err error) {
				s.ErrorIs(err, errBoom)
				s.NotErrorIs(err, file.ErrStoreFull)
			},
		},
		{
			name: "when the Object Store is at its max_bytes, the upload is ErrStoreFull, " +
				"and says how to free room",
			in: file.UploadInput{Name: "nginx.conf", File: bytes.NewReader(content)},
			setup: func() {
				notFound("nginx.conf")
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil, &jetstream.APIError{
						Code: 503, ErrorCode: 10077, Description: "maximum bytes exceeded",
					})
			},
			validateFunc: func(_ file.UploadResponse, err error) {
				s.ErrorIs(err, file.ErrStoreFull)
				s.EqualError(err, "the Object Store is full: list its files with osapi "+
					"client file list, and delete each that no deploy needs with osapi client "+
					"file delete --name <name>. osapi cluster apply removes each binary of osapi "+
					"that no host uses")
			},
		},
		{
			name: "when the store cannot be read, the upload is a 500 and writes nothing",
			in:   file.UploadInput{Name: "nginx.conf", File: unread{s}},
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(nil, errBoom)
			},
			validateFunc: func(_ file.UploadResponse, err error) { s.ErrorIs(err, errBoom) },
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			d := s.deps()
			d.MaxUpload = cmp.Or(tc.maxUpload, 1<<20)

			got, err := file.Upload(context.Background(), d, tc.in)

			tc.validateFunc(got, err)
		})
	}
}

func (s *MethodsPublicTestSuite) TestUpdate() {
	exists := &jetstream.ObjectInfo{Digest: digest(content), Size: uint64(len(content))}
	other := &jetstream.ObjectInfo{Digest: "SHA-256=old"}

	tests := []struct {
		name     string
		in       file.UpdateInput
		setup    func()
		wantErr  error
		wantCode int
		changed  bool
	}{
		{
			name: "when the store cannot be read, the update is a 500 and writes nothing",
			in:   file.UpdateInput{Name: "nginx.conf", File: unread{s}},
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
		{
			name: "when an update names a file that is not there, it is ErrNotFound and writes nothing",
			in:   file.UpdateInput{Name: "nginx.conf", File: unread{s}},
			setup: func() {
				s.objects.EXPECT().
					Info(gomock.Any(), "nginx.conf").
					Return(nil, jetstream.ErrObjectNotFound)
			},
			wantErr: file.ErrNotFound,
		},
		{
			name: "when the store has no info and no error, the update is ErrNotFound",
			in:   file.UpdateInput{Name: "nginx.conf", File: unread{s}},
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(nil, nil)
			},
			wantErr: file.ErrNotFound,
		},
		{
			name: "when an update has other content, it streams to the store and replaces it",
			in:   file.UpdateInput{Name: "nginx.conf", File: bytes.NewReader(content)},
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(other, nil)
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(put(nil))
			},
			changed: true,
		},
		{
			name: "when an update has the SHA-256 of the stored file, nothing is read or written",
			in:   file.UpdateInput{Name: "nginx.conf", Sha256: hexOf(content), File: unread{s}},
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(exists, nil)
			},
		},
		{
			name: "when an update with no SHA-256 stores the same content, it did not change",
			in:   file.UpdateInput{Name: "nginx.conf", File: bytes.NewReader(content)},
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(exists, nil)
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(put(nil))
			},
		},
		{
			name:    "when an update names an osapi file, it is ErrProtected",
			in:      file.UpdateInput{Name: "osapi/x", File: unread{s}},
			setup:   func() {},
			wantErr: file.ErrProtected,
		},
		{
			name: "when a body has another SHA-256 than the query, the file before stays",
			in: file.UpdateInput{
				Name: "nginx.conf", Sha256: hexOf([]byte("other")), File: bytes.NewReader(content),
			},
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(other, nil)
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(put(nil))
			},
			wantErr: file.ErrBody,
		},
		{
			name: "when the store fails, the update is a 500",
			in:   file.UpdateInput{Name: "nginx.conf", File: bytes.NewReader(content)},
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(other, nil)
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			d := s.deps()
			d.MaxUpload = 1 << 20

			got, err := file.Update(context.Background(), d, tc.in)

			if tc.wantErr != nil {
				s.ErrorIs(err, tc.wantErr)

				return
			}
			s.Require().NoError(err)
			s.Equal(tc.wantCode, answered(err))
			s.Equal(tc.changed, got.Changed)
			s.Equal(types.ContentRaw, got.ContentType)
			s.Equal(hexOf(content), got.Sha256)
		})
	}
}

func (s *MethodsPublicTestSuite) TestDelete() {
	tests := []struct {
		name     string
		fileName string
		setup    func()
		wantErr  error
	}{
		{
			name: "when the file is there, it goes", fileName: "nginx.conf",
			setup: func() {
				s.objects.EXPECT().
					Info(gomock.Any(), "nginx.conf").
					Return(&jetstream.ObjectInfo{}, nil)
				s.objects.EXPECT().Delete(gomock.Any(), "nginx.conf").Return(nil)
			},
		},
		{
			name: "when the file is an osapi file, it is ErrProtected", fileName: "osapi/x",
			setup: func() {}, wantErr: file.ErrProtected,
		},
		{
			name: "when the file is not there, it is ErrNotFound", fileName: "nginx.conf",
			setup: func() {
				s.objects.EXPECT().
					Info(gomock.Any(), "nginx.conf").
					Return(nil, jetstream.ErrObjectNotFound)
			},
			wantErr: file.ErrNotFound,
		},
		{
			name: "when the info fails, it is a 500", fileName: "nginx.conf",
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").Return(nil, errBoom)
			},
			wantErr: errBoom,
		},
		{
			name: "when the delete fails, it is a 500", fileName: "nginx.conf",
			setup: func() {
				s.objects.EXPECT().
					Info(gomock.Any(), "nginx.conf").
					Return(&jetstream.ObjectInfo{}, nil)
				s.objects.EXPECT().Delete(gomock.Any(), "nginx.conf").Return(errBoom)
			},
			wantErr: errBoom,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			_, err := file.Delete(
				context.Background(),
				s.deps(),
				file.DeleteInput{Name: tc.fileName},
			)
			if tc.wantErr == nil {
				s.NoError(err)

				return
			}
			s.ErrorIs(err, tc.wantErr)
		})
	}
}

func (s *MethodsPublicTestSuite) TestStale() {
	// id is the machine ID of host n, which keys its records.
	id := func(n string) string { return strings.Repeat(n, 32) }
	key := func(machineID string) string { return machineID + "." + hexOf([]byte(machineID)) }
	// registry expects the agents of the registry to be listed once.
	registry := func(agents ...job.AgentInfo) {
		s.agents.EXPECT().ListAgents(gomock.Any()).Return(agents, nil)
	}
	// state is a record of a deploy of object, from an object whose checksum
	// was objectSHA. The file's checksum is never the object's, as for a
	// template.
	state := func(object, path, objectSHA string, undeployed bool) []byte {
		u := ""
		if undeployed {
			u = `,"undeployed_at":"2026-11-17T00:00:00Z"`
		}

		return []byte(`{"object_name":"` + object + `","path":"` + path +
			`","sha256":"rendered","object_sha256":"` + objectSHA +
			`","deployed_at":"2026-11-17T00:00:00Z"` + u + `}`)
	}

	tests := []struct {
		name         string
		noStates     bool
		scope        []string
		setup        func()
		validateFunc func(file.StaleDeploymentsResponse, error)
	}{
		{
			name: "when deploys changed, went, or match, only the changed and the gone are stale",
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).Return([]string{
					key(id("1")), key(id("2")), key(id("3")), key(id("4")), "bad", "short",
				}, nil)
				s.states.EXPECT().Get(gomock.Any(), key(id("1"))).
					Return(entry{value: state("svc", "/etc/systemd/system/a.service", "old", false)}, nil)
				s.states.EXPECT().Get(gomock.Any(), key(id("2"))).
					Return(entry{value: state("ca", "/usr/local/share/ca-certificates/a.crt", "x", false)}, nil)
				s.states.EXPECT().Get(gomock.Any(), key(id("3"))).
					Return(entry{value: state("cron", "/etc/cron.d/a", hexOf(content), false)}, nil)
				s.states.EXPECT().Get(gomock.Any(), key(id("4"))).
					Return(entry{value: state("f", "/etc/a", "y", true)}, nil)
				s.states.EXPECT().Get(gomock.Any(), "bad").Return(entry{value: []byte("{")}, nil)
				s.states.EXPECT().Get(gomock.Any(), "short").Return(nil, errBoom)
				s.objects.EXPECT().
					Info(gomock.Any(), "svc").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
				s.objects.EXPECT().
					Info(gomock.Any(), "ca").
					Return(nil, jetstream.ErrObjectNotFound)
				s.objects.EXPECT().
					Info(gomock.Any(), "cron").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
				registry(
					job.AgentInfo{MachineID: id("1"), Hostname: "web-01"},
					job.AgentInfo{MachineID: id("2"), Hostname: "web-02"},
				)
			},
			validateFunc: func(got file.StaleDeploymentsResponse, err error) {
				s.Require().NoError(err)
				s.Require().Equal(2, got.TotalItems)
				s.Equal(file.StaleDeployment{
					ObjectName: "svc", Hostname: "web-01", Provider: "service",
					Path: "/etc/systemd/system/a.service", DeployedSha: "old",
					CurrentSha: hexOf(content), DeployedAt: "2026-11-17T00:00:00Z",
				}, got.Items[0])
				s.Equal("certificate", got.Items[1].Provider)
				s.Equal("web-02", got.Items[1].Hostname)
				s.Empty(got.Items[1].CurrentSha)
			},
		},
		{
			name: "when a template deploy's object did not change, it is not stale",
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).Return([]string{"web-01"}, nil)
				s.states.EXPECT().Get(gomock.Any(), "web-01").
					Return(entry{value: state("t", "/etc/app.conf", hexOf(content), false)}, nil)
				s.objects.EXPECT().
					Info(gomock.Any(), "t").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
			},
			validateFunc: func(got file.StaleDeploymentsResponse, err error) {
				s.Require().NoError(err)
				s.Empty(got.Items)
			},
		},
		{
			name: "when a template deploy's object changed, it is stale with the deployed object's checksum",
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).Return([]string{"web-01"}, nil)
				s.states.EXPECT().Get(gomock.Any(), "web-01").
					Return(entry{value: state("t", "/etc/app.conf", "old", false)}, nil)
				s.objects.EXPECT().
					Info(gomock.Any(), "t").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
				registry()
			},
			validateFunc: func(got file.StaleDeploymentsResponse, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Items, 1)
				s.Equal("old", got.Items[0].DeployedSha)
				s.Equal(hexOf(content), got.Items[0].CurrentSha)
			},
		},
		{
			name: "when a record has no object checksum, it is stale until the next deploy",
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).Return([]string{"web-01"}, nil)
				s.states.EXPECT().Get(gomock.Any(), "web-01").Return(entry{value: []byte(
					`{"object_name":"t","path":"/etc/app.conf","sha256":"` + hexOf(content) + `"}`,
				)}, nil)
				s.objects.EXPECT().
					Info(gomock.Any(), "t").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
				registry()
			},
			validateFunc: func(got file.StaleDeploymentsResponse, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Items, 1)
				s.Empty(got.Items[0].DeployedSha)
			},
		},
		{
			name: "when a record names no object, it is not stale",
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).Return([]string{"web-01"}, nil)
				s.states.EXPECT().Get(gomock.Any(), "web-01").
					Return(entry{value: state("", "/etc/sysctl.d/osapi-a.conf", "", false)}, nil)
			},
			validateFunc: func(got file.StaleDeploymentsResponse, err error) {
				s.Require().NoError(err)
				s.Empty(got.Items)
			},
		},
		{
			name: "when the store cannot be read, it is a 500, not each deploy stale",
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).Return([]string{"web-01"}, nil)
				s.states.EXPECT().Get(gomock.Any(), "web-01").
					Return(entry{value: state("t", "/etc/app.conf", hexOf(content), false)}, nil)
				s.objects.EXPECT().Info(gomock.Any(), "t").Return(nil, errBoom)
			},
			validateFunc: func(_ file.StaleDeploymentsResponse, err error) {
				s.EqualError(err, "failed to get file info")
			},
		},
		{
			name: "when the host of a deploy is renamed, the deploy names it as the registry does now",
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).Return([]string{key(id("1"))}, nil)
				s.states.EXPECT().Get(gomock.Any(), key(id("1"))).
					Return(entry{value: state("f", "/etc/app.conf", "old", false)}, nil)
				s.objects.EXPECT().
					Info(gomock.Any(), "f").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
				registry(job.AgentInfo{MachineID: id("1"), Hostname: "web-03"})
			},
			validateFunc: func(got file.StaleDeploymentsResponse, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Items, 1)
				s.Equal("web-03", got.Items[0].Hostname)
			},
		},
		{
			name: "when no agent in the registry has the machine, the deploy names its machine ID",
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).Return([]string{key(id("1"))}, nil)
				s.states.EXPECT().Get(gomock.Any(), key(id("1"))).
					Return(entry{value: state("f", "/etc/app.conf", "old", false)}, nil)
				s.objects.EXPECT().
					Info(gomock.Any(), "f").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
				registry(job.AgentInfo{MachineID: id("2"), Hostname: "web-02"})
			},
			validateFunc: func(got file.StaleDeploymentsResponse, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Items, 1)
				s.Equal(id("1"), got.Items[0].Hostname)
			},
		},
		{
			name: "when the registry cannot be read, it is a 500",
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).Return([]string{key(id("1"))}, nil)
				s.states.EXPECT().Get(gomock.Any(), key(id("1"))).
					Return(entry{value: state("f", "/etc/app.conf", "old", false)}, nil)
				s.objects.EXPECT().
					Info(gomock.Any(), "f").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
				s.agents.EXPECT().ListAgents(gomock.Any()).Return(nil, errBoom)
			},
			validateFunc: func(_ file.StaleDeploymentsResponse, err error) {
				s.EqualError(err, "failed to list agents")
			},
		},
		{
			name:     "when there is no state KV, it is ErrNoState",
			noStates: true,
			setup:    func() {},
			validateFunc: func(_ file.StaleDeploymentsResponse, err error) {
				s.ErrorIs(err, file.ErrNoState)
			},
		},
		{
			name:  "when the token has a scope, only the deploys on its hosts are listed and counted",
			scope: []string{"web-01"},
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).
					Return([]string{key(id("1")), key(id("2")), key(id("3"))}, nil)
				s.states.EXPECT().Get(gomock.Any(), gomock.Any()).
					Return(entry{value: state("f", "/etc/a", "old", false)}, nil).Times(3)
				s.objects.EXPECT().Info(gomock.Any(), "f").
					Return(nil, jetstream.ErrObjectNotFound).Times(3)
				// The registry has no agent of the third machine.
				registry(
					job.AgentInfo{MachineID: id("1"), Hostname: "web-01"},
					job.AgentInfo{MachineID: id("2"), Hostname: "web-02"},
				)
			},
			validateFunc: func(got file.StaleDeploymentsResponse, err error) {
				s.Require().NoError(err)
				s.Require().Len(got.Items, 1)
				s.Equal(1, got.TotalItems)
				s.Equal("web-01", got.Items[0].Hostname)
			},
		},
		{
			name:  "when the keys cannot be read, it is a 500",
			setup: func() { s.states.EXPECT().Keys(gomock.Any()).Return(nil, errBoom) },
			validateFunc: func(_ file.StaleDeploymentsResponse, err error) {
				s.EqualError(err, "failed to list file state keys")
			},
		},
		{
			name: "when a deploy is a plain file or a cron job, its provider says so",
			setup: func() {
				s.states.EXPECT().Keys(gomock.Any()).Return([]string{"web-05", "web-06"}, nil)
				s.states.EXPECT().Get(gomock.Any(), "web-05").
					Return(entry{value: state("f", "/etc/app.conf", "z", false)}, nil)
				s.states.EXPECT().Get(gomock.Any(), "web-06").
					Return(entry{value: state("c", "/etc/cron.daily/backup", "z", false)}, nil)
				s.objects.EXPECT().
					Info(gomock.Any(), "f").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
				s.objects.EXPECT().
					Info(gomock.Any(), "c").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
				registry()
			},
			validateFunc: func(got file.StaleDeploymentsResponse, err error) {
				s.Require().NoError(err)
				s.Equal("file", got.Items[0].Provider)
				s.Equal("web-05", got.Items[0].Hostname)
				s.Equal("cron", got.Items[1].Provider)
			},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			d := s.deps()
			if tc.noStates {
				d.States = nil
			}
			ctx := authtoken.WithTargets(context.Background(), tc.scope)
			tc.validateFunc(file.Stale(ctx, d, file.StaleInput{}))
		})
	}
}

func token(
	perms ...string,
) string {
	t, _ := authtoken.New().
		Generate(signingKey, []types.Role{types.RoleRead}, "test", perms, nil)

	return t
}

// TestRoutes runs requests through the generated routes, with the auth, the
// decoding of the path, the query and the body, the validation and the
// status mapping of the runtime.
func (s *MethodsPublicTestSuite) TestRoutes() {
	created := func(name string) func() {
		return func() {
			s.objects.EXPECT().Info(gomock.Any(), name).Return(nil, jetstream.ErrObjectNotFound)
			s.objects.EXPECT().Put(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(put(nil))
		}
	}
	tests := []struct {
		name     string
		method   string
		path     string
		data     []byte
		token    string
		noStore  bool
		setup    func()
		wantCode int
		wantLoc  string
	}{
		{
			name:     "when an upload is new, it is a 201 with Location",
			method:   http.MethodPost,
			path:     "/api/file/nginx.conf?sha256=" + hexOf(content),
			data:     content,
			token:    token("objectstore:write"),
			setup:    created("nginx.conf"),
			wantCode: http.StatusCreated,
			wantLoc:  "/api/file/nginx.conf",
		},
		{
			name:   "when an upload has the SHA-256 of the stored file, it is a 200",
			method: http.MethodPost,
			path:   "/api/file/nginx.conf?sha256=" + hexOf(content),
			data:   content,
			token:  token("objectstore:write"),
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").
					Return(&jetstream.ObjectInfo{Digest: digest(content)}, nil)
			},
			wantCode: http.StatusOK,
		},
		{
			name:     "when an upload has no body, it is a 400 before the handler",
			method:   http.MethodPost,
			path:     "/api/file/nginx.conf",
			token:    token("objectstore:write"),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:     "when an upload has a SHA-256 that is not 64 hex characters, it is a 400",
			method:   http.MethodPost,
			path:     "/api/file/nginx.conf?sha256=abc",
			data:     content,
			token:    token("objectstore:write"),
			setup:    func() {},
			wantCode: http.StatusBadRequest,
		},
		{
			name:   "when an upload has a content type that is not raw or template, it is a 400",
			method: http.MethodPost, path: "/api/file/nginx.conf?content_type=zip", data: content,
			token: token("objectstore:write"), setup: func() {}, wantCode: http.StatusBadRequest,
		},
		{
			name:   "when an upload is a template that reads the facts as a whole, it is a 400",
			method: http.MethodPost, path: "/api/file/app.conf.tmpl?content_type=template",
			data:  []byte("{{ .Facts.architecture }}"),
			token: token("objectstore:write"), setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "app.conf.tmpl").
					Return(nil, jetstream.ErrObjectNotFound)
			}, wantCode: http.StatusBadRequest,
		},
		{
			name:   "when an upload is a template that reads a key that is not a fact key, it is a 400",
			method: http.MethodPost,
			path:   "/api/file/app.conf.tmpl?content_type=template",
			data:   []byte(`{{ .Fact "custom.gateway" }}`),
			token:  token("objectstore:write"),
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "app.conf.tmpl").
					Return(nil, jetstream.ErrObjectNotFound)
			},
			wantCode: http.StatusBadRequest,
		},
		{
			name:   "when an upload is a template that reads a fact and a var, it is a 201",
			method: http.MethodPost, path: "/api/file/app.conf.tmpl?content_type=template",
			data:     []byte(`{{ range .Fact "interfaces" }}{{ .Name }}{{ end }} {{ .Vars.port }}`),
			token:    token("objectstore:write"),
			setup:    created("app.conf.tmpl"),
			wantCode: http.StatusCreated,
			wantLoc:  "/api/file/app.conf.tmpl",
		},
		{
			name:   "when a raw upload has the text of a template, it is not checked",
			method: http.MethodPost, path: "/api/file/app.conf?content_type=raw",
			data:     []byte("{{ .Facts.architecture }}"),
			token:    token("objectstore:write"),
			setup:    created("app.conf"),
			wantCode: http.StatusCreated,
			wantLoc:  "/api/file/app.conf",
		},
		{
			name:   "when an update is a template that reads the facts as a whole, it is a 400",
			method: http.MethodPut, path: "/api/file/app.conf.tmpl?content_type=template",
			data:  []byte("{{ .Facts.architecture }}"),
			token: token("objectstore:write"), setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "app.conf.tmpl").
					Return(&jetstream.ObjectInfo{Digest: "SHA-256=old"}, nil)
			}, wantCode: http.StatusBadRequest,
		},
		{
			name:   "when an upload has other content, it is a 409",
			method: http.MethodPost,
			path:   "/api/file/nginx.conf",
			data:   content,
			token:  token("objectstore:write"),
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").
					Return(&jetstream.ObjectInfo{Digest: "SHA-256=old"}, nil)
			},
			wantCode: http.StatusConflict,
		},
		{
			name:     "when an upload names an osapi file, it is a 403",
			method:   http.MethodPost,
			path:     "/api/file/osapi%2Fx",
			data:     content,
			token:    token("objectstore:write"),
			setup:    func() {},
			wantCode: http.StatusForbidden,
		},
		{
			name:   "when an update replaces a file, it is a 200",
			method: http.MethodPut,
			path:   "/api/file/nginx.conf",
			data:   content,
			token:  token("objectstore:write"),
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").
					Return(&jetstream.ObjectInfo{Digest: "SHA-256=old"}, nil)
				s.objects.EXPECT().
					Put(gomock.Any(), gomock.Any(), gomock.Any()).
					DoAndReturn(put(nil))
			},
			wantCode: http.StatusOK,
		},
		{
			name:   "when an update names a file that is not there, it is a 404",
			method: http.MethodPut,
			path:   "/api/file/nginx.conf",
			data:   content,
			token:  token("objectstore:write"),
			setup: func() {
				s.objects.EXPECT().Info(gomock.Any(), "nginx.conf").
					Return(nil, jetstream.ErrObjectNotFound)
			},
			wantCode: http.StatusNotFound,
		},
		{
			name:     "when the token has only objectstore:read, an update is a 403",
			method:   http.MethodPut,
			path:     "/api/file/nginx.conf",
			data:     content,
			token:    token("objectstore:read"),
			setup:    func() {},
			wantCode: http.StatusForbidden,
		},
		{
			name:   "when the token has the file permissions of host files, an upload is a 403",
			method: http.MethodPost,
			path:   "/api/file/nginx.conf?sha256=" + hexOf(content),
			data:   content,
			token: token(
				"file:read",
				"file:write",
			),
			setup:    func() {},
			wantCode: http.StatusForbidden,
		},
		{
			name:   "when there is no Object Store, a list is a 503",
			method: http.MethodGet,
			path:   "/api/file",
			token: token(
				"objectstore:read",
			),
			noStore:  true,
			setup:    func() {},
			wantCode: http.StatusServiceUnavailable,
		},
		{
			name:   "when a delete succeeds, it is a 204",
			method: http.MethodDelete,
			path:   "/api/file/nginx.conf",
			token:  token("objectstore:write"),
			setup: func() {
				s.objects.EXPECT().
					Info(gomock.Any(), "nginx.conf").
					Return(&jetstream.ObjectInfo{}, nil)
				s.objects.EXPECT().Delete(gomock.Any(), "nginx.conf").Return(nil)
			},
			wantCode: http.StatusNoContent,
		},
		{
			name:     "when there is no token, it is a 401",
			method:   http.MethodGet,
			path:     "/api/file/stale",
			setup:    func() {},
			wantCode: http.StatusUnauthorized,
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			tc.setup()
			d := s.deps()
			d.MaxUpload = 1 << 20
			if tc.noStore {
				d = file.Deps{}
			}
			srv := server.New(slog.Default(), authtoken.Keys{signingKey}, nil, d)
			e := echo.New()
			srv.Mount(e, gen.Routes(srv))

			req := httptest.NewRequest(tc.method, tc.path, bytes.NewReader(tc.data))
			if tc.data != nil {
				req.Header.Set("Content-Type", "application/octet-stream")
			}
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)

			s.Equal(tc.wantCode, rec.Code, rec.Body.String())
			s.Equal(tc.wantLoc, rec.Header().Get("Location"))
		})
	}
}

func TestMethodsPublicTestSuite(t *testing.T) {
	suite.Run(t, new(MethodsPublicTestSuite))
}
