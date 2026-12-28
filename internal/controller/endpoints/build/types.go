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

package build

import "github.com/osapi-io/osapi/pkg/sdk/types"

// KeyListInput is the input of the list of the keys, which has none.
type KeyListInput struct{}

// KeyList is each build key of the fleet, by number.
type KeyList struct {
	_ struct{} `schema:"BuildKeyList"`

	Items      []types.BuildKey `json:"items"       doc:"Each build key of the fleet, by number." empty:"The fleet has no build key: a controller makes its key at its start."`
	TotalItems int              `json:"total_items" doc:"The number of the keys."`
}

// KeyCreateInput is the input of the make of a key, which has none.
type KeyCreateInput struct{}

// KeyRotateInput names the build key to rotate.
type KeyRotateInput struct {
	Number int `json:"number" in:"path" validate:"required,min=1" doc:"The number of the build key that the controller signs with, as osapi client build key list gives it." example:"2"`
}

// KeyRevokeInput names the build key to revoke.
type KeyRevokeInput struct {
	Number int `json:"number" in:"path" validate:"required,min=1" doc:"The number of the build key, as osapi client build key list gives it." example:"2"`
}

// SignatureCreateInput is the build to sign.
type SignatureCreateInput struct {
	Body SignatureRequest `json:"body" in:"body" validate:"required"`
}

// SignatureRequest is the SHA-256 of a binary, its release, and the modules
// that osapi xbuild built in.
type SignatureRequest struct {
	SHA256     string                `json:"sha256"            validate:"required,sha256_hex" doc:"The SHA-256 of the binary, in hex."                                                                                                                                                                                        example:"9b74c9897bac770ffc029102a200c5de3a1b2c4d5e6f708192a3b4c5d6e7f809"`
	Release    string                `json:"release,omitempty" validate:"omitempty,max=64"    doc:"The release of osapi whose attestation the caller checked, such as v1.4.0. Empty for a build that is not a release."                                                                                                       example:"v1.4.0"`
	Extensions []types.BuildModule   `json:"extensions"        validate:"max=256,dive"        doc:"Each module that osapi xbuild built in, with its version and its go.sum hash. Empty for a build with no extension."`
	Parts      []types.ExtensionPart `json:"parts,omitempty"   validate:"max=256,dive"        doc:"Each extension of the modules, with its module and the powers that its definition declares, as osapi xbuild put them in the build information of the binary. A module that waits for an approval shows them to the admin."`
}

// SignatureGetInput names the build whose signature to get.
type SignatureGetInput struct {
	SHA256 string `json:"sha256" in:"path" validate:"required,sha256_hex" doc:"The SHA-256 of the binary, in hex." example:"9b74c9897bac770ffc029102a200c5de3a1b2c4d5e6f708192a3b4c5d6e7f809"`
}
