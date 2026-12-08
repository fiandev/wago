package httpapi

import (
	"context"
	"fmt"
	"strings"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

var (
	_ wa.LabelsClient     = (*fakeClient)(nil)
	_ wa.OperationsClient = (*fakeClient)(nil)
)

func (f *fakeClient) CreateLabel(_ context.Context, labelID, name string, colorID int32) error {
	if labelID == "" {
		return &model.BadRequestError{Message: "label_id cannot be empty"}
	}
	if name == "" {
		return &model.BadRequestError{Message: "label name cannot be empty"}
	}
	f.record(fmt.Sprintf("CreateLabel|%s|%s|%d", labelID, name, colorID))
	return nil
}

func (f *fakeClient) DeleteLabel(_ context.Context, labelID string) error {
	if labelID == "" {
		return &model.BadRequestError{Message: "label_id cannot be empty"}
	}
	f.record("DeleteLabel|" + labelID)
	return nil
}

func (f *fakeClient) SetChatLabel(_ context.Context, labelID, chatJID string, labeled bool) error {
	if labelID == "" {
		return &model.BadRequestError{Message: "label_id cannot be empty"}
	}
	if _, err := model.ParseJID(chatJID); err != nil {
		return err
	}
	f.record(fmt.Sprintf("SetChatLabel|%s|%s|%t", labelID, chatJID, labeled))
	return nil
}

func (f *fakeClient) SetMessageLabel(_ context.Context, labelID, chatJID, messageID string, labeled bool) error {
	if labelID == "" {
		return &model.BadRequestError{Message: "label_id cannot be empty"}
	}
	if messageID == "" {
		return &model.BadRequestError{Message: "message_id cannot be empty"}
	}
	if _, err := model.ParseJID(chatJID); err != nil {
		return err
	}
	f.record(fmt.Sprintf("SetMessageLabel|%s|%s|%s|%t", labelID, chatJID, messageID, labeled))
	return nil
}

func (f *fakeClient) SetQuickReply(_ context.Context, params model.QuickReplyParams) error {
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
	f.record(fmt.Sprintf("SetQuickReply|%s|%s|%s|%d", params.ID, params.Shortcut, params.Message, params.Count))
	return nil
}

func (f *fakeClient) DeleteQuickReply(_ context.Context, id string) error {
	if id == "" {
		return &model.BadRequestError{Message: "quick reply id cannot be empty"}
	}
	f.record("DeleteQuickReply|" + id)
	return nil
}

func (f *fakeClient) SetLinkPreviewsDisabled(_ context.Context, disabled bool) error {
	f.record(fmt.Sprintf("SetLinkPreviewsDisabled|%t", disabled))
	return nil
}

func (f *fakeClient) ResyncAppState(_ context.Context, collections []string, fullSync bool) (model.AppStateResyncReport, error) {
	f.record(fmt.Sprintf("ResyncAppState|%s|%t", strings.Join(collections, ","), fullSync))
	if v, ok := f.getExt("resync_report").(model.AppStateResyncReport); ok {
		return v, nil
	}
	return model.AppStateResyncReport{
		Synced:    append([]string{}, collections...),
		Fatal:     []string{},
		Retryable: []string{},
		Skipped:   []string{},
		AllSynced: true,
	}, nil
}

func (f *fakeClient) SetSkipHistorySync(skip bool) {
	f.setExt("skip_history_sync", skip)
}
