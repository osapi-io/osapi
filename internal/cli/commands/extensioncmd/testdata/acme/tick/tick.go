// Package tick is the reconciler acme-tick.
package tick

import (
	"context"
	"time"

	"github.com/osapi-io/osapi/pkg/sdk/extension/reconciler"
)

// Reconciler is the definition of acme-tick.
var Reconciler = reconciler.Register(reconciler.Define(
	"acme-tick",
	"Does nothing each minute.",
	Reconcile,
	reconciler.Kind("Tick"),
	reconciler.Every(time.Minute),
))

// Deps is what Reconcile uses.
type Deps struct{}

// Reconcile does nothing.
func Reconcile(
	_ context.Context,
	_ Deps,
	_ reconciler.Request,
) (reconciler.Result, error) {
	return reconciler.Result{}, nil
}
