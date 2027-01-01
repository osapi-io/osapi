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

package client_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

type FilePublicTestSuite struct {
	suite.Suite

	ctx context.Context
}

func (suite *FilePublicTestSuite) SetupTest() {
	suite.ctx = context.Background()
}

func (suite *FilePublicTestSuite) TestUpload() {
	fileContent := []byte("content")
	hash := sha256.Sum256(fileContent)
	contentSHA := fmt.Sprintf("%x", hash)
	created := func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(
			[]byte(
				`{"name":"nginx.conf","sha256":"abc123","size":1024,"changed":true,"content_type":"raw"}`,
			),
		)
	}
	received := &atomic.Int64{}
	big := &largeBody{s: suite, size: 64 << 20, window: 16 << 20, received: received}
	sent := &countedFile{Reader: bytes.NewReader(fileContent)}

	tests := []struct {
		name         string
		handler      http.HandlerFunc
		serverURL    string
		file         io.Reader
		validateFunc func(*client.Response[client.FileUploadResponse], error)
	}{
		{
			name: "when a file can seek, it is the body, with its SHA-256 in the query",
			handler: func(w http.ResponseWriter, r *http.Request) {
				suite.Equal(http.MethodPost, r.Method)
				suite.Equal("/api/file/nginx.conf", r.URL.Path)
				suite.Equal("raw", r.URL.Query().Get("content_type"))
				suite.Equal(contentSHA, r.URL.Query().Get("sha256"))
				suite.Equal("application/octet-stream", r.Header.Get("Content-Type"))
				data, err := io.ReadAll(r.Body)
				suite.Require().NoError(err)
				suite.Equal(fileContent, data)
				created(w)
			},
			validateFunc: func(resp *client.Response[client.FileUploadResponse], err error) {
				suite.NoError(err)
				suite.NotNil(resp)
				suite.Equal("nginx.conf", resp.Data.Name)
				suite.Equal("abc123", resp.Data.SHA256)
				suite.Equal(1024, resp.Data.Size)
				suite.True(resp.Data.Changed)
				suite.Equal(types.ContentRaw, resp.Data.ContentType)
			},
		},
		{
			name: "when the stored file has the SHA-256, the controller answers first, " +
				"and none of the file is sent",
			file: sent,
			handler: func(w http.ResponseWriter, r *http.Request) {
				suite.Equal(contentSHA, r.URL.Query().Get("sha256"))
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = fmt.Fprintf(
					w,
					`{"name":"nginx.conf","sha256":"%s","size":7,"changed":false,"content_type":"raw"}`,
					contentSHA,
				)
			},
			validateFunc: func(resp *client.Response[client.FileUploadResponse], err error) {
				suite.Require().NoError(err)
				suite.False(resp.Data.Changed)
				suite.Zero(sent.afterSeek)
			},
		},
		{
			name: "when a file cannot seek, it streams with no SHA-256",
			file: io.MultiReader(bytes.NewReader(fileContent)),
			handler: func(w http.ResponseWriter, r *http.Request) {
				suite.False(r.URL.Query().Has("sha256"))
				data, err := io.ReadAll(r.Body)
				suite.Require().NoError(err)
				suite.Equal(fileContent, data)
				created(w)
			},
			validateFunc: func(_ *client.Response[client.FileUploadResponse], err error) {
				suite.NoError(err)
			},
		},
		{
			name: "when a file cannot go back to its start, such as a pipe, it streams with no SHA-256",
			file: pipe{Reader: bytes.NewReader(fileContent)},
			handler: func(w http.ResponseWriter, r *http.Request) {
				suite.False(r.URL.Query().Has("sha256"))
				data, err := io.ReadAll(r.Body)
				suite.Require().NoError(err)
				suite.Equal(fileContent, data)
				created(w)
			},
			validateFunc: func(_ *client.Response[client.FileUploadResponse], err error) {
				suite.NoError(err)
			},
		},
		{
			name: "when a file is larger than memory, it streams: the client holds none of it whole",
			file: big,
			handler: func(w http.ResponseWriter, r *http.Request) {
				chunk := make([]byte, 128<<10)
				for {
					n, err := r.Body.Read(chunk)
					received.Add(int64(n))
					if err != nil {
						break
					}
				}
				created(w)
			},
			validateFunc: func(_ *client.Response[client.FileUploadResponse], err error) {
				suite.NoError(err)
				suite.Equal(big.size, received.Load())
			},
		},
		{
			name: "when server returns 409 returns ConflictError",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"file already exists"}`))
			},
			validateFunc: func(resp *client.Response[client.FileUploadResponse], err error) {
				suite.Error(err)
				suite.Nil(resp)

				var target *client.ConflictError
				suite.Require().True(errors.As(err, &target), "err is %T: %v", err, err)
				suite.Equal(http.StatusConflict, target.StatusCode)
			},
		},
		{
			name: "when server returns 400 returns ValidationError",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"the file is empty"}`))
			},
			validateFunc: func(resp *client.Response[client.FileUploadResponse], err error) {
				suite.Error(err)
				suite.Nil(resp)

				var target *client.ValidationError
				suite.Require().True(errors.As(err, &target), "err is %T: %v", err, err)
				suite.Equal(http.StatusBadRequest, target.StatusCode)
			},
		},
		{
			name: "when server returns 403 returns AuthError",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":"forbidden"}`))
			},
			validateFunc: func(resp *client.Response[client.FileUploadResponse], err error) {
				suite.Error(err)
				suite.Nil(resp)

				var target *client.AuthError
				suite.Require().True(errors.As(err, &target), "err is %T: %v", err, err)
				suite.Equal(http.StatusForbidden, target.StatusCode)
			},
		},
		{
			name:      "when client HTTP call fails returns error",
			serverURL: "http://127.0.0.1:0",
			validateFunc: func(resp *client.Response[client.FileUploadResponse], err error) {
				suite.Error(err)
				suite.Nil(resp)
			},
		},
		{
			name: "when server returns 201 with no JSON body returns a decode error",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusCreated)
			},
			validateFunc: func(resp *client.Response[client.FileUploadResponse], err error) {
				suite.Nil(resp)
				suite.ErrorContains(err, "POST /api/file/nginx.conf: decode response")
			},
		},
		{
			name: "when a file that can seek fails to read, the hash is the error",
			file: &errSeeker{err: errors.New("read failed")},
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusCreated)
			},
			validateFunc: func(resp *client.Response[client.FileUploadResponse], err error) {
				suite.Nil(resp)
				suite.ErrorContains(err, "hash the body: read failed")
			},
		},
		{
			name: "when a file does not seek back to its start after the hash, it is the error",
			file: &noRewind{Reader: strings.NewReader("data")},
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusCreated)
			},
			validateFunc: func(resp *client.Response[client.FileUploadResponse], err error) {
				suite.Nil(resp)
				suite.ErrorContains(err, "hash the body: no rewind")
			},
		},
		{
			name: "when a file that cannot seek fails to read, the send is the error",
			file: &errReader{err: errors.New("read failed")},
			handler: func(w http.ResponseWriter, r *http.Request) {
				// The answer is the same whether the read fails.
				_, _ = io.ReadAll(r.Body)
				w.WriteHeader(http.StatusCreated)
			},
			validateFunc: func(resp *client.Response[client.FileUploadResponse], err error) {
				suite.Nil(resp)
				suite.ErrorContains(err, "read failed")
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			var (
				serverURL string
				cleanup   func()
			)

			if tc.serverURL != "" {
				serverURL = tc.serverURL
				cleanup = func() {}
			} else {
				server := httptest.NewServer(tc.handler)
				serverURL = server.URL
				cleanup = server.Close
			}
			defer cleanup()

			sut := client.New(
				serverURL,
				"test-token",
				client.WithLogger(slog.Default()),
			)

			file := tc.file
			if file == nil {
				file = bytes.NewReader(fileContent)
			}

			resp, err := sut.File.Upload(
				suite.ctx,
				"nginx.conf",
				"raw",
				file,
			)
			tc.validateFunc(resp, err)
		})
	}
}

