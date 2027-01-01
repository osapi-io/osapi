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

package client

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The two methods of the file group that stream their body, PostFile and
// PutFileByName, are written here by hand: the generator writes a method
// only for a JSON body. It writes their examples, which call each one with
// the arguments in the order of FormArgs in internal/sdk/gen/sdkmodel: the
// keys of the path, the query parameters but sha256, and then the file.

// Upload creates a file in the Object Store. It streams file as the body:
// no hop holds the whole file. A file that can seek, such as an *os.File,
// is hashed first, so a stored file with the same content answers with
// Changed false, and none of the file is sent. A file with other content
// is a ConflictError: Update replaces it.
func (s *FileService) Upload(
	ctx context.Context,
	name string,
	contentType types.ContentType,
	file io.Reader,
) (*Response[FileUploadResponse], error) {
	return s.stream(ctx, http.MethodPost, name, contentType, file)
}

// Update replaces a file that exists in the Object Store, as Upload streams
// it. A name that is not there is a NotFoundError: Upload creates it.
func (s *FileService) Update(
	ctx context.Context,
	name string,
	contentType types.ContentType,
	file io.Reader,
) (*Response[FileUploadResponse], error) {
	return s.stream(ctx, http.MethodPut, name, contentType, file)
}

// stream sends file as the body of the write of name, and decodes the
// answer of the write.
func (s *FileService) stream(
	ctx context.Context,
	method string,
	name string,
	contentType types.ContentType,
	file io.Reader,
) (*Response[FileUploadResponse], error) {
	path := "/api/file/" + url.PathEscape(name)
	target := path
	if contentType != "" {
		target += "?" + url.Values{"content_type": {string(contentType)}}.Encode()
	}
	resp, err := s.client.Stream(ctx, method, target, file)
	if err != nil {
		return nil, err
	}

	return decode[FileUploadResponse](method, path, resp)
}

// FileChanged is whether content differs from the file of the same name in
// the Object Store.
type FileChanged struct {
	// Name is the name of the file.
	Name string `json:"name"`
	// SHA256 is the SHA-256 of the content.
	SHA256 string `json:"sha256"`
	// Changed is true when the content differs from the stored file, or
	// no file has the name.
	Changed bool `json:"changed"`
}

// GetChanged computes the SHA-256 of the content as it reads it, and
// compares it with the SHA-256 of the stored file. Changed is true when the
// content differs, or the file does not exist yet.
func (s *FileService) GetChanged(
	ctx context.Context,
	name string,
	file io.Reader,
) (*Response[FileChanged], error) {
	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}
	sha256Hex := hex.EncodeToString(sum.Sum(nil))

	existing, err := s.Get(ctx, name)
	if err != nil {
		var notFound *NotFoundError
		if errors.As(err, &notFound) {
			return NewResponse(FileChanged{
				Name:    name,
				Changed: true,
				SHA256:  sha256Hex,
			}, nil), nil
		}

		return nil, fmt.Errorf("check file %s: %w", name, err)
	}

	return NewResponse(FileChanged{
		Name:    name,
		Changed: existing.Data.SHA256 != sha256Hex,
		SHA256:  sha256Hex,
	}, nil), nil
}
