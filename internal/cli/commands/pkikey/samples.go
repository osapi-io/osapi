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

import (
	"github.com/osapi-io/osapi/internal/pki"
	"github.com/osapi-io/osapi/internal/wiring"
)

// sampleEncryptionKey is the public encryption key of the samples: of the
// hybrid suite, from the seed 0, 1, ..., 31.
var sampleEncryptionKey = func() string {
	seed := make(pki.EncryptionKey, 33)
	seed[0] = 1
	for i := range 32 {
		seed[i+1] = byte(i)
	}
	pub, err := seed.Public()
	wiring.Report(err)

	return pub
}()

var (
	sampleController = Key{
		Name: controllerName, Kind: KindSigning, Component: componentController, State: StateOK,
		File: "/var/lib/osapi/signer/controller.skey", Algorithm: "Ed25519 and ML-DSA-65",
		Approved:    true,
		Fingerprint: "SHA256:9c1f2e3d4b5a69788796a5b4c3d2e1f0a9b8c7d6e5f4a3b2c1d0e9f8a7b6c5d4",
	}
	sampleAgent = Key{
		Name: agentName, Kind: KindSigning, Component: componentAgent, State: StateOK,
		File: "/var/lib/osapi/agent/pki/agent.skey", Algorithm: "Ed25519 and ML-DSA-65",
		Approved:    true,
		Fingerprint: "SHA256:4b2a7c6d5e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b",
		MachineID:   "d530664edc1c431eb5ef1e9dfd6617a5",
		Admit: "osapi client admission admit --machine-id d530664edc1c431eb5ef1e9dfd6617a5 " +
			"--fingerprint SHA256:4b2a7c6d5e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b",
	}
	sampleJetStream = Key{
		Name:      "jetstream",
		Kind:      KindEncryption,
		Component: "nats",
		State:     StateOK,
		File:      "/var/lib/osapi/nats/pki/jetstream/jetstream.key",
		Algorithm: algAES256GCM,
		Approved:  true,
		KeyID:     "7f3a9c1e5b2d8f40",
	}
	sampleVault = Key{
		Name:      "vault:default",
		Kind:      KindEncryption,
		Component: "vault",
		State:     StateOK,
		File:      "/var/lib/osapi/signer/vault-default.key",
		Algorithm: algAES256GCM, Approved: true,
		KeyID: "b8e14a2c9d3f6071",
		Keys:  1,
	}
	sampleList = ListOutput{Items: []Key{
		sampleController,
		sampleAgent,
		{
			Name:      agentEncryptionName,
			Kind:      KindEncryption,
			Component: componentAgent,
			State:     StateOK,
			File:      "/var/lib/osapi/agent/pki/agent.kkey",
			Algorithm: "HPKE MLKEM768-P256, then AES-256-GCM",
			Approved:  true,
			PublicKey: sampleEncryptionKey,
		},
		sampleJetStream,
		sampleVault,
	}}
	sampleRotate = RotateOutput{Key: sampleVault, Values: 12, Next: vaultRotateNext}
	sampleCreate = CreateOutput{Key: sampleAgent, Next: agentCreateNext}
)
