package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
)

// cloudMessageSendOpIDs are the six /messages sends that the frozen spec also
// tags "cloud". Enumerated explicitly so the count check survives a future
// tag reshuffle.
var cloudMessageSendOpIDs = []string{
	"send_template",
	"send_catalog",
	"send_product",
	"send_product_list",
	"send_order_details",
	"send_order_status",
}

func readFrozenCloudSpec(t *testing.T) (frozenSpec, map[string]map[string]frozenOperation, []string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "api", "openapi.json"))
	if err != nil {
		t.Fatalf("read api/openapi.json: %v", err)
	}
	var frozen frozenSpec
	if err := json.Unmarshal(raw, &frozen); err != nil {
		t.Fatalf("parse api/openapi.json: %v", err)
	}

	subset := make(map[string]map[string]frozenOperation)
	var ids []string
	for path, methods := range frozen.Paths {
		for method, op := range methods {
			isCloud := false
			for _, tag := range op.Tags {
				if tag == "cloud" {
					isCloud = true
					break
				}
			}
			if !isCloud {
				for _, id := range cloudMessageSendOpIDs {
					if op.OperationID == id {
						isCloud = true
						break
					}
				}
			}
			if !isCloud {
				continue
			}
			if subset[path] == nil {
				subset[path] = make(map[string]frozenOperation)
			}
			subset[path][method] = op
			ids = append(ids, op.OperationID)
		}
	}
	return frozen, subset, ids
}

// assertCloudContract requires every requested operation (or every tag=cloud
// operation when opIDs is empty) to exist with an identical path, method and
// operation ID. It fails if the frozen count does not match the request.
func assertCloudContract(t *testing.T, srv *Server, opIDs ...string) {
	t.Helper()
	_, byTag, tagIDs := readFrozenCloudSpec(t)

	subset := byTag
	if len(opIDs) > 0 {
		want := make(map[string]bool, len(opIDs))
		for _, id := range opIDs {
			want[id] = true
		}
		subset = make(map[string]map[string]frozenOperation)
		found := 0
		for path, methods := range byTag {
			for method, op := range methods {
				if !want[op.OperationID] {
					continue
				}
				if subset[path] == nil {
					subset[path] = make(map[string]frozenOperation)
				}
				subset[path][method] = op
				found++
			}
		}
		if found != len(want) {
			t.Fatalf("assertCloudContract: requested %d operation IDs, found %d in frozen spec", len(want), found)
		}
	} else {
		opIDs = tagIDs
	}

	diffs := checkOpenAPIContract(frozenSpec{OpenAPI: "3.1.0", Paths: subset}, srv.API.OpenAPI())
	if len(diffs) > 0 {
		t.Fatalf("cloud OpenAPI contract failed (%d diffs):\n%s", len(diffs), strings.Join(diffs, "\n"))
	}
	if len(opIDs) == 0 {
		t.Fatal("assertCloudContract: no cloud operations selected")
	}
}

func TestOpenAPIContractPhase5(t *testing.T) {
	_, _, ids := readFrozenCloudSpec(t)
	if len(ids) != 69 {
		t.Fatalf("expected 69 cloud operations in frozen spec, got %d: %v", len(ids), ids)
	}

	srv, _ := newTestServer(t)
	assertCloudContract(t, srv, ids...)

	// The emitted document must contain exactly the same 69 cloud operation IDs.
	emitted := 0
	for _, methods := range srv.API.OpenAPI().Paths {
		for _, op := range []*huma.Operation{
			methods.Get, methods.Post, methods.Put, methods.Patch,
			methods.Delete, methods.Head, methods.Options, methods.Trace,
		} {
			if op == nil {
				continue
			}
			for _, tag := range op.Tags {
				if tag == "cloud" {
					emitted++
					break
				}
			}
		}
	}
	if emitted != 69 {
		t.Fatalf("emitted document has %d cloud-tagged operations, want 69", emitted)
	}
}

