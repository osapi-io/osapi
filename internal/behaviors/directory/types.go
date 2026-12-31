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

package directory

// GetInput names the directory to read.
type GetInput struct {
	Path string `json:"path" validate:"required,clean_path" doc:"Absolute path of the directory" telemetry:"attr"`
}

// UpdateInput is a directory, with its mode, owner and group.
type UpdateInput struct {
	Path  string `json:"path"            validate:"required,clean_path,not_osapi_path,not_system_dir,directory_writes" doc:"Absolute path of the directory; the parents that are not there are made with 0755"                                telemetry:"attr"`
	Mode  string `json:"mode"            validate:"required,file_mode,dir_mode"                                        doc:"Permissions in octal, such as 0755 or 2770; the setgid bit (2000) is the only special bit that a directory takes"`
	Owner string `json:"owner,omitempty" validate:"omitempty,account_name"                                             doc:"User that owns the directory; root for a new one, and left as it is when empty"`
	Group string `json:"group,omitempty" validate:"omitempty,account_name"                                             doc:"Group that owns the directory; root for a new one, and left as it is when empty"`
}

// DeleteInput names the directory to remove.
type DeleteInput struct {
	Path      string `json:"path"                validate:"required,clean_path,not_osapi_path,not_system_dir,not_system_tree,directory_writes" doc:"Absolute path of the directory"                                                       telemetry:"attr"`
	Recursive bool   `json:"recursive,omitempty" validate:"omitempty"                                                                          doc:"Also remove what the directory holds; without it, only an empty directory is removed"`
}

// Entry is a directory of the host.
type Entry struct {
	Path   string `json:"path"   doc:"Absolute path of the directory"`
	Exists bool   `json:"exists" doc:"Whether the host has a directory at the path"`
	Mode   string `json:"mode"   doc:"Permissions in octal, such as 2770"`
	Owner  string `json:"owner"  doc:"User that owns the directory, or its ID when the host has no such user"`
	Group  string `json:"group"  doc:"Group that owns the directory, or its ID when the host has no such group"`
}

// Result is a directory after a write.
type Result struct {
	Path    string `json:"path"    doc:"Absolute path of the directory"`
	Changed bool   `json:"changed" doc:"Whether the host changed"`
}
