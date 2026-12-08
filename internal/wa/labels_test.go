package wa

import (
	"slices"
	"testing"

	"go.mau.fi/whatsmeow/appstate"

	"github.com/fiandev/wago/internal/model"
)

func TestBuildQuickReplyUpsertPatch(t *testing.T) {
	patch := buildQuickReplyUpsertPatch(model.QuickReplyParams{
		ID:       "qr-1",
		Shortcut: "/hello",
		Message:  "Hello!",
		Keywords: []string{"hi", "greet"},
		Count:    3,
	}, 1700000000000)

	if patch.Type != appstate.WAPatchRegular {
		t.Fatalf("Type = %q, want %q", patch.Type, appstate.WAPatchRegular)
	}
	if len(patch.Mutations) != 1 {
		t.Fatalf("len(Mutations) = %d, want 1", len(patch.Mutations))
	}
	m := patch.Mutations[0]
	if !slices.Equal(m.Index, []string{"quick_reply", "qr-1"}) {
		t.Fatalf("Index = %v", m.Index)
	}
	if m.Version != 2 {
		t.Fatalf("Version = %d, want 2", m.Version)
	}
	act := m.Value.GetQuickReplyAction()
	if act == nil || act.GetShortcut() != "/hello" || act.GetMessage() != "Hello!" || act.GetCount() != 3 || act.GetDeleted() {
		t.Fatalf("unexpected QuickReplyAction: %+v", act)
	}
	if !slices.Equal(act.GetKeywords(), []string{"hi", "greet"}) {
		t.Fatalf("Keywords = %v", act.GetKeywords())
	}
	if m.Value.GetTimestamp() != 1700000000000 {
		t.Fatalf("Timestamp = %d", m.Value.GetTimestamp())
	}
}

func TestBuildQuickReplyDeletePatch(t *testing.T) {
	patch := buildQuickReplyDeletePatch("qr-1", 1700000000001)
	if patch.Type != appstate.WAPatchRegular || len(patch.Mutations) != 1 {
		t.Fatalf("unexpected patch: %+v", patch)
	}
	m := patch.Mutations[0]
	if !slices.Equal(m.Index, []string{"quick_reply", "qr-1"}) || m.Version != 2 {
		t.Fatalf("unexpected index/version: %v %d", m.Index, m.Version)
	}
	act := m.Value.GetQuickReplyAction()
	if act == nil || !act.GetDeleted() || act.GetShortcut() != "" || act.GetMessage() != "" || act.GetCount() != 0 {
		t.Fatalf("unexpected delete QuickReplyAction: %+v", act)
	}
}

func TestBuildLinkPreviewsPatch(t *testing.T) {
	patch := buildLinkPreviewsPatch(true, 1700000000002)
	if patch.Type != appstate.WAPatchRegular || len(patch.Mutations) != 1 {
		t.Fatalf("unexpected patch: %+v", patch)
	}
	m := patch.Mutations[0]
	if !slices.Equal(m.Index, []string{"setting_disableLinkPreviews"}) || m.Version != 8 {
		t.Fatalf("unexpected index/version: %v %d", m.Index, m.Version)
	}
	act := m.Value.GetPrivacySettingDisableLinkPreviewsAction()
	if act == nil || !act.GetIsPreviewsDisabled() {
		t.Fatalf("unexpected PrivacySettingDisableLinkPreviewsAction: %+v", act)
	}
}
