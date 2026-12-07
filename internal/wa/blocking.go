package wa

import (
	"context"
	"fmt"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/fiandev/wago/internal/model"
)

func (w *whatsmeowClient) GetBlocklist(ctx context.Context) ([]string, error) {
	bl, err := w.client.GetBlocklist(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("get blocklist: %w", err)
	}
	out := make([]string, 0, len(bl.Items))
	for _, item := range bl.Items {
		jid := item.PN
		if jid.IsEmpty() {
			jid = item.LID
		}
		out = append(out, jid.String())
	}
	return out, nil
}

func (w *whatsmeowClient) UpdateBlocklist(ctx context.Context, jid string, block bool) error {
	parsed, err := types.ParseJID(jid)
	if err != nil {
		return &model.InvalidJIDError{Raw: jid}
	}
	action := events.BlocklistChangeActionUnblock
	if block {
		action = events.BlocklistChangeActionBlock
	}
	if _, err := w.client.UpdateBlocklist(ctx, parsed, action, ""); err != nil {
		return fmt.Errorf("update blocklist: %w", err)
	}
	return nil
}

func (w *whatsmeowClient) RejectCall(ctx context.Context, from, callID string) error {
	parsed, err := types.ParseJID(from)
	if err != nil {
		return &model.InvalidJIDError{Raw: from}
	}
	if err := w.client.RejectCall(ctx, parsed, callID); err != nil {
		return fmt.Errorf("reject call: %w", err)
	}
	return nil
}
