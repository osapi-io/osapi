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

package types

// Permission represents a fine-grained resource:verb permission.
// Permissions use the format "resource:verb" (e.g., "status:read",
// "command:execute").
type Permission string

// ExtensionPermission is the form of the permission of a part of an
// extension, <vendor>.<name>:<verb>, such as acme.hello:read. Values does not
// list it, because the extensions of a build are not known when osapi is
// built.
const ExtensionPermission = `^[a-z][a-z0-9]*\.[a-z][a-z0-9]*:[a-z]+$`

// Pattern is ExtensionPermission: the spec takes a value of Values, or a
// permission of an extension.
func (Permission) Pattern() string { return ExtensionPermission }

// Role represents a built-in RBAC role name.
type Role string
