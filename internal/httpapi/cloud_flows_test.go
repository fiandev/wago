package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const flowsBase = "/api/v1/sessions/cloud-main/cloud"

// flowMultipartParts decodes a multipart body and returns text fields and file
// parts (with their part content types) separately.
func flowMultipartParts(t *testing.T, req fakeGraphRequest) (map[string]string, map[string][]byte, map[string]string) {
	t.Helper()
	_, params, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if err != nil {
		t.Fatalf("parse multipart content type: %v", err)
	}
	mr := multipart.NewReader(bytes.NewReader(req.Body), params["boundary"])
	fields := map[string]string{}
	files := map[string][]byte{}
	fileTypes := map[string]string{}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read multipart part: %v", err)
		}
		data, err := io.ReadAll(part)
		if err != nil {
			t.Fatalf("read multipart part body: %v", err)
		}
		name := part.FormName()
		if part.FileName() != "" {
			files[name] = data
			fileTypes[name] = part.Header.Get("Content-Type")
		} else {
			fields[name] = string(data)
		}
	}
	return fields, files, fileTypes
}

func flowGraphQuery(t *testing.T, req fakeGraphRequest) url.Values {
	t.Helper()
	values, err := url.ParseQuery(req.RawQuery)
	if err != nil {
		t.Fatalf("parse raw query %q: %v", req.RawQuery, err)
	}
	return values
}

func TestCloudFlowsHappyPath(t *testing.T) {
	type op struct {
		name        string
		method      string
		path        string
		body        string
		graphMethod string
		graphPath   string
	}
	ops := []op{
		{"list_flows", http.MethodGet, flowsBase + "/flows", "", http.MethodGet, "/v21.0/waba-cloud-main/flows"},
		{"create_flow", http.MethodPost, flowsBase + "/flows", `{"name":"Booking","categories":["APPOINTMENT_BOOKING"],"clone_flow_id":"flow-0"}`, http.MethodPost, "/v21.0/waba-cloud-main/flows"},
		{"migrate_flows", http.MethodPost, flowsBase + "/flows-migrate", `{"source_waba_id":"waba-src","source_flow_names":["A","B"]}`, http.MethodPost, "/v21.0/waba-cloud-main/migrate_flows"},
		{"get_flow", http.MethodGet, flowsBase + "/flows/flow-1", "", http.MethodGet, "/v21.0/flow-1"},
		{"update_flow_metadata", http.MethodPost, flowsBase + "/flows/flow-1", `{"name":"New","endpoint_uri":"https://example.com/f"}`, http.MethodPost, "/v21.0/flow-1"},
		{"delete_flow", http.MethodDelete, flowsBase + "/flows/flow-1", "", http.MethodDelete, "/v21.0/flow-1"},
		{"get_flow_assets", http.MethodGet, flowsBase + "/flows/flow-1/assets", "", http.MethodGet, "/v21.0/flow-1/assets"},
		{"deprecate_flow", http.MethodPost, flowsBase + "/flows/flow-1/deprecate", "", http.MethodPost, "/v21.0/flow-1/deprecate"},
		{"update_flow_json", http.MethodPut, flowsBase + "/flows/flow-1/json", `{"version":"3.0","screens":[{"id":"WELCOME"}]}`, http.MethodPost, "/v21.0/flow-1/assets"},
		{"flow_metrics", http.MethodGet, flowsBase + "/flows/flow-1/metrics?metric=ENDPOINT_REQUEST_COUNT&granularity=DAY&since=2024-01-01&until=2024-01-31", "", http.MethodGet, "/v21.0/flow-1"},
		{"publish_flow", http.MethodPost, flowsBase + "/flows/flow-1/publish", "", http.MethodPost, "/v21.0/flow-1/publish"},
		{"send_flow", http.MethodPost, flowsBase + "/flows/flow-1/send", `{"to":"6281","flow_cta":"Book","body":"Pick a slot","screen":"WELCOME","flow_token":"tok-1","header":"Clinic","data":{"name":"Ada"}}`, http.MethodPost, "/v21.0/pn-cloud-main/messages"},
		{"configure_flow_endpoint", http.MethodPost, flowsBase + "/flow-endpoint", `{"forward_url":"https://8.8.8.8/flow"}`, http.MethodPost, "/v21.0/pn-cloud-main/whatsapp_business_encryption"},
	}

	for _, tc := range ops {
		t.Run(tc.name, func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)
			fg.Script(http.StatusOK, `{"success":true}`)

			var body any
			if tc.body != "" {
				body = []byte(tc.body)
			}
			rec := cloudRequest(t, srv, tc.method, tc.path, body, true)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
			}

			req := fg.Request(t, 1, tc.graphMethod, tc.graphPath)
			if got := req.Header.Get("Authorization"); got != "Bearer EAAG-test-access-token" {
				t.Errorf("authorization = %q", got)
			}
			if tc.name == "flow_metrics" {
				fields := flowGraphQuery(t, req).Get("fields")
				want := "metric.name(ENDPOINT_REQUEST_COUNT).granularity(DAY).since(2024-01-01).until(2024-01-31)"
				if fields != want {
					t.Errorf("fields = %q, want %q", fields, want)
				}
			}
		})
	}
}

