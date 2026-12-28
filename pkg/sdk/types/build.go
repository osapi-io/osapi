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

import "time"

// BuildModule is a module that a build has in it, with its version and its
// go.sum hash: an item of the extension list of a signature of the build.
type BuildModule struct {
	// Module is the Go module.
	Module string `json:"module" validate:"required,max=255" doc:"The Go module." example:"github.com/acme/osapi-backup"`
	// ModuleVersion is the version of the module. (devel) is a module that a
	// replace directive points to a directory.
	ModuleVersion string `json:"module_version" validate:"required,max=128" doc:"The version of the module. (devel) is a module that a replace directive points to a directory." example:"v0.4.0" label:"Module version"`
	// Sum is the go.sum hash of the module, h1:..., from the build
	// information of the binary. It is empty for a module with no hash.
	Sum string `json:"sum,omitempty" validate:"omitempty,max=128" doc:"The go.sum hash of the module, h1:..., from the build information of the binary. Absent for a module with no hash." example:"h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs=" render:"short=16"`
}

// BuildKey is a key that signs the builds of the fleet. A controller keeps
// the private key in its key directory, as it keeps the controller key, and
// the fleet keeps the public key with its number.
type BuildKey struct {
	// Number is the number of the key in the fleet: 1 for the first key, and
	// one more for each key after it.
	Number int `json:"number" doc:"The number of the key in the fleet: 1 for the first key, and one more for each key after it." example:"2"`
	// Fingerprint is the SHA-256 of the public key, which starts with the ID
	// of its suite.
	Fingerprint string `json:"fingerprint" doc:"The SHA-256 of the public key, which starts with the ID of its suite." example:"3f9a0c1d5e7b2a4c6e8f0a1b3c5d7e9f1a2b4c6d8e0f2a3b5c7d9e1f3a5b7c9d" render:"short=16"`
	// Controller is the hostname of the controller that has the private key.
	Controller string `json:"controller" doc:"The hostname of the controller that has the private key." example:"ops-01"`
	// Signs is true for the key that its controller signs with: its newest
	// key, which is not revoked.
	Signs bool `json:"signs" doc:"True for the key that its controller signs with: its newest key, which is not revoked."`
	// CreatedAt is when the controller made the key.
	CreatedAt time.Time `json:"created_at" doc:"When the controller made the key." label:"Created"`
	// RevokedAt is when a person revoked the key. It is zero for a key that
	// is not revoked.
	RevokedAt time.Time `json:"revoked_at,omitzero" doc:"When a person revoked the key. A signature of a revoked key is not valid. Absent for a key that is not revoked." label:"Revoked"`
	// RevokedBy is the subject of the token that revoked the key.
	RevokedBy string `json:"revoked_by,omitempty" doc:"The subject of the token that revoked the key. Absent for a key that is not revoked." example:"alice" label:"Revoked by"`
	// PublicKey is the public key, which starts with the ID of its suite.
	PublicKey []byte `json:"public_key" doc:"The public key, which starts with the ID of its suite." render:"-"`
}

// BuildSignature is the signature of a build by a build key of the fleet:
// the proof that a person with build:sign built this binary, with these
// extension versions.
type BuildSignature struct {
	// Key is the number of the build key that signed the build.
	Key int `json:"key" doc:"The number of the build key that signed the build." example:"2"`
	// SHA256 is the SHA-256 of the binary.
	SHA256 string `json:"sha256" doc:"The SHA-256 of the binary, in hex." example:"9b74c9897bac770ffc029102a200c5de3a1b2c4d5e6f708192a3b4c5d6e7f809" render:"short=16" label:"SHA-256"`
	// Release is the release of osapi whose attestation the signer checked
	// before it asked for the signature, such as v1.4.0. It is empty for a
	// build that is not a release.
	Release string `json:"release,omitempty" doc:"The release of osapi whose attestation the signer checked before it asked for the signature, such as v1.4.0. Absent for a build that is not a release." example:"v1.4.0" none:"not a release"`
	// Extensions are the modules that osapi xbuild built in, each with its
	// version and its go.sum hash, by module.
	Extensions []BuildModule `json:"extensions" doc:"Each module that osapi xbuild built in, with its version and its go.sum hash, by module. Empty for a build with no extension." empty:"The build has no extension."`
	// SignedBy is the subject of the token that asked for the signature.
	SignedBy string `json:"signed_by" doc:"The subject of the token that asked for the signature." example:"alice" label:"Signed by"`
	// SignedAt is when the controller signed the build.
	SignedAt time.Time `json:"signed_at" doc:"When the controller signed the build." label:"Signed"`
	// Signature is the signature of the build key.
	Signature []byte `json:"signature" doc:"The signature of the build key over the key number, the SHA-256, the release, each module, the signer and the time." render:"-"`
	// PublicKey is the public key of the build key. The fleet keeps it with
	// the key, so a signature that the fleet keeps has none.
	PublicKey []byte `json:"public_key,omitempty" doc:"The public key of the build key that signed the build." render:"-"`
	// Endorsement is the signature of the controller key over the number and
	// the public key of the build key: a host that trusts the controller key
	// trusts the build key with it.
	Endorsement []byte `json:"endorsement,omitempty" doc:"The signature of the controller key over the number and the public key of the build key, so that a host that trusts the controller key trusts the build key." render:"-"`
}
