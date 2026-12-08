package httpapi

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/fiandev/wago/internal/model"
)

func TestCommunitiesRouteGatesAndSuccess(t *testing.T) {
	const communityJID = "120363000000000200@g.us"
	const subgroupJID = "120363000000000202@g.us"

	drvDisc := &fakeDriver{autoConnect: false}
	srvDisc, _ := newTestServerWithDriver(t, drvDisc)
	if rec, _ := doJSON(t, srvDisc, http.MethodPost, "/api/v1/sessions", testSuperadmin, map[string]any{"id": "disc"}); rec.Code != http.StatusOK {
		t.Fatalf("seed disconnected session: %d", rec.Code)
	}

	drvConn := &fakeDriver{autoConnect: true}
	srvConn, _ := newTestServerWithDriver(t, drvConn)
	fc := setupConnectedSession(t, drvConn, srvConn, "cm1")

	cases := []struct {
		name       string
		method     string
		suffix     string
		body       any
		wantCall   string
		checkShape func(t *testing.T, out map[string]any)
	}{
		{
			name:     "list_communities",
			method:   http.MethodGet,
			suffix:   "/communities",
			wantCall: "ListCommunities",
			checkShape: func(t *testing.T, out map[string]any) {
				list, ok := out["communities"].([]any)
				if !ok || len(list) != 1 {
					t.Fatalf("communities = %v", out["communities"])
				}
				c := list[0].(map[string]any)
				for _, k := range []string{"jid", "name", "description", "participants"} {
					if _, exists := c[k]; !exists {
						t.Fatalf("missing key %q in CommunitySummary: %v", k, c)
					}
				}
			},
		},
		{
			name:     "create_community",
			method:   http.MethodPost,
			suffix:   "/communities",
			body:     map[string]any{"name": "My Community", "description": "Hello"},
			wantCall: "CreateCommunity|My Community|Hello",
			checkShape: func(t *testing.T, out map[string]any) {
				if out["jid"] != "120363000000000201@g.us" {
					t.Fatalf("jid = %v", out["jid"])
				}
			},
		},
		{
			name:     "list_subgroups",
			method:   http.MethodGet,
			suffix:   "/communities/" + communityJID + "/subgroups",
			wantCall: "ListSubgroups|" + communityJID,
			checkShape: func(t *testing.T, out map[string]any) {
				list, ok := out["subgroups"].([]any)
				if !ok || len(list) != 1 {
					t.Fatalf("subgroups = %v", out["subgroups"])
				}
				sg := list[0].(map[string]any)
				for _, k := range []string{"jid", "subject", "participants", "announcement", "general_chat"} {
					if _, exists := sg[k]; !exists {
						t.Fatalf("missing key %q in CommunitySubgroupItem: %v", k, sg)
					}
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if rec, _ := doJSON(t, srvConn, tc.method, "/api/v1/sessions/cm1"+tc.suffix, "", tc.body); rec.Code != http.StatusUnauthorized {
				t.Fatalf("missing token: got %d, want 401", rec.Code)
			}
			if rec, _ := doJSON(t, srvConn, tc.method, "/api/v1/sessions/unknown"+tc.suffix, testSuperadmin, tc.body); rec.Code != http.StatusNotFound {
				t.Fatalf("unknown session: got %d, want 404", rec.Code)
			}
			if rec, _ := doJSON(t, srvDisc, tc.method, "/api/v1/sessions/disc"+tc.suffix, testSuperadmin, tc.body); rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("disconnected session: got %d, want 503", rec.Code)
			}
			rec, out := doJSON(t, srvConn, tc.method, "/api/v1/sessions/cm1"+tc.suffix, testSuperadmin, tc.body)
			if rec.Code != http.StatusOK {
				t.Fatalf("connected success: got %d, want 200 (%s)", rec.Code, rec.Body.String())
			}
			tc.checkShape(t, out)
			if !slices.Contains(fc.recorded(), tc.wantCall) {
				t.Fatalf("recorded calls = %v, missing %q", fc.recorded(), tc.wantCall)
			}
		})
	}

	t.Run("join_subgroup deferred 501", func(t *testing.T) {
		path := "/communities/" + communityJID + "/subgroups/" + subgroupJID + "/join"
		if rec, _ := doJSON(t, srvConn, http.MethodPost, "/api/v1/sessions/cm1"+path, "", nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("missing token: got %d, want 401", rec.Code)
		}
		if rec, _ := doJSON(t, srvConn, http.MethodPost, "/api/v1/sessions/unknown"+path, testSuperadmin, nil); rec.Code != http.StatusNotFound {
			t.Fatalf("unknown session: got %d, want 404", rec.Code)
		}
		rec, _ := doJSON(t, srvConn, http.MethodPost, "/api/v1/sessions/cm1"+path, testSuperadmin, nil)
		if rec.Code != http.StatusNotImplemented {
			t.Fatalf("got %d, want 501 (%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("create_community validation and empty list", func(t *testing.T) {
		if rec, _ := doJSON(t, srvConn, http.MethodPost, "/api/v1/sessions/cm1/communities", testSuperadmin, map[string]any{
			"name": strings.Repeat("x", 101),
		}); rec.Code != http.StatusBadRequest {
			t.Fatalf("long name: got %d, want 400", rec.Code)
		}
		if rec, _ := doJSON(t, srvConn, http.MethodPost, "/api/v1/sessions/cm1/communities", testSuperadmin, map[string]any{
			"name":        "Ok",
			"description": strings.Repeat("y", 2049),
		}); rec.Code != http.StatusBadRequest {
			t.Fatalf("long description: got %d, want 400", rec.Code)
		}
		if rec, _ := doJSON(t, srvConn, http.MethodGet, "/api/v1/sessions/cm1/communities/bad@/subgroups", testSuperadmin, nil); rec.Code != http.StatusBadRequest {
			t.Fatalf("bad jid: got %d, want 400", rec.Code)
		}

		fc.setExt(extCommunitiesKey, []model.CommunitySummary{})
		rec, _ := doJSON(t, srvConn, http.MethodGet, "/api/v1/sessions/cm1/communities", testSuperadmin, nil)
		raw := map[string]json.RawMessage{}
		_ = json.Unmarshal(rec.Body.Bytes(), &raw)
		if string(raw["communities"]) != "[]" {
			t.Fatalf("communities = %s, want []", raw["communities"])
		}
	})
}
