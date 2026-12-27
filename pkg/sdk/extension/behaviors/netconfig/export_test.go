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

package netconfig

// ExportDestroyCheckpoint exposes destroyCheckpoint for testing.
var ExportDestroyCheckpoint = destroyCheckpoint

// ExportNewDebian exposes newDebian for testing.
var ExportNewDebian = newDebian

// ExportNewFiles exposes newFiles for testing.
var ExportNewFiles = newFiles

// ExportFiles is the netplan files of osapi, for testing.
type ExportFiles = files

// ExportFile is one netplan file of osapi, for testing.
type ExportFile = file

// ExportDefinition is a definition as netplan status reports it, for
// testing.
type ExportDefinition = definition

// ExportSection exposes section for testing.
var ExportSection = section

// ExportOthers exposes the others of a definition for testing.
func ExportOthers(
	d ExportDefinition,
	name string,
) string {
	return d.others(name)
}

// ExportNewLinux exposes newLinux for testing.
var ExportNewLinux = newLinux

// ExportNMFields exposes nmFields for testing.
var ExportNMFields = nmFields