func TestCloudDuplicateOpIDHelper(t *testing.T) {
	newAPI := func(t *testing.T) huma.API {
		t.Helper()
		cfg := huma.DefaultConfig("cloud-test", "1.0.0")
		return humachi.New(chi.NewRouter(), cfg)
	}
	plain := func(context.Context, *struct{}) (*struct{ Body string }, error) {
		return &struct{ Body string }{}, nil
	}

	t.Run("huma panics on duplicate operation ID", func(t *testing.T) {
		api := newAPI(t)
		huma.Register(api, huma.Operation{OperationID: "send_typing", Method: http.MethodPost, Path: "/a"}, plain)
		defer func() {
			if recover() == nil {
				t.Fatal("expected huma to panic on a duplicate operation ID")
			}
		}()
		huma.Register(api, huma.Operation{OperationID: "send_typing", Method: http.MethodPost, Path: "/b"}, plain)
	})

	t.Run("registerFrozen rewrites the ID after registration", func(t *testing.T) {
		api := newAPI(t)
		huma.Register(api, huma.Operation{OperationID: "send_typing", Method: http.MethodPost, Path: "/existing"}, plain)

		registerCloudStub[cloudInSession](api, cloudOperation("send_typing", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/typing"))

		existing := api.OpenAPI().Paths["/existing"].Post
		frozen := api.OpenAPI().Paths["/api/v1/sessions/{session_id}/cloud/typing"].Post
		if existing == nil || frozen == nil {
			t.Fatalf("missing operation after registerFrozen: existing=%v frozen=%v", existing, frozen)
		}
		if existing.OperationID != "send_typing" || frozen.OperationID != "send_typing" {
			t.Fatalf("operation IDs = %q / %q, want send_typing", existing.OperationID, frozen.OperationID)
		}
	})
}

func TestCloudRawRoutesMounted(t *testing.T) {
	srv, _ := newTestServer(t)
	doc := srv.API.OpenAPI()
	rawPaths := []string{
		"/api/v1/sessions/{session_id}/cloud/webhook",
		"/api/v1/sessions/{session_id}/cloud/media",
		"/api/v1/sessions/{session_id}/cloud/media/{media_id}",
		"/api/v1/sessions/{session_id}/cloud/media/{media_id}/download",
		"/api/v1/sessions/{session_id}/cloud/flow-endpoint/exchange",
	}
	for _, p := range rawPaths {
		if _, ok := doc.Paths[p]; ok {
			t.Errorf("raw route %s must not appear in the OpenAPI document", p)
		}
	}

	// Webhook is auth-exempt (Meta calls it directly): an unknown session is a
	// 404, never a 401 from the bearer middleware.
	rec := cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/cloud-main/cloud/webhook?hub.mode=subscribe", nil, false)
	if rec.Code == http.StatusUnauthorized {
		t.Fatalf("GET webhook was not auth-exempt: %d", rec.Code)
	}
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET webhook = %d, want 404 (body %s)", rec.Code, rec.Body.String())
	}

	// Media routes stay bearer-protected.
	rec = cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/cloud-main/cloud/media/m1", nil, false)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated media GET = %d, want 401", rec.Code)
	}
	rec = cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/cloud-main/cloud/media/m1", nil, true)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("authenticated media GET = %d, want 404 (body %s)", rec.Code, rec.Body.String())
	}
	rec = cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/cloud-main/cloud/media/m1/download", nil, true)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("authenticated media download = %d, want 404", rec.Code)
	}

	// Exchange is auth-exempt: an unknown session is a 404, never a 401 from the
	// bearer middleware.
	rec = cloudRequest(t, srv, http.MethodPost, "/api/v1/sessions/cloud-main/cloud/flow-endpoint/exchange", []byte(`{}`), false)
	if rec.Code == http.StatusUnauthorized {
		t.Fatalf("flow endpoint exchange was not auth-exempt: %d", rec.Code)
	}
	if rec.Code != http.StatusNotFound {
		t.Fatalf("flow endpoint exchange = %d, want 404 (body %s)", rec.Code, rec.Body.String())
	}
}

func TestCloudAdditionalPropertiesAccepted(t *testing.T) {
	srv, _, _ := newTestServerWithCloud(t)

	cases := []struct {
		name string
		path string
		body string
	}{
		{
			"connect",
			"/api/v1/sessions/cloud-main/cloud/connect",
			`{"waba_id":"w","phone_number_id":"p","access_token":"t","app_secret":"s","webhook_verify_token":"v","totally_unknown_field":{"nested":true}}`,
		},
		{"send_template", "/api/v1/sessions/cloud-main/messages/template", `{"to":"628","name":"hello_world","language_code":"en_US","unknown_extra":[1,2,3]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := cloudRequest(t, srv, http.MethodPost, tc.path, []byte(tc.body), true)
			if rec.Code == http.StatusUnprocessableEntity {
				t.Fatalf("unknown body field rejected with 422: %s", rec.Body.String())
			}
			// Both operations are implemented; unknown fields must be ignored.
			if tc.name == "connect" || tc.name == "send_template" {
				if rec.Code != http.StatusOK {
					t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
				}
				return
			}
			if rec.Code != http.StatusNotImplemented {
				t.Fatalf("status = %d, want 501 (body %s)", rec.Code, rec.Body.String())
			}
			env := decodeErrorEnvelope(t, rec)
			if env.Success || env.Error.Code != http.StatusNotImplemented {
				t.Fatalf("unexpected error envelope: %+v", env)
			}
		})
	}
}

// compile-time guard that the shared cloud response type stays usable.
var _ = cloudRawOutput{}
