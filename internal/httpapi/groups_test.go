package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fiandev/wago/internal/model"
)

func TestGroupsRouteGatesAndSuccess(t *testing.T) {
	const groupJID = "120363000000000001@g.us"
	const participant = "559999999999@s.whatsapp.net"

	samplePNG := makeTestPNGBase64(t, 100, 60)

	cases := []struct {
		name       string
		method     string
		suffix     string
		body       any
		wantCall   string
		checkShape func(t *testing.T, out map[string]any)
	}{
		{
			name:     "list_groups",
			method:   http.MethodGet,
			suffix:   "/groups",
			wantCall: "ListGroups",
			checkShape: func(t *testing.T, out map[string]any) {
				if out["total"] != float64(1) {
					t.Fatalf("total = %v, want 1", out["total"])
				}
				groups, ok := out["groups"].([]any)
				if !ok || len(groups) != 1 {
					t.Fatalf("groups = %v", out["groups"])
				}
				g := groups[0].(map[string]any)
				for _, k := range []string{"jid", "subject", "participants", "addressing_mode"} {
					if _, exists := g[k]; !exists {
						t.Fatalf("missing key %q in GroupInfo: %v", k, g)
					}
				}
			},
		},
		{
			name:     "create_group",
			method:   http.MethodPost,
			suffix:   "/groups",
			body:     map[string]any{"name": "My Group", "participants": []string{participant}, "member_add_mode": "all_member_add"},
			wantCall: "CreateGroup|My Group|" + participant,
			checkShape: func(t *testing.T, out map[string]any) {
				if out["group_jid"] != "120363000000000099@g.us" {
					t.Fatalf("group_jid = %v", out["group_jid"])
				}
			},
		},
		{
			name:     "get_invite_info",
			method:   http.MethodGet,
			suffix:   "/groups/invite/AbCdEf123456",
			wantCall: "GetInviteInfo|AbCdEf123456",
			checkShape: func(t *testing.T, out map[string]any) {
				for _, k := range []string{"group_jid", "subject", "participants", "creator", "created_at"} {
					if _, exists := out[k]; !exists {
						t.Fatalf("missing key %q in InviteInfoResponse: %v", k, out)
					}
				}
			},
		},
		{
			name:     "join_group",
			method:   http.MethodPost,
			suffix:   "/groups/join",
			body:     map[string]any{"code": "https://chat.whatsapp.com/AbCdEf123456"},
			wantCall: "JoinGroup|https://chat.whatsapp.com/AbCdEf123456",
			checkShape: func(t *testing.T, out map[string]any) {
				if out["group_jid"] != "120363000000000077@g.us" {
					t.Fatalf("group_jid = %v", out["group_jid"])
				}
				if _, exists := out["pending_approval"]; !exists {
					t.Fatalf("missing pending_approval: %v", out)
				}
			},
		},
		{
			name:     "get_group",
			method:   http.MethodGet,
			suffix:   "/groups/" + groupJID,
			wantCall: "GetGroup|" + groupJID,
			checkShape: func(t *testing.T, out map[string]any) {
				if out["jid"] != groupJID || out["subject"] != "Test Group" || out["addressing_mode"] != "Pn" {
					t.Fatalf("unexpected GroupInfo: %v", out)
				}
			},
		},
		{
			name:     "get_group_info",
			method:   http.MethodGet,
			suffix:   "/groups/" + groupJID + "/info",
			wantCall: "GetGroupInfo|" + groupJID,
			checkShape: func(t *testing.T, out map[string]any) {
				for _, k := range []string{
					"participants", "addressing_mode", "subject", "description",
					"creator", "creation_time", "is_announce", "is_locked",
					"ephemeral_expiration", "membership_approval",
				} {
					if _, exists := out[k]; !exists {
						t.Fatalf("missing key %q in GroupInfoCached: %v", k, out)
					}
				}
			},
		},
		{
			name:     "set_group_subject",
			method:   http.MethodPut,
			suffix:   "/groups/" + groupJID + "/subject",
			body:     map[string]any{"subject": "Updated Subject"},
			wantCall: "SetGroupSubject|" + groupJID + "|Updated Subject",
			checkShape: func(t *testing.T, out map[string]any) {
				if out["success"] != true {
					t.Fatalf("success = %v", out)
				}
			},
		},
		{
			name:     "set_group_description",
			method:   http.MethodPut,
			suffix:   "/groups/" + groupJID + "/description",
			body:     map[string]any{"description": "Updated Desc", "prev_id": "p1"},
			wantCall: "SetGroupDescription|" + groupJID + "|Updated Desc|p1",
			checkShape: func(t *testing.T, out map[string]any) {
				if out["success"] != true {
					t.Fatalf("success = %v", out)
				}
			},
		},
		{
			name:     "leave_group",
			method:   http.MethodPost,
			suffix:   "/groups/" + groupJID + "/leave",
			wantCall: "LeaveGroup|" + groupJID,
			checkShape: func(t *testing.T, out map[string]any) {
				if out["success"] != true {
					t.Fatalf("success = %v", out)
				}
			},
		},
		{
			name:     "add_participants",
			method:   http.MethodPost,
			suffix:   "/groups/" + groupJID + "/participants",
			body:     map[string]any{"participants": []string{participant}},
			wantCall: "AddParticipants|" + groupJID + "|" + participant,
			checkShape: func(t *testing.T, out map[string]any) {
				results, ok := out["results"].([]any)
				if !ok || len(results) != 1 {
					t.Fatalf("results = %v", out["results"])
				}
				r := results[0].(map[string]any)
				if r["jid"] != participant || r["status"] != "ok" {
					t.Fatalf("result item = %v", r)
				}
			},
		},
		{
			name:     "remove_participants",
			method:   http.MethodDelete,
			suffix:   "/groups/" + groupJID + "/participants",
			body:     map[string]any{"participants": []string{participant}},
			wantCall: "RemoveParticipants|" + groupJID + "|" + participant,
			checkShape: func(t *testing.T, out map[string]any) {
				results, ok := out["results"].([]any)
				if !ok || len(results) != 1 {
					t.Fatalf("results = %v", out["results"])
				}
			},
		},
		{
			name:     "promote_participants",
			method:   http.MethodPost,
			suffix:   "/groups/" + groupJID + "/admins",
			body:     map[string]any{"participants": []string{participant}},
			wantCall: "PromoteParticipants|" + groupJID + "|" + participant,
			checkShape: func(t *testing.T, out map[string]any) {
				if out["success"] != true {
					t.Fatalf("success = %v", out)
				}
			},
		},
		{
			name:     "demote_participants",
			method:   http.MethodDelete,
			suffix:   "/groups/" + groupJID + "/admins",
			body:     map[string]any{"participants": []string{participant}},
			wantCall: "DemoteParticipants|" + groupJID + "|" + participant,
			checkShape: func(t *testing.T, out map[string]any) {
				if out["success"] != true {
					t.Fatalf("success = %v", out)
				}
			},
		},
		{
			name:     "get_invite_link",
			method:   http.MethodGet,
			suffix:   "/groups/" + groupJID + "/invite-link?reset=true",
			wantCall: "GetInviteLink|" + groupJID + "|true",
			checkShape: func(t *testing.T, out map[string]any) {
				if out["invite_link"] != "https://chat.whatsapp.com/ResetCode999" {
					t.Fatalf("invite_link = %v", out["invite_link"])
				}
			},
		},
		{
			name:     "set_group_settings",
			method:   http.MethodPut,
			suffix:   "/groups/" + groupJID + "/settings",
			body:     map[string]any{"member_add_mode": "all_member_add", "announce": true, "locked": false},
			wantCall: "SetGroupSettings|" + groupJID,
			checkShape: func(t *testing.T, out map[string]any) {
				if out["success"] != true {
					t.Fatalf("success = %v", out)
				}
			},
		},
		{
			name:   "set_group_picture",
			method: http.MethodPut,
			suffix: "/groups/" + groupJID + "/picture",
			body: map[string]any{
				"image": map[string]any{
					"data":     samplePNG,
					"mimetype": "image/png",
				},
			},
			checkShape: func(t *testing.T, out map[string]any) {
				if out["success"] != true {
					t.Fatalf("success = %v", out)
				}
			},
		},
	}

	// Setup server with disconnected session first, plus a connected session.
	drv := &fakeDriver{autoConnect: false}
	srv, _ := newTestServerWithDriver(t, drv)
	if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions", testSuperadmin, map[string]any{"id": "disc"}); rec.Code != http.StatusOK {
		t.Fatalf("seed disconnected session: %d", rec.Code)
	}

	drvConn := &fakeDriver{autoConnect: true}
	srvConn, _ := newTestServerWithDriver(t, drvConn)
	fc := setupConnectedSession(t, drvConn, srvConn, "grp1")

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// 1. Missing token -> 401
			if rec, _ := doJSON(t, srvConn, tc.method, "/api/v1/sessions/grp1"+tc.suffix, "", tc.body); rec.Code != http.StatusUnauthorized {
				t.Fatalf("missing token: got %d, want 401", rec.Code)
			}
			// 2. Unknown session -> 404
			if rec, _ := doJSON(t, srvConn, tc.method, "/api/v1/sessions/unknown"+tc.suffix, testSuperadmin, tc.body); rec.Code != http.StatusNotFound {
				t.Fatalf("unknown session: got %d, want 404 (%s)", rec.Code, rec.Body.String())
			}
			// 3. Existing disconnected session -> 503
			if rec, _ := doJSON(t, srv, tc.method, "/api/v1/sessions/disc"+tc.suffix, testSuperadmin, tc.body); rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("disconnected session: got %d, want 503 (%s)", rec.Code, rec.Body.String())
			}
			// 4. Connected success -> 200 + shape + fake call recorded
			rec, out := doJSON(t, srvConn, tc.method, "/api/v1/sessions/grp1"+tc.suffix, testSuperadmin, tc.body)
			if rec.Code != http.StatusOK {
				t.Fatalf("connected success: got %d, want 200 (%s)", rec.Code, rec.Body.String())
			}
			tc.checkShape(t, out)
			if tc.wantCall != "" && !slices.Contains(fc.recorded(), tc.wantCall) {
				t.Fatalf("recorded calls = %v, missing %q", fc.recorded(), tc.wantCall)
			}
		})
	}

	// Verify set_group_picture actually cropped/resized to 640x640 JPEG.
	uploaded, ok := fc.getExt(extGroupPhotoKey).([]byte)
	if !ok || len(uploaded) == 0 {
		t.Fatalf("expected group photo bytes stored in fake client")
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(uploaded))
	if err != nil {
		t.Fatalf("decode uploaded jpeg: %v", err)
	}
	if cfg.Width != 640 || cfg.Height != 640 {
		t.Fatalf("uploaded jpeg dimensions = %dx%d, want 640x640", cfg.Width, cfg.Height)
	}
}

