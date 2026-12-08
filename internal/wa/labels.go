package wa

import (
	"context"
	"fmt"
	"time"

	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/fiandev/wago/internal/model"
)

// LabelsClient exposes WhatsApp app-state operations for labels, quick replies, and link previews.
type LabelsClient interface {
	CreateLabel(ctx context.Context, labelID, name string, colorID int32) error
	DeleteLabel(ctx context.Context, labelID string) error
	SetChatLabel(ctx context.Context, labelID, chatJID string, labeled bool) error
	SetMessageLabel(ctx context.Context, labelID, chatJID, messageID string, labeled bool) error
	SetQuickReply(ctx context.Context, params model.QuickReplyParams) error
	DeleteQuickReply(ctx context.Context, id string) error
	SetLinkPreviewsDisabled(ctx context.Context, disabled bool) error
}

var _ LabelsClient = (*whatsmeowClient)(nil)

func (w *whatsmeowClient) CreateLabel(ctx context.Context, labelID, name string, colorID int32) error {
	if labelID == "" {
		return &model.BadRequestError{Message: "label_id cannot be empty"}
	}
	if name == "" {
		return &model.BadRequestError{Message: "label name cannot be empty"}
	}
	if err := w.client.SendAppState(ctx, appstate.BuildLabelEdit(labelID, name, colorID, false)); err != nil {
		return fmt.Errorf("create label: %w", err)
	}
	return nil
}

func (w *whatsmeowClient) DeleteLabel(ctx context.Context, labelID string) error {
	if labelID == "" {
		return &model.BadRequestError{Message: "label_id cannot be empty"}
	}
	if err := w.client.SendAppState(ctx, appstate.BuildLabelEdit(labelID, "", 0, true)); err != nil {
		return fmt.Errorf("delete label: %w", err)
	}
	return nil
}

func (w *whatsmeowClient) SetChatLabel(ctx context.Context, labelID, chatJID string, labeled bool) error {
	if labelID == "" {
		return &model.BadRequestError{Message: "label_id cannot be empty"}
	}
	jid, err := types.ParseJID(chatJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: chatJID}
	}
	if err := w.client.SendAppState(ctx, appstate.BuildLabelChat(jid, labelID, labeled)); err != nil {
		return fmt.Errorf("set chat label: %w", err)
	}
	return nil
}

func (w *whatsmeowClient) SetMessageLabel(ctx context.Context, labelID, chatJID, messageID string, labeled bool) error {
	if labelID == "" {
		return &model.BadRequestError{Message: "label_id cannot be empty"}
	}
	if messageID == "" {
		return &model.BadRequestError{Message: "message_id cannot be empty"}
	}
	jid, err := types.ParseJID(chatJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: chatJID}
	}
	if err := w.client.SendAppState(ctx, appstate.BuildLabelMessage(jid, labelID, messageID, labeled)); err != nil {
		return fmt.Errorf("set message label: %w", err)
	}
	return nil
}

func (w *whatsmeowClient) SetQuickReply(ctx context.Context, params model.QuickReplyParams) error {
	if params.ID == "" {
		return &model.BadRequestError{Message: "quick reply id cannot be empty"}
	}
	if params.Shortcut == "" {
		return &model.BadRequestError{Message: "quick reply shortcut cannot be empty"}
	}
	if params.Message == "" {
		return &model.BadRequestError{Message: "quick reply message cannot be empty"}
	}
	if params.Count < 0 {
		return &model.BadRequestError{Message: "quick reply count cannot be negative"}
	}
	patch := buildQuickReplyUpsertPatch(params, time.Now().UnixMilli())
	if err := w.client.SendAppState(ctx, patch); err != nil {
		return fmt.Errorf("set quick reply: %w", err)
	}
	return nil
}

func (w *whatsmeowClient) DeleteQuickReply(ctx context.Context, id string) error {
	if id == "" {
		return &model.BadRequestError{Message: "quick reply id cannot be empty"}
	}
	patch := buildQuickReplyDeletePatch(id, time.Now().UnixMilli())
	if err := w.client.SendAppState(ctx, patch); err != nil {
		return fmt.Errorf("delete quick reply: %w", err)
	}
	return nil
}

func (w *whatsmeowClient) SetLinkPreviewsDisabled(ctx context.Context, disabled bool) error {
	patch := buildLinkPreviewsPatch(disabled, time.Now().UnixMilli())
	if err := w.client.SendAppState(ctx, patch); err != nil {
		return fmt.Errorf("set link previews: %w", err)
	}
	return nil
}

func buildQuickReplyUpsertPatch(params model.QuickReplyParams, tsMs int64) appstate.PatchInfo {
	return appstate.PatchInfo{
		Type: appstate.WAPatchRegular,
		Mutations: []appstate.MutationInfo{{
			Index:   []string{appstate.IndexQuickReply, params.ID},
			Version: 2,
			Value: &waSyncAction.SyncActionValue{
				Timestamp: proto.Int64(tsMs),
				QuickReplyAction: &waSyncAction.QuickReplyAction{
					Shortcut: proto.String(params.Shortcut),
					Message:  proto.String(params.Message),
					Keywords: params.Keywords,
					Count:    proto.Int32(params.Count),
					Deleted:  proto.Bool(false),
				},
			},
		}},
	}
}

func buildQuickReplyDeletePatch(id string, tsMs int64) appstate.PatchInfo {
	return appstate.PatchInfo{
		Type: appstate.WAPatchRegular,
		Mutations: []appstate.MutationInfo{{
			Index:   []string{appstate.IndexQuickReply, id},
			Version: 2,
			Value: &waSyncAction.SyncActionValue{
				Timestamp: proto.Int64(tsMs),
				QuickReplyAction: &waSyncAction.QuickReplyAction{
					Shortcut: proto.String(""),
					Message:  proto.String(""),
					Count:    proto.Int32(0),
					Deleted:  proto.Bool(true),
				},
			},
		}},
	}
}

func buildLinkPreviewsPatch(disabled bool, tsMs int64) appstate.PatchInfo {
	return appstate.PatchInfo{
		Type: appstate.WAPatchRegular,
		Mutations: []appstate.MutationInfo{{
			Index:   []string{appstate.IndexSettingDisableLinkPreviews},
			Version: 8,
			Value: &waSyncAction.SyncActionValue{
				Timestamp: proto.Int64(tsMs),
				PrivacySettingDisableLinkPreviewsAction: &waSyncAction.PrivacySettingDisableLinkPreviewsAction{
					IsPreviewsDisabled: proto.Bool(disabled),
				},
			},
		}},
	}
}