func TestCloudFlowsRequestBodies(t *testing.T) {
	t.Run("create_flow multipart", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		fg.Script(http.StatusOK, `{"id":"flow-1"}`)
		rec := cloudRequest(t, srv, http.MethodPost, flowsBase+"/flows",
			[]byte(`{"name":"Booking","categories":["SURVEY","OTHER"],"clone_flow_id":"flow-0","unknown":1}`), true)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d (body %s)", rec.Code, rec.Body.String())
		}
		fields, files, _ := flowMultipartParts(t, fg.Request(t, 1, http.MethodPost, "/v21.0/waba-cloud-main/flows"))
		if len(files) != 0 {
			t.Errorf("unexpected file parts: %v", files)
		}
		if fields["name"] != "Booking" || fields["categories"] != `["SURVEY","OTHER"]` || fields["clone_flow_id"] != "flow-0" {
			t.Errorf("multipart fields = %v", fields)
		}
	})

	t.Run("update_flow_metadata only sends present fields", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		fg.Script(http.StatusOK, `{"success":true}`)
		rec := cloudRequest(t, srv, http.MethodPost, flowsBase+"/flows/flow-1",
			[]byte(`{"categories":["OTHER"],"unknown":true}`), true)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d (body %s)", rec.Code, rec.Body.String())
		}
		fields, _, _ := flowMultipartParts(t, fg.Request(t, 1, http.MethodPost, "/v21.0/flow-1"))
		if len(fields) != 1 || fields["categories"] != `["OTHER"]` {
			t.Errorf("multipart fields = %v, want only categories", fields)
		}
	})

	t.Run("migrate_flows multipart", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		fg.Script(http.StatusOK, `{"success":true}`)
		rec := cloudRequest(t, srv, http.MethodPost, flowsBase+"/flows-migrate",
			[]byte(`{"source_waba_id":"waba-src","source_flow_names":["A","B"]}`), true)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d (body %s)", rec.Code, rec.Body.String())
		}
		fields, _, _ := flowMultipartParts(t, fg.Request(t, 1, http.MethodPost, "/v21.0/waba-cloud-main/migrate_flows"))
		if fields["source_waba_id"] != "waba-src" || fields["source_flow_names"] != `["A","B"]` {
			t.Errorf("multipart fields = %v", fields)
		}
	})

	t.Run("update_flow_json uploads application/json file", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		fg.Script(http.StatusOK, `{"success":true}`)
		rec := cloudRequest(t, srv, http.MethodPut, flowsBase+"/flows/flow-1/json",
			[]byte(`{"version":"3.0","screens":[]}`), true)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d (body %s)", rec.Code, rec.Body.String())
		}
		fields, files, types := flowMultipartParts(t, fg.Request(t, 1, http.MethodPost, "/v21.0/flow-1/assets"))
		if fields["name"] != "flow.json" || fields["asset_type"] != "FLOW_JSON" {
			t.Errorf("multipart fields = %v", fields)
		}
		if types["file"] != "application/json" {
			t.Errorf("file part content type = %q, want application/json", types["file"])
		}
		if string(files["file"]) != `{"screens":[],"version":"3.0"}` && string(files["file"]) != `{"version":"3.0","screens":[]}` {
			t.Errorf("flow json = %s", files["file"])
		}
	})

	t.Run("send_flow builds interactive flow payload", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		fg.Script(http.StatusOK, `{"messages":[{"id":"wamid.FLOW"}]}`)
		rec := cloudRequest(t, srv, http.MethodPost, flowsBase+"/flows/flow-1/send",
			[]byte(`{"to":"6281","flow_cta":"Book","body":"Pick a slot","header":"Clinic","footer":"Thanks","flow_token":"tok-1","screen":"WELCOME","data":{"name":"Ada"}}`), true)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d (body %s)", rec.Code, rec.Body.String())
		}
		var resp struct {
			MessageID string `json:"message_id"`
			Timestamp int64  `json:"timestamp"`
			To        string `json:"to"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if resp.MessageID != "wamid.FLOW" || resp.To != "6281" || resp.Timestamp <= 0 {
			t.Fatalf("response = %+v", resp)
		}

		var envelope map[string]any
		if err := json.Unmarshal(fg.Request(t, 1, http.MethodPost, "/v21.0/pn-cloud-main/messages").Body, &envelope); err != nil {
			t.Fatalf("decode graph body: %v", err)
		}
		if envelope["type"] != "interactive" {
			t.Fatalf("type = %v", envelope["type"])
		}
		interactive := envelope["interactive"].(map[string]any)
		if interactive["type"] != "flow" {
			t.Fatalf("interactive.type = %v", interactive["type"])
		}
		action := interactive["action"].(map[string]any)
		if action["name"] != "flow" {
			t.Fatalf("action.name = %v", action["name"])
		}
		parameters := action["parameters"].(map[string]any)
		if parameters["flow_message_version"] != "3" || parameters["flow_id"] != "flow-1" ||
			parameters["flow_action"] != "navigate" || parameters["mode"] != "published" ||
			parameters["flow_token"] != "tok-1" {
			t.Fatalf("parameters = %v", parameters)
		}
		payload := parameters["flow_action_payload"].(map[string]any)
		if payload["screen"] != "WELCOME" {
			t.Fatalf("flow_action_payload = %v", payload)
		}
		if data := payload["data"].(map[string]any); data["name"] != "Ada" {
			t.Fatalf("data = %v", payload["data"])
		}
	})

	t.Run("send_flow data_exchange has no action payload", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		fg.Script(http.StatusOK, `{"messages":[{"id":"wamid.FLOW"}]}`)
		rec := cloudRequest(t, srv, http.MethodPost, flowsBase+"/flows/flow-1/send",
			[]byte(`{"to":"6281","flow_cta":"Book","body":"Pick","flow_action":"data_exchange"}`), true)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d (body %s)", rec.Code, rec.Body.String())
		}
		var envelope map[string]any
		_ = json.Unmarshal(fg.Request(t, 1, http.MethodPost, "/v21.0/pn-cloud-main/messages").Body, &envelope)
		parameters := envelope["interactive"].(map[string]any)["action"].(map[string]any)["parameters"].(map[string]any)
		if _, ok := parameters["flow_action_payload"]; ok {
			t.Fatalf("data_exchange must not carry flow_action_payload: %v", parameters)
		}
	})
}

func TestCloudFlowsValidationNoOutbound(t *testing.T) {
	cases := []struct {
		name    string
		method  string
		path    string
		body    string
		wantMsg string
	}{
		{"create_flow empty categories", http.MethodPost, flowsBase + "/flows", `{"name":"x","categories":[]}`, "categories must contain at least one category"},
		{"create_flow missing name", http.MethodPost, flowsBase + "/flows", `{"categories":["OTHER"]}`, ""},
		{"update_flow_metadata nothing", http.MethodPost, flowsBase + "/flows/flow-1", `{"unknown":true}`, "at least one of name, categories, endpoint_uri is required"},
		{"migrate_flows invalid source", http.MethodPost, flowsBase + "/flows-migrate", `{"source_waba_id":"bad/id"}`, "invalid source_waba_id"},
		{"flow_metrics bad metric", http.MethodGet, flowsBase + "/flows/flow-1/metrics?metric=NOPE&granularity=DAY", "", "metric must be one of ENDPOINT_REQUEST_COUNT, ENDPOINT_REQUEST_ERROR, ENDPOINT_REQUEST_ERROR_RATE, ENDPOINT_REQUEST_LATENCY_SECONDS_CEIL, ENDPOINT_AVAILABILITY"},
		{"flow_metrics bad granularity", http.MethodGet, flowsBase + "/flows/flow-1/metrics?metric=ENDPOINT_REQUEST_COUNT&granularity=WEEK", "", "granularity must be one of DAY, HOUR, LIFETIME"},
		{"flow_metrics bad since", http.MethodGet, flowsBase + "/flows/flow-1/metrics?metric=ENDPOINT_REQUEST_COUNT&granularity=DAY&since=2024-1-1", "", "since must be YYYY-MM-DD"},
		{"flow_metrics bad until", http.MethodGet, flowsBase + "/flows/flow-1/metrics?metric=ENDPOINT_REQUEST_COUNT&granularity=DAY&until=31-01-2024", "", "until must be YYYY-MM-DD"},
		{"invalid flow id", http.MethodGet, flowsBase + "/flows/flow$1", "", "invalid flow_id"},
		{"send_flow bad action", http.MethodPost, flowsBase + "/flows/flow-1/send", `{"to":"6281","flow_cta":"B","body":"B","flow_action":"live"}`, "flow_action must be navigate or data_exchange"},
		{"send_flow bad mode", http.MethodPost, flowsBase + "/flows/flow-1/send", `{"to":"6281","flow_cta":"B","body":"B","mode":"live"}`, "mode must be published or draft"},
		{"send_flow navigate without screen", http.MethodPost, flowsBase + "/flows/flow-1/send", `{"to":"6281","flow_cta":"B","body":"B"}`, "screen is required when flow_action is navigate"},
		{"configure_flow_endpoint private forward URL", http.MethodPost, flowsBase + "/flow-endpoint", `{"forward_url":"http://127.0.0.1:9/handler"}`, ""},
		{"configure_flow_endpoint loopback literal", http.MethodPost, flowsBase + "/flow-endpoint", `{"forward_url":"http://[::1]/handler"}`, ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)
			var body any
			if tc.body != "" {
				body = []byte(tc.body)
			}
			rec := cloudRequest(t, srv, tc.method, tc.path, body, true)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
			}
			if tc.wantMsg != "" {
				env := decodeErrorEnvelope(t, rec)
				if env.Error.Message != tc.wantMsg {
					t.Fatalf("message = %q, want %q", env.Error.Message, tc.wantMsg)
				}
			}
			if got := fg.Count(); got != 0 {
				t.Fatalf("invalid request made %d outbound Graph calls", got)
			}
		})
	}
}

func TestCloudFlowsMetaErrors(t *testing.T) {
	ops := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"list_flows", http.MethodGet, flowsBase + "/flows", ""},
		{"create_flow", http.MethodPost, flowsBase + "/flows", `{"name":"x","categories":["OTHER"]}`},
		{"migrate_flows", http.MethodPost, flowsBase + "/flows-migrate", `{"source_waba_id":"waba-src"}`},
		{"get_flow", http.MethodGet, flowsBase + "/flows/flow-1", ""},
		{"update_flow_metadata", http.MethodPost, flowsBase + "/flows/flow-1", `{"name":"n"}`},
		{"delete_flow", http.MethodDelete, flowsBase + "/flows/flow-1", ""},
		{"get_flow_assets", http.MethodGet, flowsBase + "/flows/flow-1/assets", ""},
		{"deprecate_flow", http.MethodPost, flowsBase + "/flows/flow-1/deprecate", ""},
		{"update_flow_json", http.MethodPut, flowsBase + "/flows/flow-1/json", `{"version":"3.0"}`},
		{"flow_metrics", http.MethodGet, flowsBase + "/flows/flow-1/metrics?metric=ENDPOINT_AVAILABILITY&granularity=LIFETIME", ""},
		{"publish_flow", http.MethodPost, flowsBase + "/flows/flow-1/publish", ""},
		{"send_flow", http.MethodPost, flowsBase + "/flows/flow-1/send", `{"to":"6281","flow_cta":"B","body":"B","screen":"S"}`},
		{"configure_flow_endpoint", http.MethodPost, flowsBase + "/flow-endpoint", `{"forward_url":"https://8.8.8.8/flow"}`},
	}
	for _, tc := range ops {
		t.Run(tc.name, func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)
			fg.Script(http.StatusBadRequest, `{"error":{"message":"bad request","code":100}}`)
			var body any
			if tc.body != "" {
				body = []byte(tc.body)
			}
			rec := cloudRequest(t, srv, tc.method, tc.path, body, true)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
			}
			env := decodeErrorEnvelope(t, rec)
			want := `Meta rejected the request (400): {"error":{"message":"bad request","code":100}}`
			if env.Error.Message != want {
				t.Fatalf("message = %q, want %q", env.Error.Message, want)
			}
			if fg.Count() != 1 {
				t.Fatalf("outbound calls = %d, want 1", fg.Count())
			}
		})
	}

	t.Run("Meta 5xx is 500", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		fg.Script(http.StatusInternalServerError, `{"error":{"message":"boom"}}`)
		rec := cloudRequest(t, srv, http.MethodGet, flowsBase+"/flows", nil, true)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500", rec.Code)
		}
		env := decodeErrorEnvelope(t, rec)
		want := `Meta call failed: cloud API returned 500: {"error":{"message":"boom"}}`
		if env.Error.Message != want {
			t.Fatalf("message = %q, want %q", env.Error.Message, want)
		}
	})
}

func TestCloudFlowsSessionGuards(t *testing.T) {
	ops := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"list_flows", http.MethodGet, "/flows", ""},
		{"create_flow", http.MethodPost, "/flows", `{"name":"x","categories":["OTHER"]}`},
		{"migrate_flows", http.MethodPost, "/flows-migrate", `{"source_waba_id":"waba-src"}`},
		{"get_flow", http.MethodGet, "/flows/flow-1", ""},
		{"update_flow_metadata", http.MethodPost, "/flows/flow-1", `{"name":"n"}`},
		{"delete_flow", http.MethodDelete, "/flows/flow-1", ""},
		{"get_flow_assets", http.MethodGet, "/flows/flow-1/assets", ""},
		{"deprecate_flow", http.MethodPost, "/flows/flow-1/deprecate", ""},
		{"update_flow_json", http.MethodPut, "/flows/flow-1/json", `{"version":"3.0"}`},
		{"flow_metrics", http.MethodGet, "/flows/flow-1/metrics?metric=ENDPOINT_REQUEST_COUNT&granularity=DAY", ""},
		{"publish_flow", http.MethodPost, "/flows/flow-1/publish", ""},
		{"send_flow", http.MethodPost, "/flows/flow-1/send", `{"to":"6281","flow_cta":"B","body":"B","screen":"S"}`},
		{"configure_flow_endpoint", http.MethodPost, "/flow-endpoint", `{}`},
		{"flow_public_key", http.MethodGet, "/flow-endpoint/public-key", ""},
	}

	for _, tc := range ops {
		t.Run(tc.name+" non-cloud", func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)
			var body any
			if tc.body != "" {
				body = []byte(tc.body)
			}
			rec := cloudRequest(t, srv, tc.method, "/api/v1/sessions/web-main/cloud"+tc.path, body, true)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
			}
			env := decodeErrorEnvelope(t, rec)
			if env.Error.Message != "Not a whatsapp_cloud session" {
				t.Fatalf("message = %q", env.Error.Message)
			}
			if fg.Count() != 0 {
				t.Fatalf("non-cloud request made outbound Graph calls")
			}
		})

		t.Run(tc.name+" unknown", func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)
			var body any
			if tc.body != "" {
				body = []byte(tc.body)
			}
			rec := cloudRequest(t, srv, tc.method, "/api/v1/sessions/does-not-exist/cloud"+tc.path, body, true)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404 (body %s)", rec.Code, rec.Body.String())
			}
			if fg.Count() != 0 {
				t.Fatalf("unknown-session request made outbound Graph calls")
			}
		})
	}
}

func TestCloudFlowEndpointConfigureAndPublicKey(t *testing.T) {
	srv, a, fg := newTestServerWithCloud(t)
	fg.Script(http.StatusOK, `{"id":"pn-cloud-main","business_public_key":"registered"}`)

	rec := cloudRequest(t, srv, http.MethodPost, flowsBase+"/flow-endpoint",
		[]byte(`{"forward_url":"https://8.8.8.8/flow"}`), true)
	if rec.Code != http.StatusOK {
		t.Fatalf("configure status = %d (body %s)", rec.Code, rec.Body.String())
	}
	var configured struct {
		PublicKey    string          `json:"public_key"`
		EndpointPath string          `json:"endpoint_path"`
		MetaResponse json.RawMessage `json:"meta_response"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &configured); err != nil {
		t.Fatalf("decode configure response: %v", err)
	}
	if !strings.HasPrefix(configured.PublicKey, "-----BEGIN PUBLIC KEY-----\n") {
		t.Fatalf("public_key is not SPKI PEM: %q", configured.PublicKey)
	}
	if configured.EndpointPath != "/api/v1/sessions/cloud-main/cloud/flow-endpoint/exchange" {
		t.Fatalf("endpoint_path = %q", configured.EndpointPath)
	}
	if string(configured.MetaResponse) != `{"id":"pn-cloud-main","business_public_key":"registered"}` {
		t.Fatalf("meta_response = %s", configured.MetaResponse)
	}

	fields, _, _ := flowMultipartParts(t, fg.Request(t, 1, http.MethodPost, "/v21.0/pn-cloud-main/whatsapp_business_encryption"))
	if fields["business_public_key"] != configured.PublicKey {
		t.Fatalf("registered key = %q, want %q", fields["business_public_key"], configured.PublicKey)
	}

	// The private key is stored and the forward URL is preserved.
	priv, forward, err := a.DB.GetFlowEndpoint(t.Context(), "cloud-main")
	if err != nil || priv == "" {
		t.Fatalf("stored flow key missing: %v", err)
	}
	if forward == nil || *forward != "https://8.8.8.8/flow" {
		t.Fatalf("stored forward URL = %v", forward)
	}

	// flow_public_key returns the stored key deterministically and makes no
	// Graph call.
	before := fg.Count()
	rec = cloudRequest(t, srv, http.MethodGet, flowsBase+"/flow-endpoint/public-key", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("public-key status = %d (body %s)", rec.Code, rec.Body.String())
	}
	var first struct {
		PublicKey string `json:"public_key"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &first); err != nil {
		t.Fatalf("decode public key: %v", err)
	}
	if first.PublicKey != configured.PublicKey {
		t.Fatalf("public-key = %q, want %q", first.PublicKey, configured.PublicKey)
	}
	rec = cloudRequest(t, srv, http.MethodGet, flowsBase+"/flow-endpoint/public-key", nil, true)
	var second struct {
		PublicKey string `json:"public_key"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &second)
	if second.PublicKey != first.PublicKey {
		t.Fatal("flow_public_key is not deterministic")
	}
	if fg.Count() != before {
		t.Fatalf("flow_public_key made %d outbound Graph calls", fg.Count()-before)
	}
}

func TestCloudFlowPublicKeyGeneratesOnFirstRead(t *testing.T) {
	srv, a, fg := newTestServerWithCloud(t)

	rec := cloudRequest(t, srv, http.MethodGet, flowsBase+"/flow-endpoint/public-key", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d (body %s)", rec.Code, rec.Body.String())
	}
	var first struct {
		PublicKey string `json:"public_key"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &first)
	if !strings.HasPrefix(first.PublicKey, "-----BEGIN PUBLIC KEY-----") {
		t.Fatalf("public_key = %q", first.PublicKey)
	}
	priv, _, err := a.DB.GetFlowEndpoint(t.Context(), "cloud-main")
	if err != nil || priv == "" {
		t.Fatalf("generated private key not persisted: %v", err)
	}
	if fg.Count() != 0 {
		t.Fatalf("flow_public_key made %d outbound Graph calls", fg.Count())
	}
}