func (suite *FilePublicTestSuite) TestUpdate() {
	body := func(changed bool) string {
		return fmt.Sprintf(
			`{"name":"nginx.conf","sha256":"abc","size":7,"changed":%v,"content_type":"raw"}`,
			changed,
		)
	}

	tests := []struct {
		name         string
		handler      http.HandlerFunc
		serverURL    string
		validateFunc func(*client.Response[client.FileUploadResponse], error)
	}{
		{
			name: "when the file existed, it is replaced from the body: 200",
			handler: func(w http.ResponseWriter, r *http.Request) {
				suite.Equal(http.MethodPut, r.Method)
				suite.Equal("/api/file/nginx.conf", r.URL.Path)
				suite.Len(r.URL.Query().Get("sha256"), 64)
				data, err := io.ReadAll(r.Body)
				suite.Require().NoError(err)
				suite.Equal("content", string(data))
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(body(true)))
			},
			validateFunc: func(resp *client.Response[client.FileUploadResponse], err error) {
				suite.Require().NoError(err)
				suite.True(resp.Data.Changed)
			},
		},
		{
			name: "when the server returns 403 returns AuthError",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":"cannot overwrite protected osapi file"}`))
			},
			validateFunc: func(resp *client.Response[client.FileUploadResponse], err error) {
				suite.Nil(resp)
				var target *client.AuthError
				suite.Require().True(errors.As(err, &target), "err is %T: %v", err, err)
			},
		},
		{
			name:      "when the HTTP call fails returns error",
			serverURL: "http://127.0.0.1:0",
			validateFunc: func(resp *client.Response[client.FileUploadResponse], err error) {
				suite.Nil(resp)
				suite.ErrorContains(err, "PUT /api/file/nginx.conf")
			},
		},
		{
			name: "when the answer has no body returns a decode error",
			handler: func(w http.ResponseWriter, r *http.Request) {
				// The answer is the same whether the read fails.
				_, _ = io.ReadAll(r.Body)
				w.WriteHeader(http.StatusOK)
			},
			validateFunc: func(resp *client.Response[client.FileUploadResponse], err error) {
				suite.Nil(resp)
				suite.ErrorContains(err, "PUT /api/file/nginx.conf: decode response")
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			url := tc.serverURL
			if tc.handler != nil {
				server := httptest.NewServer(tc.handler)
				defer server.Close()
				url = server.URL
			}
			sut := client.New(url, "test-token", client.WithLogger(slog.Default()))

			tc.validateFunc(sut.File.Update(
				suite.ctx, "nginx.conf", "raw", bytes.NewReader([]byte("content")),
			))
		})
	}
}

