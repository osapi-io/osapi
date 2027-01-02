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

// Package file is the endpoint group for the files in the Object Store:
// what a deploy writes to a host.
package file

import (
	"errors"
	"net/http"
	"strings"

	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

var (
	// ErrNotFound is a file that is not there.
	ErrNotFound = errors.New("file not found")
	// ErrExists is a file that exists with other content.
	ErrExists = errors.New("file exists with other content")
	// ErrProtected is a file that osapi owns.
	ErrProtected = errors.New("file is protected")
	// ErrNoStore is a controller with no Object Store.
	ErrNoStore = errors.New("the Object Store is not configured")
	// ErrNoState is a controller with no file state KV.
	ErrNoState = errors.New("the file state KV is not configured")
	// ErrStoreFull is an Object Store at its max_bytes.
	ErrStoreFull = errors.New("the Object Store is full")
	// ErrBody is a body that is not a file to store: over the limit, empty,
	// with another SHA-256 than the query, or a template that does not
	// check.
	ErrBody = errors.New("the body is not a valid file")
)

// notAContentType is a content type that the API refuses, for the Fails of
// the upload and the update.
const notAContentType = "zip"

// noStore503 is the 503 of each method, when the controller has no Object
// Store.
var noStore503 = endpoint.Unavailable(ErrNoStore,
	"The Object Store is not configured on the controller.")

// body400 is the 400 of a write whose body is not a file to store.
var body400 = endpoint.Invalid(
	ErrBody,
	"The request is not valid, or the body is over the upload limit, empty, has another SHA-256 than the query, or is a template that does not check.",
)

// full507 is the 507 of a write, when the Object Store is at its max_bytes.
var full507 = endpoint.InsufficientStorage(ErrStoreFull,
	"The Object Store is at its max_bytes. Delete a file that no deploy needs to free room.")

// Group is the file group's definition.
var Group = endpoint.Register(endpoint.Define(
	"file",
	"Manage the files in the Object Store",
	endpoint.Area(types.AreaObjectStore),
	// objectstore, not file: file is the behavior that writes files on a host.
	endpoint.Resource("objectstore"),
	endpoint.SubDoc("stale", "Read the deployments whose file changed since"),
	endpoint.Title("File Management API"),
	endpoint.Tag("file_operations", "File", "Object Store file management operations."),
	endpoint.Uses[Deps](),
	endpoint.Get[ListInput, ListResponse]("list").
		Handle(List).
		ID("GetFiles").
		Describe("List stored files").
		Explain("List all files stored in the Object Store.").
		Returns("List of stored files.").
		Command("List stored files", "").
		Example("").
		Prints(sampleList).
		Example("--json").
		Errors(noStore503),
	endpoint.Post[UploadInput, UploadResponse]("upload").
		// A deploy writes the content of a stored file to a host as root, so a
		// change to a stored file is a change to what the next deploy writes.
		AdminOnly().
		Fails("no file", UploadInput{Name: sampleName}).
		Fails("a name over 255 characters", UploadInput{Name: long}).
		Fails("a content type that is not raw or template", UploadInput{Name: sampleName, ContentType: notAContentType}).
		Fails("a SHA-256 that is not 64 hex characters", UploadInput{Name: sampleName, Sha256: "abc"}).
		Handle(Upload).
		ID("PostFile").
		Describe("Upload a file").
		Explain("Upload a file to the Object Store. The body is the file, which the controller "+
			"streams to the store: a body over controller.api.max_upload, an empty body, or a body "+
			"with another SHA-256 than the query is 400, and the store keeps no part of it.").
		Returns("The file is new.").
		Status(http.StatusCreated).
		Location("name").
		Answers(http.StatusOK, "The file exists with the same content. Nothing changed.").
		Errors(
			endpoint.Conflict(ErrExists,
				"The file exists with different content. Replace it with PUT /api/file/{name}."),
			endpoint.Forbidden(ErrProtected, "The file is an osapi file, which a caller cannot write."),
			body400,
			noStore503,
			full507,
		).
		Command("Upload a file to the Object Store",
			"The command streams the file to the controller, with its SHA-256 in the\n"+
				"query. An upload of the same content changes nothing (`Changed: false`), and\n"+
				"the controller does not read the body. If the file exists with different\n"+
				"content, the command rejects the upload with 409 Conflict. `file update`\n"+
				"replaces the file.").
		Example("--name app.conf --file /tmp/app.conf").
		Prints(sampleUpload).
		Check("client file get", "--name app.conf",
			"name", sampleName, "sha256", "{out.sha256}", "size", "{out.size}", "content_type", "raw").
		Example("--name app.conf.tmpl --file /tmp/app.conf.tmpl --content-type template").
		Prints(sampleUploadTemplate).
		Check("client file get", "--name app.conf.tmpl",
			"name", "app.conf.tmpl", "sha256", "{out.sha256}", "content_type", "template"),
	endpoint.Get[GetInput, InfoResponse]("get").
		Fails("a name over 255 characters", GetInput{Name: long}).
		Handle(Get).
		ID("GetFileByName").
		Describe("Get file metadata").
		Explain("Get metadata for a specific file in the Object Store.").
		Returns("The metadata of the file.").
		Command("Get file metadata", "").
		Example("--name app.conf").
		Prints(sampleInfo).
		Example("--name app.conf --json").
		Errors(endpoint.NotFound(ErrNotFound, "File not found."), noStore503),
	endpoint.Put[UpdateInput, UploadResponse]("update").
		AdminOnly().
		Handle(Update).
		ID("PutFileByName").
		Describe("Replace a file").
		Explain("Replace a file that exists in the Object Store. A name that is not there is "+
			"404: upload creates it. The body is the file, as the upload streams it, and the file "+
			"before stays when the body is refused.").
		Returns("The file after the update. changed says whether its content changed.").
		Command("Replace a file in the Object Store",
			"The command streams the new content of a stored file, with its SHA-256 in\n"+
				"the query. The same content changes nothing (`Changed: false`), and the\n"+
				"controller does not read the body. A name that is not there is refused\n"+
				"with 404: `file upload` creates it.").
		Example("--name app.conf --file /tmp/app.conf").
		Prints(sampleUpload).
		Check("client file get", "--name app.conf",
			"name", sampleName, "sha256", "{out.sha256}", "content_type", "raw").
		Fails("no file", UpdateInput{Name: sampleName}).
		Fails("a name over 255 characters", UpdateInput{Name: long}).
		Fails("a content type that is not raw or template", UpdateInput{Name: sampleName, ContentType: notAContentType}).
		Fails("a SHA-256 that is not 64 hex characters", UpdateInput{Name: sampleName, Sha256: "abc"}).
		Errors(
			endpoint.NotFound(ErrNotFound, "No file has that name. Upload it with POST /api/file/{name}."),
			endpoint.Forbidden(ErrProtected, "The file is an osapi file, which a caller cannot write."),
			body400,
			noStore503,
			full507,
		),
	endpoint.Delete[DeleteInput, struct{}]("delete").
		AdminOnly().
		Fails("a name over 255 characters", DeleteInput{Name: long}).
		Handle(Delete).
		ID("DeleteFileByName").
		Describe("Delete a file").
		Explain("Delete a file from the Object Store.").
		Returns("File deleted.").
		Status(http.StatusNoContent).
		Errors(
			endpoint.NotFound(ErrNotFound, "File not found."),
			endpoint.Forbidden(ErrProtected, "The file is an osapi file, which a caller cannot delete."),
			noStore503,
		).
		Command("Delete a file from the Object Store", "").
		Example("--name app.conf").
		CheckFails("client file get", "--name app.conf", "not found").
		Example("--name app.conf --json").
		CheckFails("client file get", "--name app.conf", "not found"),
	endpoint.Get[StaleInput, StaleDeploymentsResponse]("stale").
		Handle(Stale).
		Sub("stale").
		Use("list").
		ID("GetFileStale").
		Describe("List stale file deployments").
		Explain("Returns deployments where the source object in the Object Store has been "+
			"updated since the file was last deployed. Controller-only check that compares "+
			"state KV SHA-256 hashes against current object content.").
		Returns("The stale deployments.").
		Command("List stale file deployments",
			"The list shows the deployments whose object changed after the last\n"+
				"deploy. Those are the files that you must deploy again.").
		Example("").
		Prints(sampleStale).
		Example("--json").
		Errors(
			noStore503,
			endpoint.Unavailable(ErrNoState, "The Object Store or the file state KV is not configured."),
		),
))

// long is a name over the 255 characters a file name may have, for the
// inputs that Fails declares.
var long = strings.Repeat("a", 256)
