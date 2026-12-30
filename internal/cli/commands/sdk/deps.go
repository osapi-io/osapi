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

package sdk

import (
	"reflect"

	"github.com/osapi-io/osapi/pkg/sdk/client"
	"github.com/osapi-io/osapi/pkg/sdk/extension"
	"github.com/osapi-io/osapi/pkg/sdk/types"
)

// Deps is what the sdk commands read: the SDK's description of itself.
type Deps struct {
	// Types are the types for values, types.All in the binary.
	Types func() []types.TypeSpec
	// Services are the services of the client, client.Services in the binary.
	Services func() []client.ServiceSpec
	// Packages are the packages of the extension kit, extension.Packages in
	// the binary.
	Packages func() []extension.PackageSpec
	// Runtime are the packages of the kit for generated code only, which
	// validate checks, extension.Runtime in the binary.
	Runtime func() []extension.PackageSpec
	// Structs are the config and the input of each method of the binary,
	// whose validate tags validate reads.
	Structs func() []reflect.Type
}
