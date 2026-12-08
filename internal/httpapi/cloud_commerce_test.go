package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestGetCommerceSettings(t *testing.T) {
	srv, _, fg := newTestServerWithCloud(t)
	fg.Script(http.StatusOK, `{"is_cart_enabled":true,"is_catalog_visible":false}`)

	rec := cloudRequest(t, srv, http.MethodGet,
		"/api/v1/sessions/cloud-main/cloud/commerce-settings", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET commerce settings = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}

	req := fg.Request(t, 1, http.MethodGet, "/v21.0/pn-cloud-main/whatsapp_commerce_settings")
	if req.RawQuery != "" {
		t.Errorf("query = %q, want empty", req.RawQuery)
	}
	if got := req.Header.Get("Authorization"); got != "Bearer EAAG-test-access-token" {
		t.Errorf("authorization = %q, want the session bearer token", got)
	}
	if len(req.Body) != 0 {
		t.Errorf("GET body = %q, want empty", req.Body)
	}

	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v (body %s)", err, rec.Body.String())
	}
	if got["is_cart_enabled"] != true || got["is_catalog_visible"] != false {
		t.Errorf("response = %v, want Meta's JSON verbatim", got)
	}
}

func TestGetCommerceSettingsErrors(t *testing.T) {
	t.Run("meta 4xx becomes 400", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		fg.Script(http.StatusBadRequest, `{"error":{"message":"bad settings"}}`)

		rec := cloudRequest(t, srv, http.MethodGet,
			"/api/v1/sessions/cloud-main/cloud/commerce-settings", nil, true)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
		}
		env := decodeErrorEnvelope(t, rec)
		want := `Meta rejected the request (400): {"error":{"message":"bad settings"}}`
		if env.Error.Message != want {
			t.Errorf("message = %q, want %q", env.Error.Message, want)
		}
	})

	t.Run("meta 5xx becomes 500", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		fg.Script(http.StatusBadGateway, `upstream down`)

		rec := cloudRequest(t, srv, http.MethodGet,
			"/api/v1/sessions/cloud-main/cloud/commerce-settings", nil, true)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500 (body %s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("web session is rejected without a graph call", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)

		rec := cloudRequest(t, srv, http.MethodGet,
			"/api/v1/sessions/web-main/cloud/commerce-settings", nil, true)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
		}
		if msg := decodeErrorEnvelope(t, rec).Error.Message; msg != "Not a whatsapp_cloud session" {
			t.Errorf("message = %q", msg)
		}
		if fg.Count() != 0 {
			t.Errorf("made %d graph calls, want 0", fg.Count())
		}
	})

	t.Run("unknown session is 404 without a graph call", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)

		rec := cloudRequest(t, srv, http.MethodGet,
			"/api/v1/sessions/nope/cloud/commerce-settings", nil, true)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body %s)", rec.Code, rec.Body.String())
		}
		if fg.Count() != 0 {
			t.Errorf("made %d graph calls, want 0", fg.Count())
		}
	})
}

func TestUpdateCommerceSettings(t *testing.T) {
	tests := []struct {
		name      string
		body      map[string]any
		wantQuery string
	}{
		{
			name:      "both flags",
			body:      map[string]any{"is_cart_enabled": true, "is_catalog_visible": false},
			wantQuery: "is_cart_enabled=true&is_catalog_visible=false",
		},
		{
			name:      "one flag leaves the other untouched",
			body:      map[string]any{"is_catalog_visible": true},
			wantQuery: "is_catalog_visible=true",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)
			fg.Script(http.StatusOK, `{"success":true}`)

			rec := cloudRequest(t, srv, http.MethodPost,
				"/api/v1/sessions/cloud-main/cloud/commerce-settings", tc.body, true)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
			}

			req := fg.Request(t, 1, http.MethodPost, "/v21.0/pn-cloud-main/whatsapp_commerce_settings")
			if req.RawQuery != tc.wantQuery {
				t.Errorf("query = %q, want %q", req.RawQuery, tc.wantQuery)
			}
			if got := req.Header.Get("Authorization"); got != "Bearer EAAG-test-access-token" {
				t.Errorf("authorization = %q", got)
			}
			if len(req.Body) != 0 {
				t.Errorf("body = %q, want no request body", req.Body)
			}

			var got map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if got["success"] != true {
				t.Errorf("response = %v, want Meta's JSON verbatim", got)
			}
		})
	}
}

func TestUpdateCommerceSettingsValidation(t *testing.T) {
	t.Run("no flag is a 400 with no graph call", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)

		rec := cloudRequest(t, srv, http.MethodPost,
			"/api/v1/sessions/cloud-main/cloud/commerce-settings", map[string]any{}, true)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
		}
		want := "at least one of is_cart_enabled, is_catalog_visible is required"
		if msg := decodeErrorEnvelope(t, rec).Error.Message; msg != want {
			t.Errorf("message = %q, want %q", msg, want)
		}
		if fg.Count() != 0 {
			t.Errorf("made %d graph calls, want 0", fg.Count())
		}
	})

	t.Run("web session is rejected without a graph call", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)

		rec := cloudRequest(t, srv, http.MethodPost,
			"/api/v1/sessions/web-main/cloud/commerce-settings",
			map[string]any{"is_cart_enabled": true}, true)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
		}
		if msg := decodeErrorEnvelope(t, rec).Error.Message; msg != "Not a whatsapp_cloud session" {
			t.Errorf("message = %q", msg)
		}
		if fg.Count() != 0 {
			t.Errorf("made %d graph calls, want 0", fg.Count())
		}
	})

	t.Run("unknown session is 404", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)

		rec := cloudRequest(t, srv, http.MethodPost,
			"/api/v1/sessions/nope/cloud/commerce-settings",
			map[string]any{"is_cart_enabled": true}, true)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body %s)", rec.Code, rec.Body.String())
		}
		if fg.Count() != 0 {
			t.Errorf("made %d graph calls, want 0", fg.Count())
		}
	})

	t.Run("update meta 4xx becomes 400", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		fg.Script(http.StatusForbidden, `{"error":{"message":"nope"}}`)

		rec := cloudRequest(t, srv, http.MethodPost,
			"/api/v1/sessions/cloud-main/cloud/commerce-settings",
			map[string]any{"is_cart_enabled": true}, true)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
		}
		want := `Meta rejected the request (403): {"error":{"message":"nope"}}`
		if msg := decodeErrorEnvelope(t, rec).Error.Message; msg != want {
			t.Errorf("message = %q, want %q", msg, want)
		}
	})
}
