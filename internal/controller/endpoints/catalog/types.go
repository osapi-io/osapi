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

package catalog

import (
	"maps"
	"slices"

	"github.com/osapi-io/osapi/internal/authtoken"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// GetInput is the input of get, which has none.
type GetInput struct{}

// OperationID is the operationId of an operation of the API, such as
// GetAgents. Its schema takes each operation of osapi that needs a
// permission, or the operation of an extension.
type OperationID string

// Values are each operation that needs a permission, in order.
func (OperationID) Values() []OperationID {
	ops := authtoken.Operations()
	ids := make([]OperationID, 0, len(ops))
	for _, id := range slices.Sorted(maps.Keys(ops)) {
		ids = append(ids, OperationID(id))
	}

	return ids
}

// Valid reports whether id is an operation that needs a permission.
func (id OperationID) Valid() bool {
	_, ok := authtoken.Operations()[string(id)]

	return ok
}

// Pattern is the form of the operationId of an operation of an extension,
// such as GetAcmeGreetList, which Values does not list: the extensions of a
// build are not known when osapi is built. An operationId is in Pascal case.
func (OperationID) Pattern() string { return `^[A-Z][A-Za-z0-9]*$` }

// Response is what the UI reads from the controller after sign-in:
// the behaviors, the areas, the permissions and the roles, the permission
// of each operation, the tones of the statuses and the counts, and the
// host families.
type Response struct {
	_            struct{}           `title:"Catalog" schema:"CatalogResponse"`
	Behaviors    []Behavior         `                                         json:"behaviors"     doc:"Each behavior that the API serves, and each internal behavior, in the order of the registry."`
	Areas        []Area             `                                         json:"areas"         doc:"Each area, in order, with its label."`
	Permissions  []types.Permission `                                         json:"permissions"   doc:"Each permission that osapi knows."                                                                                                                                   render:"-"`
	Roles        []Role             `                                         json:"roles"         doc:"The built-in roles, in order, with the permissions of each."`
	Operations   []Operation        `                                         json:"operations"    doc:"The permission of each operation that needs one, in the order of the operationIds."`
	StatusTones  map[string]string  `                                         json:"status_tones"  doc:"The tone of each status word, as the CLI colors it: ok, warn or err."                                                                                                render:"-"`
	CountTones   map[string]string  `                                         json:"count_tones"   doc:"The tone of a count above zero, by what it counts: ok, warn or err."                                                                                                 render:"-"`
	HostFamilies []string           `                                         json:"host_families" doc:"The host platforms that gohai names. A method's runs_on has * for any other Linux."`
	Targets      []Target           `                                         json:"targets"       doc:"The targets that name no host: each agent, or any one agent."`
	Controller   []ControllerMethod `                                         json:"controller"    doc:"Each method of an endpoint group of the Object Store area: a call of the controller that takes no target."`
	Endpoints    []Endpoint         `                                         json:"endpoints"     doc:"Each endpoint group of an extension, in the order of the registry, with the spec of each method: its route, its permission, its input fields and its output fields."`
	Collectors   []Collector        `                                         json:"collectors"    doc:"Each gohai extension of the binary, in the order of gohai, with the fields of its fact as gohai extension get gives them."`
	RenderTags   []string           `                                         json:"render_tags"   doc:"The render tags of an output field, as the CLI reads them. short= takes a number, such as short=12."`
	Outcomes     []string           `                                         json:"outcomes"      doc:"The outcomes of a host, from the best to the worst, as the CLI's summary orders them."`
}

// ControllerMethod is a method of an endpoint group of the controller.
type ControllerMethod struct {
	_ struct{} `schema:"CatalogControllerMethod"`

	Group      string           `json:"group"      doc:"The endpoint group."                    example:"file"`
	Method     string           `json:"method"     doc:"The method."                            example:"list"`
	Doc        string           `json:"doc"        doc:"What the method does, in one line."`
	Operation  OperationID      `json:"operation"  doc:"The operationId that the method calls."`
	Permission types.Permission `json:"permission" doc:"The permission that it needs."`
}

// Endpoint is an endpoint group of an extension, which the UI shows on one
// generic page from this spec.
type Endpoint struct {
	_ struct{} `schema:"CatalogEndpoint"`

	Name    string           `json:"name"             doc:"The name of the group, <vendor>.<name>."                        example:"acme.greet"`
	Title   string           `json:"title"            doc:"The title of the group, which is its name when it sets none."   example:"Greet API"`
	Doc     string           `json:"doc"              doc:"What the group is, in one line."                                example:"The greetings."`
	Area    string           `json:"area"             doc:"The area of the group."                                         example:"node"`
	Source  string           `json:"source,omitempty" doc:"Where the group comes from: its vendor and its module@version." example:"acme github.com/acme/osapi-backup@v0.4.0"`
	Methods []EndpointMethod `json:"methods"          doc:"The methods of the group, in its order."`
}

// EndpointMethod is a method of an endpoint group of an extension: its
// route, its permission, the fields of its input and the fields of its
// output.
type EndpointMethod struct {
	_ struct{} `schema:"CatalogEndpointMethod"`

	Name       string           `json:"name"                 doc:"The method."                                                                 example:"list"`
	Doc        string           `json:"doc"                  doc:"What the method does, in one line."`
	Long       string           `json:"long,omitempty"       doc:"The rest of its help."`
	HTTPMethod string           `json:"http_method"          doc:"The HTTP method of its route."                                               example:"GET"`
	Path       string           `json:"path"                 doc:"The path of its route."                                                      example:"/api/acme.greet"`
	Operation  OperationID      `json:"operation"            doc:"The operationId of the route."`
	Permission types.Permission `json:"permission,omitempty" doc:"The permission that it needs. Absent for a public method."`
	Fields     []Field          `json:"fields"               doc:"The fields of its input: each one in the path, in the query or in the body."`
	Columns    []Column         `json:"columns"              doc:"The fields of its output, as the CLI's output reads them."`
}

// Collector is a gohai extension: a collector whose fact the agent keeps
// next to its built-in facts.
type Collector struct {
	_ struct{} `schema:"CatalogCollector"`

	Name   string      `json:"name"   doc:"The name of the extension, <vendor>.<name>, which is the name of its fact." example:"acme.raid"`
	Fields []FactField `json:"fields" doc:"The fields of its fact, as gohai extension get gives them."`
}

// FactField is a field of the fact of a gohai extension.
type FactField struct {
	_ struct{} `schema:"CatalogFactField"`

	Name string `json:"name"          doc:"Its JSON name."                   example:"disks"`
	Type string `json:"type"          doc:"Its Go type."                     example:"int"`
	Doc  string `json:"doc,omitempty" doc:"What it holds, from its doc tag."`
}

// Target is a target that names no host.
type Target struct {
	_ struct{} `schema:"CatalogTarget"`

	Value string `json:"value" doc:"The target, as a method takes it." example:"_all"`
	Label string `json:"label" doc:"Its label."                        example:"All agents"`
	Doc   string `json:"doc"   doc:"What it sends the job to."`
}

// Area is one area: a section of the Behaviors page.
type Area struct {
	_ struct{} `schema:"CatalogArea"`

	Name  string `json:"name"  doc:"The name of the area."  example:"networking"`
	Label string `json:"label" doc:"The label of the area." example:"Networking"`
}

// Role is one built-in role.
type Role struct {
	_ struct{} `schema:"CatalogRole"`

	Name        types.Role         `json:"name"        doc:"The name of the role, as a token names it." example:"operator"`
	Description string             `json:"description" doc:"Who the role is for."`
	Permissions []types.Permission `json:"permissions" doc:"The permissions of the role."                                  table:"-"`
}

// Operation is the permission of one operation.
type Operation struct {
	_ struct{} `schema:"CatalogOperation"`

	ID         OperationID      `json:"id"         doc:"The operationId."`
	Permission types.Permission `json:"permission" doc:"The permission that the operation needs."`
}

// Behavior is one behavior, as the UI shows it. An internal behavior
// is in the catalog so a chain can name it, but it has no route: only
// another behavior calls it.
type Behavior struct {
	_ struct{} `schema:"CatalogBehavior"`

	Name      string   `json:"name"             doc:"The name of the behavior."                                                                                                                   example:"dns"`
	Title     string   `json:"title"            doc:"The title of the behavior."                                                                                                                  example:"DNS"`
	Area      string   `json:"area"             doc:"The area of the behavior, or empty for an internal behavior."                                                                                example:"networking"`
	Doc       string   `json:"doc"              doc:"What the behavior manages."                                                                                                                                                                     table:"-"`
	Internal  bool     `json:"internal"         doc:"Only other behaviors call it: it has no route."`
	Parent    string   `json:"parent,omitempty" doc:"The behavior that the behavior is under, such as user for sshkey."`
	Platforms []string `json:"platforms"        doc:"The platforms of the providers of the behavior."`
	Uses      []string `json:"uses"             doc:"The behaviors that the behavior calls."`
	UsedBy    []string `json:"used_by"          doc:"The behaviors that call the behavior."`
	Chain     string   `json:"chain"            doc:"The chain of the behavior, as osapi dsl chain list prints it."`
	Methods   []Method `json:"methods"          doc:"The methods of the behavior."`
	Source    string   `json:"source,omitempty" doc:"Where a behavior of an extension comes from: its vendor and its module@version, as osapi dsl behavior list shows it. Absent for a built-in." example:"acme github.com/acme/osapi-backup@v0.4.0"`
}

// Method is one method of a behavior, as the UI shows and runs it.
type Method struct {
	_ struct{} `schema:"CatalogMethod"`

	Name       string           `json:"name"                  doc:"The name of the method."                                                                                                          example:"update"`
	Kind       types.MethodKind `json:"kind"                  doc:"What the method does to a host, by the verb of its permission: read, write or action."                                            example:"write"`
	Doc        string           `json:"doc"                   doc:"What the method does."`
	Long       string           `json:"long,omitempty"        doc:"The rest of what the method does."`
	HTTPMethod string           `json:"http_method,omitempty" doc:"The HTTP method of the route. An internal behavior has no route."                                                                 example:"PUT"`
	Path       string           `json:"path,omitempty"        doc:"The path of the route."`
	Permission types.Permission `json:"permission,omitempty"  doc:"The permission of the method. An internal behavior has none."`
	Platforms  []string         `json:"platforms"             doc:"The platforms that the method runs on: those that its On limits it to, else each platform of the behavior."`
	RunsOn     []string         `json:"runs_on"               doc:"The host platforms that the method runs on, as the agent decides, and * for a Linux host whose platform gohai has no family for."`
	Input      string           `json:"input"                 doc:"The input type and its fields, a required one marked *."`
	Output     string           `json:"output"                doc:"The output type and its fields."`
	Fields     []Field          `json:"fields"                doc:"The fields of the input."`
	Columns    []Column         `json:"columns"               doc:"The fields of the rows that the method answers, as the CLI's output reads them."`
	Calls      []Call           `json:"calls"                 doc:"The calls that the examples of the method make to other behaviors."`
	Examples   []Example        `json:"examples"              doc:"The examples of the method."`
	Disruptive bool             `json:"disruptive,omitempty"  doc:"The method can interrupt a host, such as a reboot."`
	Disruption string           `json:"disruption,omitempty"  doc:"What the method interrupts."`
}

// Field is one input field of a method: a field of the form of a
// step.
type Field struct {
	_ struct{} `schema:"CatalogField"`

	Name     string          `json:"name"              doc:"The json name of the field."                                                         example:"servers"`
	In       types.FieldIn   `json:"in"                doc:"Where the field goes in the request: path, query or body."                           example:"body"    validate:"enum"`
	Kind     types.FieldKind `json:"kind"              doc:"How a form takes the value: string, number, bool, list, object or text."             example:"list"    validate:"enum"`
	Required bool            `json:"required"          doc:"The request needs the field."`
	Doc      string          `json:"doc"               doc:"What the field is."`
	Options  []string        `json:"options,omitempty" doc:"The values that the field takes: those of its type with enum, or of its oneof rule."`
	Secret   bool            `json:"secret,omitempty"  doc:"The field is a secret."`
}

// Column is one field of the rows that a method answers, as the
// CLI's output shows it: its label, its render tag, such as bytes, the text
// for no value, the text in front of a value, and the decimals of a number.
// A field that holds an object or a list of objects has the columns of the
// object, so the UI shows it as the CLI does, with no card of its own.
type Column struct {
	_ struct{} `schema:"CatalogColumn"`

	Name     string           `json:"name"               doc:"The json name of the field."                                        example:"total"`
	Label    string           `json:"label"              doc:"The label of the field."                                            example:"Total"`
	Doc      string           `json:"doc"                doc:"What the field is."`
	Render   string           `json:"render,omitempty"   doc:"The render tag of the field, such as bytes."                        example:"bytes"`
	None     string           `json:"none,omitempty"     doc:"The text of the field when it has no value, from its none tag."     example:"none"`
	Prefix   string           `json:"prefix,omitempty"   doc:"The text in front of each value of the field, from its prefix tag." example:":"`
	Decimals int              `json:"decimals,omitempty" doc:"The decimals that a number of the field prints with."               example:"2"`
	Kind     types.ColumnKind `json:"kind"               doc:"What the field holds: value, values, object or list."               example:"value" validate:"enum"`
	Columns  []Column         `json:"columns,omitempty"  doc:"The columns of an object, or of a list of objects."`
}

// Call is one call that a method makes to another behavior, with the
// calls that it makes in turn, as the examples of the method record them.
type Call struct {
	_ struct{} `schema:"CatalogCall"`

	Behavior string `json:"behavior"        doc:"The behavior that is called."   example:"package"`
	Method   string `json:"method"          doc:"The method that is called."     example:"get"`
	Calls    []Call `json:"calls,omitempty" doc:"The calls that the call makes."`
}

// Example is one example of a method: what it does, its input and
// its output. A secret of an input is [redacted].
type Example struct {
	_ struct{} `schema:"CatalogExample"`

	Doc    string `json:"doc"              doc:"What the example does."`
	Input  any    `json:"input"            doc:"The input of the example."`
	Output any    `json:"output,omitempty" doc:"The output of the example."`
}