func (suite *FilePublicTestSuite) TestChanged() {
	fileContent := []byte("content")
	hash := sha256.Sum256(fileContent)
	contentSHA := fmt.Sprintf("%x", hash)

	differentContent := []byte("different")
	diffHash := sha256.Sum256(differentContent)
	diffSHA := fmt.Sprintf("%x", diffHash)

	tests := []struct {
		name         string
		handler      http.HandlerFunc
		serverURL    string
		file         io.Reader
		validateFunc func(*client.Response[client.FileChanged], error)
	}{
		{
			name: "when file does not exist returns changed true",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":"file not found"}`))
			},
			validateFunc: func(resp *client.Response[client.FileChanged], err error) {
				suite.NoError(err)
				suite.NotNil(resp)
				suite.True(resp.Data.Changed)
				suite.Equal("nginx.conf", resp.Data.Name)
				suite.Equal(contentSHA, resp.Data.SHA256)
			},
		},
		{
			name: "when SHA matches returns changed false",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = fmt.Fprintf(
					w,
					`{"name":"nginx.conf","sha256":"%s","size":7,"content_type":"raw"}`,
					contentSHA,
				)
			},
			validateFunc: func(resp *client.Response[client.FileChanged], err error) {
				suite.NoError(err)
				suite.NotNil(resp)
				suite.False(resp.Data.Changed)
				suite.Equal(contentSHA, resp.Data.SHA256)
			},
		},
		{
			name: "when SHA differs returns changed true",
			file: bytes.NewReader(differentContent),
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = fmt.Fprintf(
					w,
					`{"name":"nginx.conf","sha256":"%s","size":7,"content_type":"raw"}`,
					contentSHA,
				)
			},
			validateFunc: func(resp *client.Response[client.FileChanged], err error) {
				suite.NoError(err)
				suite.NotNil(resp)
				suite.True(resp.Data.Changed)
				suite.Equal(diffSHA, resp.Data.SHA256)
			},
		},
		{
			name: "when server returns 403 returns error",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":"forbidden"}`))
			},
			validateFunc: func(resp *client.Response[client.FileChanged], err error) {
				suite.Error(err)
				suite.Nil(resp)
				suite.Contains(err.Error(), "check file nginx.conf")
			},
		},
		{
			name: "when file reader returns error",
			file: &errReader{err: errors.New("read failed")},
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusOK)
			},
			validateFunc: func(resp *client.Response[client.FileChanged], err error) {
				suite.Error(err)
				suite.Nil(resp)
				suite.Contains(err.Error(), "read file")
			},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			var (
				serverURL string
				cleanup   func()
			)

			if tc.serverURL != "" {
				serverURL = tc.serverURL
				cleanup = func() {}
			} else {
				server := httptest.NewServer(tc.handler)
				serverURL = server.URL
				cleanup = server.Close
			}
			defer cleanup()

			sut := client.New(
				serverURL,
				"test-token",
				client.WithLogger(slog.Default()),
			)

			file := tc.file
			if file == nil {
				file = bytes.NewReader(fileContent)
			}

			resp, err := sut.File.GetChanged(
				suite.ctx,
				"nginx.conf",
				file,
			)
			tc.validateFunc(resp, err)
		})
	}
}

