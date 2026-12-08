package app

import (
	"context"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

// featureClient asserts that a connected client implements the per-feature
// interface T. Clients that lack the feature yield a 501 DeferredError.
func featureClient[T any](c wa.SessionClient, feature string) (T, error) {
	fc, ok := c.(T)
	if !ok {
		var zero T
		return zero, &model.DeferredError{Feature: feature, Reason: "not supported by the active WhatsApp client"}
	}
	return fc, nil
}

// initFeatures sets up per-feature state owned by feature files.
func (a *App) initFeatures() {
	a.initOperations()
	a.initStoreEvents()
	a.initNATS()
}

// startFeatureWorkers launches background workers owned by feature files.
func (a *App) startFeatureWorkers(ctx context.Context) {
	a.startScheduler(ctx)
	a.startNATS(ctx)
}

// stopFeatures releases resources owned by feature files.
func (a *App) stopFeatures() {
	a.stopNATS()
}
