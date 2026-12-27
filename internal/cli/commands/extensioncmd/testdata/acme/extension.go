// Package acme is the extension acme of osapi: the behavior acme.hello,
// the endpoint group acmegreet and the reconciler acme-tick. osapi xbuild
// --with example.com/acme compiles each part in.
package acme

import (
	_ "example.com/acme/greet/gen"
	_ "example.com/acme/hello/gen"
	_ "example.com/acme/tick"
)