type errReader struct {
	err error
}

func (r *errReader) Read(
	_ []byte,
) (int, error) {
	return 0, r.err
}

// errSeeker is a file that can seek and fails each read.
type errSeeker struct {
	errReader
}

func (*errSeeker) Seek(
	_ int64,
	_ int,
) (int64, error) {
	return 0, nil
}

// noRewind is a file that tells where it is, and fails a seek to its start.
type noRewind struct {
	*strings.Reader
}

func (f *noRewind) Seek(
	offset int64,
	whence int,
) (int64, error) {
	if whence == io.SeekStart {
		return 0, errors.New("no rewind")
	}

	return f.Reader.Seek(offset, whence)
}

// pipe is a file that has Seek, as an *os.File of a pipe does, and cannot
// seek.
type pipe struct {
	io.Reader
}

func (pipe) Seek(
	_ int64,
	_ int,
) (int64, error) {
	return 0, errors.New("illegal seek")
}

// countedFile is a file that counts the bytes read after its last seek:
// the bytes that the client sent after its hash.
type countedFile struct {
	*bytes.Reader
	afterSeek int
}

func (f *countedFile) Read(
	p []byte,
) (int, error) {
	n, err := f.Reader.Read(p)
	f.afterSeek += n

	return n, err
}

func (f *countedFile) Seek(
	offset int64,
	whence int,
) (int64, error) {
	f.afterSeek = 0

	return f.Reader.Seek(offset, whence)
}

// largeBody is a file of size bytes that cannot seek, and fails the test
// when a read gets more than window bytes ahead of what the server
// received: a client that holds the whole file reads all of it first.
type largeBody struct {
	s        *FilePublicTestSuite
	size     int64
	window   int64
	read     int64
	received *atomic.Int64
}

func (b *largeBody) Read(
	p []byte,
) (int, error) {
	if b.read == b.size {
		return 0, io.EOF
	}
	if ahead := b.read - b.received.Load(); ahead > b.window {
		b.s.Failf("the file was read into memory", "%d bytes ahead of the server", ahead)

		return 0, errors.New("read into memory")
	}
	n := int(min(int64(len(p)), b.size-b.read))
	clear(p[:n])
	b.read += int64(n)

	return n, nil
}

func TestFilePublicTestSuite(t *testing.T) {
	suite.Run(t, new(FilePublicTestSuite))
}
