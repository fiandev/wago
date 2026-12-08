package app

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/store"
)

const dueScheduledBatchLimit = 50

func (a *App) startScheduler(ctx context.Context) {
	if a.DB == nil {
		return
	}
	done := make(chan struct{})
	a.schedMu.Lock()
	a.schedDone = done
	a.schedMu.Unlock()

	go a.RunScheduler(ctx, done)
}

func (a *App) stopScheduler() {
	a.schedMu.Lock()
	done := a.schedDone
	a.schedDone = nil
	a.schedMu.Unlock()

	if done != nil {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
	if a.DB != nil {
		resetCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if n, err := a.DB.ResetSendingScheduled(resetCtx); err != nil {
			if a.Logger != nil {
				a.Logger.Warn("reset sending scheduled rows on shutdown failed", "error", err)
			}
		} else if n > 0 && a.Logger != nil {
			a.Logger.Info("reset in-flight scheduled rows to pending on shutdown", "count", n)
		}
	}
}

// RunScheduler polls scheduled_messages on SCHEDULER_POLL_MS and dispatches due rows until ctx is cancelled.
func (a *App) RunScheduler(ctx context.Context, done chan struct{}) {
	if done != nil {
		defer close(done)
	}
	if a.DB == nil {
		return
	}

	if n, err := a.DB.ResetSendingScheduled(ctx); err != nil {
		if a.Logger != nil {
			a.Logger.Warn("reset stale sending scheduled rows on startup failed", "error", err)
		}
	} else if n > 0 && a.Logger != nil {
		a.Logger.Info("reset stale sending scheduled rows to pending on startup", "count", n)
	}

	poll := a.Config.SchedulerPoll
	if poll <= 0 {
		poll = time.Second
	}
	ticker := time.NewTicker(poll)
	defer ticker.Stop()

	if a.Logger != nil {
		a.Logger.Info("scheduled-send dispatcher started", "poll_ms", poll.Milliseconds())
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := a.processDueScheduled(ctx); err != nil && ctx.Err() == nil && a.Logger != nil {
				a.Logger.Warn("scheduled-send tick failed", "error", err)
			}
		}
	}
}

func (a *App) processDueScheduled(ctx context.Context) error {
	due, err := a.DB.DuePendingScheduled(ctx, dueScheduledBatchLimit)
	if err != nil {
		return err
	}
	for _, row := range due {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		claimed, err := a.DB.ClaimScheduled(ctx, row.ID)
		if err != nil {
			return err
		}
		if !claimed {
			continue
		}
		if a.Metrics != nil {
			a.Metrics.SchedulerClaimedTotal.Inc()
		}

		resp, sendErr := a.DispatchSend(ctx, row.SessionID, row.Endpoint, []byte(row.Body))
		if sendErr == nil {
			msgID := ""
			if resp.MessageID != nil {
				msgID = *resp.MessageID
			}
			if err := a.DB.MarkScheduledSent(ctx, row.ID, msgID); err != nil && a.Logger != nil {
				a.Logger.Warn("scheduled message sent but mark_sent failed", "id", row.ID, "message_id", msgID, "error", err)
			}
			a.broadcastRawEvent(row.SessionID, string(model.EventScheduledSent), map[string]any{
				"schedule_id": row.ID,
				"endpoint":    row.Endpoint,
				"send_at":     row.SendAt,
				"message_id":  resp.MessageID,
				"to":          resp.To,
			})
			continue
		}

		if ctx.Err() != nil {
			// Leave row in `sending` so stopScheduler resets it to `pending` for retry after restart.
			return ctx.Err()
		}

		if err := a.DB.MarkScheduledFailed(ctx, row.ID, sendErr.Error()); err != nil && a.Logger != nil {
			a.Logger.Warn("scheduled message failed and mark_failed failed", "id", row.ID, "error", err)
		}
		a.broadcastRawEvent(row.SessionID, string(model.EventScheduledFailed), map[string]any{
			"schedule_id": row.ID,
			"endpoint":    row.Endpoint,
			"send_at":     row.SendAt,
			"error":       sendErr.Error(),
		})
	}
	return nil
}

// ListScheduled returns scheduled messages filtered by optional sessionID and status.
func (a *App) ListScheduled(ctx context.Context, sessionID, status string) (model.ScheduledListResponse, error) {
	rows, err := a.DB.ListScheduled(ctx, sessionID, status)
	if err != nil {
		return model.ScheduledListResponse{}, err
	}
	msgs := make([]model.ScheduledMessage, len(rows))
	for i, r := range rows {
		msgs[i] = rowToScheduledMessage(r)
	}
	return model.ScheduledListResponse{
		Messages: msgs,
		Count:    len(msgs),
	}, nil
}

// CancelScheduled cancels a pending scheduled message belonging to sessionID.
func (a *App) CancelScheduled(ctx context.Context, sessionID, id string) (model.ScheduledMessage, error) {
	row, err := a.DB.GetScheduled(ctx, sessionID, id)
	if err != nil {
		return model.ScheduledMessage{}, err
	}
	if row == nil {
		return model.ScheduledMessage{}, &model.NotFoundError{Kind: "Message", ID: "scheduled message " + id}
	}
	if row.Status != string(model.ScheduledPending) {
		return model.ScheduledMessage{}, &model.BadRequestError{
			Message: fmt.Sprintf("scheduled message %s is %s, only pending messages can be cancelled", id, row.Status),
		}
	}
	ok, err := a.DB.CancelPendingScheduled(ctx, sessionID, id)
	if err != nil {
		return model.ScheduledMessage{}, err
	}
	if !ok {
		return model.ScheduledMessage{}, &model.BadRequestError{
			Message: fmt.Sprintf("scheduled message %s was claimed by the scheduler; try again", id),
		}
	}
	updated, err := a.DB.GetScheduled(ctx, sessionID, id)
	if err != nil {
		return model.ScheduledMessage{}, err
	}
	if updated == nil {
		return model.ScheduledMessage{}, &model.NotFoundError{Kind: "Message", ID: "scheduled message " + id}
	}
	return rowToScheduledMessage(*updated), nil
}

func rowToScheduledMessage(row store.ScheduledRow) model.ScheduledMessage {
	var body map[string]any
	if err := json.Unmarshal([]byte(row.Body), &body); err != nil || body == nil {
		body = map[string]any{}
	}
	return model.ScheduledMessage{
		ID:        row.ID,
		SessionID: row.SessionID,
		Endpoint:  row.Endpoint,
		Body:      body,
		SendAt:    model.ParseStoredTimestamp(row.SendAt),
		Status:    model.ParseScheduledStatus(row.Status),
		Error:     row.Error,
		MessageID: row.MessageID,
		CreatedAt: model.ParseStoredTimestamp(row.CreatedAt),
		UpdatedAt: model.ParseStoredTimestamp(row.UpdatedAt),
	}
}