func TestGroupsValidationAndEdgeCases(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, _ := newTestServerWithDriver(t, drv)
	fc := setupConnectedSession(t, drv, srv, "gv1")
	const base = "/api/v1/sessions/gv1/groups"
	const groupJID = "120363000000000001@g.us"

	t.Run("create_group missing participants returns 400", func(t *testing.T) {
		rec, _ := doJSON(t, srv, http.MethodPost, base, testSuperadmin, map[string]any{"name": "Only Name"})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("got %d, want 400", rec.Code)
		}
	})

	t.Run("set_group_subject missing subject returns 400", func(t *testing.T) {
		rec, _ := doJSON(t, srv, http.MethodPut, base+"/"+groupJID+"/subject", testSuperadmin, map[string]any{})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("got %d, want 400", rec.Code)
		}
	})

	t.Run("set_group_subject over 100 chars returns 400", func(t *testing.T) {
		rec, _ := doJSON(t, srv, http.MethodPut, base+"/"+groupJID+"/subject", testSuperadmin, map[string]any{
			"subject": strings.Repeat("a", 101),
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("got %d, want 400", rec.Code)
		}
	})

	t.Run("set_group_description over 2048 chars returns 400", func(t *testing.T) {
		rec, _ := doJSON(t, srv, http.MethodPut, base+"/"+groupJID+"/description", testSuperadmin, map[string]any{
			"description": strings.Repeat("b", 2049),
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("got %d, want 400", rec.Code)
		}
	})

	t.Run("add_participants scalar participants returns 400", func(t *testing.T) {
		rec, _ := doJSON(t, srv, http.MethodPost, base+"/"+groupJID+"/participants", testSuperadmin, map[string]any{
			"participants": "559999999999@s.whatsapp.net",
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("got %d, want 400", rec.Code)
		}
	})

	t.Run("invalid group JID returns 400", func(t *testing.T) {
		rec, _ := doJSON(t, srv, http.MethodGet, base+"/bad@", testSuperadmin, nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("got %d, want 400", rec.Code)
		}
	})

	t.Run("set_group_settings unknown member_add_mode returns 400", func(t *testing.T) {
		rec, _ := doJSON(t, srv, http.MethodPut, base+"/"+groupJID+"/settings", testSuperadmin, map[string]any{
			"member_add_mode": "anyone",
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("got %d, want 400", rec.Code)
		}
	})

	t.Run("set_group_settings explicit null fields accepted", func(t *testing.T) {
		rec, out := doJSON(t, srv, http.MethodPut, base+"/"+groupJID+"/settings", testSuperadmin, map[string]any{
			"member_add_mode":          nil,
			"member_link_mode":         nil,
			"membership_approval_mode": nil,
			"announce":                 true,
		})
		if rec.Code != http.StatusOK || out["success"] != true {
			t.Fatalf("got %d %s, want 200", rec.Code, rec.Body.String())
		}
	})

	t.Run("set_group_settings member_link_mode returns 501", func(t *testing.T) {
		rec, _ := doJSON(t, srv, http.MethodPut, base+"/"+groupJID+"/settings", testSuperadmin, map[string]any{
			"member_link_mode": "admin_link",
		})
		if rec.Code != http.StatusNotImplemented {
			t.Fatalf("got %d, want 501 (%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("create_group member_link_mode returns 501", func(t *testing.T) {
		rec, _ := doJSON(t, srv, http.MethodPost, base, testSuperadmin, map[string]any{
			"name":             "Link Mode Group",
			"participants":     []string{"559999999999@s.whatsapp.net"},
			"member_link_mode": "admin_link",
		})
		if rec.Code != http.StatusNotImplemented {
			t.Fatalf("got %d, want 501 (%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("get_invite_link non-bool reset returns 400", func(t *testing.T) {
		rec, _ := doJSON(t, srv, http.MethodGet, base+"/"+groupJID+"/invite-link?reset=maybe", testSuperadmin, nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("got %d, want 400", rec.Code)
		}
	})

	t.Run("set_group_picture SSRF private URL blocked with 400", func(t *testing.T) {
		rec, _ := doJSON(t, srv, http.MethodPut, base+"/"+groupJID+"/picture", testSuperadmin, map[string]any{
			"image": map[string]any{
				"url": "http://127.0.0.1/secret.png",
			},
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("got %d, want 400 (%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("set_group_picture invalid image bytes returns 400", func(t *testing.T) {
		rec, _ := doJSON(t, srv, http.MethodPut, base+"/"+groupJID+"/picture", testSuperadmin, map[string]any{
			"image": map[string]any{
				"data":     base64.StdEncoding.EncodeToString([]byte("not-an-image")),
				"mimetype": "image/png",
			},
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("got %d, want 400 (%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("list_groups empty slice serializes as []", func(t *testing.T) {
		fc.setExt(extGroupsKey, []model.GroupInfo{})
		rec, out := doJSON(t, srv, http.MethodGet, base, testSuperadmin, nil)
		if rec.Code != http.StatusOK || out["total"] != float64(0) {
			t.Fatalf("got %d %v", rec.Code, out)
		}
		raw := map[string]json.RawMessage{}
		if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if string(raw["groups"]) != "[]" {
			t.Fatalf("groups = %s, want []", raw["groups"])
		}
	})
}

func makeTestPNGBase64(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{R: 30, G: 144, B: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestOpenAPIContractGroupsAndCommunities(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "api", "openapi.json"))
	if err != nil {
		t.Fatalf("read api/openapi.json: %v", err)
	}
	var frozen frozenSpec
	if err := json.Unmarshal(raw, &frozen); err != nil {
		t.Fatalf("parse api/openapi.json: %v", err)
	}

	slicePaths := make(map[string]map[string]frozenOperation)
	count := 0
	for path, methods := range frozen.Paths {
		for method, op := range methods {
			for _, tag := range op.Tags {
				if tag == "groups" || tag == "communities" {
					if slicePaths[path] == nil {
						slicePaths[path] = make(map[string]frozenOperation)
					}
					slicePaths[path][method] = op
					count++
				}
			}
		}
	}
	if count != 20 {
		t.Fatalf("expected 20 groups+communities operations in frozen spec, got %d", count)
	}

	srv, _ := newTestServer(t)
	diffs := checkOpenAPIContract(frozenSpec{OpenAPI: frozen.OpenAPI, Paths: slicePaths}, srv.API.OpenAPI())
	if len(diffs) > 0 {
		t.Fatalf("groups+communities OpenAPI contract failed (%d diffs):\n%s", len(diffs), strings.Join(diffs, "\n"))
	}
}
