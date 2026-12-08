package wa

import (
	"context"
	"errors"
	"fmt"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"

	"github.com/fiandev/wago/internal/model"
)

// OperationsClient exposes WhatsApp client operations for app-state resync and history-sync control.
type OperationsClient interface {
	ResyncAppState(ctx context.Context, collections []string, fullSync bool) (model.AppStateResyncReport, error)
	SetSkipHistorySync(skip bool)
}

var _ OperationsClient = (*whatsmeowClient)(nil)

// ParseAppStateCollection validates a single app-state collection name.
func ParseAppStateCollection(name string) (appstate.WAPatchName, error) {
	switch name {
	case string(appstate.WAPatchCriticalBlock):
		return appstate.WAPatchCriticalBlock, nil
	case string(appstate.WAPatchCriticalUnblockLow):
		return appstate.WAPatchCriticalUnblockLow, nil
	case string(appstate.WAPatchRegularLow):
		return appstate.WAPatchRegularLow, nil
	case string(appstate.WAPatchRegularHigh):
		return appstate.WAPatchRegularHigh, nil
	case string(appstate.WAPatchRegular):
		return appstate.WAPatchRegular, nil
	default:
		return "", &model.BadRequestError{
			Message: fmt.Sprintf("unknown app-state collection: %s (expected one of: critical_block, critical_unblock_low, regular_low, regular_high, regular)", name),
		}
	}
}

// NormalizeAppStateCollections validates non-empty collection names and deduplicates them in order.
func NormalizeAppStateCollections(collections []string) ([]string, error) {
	if len(collections) == 0 {
		return nil, &model.BadRequestError{Message: "collections must not be empty"}
	}
	seen := make(map[string]struct{}, len(collections))
	out := make([]string, 0, len(collections))
	for _, name := range collections {
		if _, err := ParseAppStateCollection(name); err != nil {
			return nil, err
		}
		if _, ok := seen[name]; !ok {
			seen[name] = struct{}{}
			out = append(out, name)
		}
	}
	return out, nil
}

// ParseAppStateResyncMode parses the optional resync mode and returns true for snapshot full-sync.
func ParseAppStateResyncMode(mode *string) (bool, error) {
	if mode == nil || *mode == "incremental" {
		return false, nil
	}
	if *mode == "snapshot" {
		return true, nil
	}
	return false, &model.BadRequestError{
		Message: fmt.Sprintf("unknown resync mode: %s (expected \"incremental\" or \"snapshot\")", *mode),
	}
}

func (w *whatsmeowClient) ResyncAppState(ctx context.Context, collections []string, fullSync bool) (model.AppStateResyncReport, error) {
	normalized, err := NormalizeAppStateCollections(collections)
	if err != nil {
		return model.AppStateResyncReport{}, err
	}

	report := model.AppStateResyncReport{
		Synced:    []string{},
		Fatal:     []string{},
		Retryable: []string{},
		Skipped:   []string{},
	}

	for i, name := range normalized {
		patchName, err := ParseAppStateCollection(name)
		if err != nil {
			return model.AppStateResyncReport{}, err
		}
		err = w.client.FetchAppState(ctx, patchName, fullSync, false)
		switch classifyAppStateErr(err) {
		case "":
			report.Synced = append(report.Synced, name)
		case "fatal":
			report.Fatal = append(report.Fatal, name)
		case "not_connected":
			if i == 0 {
				return model.AppStateResyncReport{}, model.ErrNotConnected
			}
			report.Retryable = append(report.Retryable, name)
		default:
			report.Retryable = append(report.Retryable, name)
		}
	}

	report.AllSynced = len(report.Fatal) == 0 && len(report.Retryable) == 0 && len(report.Skipped) == 0
	return report, nil
}

func classifyAppStateErr(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, whatsmeow.ErrNotConnected) || errors.Is(err, whatsmeow.ErrClientIsNil) {
		return "not_connected"
	}
	var iqErr *whatsmeow.IQError
	if errors.As(err, &iqErr) && (iqErr.Code == 400 || iqErr.Code == 404) {
		return "fatal"
	}
	return "retryable"
}

func (w *whatsmeowClient) SetSkipHistorySync(skip bool) {
	w.client.ManualHistorySyncDownload = skip
}
