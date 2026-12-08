package httpapi

import (
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

// Cloud API message template tests (T4). The happy-path and validation tables
// mirror src/api/cloud/admin/handlers.rs: filters, the limit clamp, the
// component-array check and every error message are exercised directly.

const (
	templatesCloudWABA = "waba-cloud-main" // matches seedCloudSession
)

func templatesSessionPath(sessionID, endpoint string) string {
	return "/api/v1/sessions/" + sessionID + endpoint
}

func TestCloudTemplateNameValidation(t *testing.T) {
	// Rust's field_list rejects expansion breakouts; template names reuse the
	// same character set and message.
	for _, bad := range []string{"US).x", `a"b`, "a.b", "a(b", "a b", "a-b"} {
		if err := cloudTemplateName(bad, "name"); err == nil {
			t.Fatalf("cloudTemplateName(%q) accepted an invalid name", bad)
		} else {
			env, ok := err.(*APIError)
			if !ok {
				t.Fatalf("cloudTemplateName(%q) error = %T, want *APIError", bad, err)
			}
			if env.Detail.Code != http.StatusBadRequest ||
				env.Detail.Message != "name may only contain letters, digits, '_' and '+'" {
				t.Fatalf("cloudTemplateName(%q) = %+v", bad, env.Detail)
			}
		}
	}
	for _, good := range []string{"", "order_update", "abc123", "a+b", "_x"} {
		if err := cloudTemplateName(good, "name"); err != nil {
			t.Fatalf("cloudTemplateName(%q) = %v, want nil", good, err)
		}
	}
}

func TestCloudAdminTemplatesHappyPath(t *testing.T) {
	srv, _, fg := newTestServerWithCloud(t)

	// 1. list_templates: every filter forwarded, limit clamped to 1000.
	fg.Script(200, `{"data":[{"name":"order_update"}],"paging":{"cursors":{"after":"abc"}}}`)
	rec := cloudRequest(t, srv, http.MethodGet,
		templatesSessionPath("cloud-main", "/cloud/templates")+
			"?name=order_update&status=APPROVED&category=UTILITY&language=en_US"+
			"&after=cur-1&before=cur-2&limit=5000", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("list templates status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req := fg.Request(t, 1, http.MethodGet, "/v21.0/"+templatesCloudWABA+"/message_templates")
	assertCloudAuth(t, req)
	wantQuery := url.Values{
		"name":     {"order_update"},
		"status":   {"APPROVED"},
		"category": {"UTILITY"},
		"language": {"en_US"},
		"after":    {"cur-1"},
		"before":   {"cur-2"},
		"limit":    {"1000"},
	}
	if got := parseCloudQuery(t, req.RawQuery); got.Encode() != wantQuery.Encode() {
		t.Fatalf("list query = %q, want %q", got.Encode(), wantQuery.Encode())
	}
	if len(req.Body) != 0 {
		t.Fatalf("list request body = %q, want empty", req.Body)
	}
	if got := decodeJSONBody(t, rec.Body.Bytes()); got["data"] == nil {
		t.Fatalf("response body not Meta's JSON verbatim: %s", rec.Body.String())
	}

	// A smaller limit is forwarded verbatim; an absent limit adds no parameter.
	fg.Script(200, `{"data":[]}`)
	rec = cloudRequest(t, srv, http.MethodGet,
		templatesSessionPath("cloud-main", "/cloud/templates")+"?limit=25", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("list with limit status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req = fg.Request(t, 2, http.MethodGet, "/v21.0/"+templatesCloudWABA+"/message_templates")
	if got := parseCloudQuery(t, req.RawQuery).Get("limit"); got != "25" {
		t.Fatalf("limit = %q, want 25", got)
	}
	fg.Script(200, `{"data":[]}`)
	rec = cloudRequest(t, srv, http.MethodGet, templatesSessionPath("cloud-main", "/cloud/templates"), nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("list without limit status = %d, want 200", rec.Code)
	}
	req = fg.Request(t, 3, http.MethodGet, "/v21.0/"+templatesCloudWABA+"/message_templates")
	if len(parseCloudQuery(t, req.RawQuery)) != 0 {
		t.Fatalf("list without filters query = %q, want none", req.RawQuery)
	}

	// 2. create_template: optional fields included, unknown fields dropped.
	fg.Script(200, `{"id":"tpl-1","status":"PENDING","category":"MARKETING"}`)
	createBody := map[string]any{
		"name":                     "seasonal_promotion",
		"language":                 "en_US",
		"category":                 "MARKETING",
		"components":               []any{map[string]any{"type": "BODY", "text": "Hi {{1}}"}},
		"allow_category_change":    true,
		"parameter_format":         "NAMED",
		"message_send_ttl_seconds": 43200,
		"unknown_extra":            map[string]any{"ignored": true},
	}
	rec = cloudRequest(t, srv, http.MethodPost, templatesSessionPath("cloud-main", "/cloud/templates"), createBody, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("create template status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req = fg.Request(t, 4, http.MethodPost, "/v21.0/"+templatesCloudWABA+"/message_templates")
	assertCloudAuth(t, req)
	wantCreate := map[string]any{
		"name":                     "seasonal_promotion",
		"language":                 "en_US",
		"category":                 "MARKETING",
		"components":               []any{map[string]any{"type": "BODY", "text": "Hi {{1}}"}},
		"allow_category_change":    true,
		"parameter_format":         "NAMED",
		"message_send_ttl_seconds": float64(43200),
	}
	if got := decodeJSONBody(t, req.Body); !reflect.DeepEqual(got, wantCreate) {
		t.Fatalf("create body = %#v, want %#v", got, wantCreate)
	}

	// 3. delete_template: name plus optional hsm_id.
	fg.Script(200, `{"success":true}`)
	rec = cloudRequest(t, srv, http.MethodDelete,
		templatesSessionPath("cloud-main", "/cloud/templates")+"?name=order_update&hsm_id=998877", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete template status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req = fg.Request(t, 5, http.MethodDelete, "/v21.0/"+templatesCloudWABA+"/message_templates")
	assertCloudAuth(t, req)
	wantDelete := url.Values{"name": {"order_update"}, "hsm_id": {"998877"}}
	if got := parseCloudQuery(t, req.RawQuery); got.Encode() != wantDelete.Encode() {
		t.Fatalf("delete query = %q, want %q", got.Encode(), wantDelete.Encode())
	}
	if len(req.Body) != 0 {
		t.Fatalf("delete request body = %q, want empty", req.Body)
	}

	// Name-only delete omits hsm_id.
	fg.Script(200, `{"success":true}`)
	rec = cloudRequest(t, srv, http.MethodDelete,
		templatesSessionPath("cloud-main", "/cloud/templates")+"?name=order_update", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete template (name only) status = %d, want 200", rec.Code)
	}
	req = fg.Request(t, 6, http.MethodDelete, "/v21.0/"+templatesCloudWABA+"/message_templates")
	if got := parseCloudQuery(t, req.RawQuery); got.Encode() != (url.Values{"name": {"order_update"}}).Encode() {
		t.Fatalf("name-only delete query = %q", got.Encode())
	}

	// 4. template_namespace.
	fg.Script(200, `{"message_template_namespace":"ns-123"}`)
	rec = cloudRequest(t, srv, http.MethodGet, templatesSessionPath("cloud-main", "/cloud/templates/namespace"), nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("namespace status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req = fg.Request(t, 7, http.MethodGet, "/v21.0/"+templatesCloudWABA)
	assertCloudAuth(t, req)
	if got := parseCloudQuery(t, req.RawQuery).Get("fields"); got != "message_template_namespace" {
		t.Fatalf("namespace fields = %q", got)
	}
	if got := decodeJSONBody(t, rec.Body.Bytes()); got["message_template_namespace"] != "ns-123" {
		t.Fatalf("namespace body not Meta's JSON verbatim: %s", rec.Body.String())
	}

	// 5. get_template.
	fg.Script(200, `{"id":"tpl-123","name":"order_update","status":"APPROVED"}`)
	rec = cloudRequest(t, srv, http.MethodGet, templatesSessionPath("cloud-main", "/cloud/templates/tpl-123"), nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("get template status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req = fg.Request(t, 8, http.MethodGet, "/v21.0/tpl-123")
	assertCloudAuth(t, req)
	if len(req.RawQuery) != 0 {
		t.Fatalf("get template query = %q, want none", req.RawQuery)
	}

	// 6. edit_template: optional fields, unknown fields dropped.
	fg.Script(200, `{"success":true}`)
	editBody := map[string]any{
		"category":                 "UTILITY",
		"components":               []any{map[string]any{"type": "BODY", "text": "Updated"}},
		"message_send_ttl_seconds": 3600,
		"ignored_extra":            true,
	}
	rec = cloudRequest(t, srv, http.MethodPost, templatesSessionPath("cloud-main", "/cloud/templates/tpl-123"), editBody, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit template status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req = fg.Request(t, 9, http.MethodPost, "/v21.0/tpl-123")
	assertCloudAuth(t, req)
	wantEdit := map[string]any{
		"category":                 "UTILITY",
		"components":               []any{map[string]any{"type": "BODY", "text": "Updated"}},
		"message_send_ttl_seconds": float64(3600),
	}
	if got := decodeJSONBody(t, req.Body); !reflect.DeepEqual(got, wantEdit) {
		t.Fatalf("edit body = %#v, want %#v", got, wantEdit)
	}

	// A single edit field is enough.
	fg.Script(200, `{"success":true}`)
	rec = cloudRequest(t, srv, http.MethodPost, templatesSessionPath("cloud-main", "/cloud/templates/tpl-123"),
		map[string]any{"message_send_ttl_seconds": 60}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("single-field edit status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req = fg.Request(t, 10, http.MethodPost, "/v21.0/tpl-123")
	if got := decodeJSONBody(t, req.Body); !reflect.DeepEqual(got, map[string]any{"message_send_ttl_seconds": float64(60)}) {
		t.Fatalf("single-field edit body = %#v", got)
	}
}

func TestCloudAdminTemplatesValidation(t *testing.T) {
	srv, _, fg := newTestServerWithCloud(t)

	cases := []struct {
		name   string
		method string
		path   string
		body   any
		want   string // "" skips the message assertion (Huma's own validation)
	}{
		{
			name:   "list bad name",
			method: http.MethodGet,
			path:   templatesSessionPath("cloud-main", "/cloud/templates") + "?name=bad%29.x",
			want:   "name may only contain letters, digits, '_' and '+'",
		},
		{
			name:   "list name with quote",
			method: http.MethodGet,
			path:   templatesSessionPath("cloud-main", "/cloud/templates") + "?name=a%22b",
			want:   "name may only contain letters, digits, '_' and '+'",
		},
		{
			name:   "list negative limit",
			method: http.MethodGet,
			path:   templatesSessionPath("cloud-main", "/cloud/templates") + "?limit=-1",
			want:   "",
		},
		{
			name:   "delete missing name",
			method: http.MethodDelete,
			path:   templatesSessionPath("cloud-main", "/cloud/templates"),
			want:   "",
		},
		{
			name:   "delete bad name",
			method: http.MethodDelete,
			path:   templatesSessionPath("cloud-main", "/cloud/templates") + "?name=a.b",
			want:   "name may only contain letters, digits, '_' and '+'",
		},
		{
			name:   "create bad category",
			method: http.MethodPost,
			path:   templatesSessionPath("cloud-main", "/cloud/templates"),
			body: map[string]any{
				"name": "promo", "language": "en_US", "category": "PROMO",
				"components": []any{},
			},
			want: "category must be one of MARKETING, UTILITY, AUTHENTICATION",
		},
		{
			name:   "create components not an array",
			method: http.MethodPost,
			path:   templatesSessionPath("cloud-main", "/cloud/templates"),
			body: map[string]any{
				"name": "promo", "language": "en_US", "category": "MARKETING",
				"components": map[string]any{"type": "BODY"},
			},
			want: "components must be an array",
		},
		{
			name:   "create components null",
			method: http.MethodPost,
			path:   templatesSessionPath("cloud-main", "/cloud/templates"),
			body: map[string]any{
				"name": "promo", "language": "en_US", "category": "MARKETING",
				"components": nil,
			},
			want: "components must be an array",
		},
		{
			name:   "create bad name",
			method: http.MethodPost,
			path:   templatesSessionPath("cloud-main", "/cloud/templates"),
			body: map[string]any{
				"name": "promo).x", "language": "en_US", "category": "MARKETING",
				"components": []any{},
			},
			want: "name may only contain letters, digits, '_' and '+'",
		},
		{
			name:   "get bad template id",
			method: http.MethodGet,
			path:   templatesSessionPath("cloud-main", "/cloud/templates/bad*id"),
			want:   "invalid template_id",
		},
		{
			name:   "edit bad template id",
			method: http.MethodPost,
			path:   templatesSessionPath("cloud-main", "/cloud/templates/bad*id"),
			body:   map[string]any{"category": "UTILITY"},
			want:   "invalid template_id",
		},
		{
			name:   "edit empty body",
			method: http.MethodPost,
			path:   templatesSessionPath("cloud-main", "/cloud/templates/tpl-1"),
			body:   map[string]any{},
			want:   "at least one of category, components, message_send_ttl_seconds is required",
		},
		{
			name:   "edit null components only",
			method: http.MethodPost,
			path:   templatesSessionPath("cloud-main", "/cloud/templates/tpl-1"),
			body:   map[string]any{"components": nil},
			want:   "at least one of category, components, message_send_ttl_seconds is required",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := fg.Count()
			rec := cloudRequest(t, srv, tc.method, tc.path, tc.body, true)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
			}
			if tc.want != "" {
				env := decodeErrorEnvelope(t, rec)
				if env.Error.Message != tc.want {
					t.Fatalf("message = %q, want %q", env.Error.Message, tc.want)
				}
			}
			if fg.Count() != before {
				t.Fatalf("invalid request made %d outbound Graph calls", fg.Count()-before)
			}
		})
	}
}

func TestCloudAdminTemplatesGraphErrors(t *testing.T) {
	srv, _, fg := newTestServerWithCloud(t)

	// Meta 4xx -> 400 echoing Meta's body verbatim.
	fg.Script(400, `{"error":{"message":"Invalid template name"}}`)
	rec := cloudRequest(t, srv, http.MethodGet,
		templatesSessionPath("cloud-main", "/cloud/templates")+"?name=order_update", nil, true)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("Meta 400 status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
	}
	env := decodeErrorEnvelope(t, rec)
	want := `Meta rejected the request (400): {"error":{"message":"Invalid template name"}}`
	if env.Error.Message != want {
		t.Fatalf("Meta 400 message = %q, want %q", env.Error.Message, want)
	}

	// Meta 5xx -> 500.
	fg.Script(503, `{"error":{"message":"try later"}}`)
	rec = cloudRequest(t, srv, http.MethodPost, templatesSessionPath("cloud-main", "/cloud/templates/tpl-123"),
		map[string]any{"category": "UTILITY"}, true)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("Meta 503 status = %d, want 500 (body %s)", rec.Code, rec.Body.String())
	}
	env = decodeErrorEnvelope(t, rec)
	if !strings.Contains(env.Error.Message, "cloud API returned 503") {
		t.Fatalf("Meta 503 message = %q", env.Error.Message)
	}
	if strings.Contains(env.Error.Message, adminCloudToken) {
		t.Fatal("error message leaked the access token")
	}
}

func TestCloudAdminTemplatesSessionGuards(t *testing.T) {
	type guardOp struct {
		name     string
		method   string
		path     string
		body     any
		usesWABA bool // get/edit address the template ID directly
	}
	ops := []guardOp{
		{"list_templates", http.MethodGet, "/cloud/templates", nil, true},
		{"create_template", http.MethodPost, "/cloud/templates",
			map[string]any{"name": "promo", "language": "en_US", "category": "MARKETING", "components": []any{}}, true},
		{"delete_template", http.MethodDelete, "/cloud/templates?name=promo", nil, true},
		{"template_namespace", http.MethodGet, "/cloud/templates/namespace", nil, true},
		{"get_template", http.MethodGet, "/cloud/templates/tpl-123", nil, false},
		{"edit_template", http.MethodPost, "/cloud/templates/tpl-123", map[string]any{"category": "UTILITY"}, false},
	}

	for _, op := range ops {
		t.Run(op.name+" non-cloud", func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)
			rec := cloudRequest(t, srv, op.method, templatesSessionPath("web-main", op.path), op.body, true)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
			}
			env := decodeErrorEnvelope(t, rec)
			if env.Error.Message != "Not a whatsapp_cloud session" {
				t.Fatalf("message = %q", env.Error.Message)
			}
			if fg.Count() != 0 {
				t.Fatalf("non-cloud request made %d outbound Graph calls", fg.Count())
			}
		})
		t.Run(op.name+" unknown session", func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)
			rec := cloudRequest(t, srv, op.method, templatesSessionPath("missing", op.path), op.body, true)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404 (body %s)", rec.Code, rec.Body.String())
			}
			if fg.Count() != 0 {
				t.Fatalf("unknown session made %d outbound Graph calls", fg.Count())
			}
		})
		if op.usesWABA {
			t.Run(op.name+" invalid stored WABA", func(t *testing.T) {
				srv, a, fg := newTestServerWithCloud(t)
				seedCloudNumberSession(t, a, "bad-waba", "bad*WABA", "pn-bad", "tok")
				rec := cloudRequest(t, srv, op.method, templatesSessionPath("bad-waba", op.path), op.body, true)
				if rec.Code != http.StatusBadRequest {
					t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
				}
				env := decodeErrorEnvelope(t, rec)
				if env.Error.Message != "session has no waba_id; set it via POST /cloud/connect" {
					t.Fatalf("message = %q", env.Error.Message)
				}
				if fg.Count() != 0 {
					t.Fatalf("invalid WABA made %d outbound Graph calls", fg.Count())
				}
			})
		}
	}
}
