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

package object

import (
	"io"

	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// GetInput names the object to read.
type GetInput struct {
	Name string `json:"name" validate:"required,min=1,max=255" doc:"The name of the object, as osapi client file upload stored it, such as nginx.conf" telemetry:"attr"`
	// Stream reads the content as a stream, which the caller reads and
	// closes, in place of Content.
	Stream bool `json:"stream" validate:"omitempty" doc:"Stream the content: the object has its size and no content or SHA-256, and the caller reads it"`
}

// Object is an object of the object store.
type Object struct {
	Name        string            `json:"name"         doc:"The name of the object"`
	Content     string            `json:"content"      doc:"The content of the object"`
	ContentType types.ContentType `json:"content_type" doc:"raw, or template for an object whose content is a Go template"`
	SHA256      string            `json:"sha256"       doc:"The SHA-256 of the content, in hex"`
	// Size is the length of the content of a stream.
	Size int64 `json:"size,omitempty" doc:"The length of the content of a stream, in bytes"`
	// r is the content of a stream.
	r io.ReadCloser
}

// Stream is the object name with its size, its content type and r, the
// stream of its content, as Open gives it.
func Stream(
	name string,
	size int64,
	contentType types.ContentType,
	r io.ReadCloser,
) Object {
	return Object{Name: name, Size: size, ContentType: contentType, r: r}
}

// Read reads the content of a stream.
func (o Object) Read(
	p []byte,
) (int, error) {
	return o.r.Read(p)
}

// Close closes the content of a stream.
func (o Object) Close() error {
	return o.r.Close()
}
