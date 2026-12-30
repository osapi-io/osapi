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

package extensioncmd

import (
	"github.com/osapi-io/osapi/internal/behavior/collectors"
	"github.com/osapi-io/osapi/internal/guide"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// The kinds of an extension, as the flag of create takes them.
const (
	kindBehavior   = string(types.ExtensionBehavior)
	kindEndpoint   = string(types.ExtensionEndpoint)
	kindReconciler = string(types.ExtensionReconciler)
	kindSink       = string(types.ExtensionSink)
	kindVault      = string(types.ExtensionVault)
	kindCollector  = string(types.ExtensionCollector)
)

// GenerateInput is the extension module to run the generators in.
type GenerateInput struct {
	Dir string `json:"dir" validate:"required" doc:"A directory of the extension module, such as the directory of its go.mod" default:"."`
}

// GenerateOutput is what the generators wrote, and the steps after it.
type GenerateOutput struct {
	_      struct{} `title:"Generate"`
	Module string   `                 json:"module"`
	Dir    string   `                 json:"dir"`
	// OSAPI is the osapi that the program of the generators linked: the
	// version that the module requires, or the directory of its replace.
	OSAPI string `json:"osapi" label:"osapi"`
	// Parts are the parts that the packages of the module register.
	Parts []Part `json:"parts"`
	// Generated is each gen package of the module after the run, or none
	// when no part has generated code, such as a reconciler.
	Generated []string `json:"generated" none:"nothing to generate"`
	Next      []Step   `json:"next"`
}

// Part is a part that the module registers: its kind and its name.
type Part struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// Step is a step after the run.
type Step struct {
	Step string `json:"step"`
}

// ListInput is the input of list, which has none.
type ListInput struct{}

// ListOutput is each extension of this binary.
type ListOutput struct {
	_     struct{}          `title:"Extensions"`
	Items []types.Extension `                   json:"items"`
}

// GetInput names the extension to show.
type GetInput struct {
	Name string `json:"name" validate:"required" doc:"The extension, <vendor>.<name>, from osapi extension list"`
}

// GetOutput is one extension of this binary: its item, whether it needs the
// privileges of root, the fields and the reads of the fact of a collector,
// the powers that its definition declares, and the commands that show the
// rest of it.
type GetOutput struct {
	_             struct{}            `title:"Extension"`
	Name          string              `                  json:"name"`
	Kind          types.ExtensionKind `                  json:"kind"`
	Module        string              `                  json:"module"`
	ModuleVersion string              `                  json:"module_version"`
	Sum           string              `                  json:"sum,omitempty"`
	SumStatus     types.SumStatus     `                  json:"sum_status"`
	// Privileged is whether the part needs the privileges of root: a
	// behavior that reaches root, or a collector with a read that only root
	// can do.
	Privileged bool `json:"privileged"`
	// Fields and Reads are of the fact of a collector, as gohai describes it.
	Fields []collectors.Field `json:"fields,omitempty"`
	Reads  []collectors.Reads `json:"reads,omitempty"`
	// Powers are what the definition of the part declares: osapi xbuild
	// reads them, and a request for the approval of its module shows them.
	Powers types.ExtensionPowers `json:"powers"`
	// More are the commands that show the rest of the part.
	More []Step `json:"more"`
}

// SpecInput is the input of spec get, which has none.
type SpecInput struct{}

// SpecOutput is each part of an extension, by kind.
type SpecOutput struct {
	Kinds []guide.Section `json:"kinds" table:"sections"`
}

// ValidateInput is the input of validate, which has none.
type ValidateInput struct{}

// ValidateOutput is each problem of each extension of this binary, and the
// fix of each rule that one breaks, by its kind and its rule.
type ValidateOutput struct {
	_          struct{}       `title:"Validation"`
	Extensions int            `                   json:"extensions"`
	Valid      bool           `                   json:"valid"`
	Problems   []Problem      `                   json:"problems,omitempty"`
	Fixes      map[string]any `                   json:"fixes,omitempty"`
}

// Problem is a rule that an extension breaks.
type Problem struct {
	Extension string `json:"extension"`
	Kind      string `json:"kind"`
	// Method is the method of a behavior or a group that the rule is about,
	// or "".
	Method  string `json:"method,omitempty"`
	Rule    string `json:"rule"`
	Message string `json:"message"`
	Fix     string `json:"fix"              table:"-"`
}

// CreateInput is the extension module to write.
type CreateInput struct {
	Name string `json:"name" validate:"required"                                                         doc:"The name of the extension, <vendor>.<name>, such as acme.hello"`
	Kind string `json:"kind" validate:"required,oneof=behavior endpoint reconciler sink vault collector" doc:"The kind of the extension: behavior, endpoint, reconciler, sink, vault or collector"`
	Dir  string `json:"dir"  validate:"omitempty"                                                        doc:"The directory to write, which has no go.mod (default: <vendor>-<name>)"`
	// Module is the path of the module.
	Module string `json:"module" validate:"omitempty" doc:"The module path of the extension (default: example.com/<vendor>/osapi-<name>, or gohai-<name> for a collector)"`
	// OSAPIVersion and OSAPIPath are the osapi that the module requires.
	OSAPIVersion string `json:"osapi_version" validate:"omitempty" doc:"The version of osapi that the module requires (default: the version of this osapi)"`
	OSAPIPath    string `json:"osapi_path"    validate:"omitempty" doc:"A checkout of osapi, which the module uses with a replace directive"`
}

// CreateOutput is the module that create wrote, and the steps after it.
type CreateOutput struct {
	_      struct{} `title:"Create"`
	Name   string   `               json:"name"`
	Kind   string   `               json:"kind"`
	Module string   `               json:"module"`
	Dir    string   `               json:"dir"`
	Files  []string `               json:"files"`
	Next   []Step   `               json:"next"`
}
