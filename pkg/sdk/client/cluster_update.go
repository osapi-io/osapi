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
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
)

// Update is the operation PutCluster: write the Cluster spec, from a file
// of YAML or JSON, on the revision that the caller read, or 0 when the
// controller has no spec. When the spec changed after that read, it is a
// ConflictError: get the spec again. The generator writes no method for a
// multipart form, so this one is written by hand.
func (s *ClusterService) Update(
	ctx context.Context,
	revision int,
	file io.Reader,
) (*Response[ClusterUpdateResult], error) {
	data, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	//nolint:errcheck // a write to a bytes.Buffer does not fail
	_ = writer.WriteField("revision", strconv.Itoa(revision))
	//nolint:errcheck // a write to a bytes.Buffer does not fail
	part, _ := writer.CreateFormFile("file", "cluster.yaml")
	//nolint:errcheck // a write to a bytes.Buffer does not fail
	_, _ = part.Write(data)
	_ = writer.Close()

	resp, err := s.client.Send(
		ctx,
		http.MethodPut,
		"/api/cluster",
		writer.FormDataContentType(),
		body.Bytes(),
	)
	if err != nil {
		return nil, err
	}

	return decode[ClusterUpdateResult](http.MethodPut, "/api/cluster", resp)
}
