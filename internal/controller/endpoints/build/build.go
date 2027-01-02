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

// Package build is the build endpoint group: the build keys of the fleet,
// and the signature of each build. A controller keeps the private part of
// its build key in its key directory, as it keeps the controller key, and
// signs a build for a person with build:sign. The agents check the
// signature before they install a binary.
package build

import (
	"slices"
	"strings"

	"github.com/osapi-io/osapi/pkg/sdk/extension/endpoint"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// signWith is a valid signature request, with change.
func signWith(
	change func(*SignatureRequest),
) SignatureCreateInput {
	r := SignatureRequest{
		SHA256: sampleSHA256, Extensions: slices.Clone(sampleSignature.Extensions),
	}
	change(&r)

	return SignatureCreateInput{Body: r}
}

// partsFail gives m an input that breaks each rule of the parts of a
// signature: their count, the name, the kind and the module of a part, and
// the count and the length of each list of its powers.
func partsFail(
	m *endpoint.Method,
) *endpoint.Method {
	part := func(change func(*types.ExtensionPart)) SignatureCreateInput {
		return signWith(func(r *SignatureRequest) {
			p := types.ExtensionPart{Name: "acme.backup", Module: sampleModule}
			change(&p)
			r.Parts = []types.ExtensionPart{p}
		})
	}
	m.Fails("more than 256 parts", signWith(func(r *SignatureRequest) {
		r.Parts = make([]types.ExtensionPart, 257)
		for i := range r.Parts {
			r.Parts[i] = types.ExtensionPart{Name: "acme.backup"}
		}
	})).
		Fails("a part with no name", part(func(p *types.ExtensionPart) { p.Name = "" })).
		Fails("a part name over 129 characters", part(func(p *types.ExtensionPart) {
			p.Name = strings.Repeat("a", 130)
		})).
		Fails("a part kind over 16 characters", part(func(p *types.ExtensionPart) {
			p.Kind = types.ExtensionKind(strings.Repeat("a", 17))
		})).
		Fails("a part module over 255 characters", part(func(p *types.ExtensionPart) {
			p.Module = strings.Repeat("a", 256)
		}))
	for _, l := range []struct {
		name string
		list func(*types.ExtensionPowers) *[]string
	}{
		{"reads_files", func(p *types.ExtensionPowers) *[]string { return &p.ReadsFiles }},
		{"writes", func(p *types.ExtensionPowers) *[]string { return &p.Writes }},
		{"runs", func(p *types.ExtensionPowers) *[]string { return &p.Runs }},
		{"runs_as_root", func(p *types.ExtensionPowers) *[]string { return &p.RunsAsRoot }},
		{"capabilities", func(p *types.ExtensionPowers) *[]string { return &p.Capabilities }},
		{"relaxes", func(p *types.ExtensionPowers) *[]string { return &p.Relaxes }},
		{"groups", func(p *types.ExtensionPowers) *[]string { return &p.Groups }},
		{"privileged_steps", func(p *types.ExtensionPowers) *[]string { return &p.PrivilegedSteps }},
		{"root_equivalent", func(p *types.ExtensionPowers) *[]string { return &p.RootEquivalent }},
		{"confined", func(p *types.ExtensionPowers) *[]string { return &p.Confined }},
		{"routes", func(p *types.ExtensionPowers) *[]string { return &p.Routes }},
		{"permissions", func(p *types.ExtensionPowers) *[]string { return &p.Permissions }},
		{"sends_audit_log", func(p *types.ExtensionPowers) *[]string { return &p.SendsAuditLog }},
		{"stores_secrets", func(p *types.ExtensionPowers) *[]string { return &p.StoresSecrets }},
	} {
		m.Fails("a part with more than 64 "+l.name, part(func(p *types.ExtensionPart) {
			*l.list(&p.Powers) = make([]string, 65)
		})).
			Fails("a part with one of its "+l.name+" over 512 characters",
				part(func(p *types.ExtensionPart) {
					*l.list(&p.Powers) = []string{strings.Repeat("a", 513)}
				}))
	}

	return m
}

// signConflict is the doc of the 409 of a signature.
const signConflict = "The controller has no build key that signs: make one with osapi client " +
	"build key create. Or the build has the module of an extension that a person disabled in " +
	"the fleet at the version of the module, or that an admin denied. Or a module of the build " +
	"waits for an approval: the error names each request and the command that approves it. " +
	"Or a module has no go.sum hash, which no approval covers."

// Group is the build group's definition. The routes, the spec, the CLI
// commands and their pages come from it.
var Group = endpoint.Register(endpoint.Define(
	"build", "The build keys of the fleet, and the signatures of its builds",
	endpoint.Area(types.AreaFleet),
	endpoint.SubDoc("key", "Make, rotate and revoke the keys that sign the builds of the fleet"),
	endpoint.SubDoc("signature", "Sign a build, and read the signature of a build"),
	endpoint.Title("Build API"),
	endpoint.Tag("build", "Build",
		"The build keys of the fleet, and the signature of each build that a build key "+
			"signed."),
	endpoint.Uses[Deps](),
	endpoint.Get[KeyListInput, KeyList]("keys").
		Handle(ListKeys).
		Sub("key").
		Use("list").
		ID("ListBuildKeys").
		Describe("List the build keys of the fleet").
		Explain("Returns each build key of the fleet by number: the controller that has its "+
			"private key, when the controller made it, whether that controller signs with "+
			"it, and who revoked it and when. A controller makes its key at its first "+
			"start, so the first install makes the first key.").
		Returns("The build keys of the fleet.").
		Command("List the build keys of the fleet",
			"Each build key, with the controller that has its private key. SIGNS is the\n"+
				"key that its controller signs with. A signature of a revoked key is not\n"+
				"valid, and an agent does not install its build.").
		Example("").
		Prints(sampleKeys),
	endpoint.Post[KeyCreateInput, types.BuildKey]("keycreate").
		AdminOnly().
		Handle(CreateKey).
		Sub("key").
		Use("create").
		ID("CreateBuildKey").
		Describe("Make a build key on the controller").
		Explain("Makes a build key on the controller that answers, when it has no key that "+
			"signs: a person revoked it. The private key stays in the key directory of the "+
			"controller. The key gets the next number of the fleet.").
		Returns("The build key.").
		Command("Make a build key on the controller",
			"Makes a build key when the controller has no key that signs, such as after\n"+
				"a person revoked it. A controller makes its first key at its start.").
		Example("").
		NoCheck("the controller of the lab has a key that signs, so the example is a 409").
		Prints(sampleKey).
		Errors(endpoint.Conflict(ErrHasKey, "The controller has a build key that signs: "+
			"rotate it to make a new one.")),
	endpoint.Post[KeyRotateInput, types.BuildKey]("keyrotate").
		AdminOnly().
		Handle(RotateKey).
		Sub("key").
		Use("rotate").
		Key("number").
		Action("rotate").
		ID("RotateBuildKey").
		Describe("Rotate the build key of the controller").
		Explain("Makes a new build key on the controller that answers, in place of the key "+
			"that it signs with, which the number names. The new key signs from now on, "+
			"with the next number of the fleet. The private key stays in the key directory "+
			"of the controller. The signatures of the old key stay valid until a person "+
			"revokes it.").
		Returns("The new build key.").
		Command("Rotate the build key of the controller",
			"Makes a new build key in place of the key that the controller signs with.\n"+
				"The new key signs each build from now on. The signatures of the old key\n"+
				"stay valid: revoke it to make them not valid. The step install of a host\n"+
				"takes a build of the new key after osapi cluster apply writes\n"+
				"/usr/local/bin/osapi.sig on it again.").
		Example("--number 1").
		NoCheck("a rotation changes the key that signs the builds of the lab").
		Prints(sampleKey).
		Fails("no number", KeyRotateInput{}).
		Fails("a number below 1", KeyRotateInput{Number: -1}).
		Errors(
			endpoint.NotFound(ErrNotFound, "The fleet has no build key with the number."),
			endpoint.Conflict(ErrNotSigning, "The controller does not sign with the build key."),
		),
	endpoint.Post[KeyRevokeInput, types.BuildKey]("keyrevoke").
		AdminOnly().
		Handle(RevokeKey).
		Sub("key").
		Use("revoke").
		Key("number").
		Action("revoke").
		ID("RevokeBuildKey").
		Describe("Revoke a build key of the fleet").
		Explain("Revokes the build key, with the subject of the token and the time. A "+
			"signature of the key is not valid from then on, so an agent does not install "+
			"a build that only it signed. A controller whose key is revoked signs no build "+
			"until a person makes a new key. A key that is revoked keeps its first "+
			"revocation.").
		Returns("The revoked build key.").
		Command("Revoke a build key of the fleet",
			"A signature of a revoked key is not valid, and an agent does not install\n"+
				"its build. Sign each build again with a key that signs, or make one with\n"+
				"osapi client build key create. Root reads no revocation: the step install\n"+
				"of a host takes a build of the key until osapi cluster apply writes\n"+
				"/usr/local/bin/osapi.sig on it again.").
		Example("--number 1").
		NoCheck("a revocation stops the builds of the lab that the key signed").
		Prints(sampleRevoked).
		Fails("no number", KeyRevokeInput{}).
		Fails("a number below 1", KeyRevokeInput{Number: -1}).
		Errors(endpoint.NotFound(ErrNotFound, "The fleet has no build key with the number.")),
	partsFail(endpoint.Post[SignatureCreateInput, types.BuildSignature]("sign")).
		Permission(types.PermBuildSign).
		AdminOnly().
		Handle(Sign).
		Sub("signature").
		NoCommand().
		ID("SignBuild").
		Describe("Sign a build").
		Explain("Signs the SHA-256 of a binary and each module that osapi xbuild built in, "+
			"with its version and its go.sum hash, with the build key of the controller "+
			"that answers. osapi xbuild --sign and osapi cluster apply call it for each "+
			"binary. The controller keeps the signature for the agents, which check it "+
			"before they install the binary. The answer has the public key of the build "+
			"key, and the signature of the controller key over it, so a host that trusts "+
			"the controller key can check the signature with no request. It needs "+
			"build:sign. The private key does not leave the controller. A signature proves "+
			"that a person with build:sign built the binary with these extension versions. "+
			"It does not vouch for the code of an extension. The controller signs a build only "+
			"when an admin approved each of its modules at its version with its go.sum hash: "+
			"a module with no decision gets a pending request, with the powers that parts "+
			"declares, and the answer is a 409 that names the request and the command that "+
			"approves it. Sign the build again after the approval. The controller refuses a "+
			"build with the module of an extension that a person disabled in the fleet, at the "+
			"version of the module, or that an admin denied, and names the module and the "+
			"reason.").
		Returns("The signature of the build.").
		Fails("no SHA-256", signWith(func(r *SignatureRequest) { r.SHA256 = "" })).
		Fails("a SHA-256 that is not one", signWith(func(r *SignatureRequest) { r.SHA256 = "9B74" })).
		Fails("a release over 64 characters", signWith(func(r *SignatureRequest) {
			r.Release = strings.Repeat("v", 65)
		})).
		Fails("more than 256 extensions", signWith(func(r *SignatureRequest) {
			r.Extensions = make([]types.BuildModule, 257)
			for i := range r.Extensions {
				r.Extensions[i] = sampleSignature.Extensions[0]
			}
		})).
		Fails("an extension with no module", signWith(func(r *SignatureRequest) {
			r.Extensions[0].Module = ""
		})).
		Fails("a module over 255 characters", signWith(func(r *SignatureRequest) {
			r.Extensions[0].Module = strings.Repeat("a", 256)
		})).
		Fails("an extension with no version", signWith(func(r *SignatureRequest) {
			r.Extensions[0].ModuleVersion = ""
		})).
		Fails("a version over 128 characters", signWith(func(r *SignatureRequest) {
			r.Extensions[0].ModuleVersion = strings.Repeat("v", 129)
		})).
		Fails("a hash over 128 characters", signWith(func(r *SignatureRequest) {
			r.Extensions[0].Sum = strings.Repeat("h", 129)
		})).
		Errors(
			endpoint.Conflict(ErrNoKey, signConflict),
			endpoint.Conflict(ErrDenied, signConflict),
			endpoint.Conflict(ErrPending, signConflict),
			endpoint.Conflict(ErrNoSum, signConflict),
		),
	endpoint.Get[SignatureGetInput, types.BuildSignature]("signature").
		Handle(GetSignature).
		Sub("signature").
		Use("get").
		Key("sha256").
		ID("GetBuildSignature").
		Describe("Get the signature of a build").
		Explain("Returns the signature of the binary with the SHA-256, with the public key of "+
			"the build key and the signature of the controller key over it. Its --json "+
			"output is the file that osapi install checks next to the binary.").
		Returns("The signature of the build.").
		Command("Get the signature of a build",
			"Shows who signed the build, when, with which key, and the extension\n"+
				"versions that it has. --json prints the signature that osapi install\n"+
				"checks when it is next to the binary as <binary>.sig.").
		Example("--sha256 "+sampleSHA256).
		NoCheck("the lab has no signature of the example SHA-256").
		Prints(sampleSignature).
		Fails("a SHA-256 that is not one", SignatureGetInput{SHA256: "9B74"}).
		Errors(
			endpoint.NotFound(ErrNotFound, "No build with the SHA-256 has a signature of the "+
				"fleet."),
			endpoint.Conflict(ErrRevoked, "The build key that signed the build is revoked."),
		),
))
