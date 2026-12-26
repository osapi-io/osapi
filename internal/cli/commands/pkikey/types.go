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

package pkikey

// The kinds of key.
const (
	// KindSigning is a key that signs, such as the controller's.
	KindSigning = "signing"
	// KindEncryption is a key that encrypts, such as the JetStream store's.
	KindEncryption = "encryption"
)

// The states of a key.
const (
	// StateOK is a key that osapi read.
	StateOK = "ok"
	// StateNotMade is a key whose file is not there, as on a host where its
	// component has not started.
	StateNotMade = "not made"
	// StateOff is the JetStream key when the config sets no key_file: the
	// store is not encrypted.
	StateOff = "off"
	// StateNoAccess is a key whose file this user cannot read, such as a
	// private key of the agent for a person in the group of its directory.
	// The row shows that the key is there.
	StateNoAccess = "no access"
)

// ListInput is the input of list, which has none.
type ListInput struct{}

// GetInput names a key.
type GetInput struct {
	Name string `json:"name" validate:"required,max=64" doc:"The name of the key, as list shows it, such as controller, agent, jetstream or vault:default."`
}

// CreateInput names the key to make.
type CreateInput struct {
	Name string `json:"name" validate:"required,max=64" doc:"The name of the key, as list shows it, such as jetstream or vault:default."`
}

// RotateInput names the key to rotate, and for the JetStream key the file
// of the new key.
type RotateInput struct {
	Name    string `json:"name"     validate:"required,max=64"   doc:"The name of the key, as list shows it: agent, controller, jetstream, or a vault key such as vault:default."`
	KeyFile string `json:"key_file" validate:"jetstream_new_key" doc:"The file of the new JetStream key, 32 bytes as hex, as openssl rand -hex 32 writes it. Only the jetstream key takes it."`
}

// ListOutput is each key.
type ListOutput struct {
	Items []Key `json:"items"`
}

// CreateOutput is the key that create made, and the steps after it.
type CreateOutput struct {
	_    struct{} `title:"Created"`
	Key  Key      `                json:"key"`
	Next []Step   `                json:"next"`
}

// Step is a step after a create or a rotation.
type Step struct {
	Step string `json:"step"`
}

// RotateOutput is the key after a rotation, and, for a vault, how many
// values the new key encrypted again, or, for the JetStream store, what the
// new key encrypts.
type RotateOutput struct {
	_         struct{} `title:"Rotated"`
	Key       Key      `                json:"key"`
	Values    int      `                json:"values,omitempty"`
	NextKey   string   `                json:"next_key,omitempty"  doc:"The fingerprint of the key that the controller switches to, for a rotation of the controller's key."`
	Streams   int      `                json:"streams,omitempty"   doc:"The streams and KV buckets that a rotation of the JetStream key copied to the new key."`
	Messages  uint64   `                json:"messages,omitempty"  doc:"The messages of those streams."`
	Consumers int      `                json:"consumers,omitempty" doc:"The consumers of those streams."`
	Next      []Step   `                json:"next"`
}

// Key is a key of osapi on this host as list and get show it. It never
// holds a secret: a public key shows its fingerprint, and a secret key its
// ID, the first 16 hex digits of its SHA-256.
type Key struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"                  doc:"signing or encryption."`
	Component   string `json:"component"             doc:"The component that uses the key: controller, agent, nats or vault."`
	State       string `json:"state"                 doc:"ok; not made, when the component has not made it on this host; off, for a JetStream store with no key; no access, for a file that this user cannot read; or unreadable, with the reason."`
	File        string `json:"file"                  doc:"The file of the key, or $NAME for a vault key in an environment variable."                                                                                                                table:"-"`
	Algorithm   string `json:"algorithm"             doc:"The algorithm of the key, from the suite of a signing or encryption key, or AES-256-GCM."`
	Approved    bool   `json:"approved"              doc:"Whether FIPS 140-3 approves the algorithm of the key."`
	Fingerprint string `json:"fingerprint,omitempty" doc:"The SHA-256 fingerprint of a public key. The agent's covers its signing and its encryption key, as its admission does."                                                                   table:"-"`
	PublicKey   string `json:"public_key,omitempty"  doc:"The public encryption key, with its suite ID, in base64url."                                                                                                                              table:"-" label:"Public key"`
	KeyID       string `json:"key_id,omitempty"      doc:"The ID of a secret key: the first 16 hex digits of its SHA-256."                                                                                                                                    label:"Key ID"`
	Keys        int    `json:"keys,omitempty"        doc:"The number of keys in a vault's key file. More than one is a rotation that did not finish: rotate again."                                                                                 table:"-"`
	Admit       string `json:"admit,omitempty"       doc:"The command that admits this machine, for the agent's key."                                                                                                                               table:"-" label:"To admit"`
	MachineID   string `json:"machine_id,omitempty"  doc:"The machine ID of this machine, which its admission and the Cluster spec name, for the agent's key."                                                                                      table:"-" label:"Machine ID"`
}
