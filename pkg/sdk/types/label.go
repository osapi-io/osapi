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

import "slices"

// LabelOwner is who owns a label key of an agent, one of its Values. The
// stored Cluster spec is the record: a key that the spec declares for the
// host of the agent is of the cluster file, and each other key is of a
// person.
type LabelOwner string

// The owners of a label key.
const (
	// LabelOwnerFile is a key that the stored Cluster spec declares for the
	// host: osapi cluster apply changes it, and agent config update refuses
	// it.
	LabelOwnerFile LabelOwner = "file"
	// LabelOwnerHand is a key that a person sets with agent config update.
	LabelOwnerHand LabelOwner = "hand"
)

// Values are each owner of a label key.
func (LabelOwner) Values() []LabelOwner {
	return []LabelOwner{LabelOwnerFile, LabelOwnerHand}
}

// Valid is whether o is one of Values.
func (o LabelOwner) Valid() bool {
	return slices.Contains(o.Values(), o)
}
