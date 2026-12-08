package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/fiandev/wago/internal/model"
)

func decodeCommerceGraphBody(t *testing.T, req fakeGraphRequest) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatalf("decode graph request body %q: %v", req.Body, err)
	}
	return body
}

func assertCommerceSendResponse(t *testing.T, rec *httptest.ResponseRecorder, wantTo string) {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	var resp model.MessageResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode MessageResponse: %v (body %s)", err, rec.Body.String())
	}
	if resp.MessageID != "wamid.TEST" {
		t.Errorf("message_id = %q, want wamid.TEST", resp.MessageID)
	}
	if resp.To != wantTo {
		t.Errorf("to = %q, want %q", resp.To, wantTo)
	}
	if resp.Timestamp <= 0 {
		t.Errorf("timestamp = %d, want a positive unix second", resp.Timestamp)
	}
}

func TestCloudCommerceSendPayloads(t *testing.T) {
	cases := []struct {
		name                string
		path                string
		bodyJSON            string
		wantTo              string
		wantInteractiveJSON string
	}{
		{
			name:     "product",
			path:     "/messages/product",
			bodyJSON: `{"to":"+62 812-3456-7890","catalog_id":"CAT-1","product_retailer_id":"SKU-1","body":"Look","footer":"Deals","unknown_extra":true}`,
			wantTo:   "6281234567890",
			wantInteractiveJSON: `{"type":"product","body":{"text":"Look"},"footer":{"text":"Deals"},
				"action":{"catalog_id":"CAT-1","product_retailer_id":"SKU-1"}}`,
		},
		{
			name:                "product without optional body and footer",
			path:                "/messages/product",
			bodyJSON:            `{"to":"6281234567890","catalog_id":"CAT-1","product_retailer_id":"SKU-2"}`,
			wantTo:              "6281234567890",
			wantInteractiveJSON: `{"type":"product","action":{"catalog_id":"CAT-1","product_retailer_id":"SKU-2"}}`,
		},
		{
			name:     "product list",
			path:     "/messages/product-list",
			bodyJSON: `{"to":"6281234567890","catalog_id":"CAT-1","header":"Picks","body":"Tap one","footer":"F","sections":[{"title":"A","product_retailer_ids":["SKU-1","SKU-2"]},{"title":"B","product_retailer_ids":["SKU-3"]}]}`,
			wantTo:   "6281234567890",
			wantInteractiveJSON: `{"type":"product_list",
				"header":{"type":"text","text":"Picks"},
				"body":{"text":"Tap one"},
				"footer":{"text":"F"},
				"action":{"catalog_id":"CAT-1","sections":[
					{"title":"A","product_items":[{"product_retailer_id":"SKU-1"},{"product_retailer_id":"SKU-2"}]},
					{"title":"B","product_items":[{"product_retailer_id":"SKU-3"}]}]}}`,
		},
		{
			name:     "catalog with thumbnail",
			path:     "/messages/catalog",
			bodyJSON: `{"to":"6281234567890","body":"Shop","footer":"Deals","thumbnail_product_retailer_id":"SKU-9"}`,
			wantTo:   "6281234567890",
			wantInteractiveJSON: `{"type":"catalog_message","body":{"text":"Shop"},"footer":{"text":"Deals"},
				"action":{"name":"catalog_message","parameters":{"thumbnail_product_retailer_id":"SKU-9"}}}`,
		},
		{
			name:                "catalog without thumbnail from a JID recipient",
			path:                "/messages/catalog",
			bodyJSON:            `{"to":"628777@s.whatsapp.net","body":"Shop"}`,
			wantTo:              "628777",
			wantInteractiveJSON: `{"type":"catalog_message","body":{"text":"Shop"},"action":{"name":"catalog_message"}}`,
		},
		{
			name:     "order details defaults to India",
			path:     "/messages/order-details",
			bodyJSON: `{"to":"6281","header":{"type":"image","image":{"link":"https://example.com/a.png"}},"body":"Your order","footer":"Thanks","parameters":{"reference_id":"ref-1","currency":"INR"}}`,
			wantTo:   "6281",
			wantInteractiveJSON: `{"type":"order_details",
				"header":{"type":"image","image":{"link":"https://example.com/a.png"}},
				"body":{"text":"Your order"},
				"footer":{"text":"Thanks"},
				"action":{"name":"review_and_pay","parameters":{"reference_id":"ref-1","currency":"INR"}}}`,
		},
		{
			name:     "order details Singapore nesting",
			path:     "/messages/order-details",
			bodyJSON: `{"to":"6281","region":"SG","body":"Your order","parameters":{"reference_id":"ref-1","currency":"SGD"}}`,
			wantTo:   "6281",
			wantInteractiveJSON: `{"type":"order_details","order_details":{
				"body":{"text":"Your order"},
				"action":{"reference_id":"ref-1","currency":"SGD"}}}`,
		},
		{
			name:     "order status",
			path:     "/messages/order-status",
			bodyJSON: `{"to":"6281","body":"Shipped","reference_id":"ref-1","status":"shipped"}`,
			wantTo:   "6281",
			wantInteractiveJSON: `{"type":"order_status","body":{"text":"Shipped"},
				"action":{"name":"review_order","parameters":{"reference_id":"ref-1","order":{"status":"shipped"}}}}`,
		},
		{
			name:     "order status with description",
			path:     "/messages/order-status",
			bodyJSON: `{"to":"6281","body":"On the way","reference_id":"ref-1","status":"shipped","description":"Courier picked it up"}`,
			wantTo:   "6281",
			wantInteractiveJSON: `{"type":"order_status","body":{"text":"On the way"},
				"action":{"name":"review_order","parameters":{"reference_id":"ref-1","order":{"status":"shipped","description":"Courier picked it up"}}}}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)
			fg.Script(http.StatusOK, `{"messages":[{"id":"wamid.TEST"}]}`)

			rec := cloudRequest(t, srv, http.MethodPost,
				"/api/v1/sessions/cloud-main"+tc.path, []byte(tc.bodyJSON), true)
			assertCommerceSendResponse(t, rec, tc.wantTo)

			req := fg.Request(t, 1, http.MethodPost, "/v21.0/pn-cloud-main/messages")
			if req.RawQuery != "" {
				t.Errorf("query = %q, want empty", req.RawQuery)
			}
			if got := req.Header.Get("Authorization"); got != "Bearer EAAG-test-access-token" {
				t.Errorf("authorization = %q, want the session bearer token", got)
			}

			envelope := decodeCommerceGraphBody(t, req)
			if envelope["messaging_product"] != "whatsapp" || envelope["recipient_type"] != "individual" || envelope["type"] != "interactive" {
				t.Errorf("envelope = %v, want whatsapp/individual/interactive", envelope)
			}
			if envelope["to"] != tc.wantTo {
				t.Errorf("graph to = %v, want %q", envelope["to"], tc.wantTo)
			}
			if _, ok := envelope["interactive"]; !ok {
				t.Fatalf("envelope has no interactive object: %v", envelope)
			}

			var want any
			if err := json.Unmarshal([]byte(tc.wantInteractiveJSON), &want); err != nil {
				t.Fatalf("bad expected interactive JSON: %v", err)
			}
			if !reflect.DeepEqual(envelope["interactive"], want) {
				gotJSON, _ := json.Marshal(envelope["interactive"])
				wantJSON, _ := json.Marshal(want)
				t.Errorf("interactive =\n%s\nwant\n%s", gotJSON, wantJSON)
			}
		})
	}
}

// --- validation -----------------------------------------------------------

func commerceSectionJSON(title string, ids ...string) string {
	quoted := make([]string, 0, len(ids))
	for _, id := range ids {
		quoted = append(quoted, fmt.Sprintf("%q", id))
	}
	return fmt.Sprintf(`{"title":%q,"product_retailer_ids":[%s]}`, title, strings.Join(quoted, ","))
}

func commerceProductListJSON(sections ...string) string {
	return `{"to":"6281","catalog_id":"CAT","header":"H","body":"B","sections":[` +
		strings.Join(sections, ",") + `]}`
}

func TestCloudCommerceSendValidation(t *testing.T) {
	manySections := make([]string, 0, 11)
	for i := 0; i < 11; i++ {
		manySections = append(manySections, commerceSectionJSON("S", "SKU"))
	}
	twenty := make([]string, 0, 20)
	for i := 0; i < 20; i++ {
		twenty = append(twenty, fmt.Sprintf("SKU-%d", i))
	}
	eleven := make([]string, 0, 11)
	for i := 0; i < 11; i++ {
		eleven = append(eleven, fmt.Sprintf("SKU-%d", i))
	}

	cases := []struct {
		name    string
		path    string
		body    string
		wantMsg string
	}{
		{
			name:    "product list without sections",
			path:    "/messages/product-list",
			body:    commerceProductListJSON(),
			wantMsg: "sections must contain between 1 and 10 entries",
		},
		{
			name:    "product list over ten sections",
			path:    "/messages/product-list",
			body:    commerceProductListJSON(manySections...),
			wantMsg: "sections must contain between 1 and 10 entries",
		},
		{
			name:    "product list over thirty products",
			path:    "/messages/product-list",
			body:    commerceProductListJSON(commerceSectionJSON("A", twenty...), commerceSectionJSON("B", eleven...)),
			wantMsg: "at most 30 products per message, got 31",
		},
		{
			name:    "product list section with blank title",
			path:    "/messages/product-list",
			body:    commerceProductListJSON(commerceSectionJSON("  ", "SKU-1")),
			wantMsg: "every section needs a title and at least one product",
		},
		{
			name:    "product list section with no products",
			path:    "/messages/product-list",
			body:    commerceProductListJSON(commerceSectionJSON("A")),
			wantMsg: "every section needs a title and at least one product",
		},
		{
			name:    "order details unknown region",
			path:    "/messages/order-details",
			body:    `{"to":"6281","region":"US","body":"B","parameters":{"reference_id":"ref"}}`,
			wantMsg: "region must be one of IN, SG",
		},
		{
			name:    "order details parameters array",
			path:    "/messages/order-details",
			body:    `{"to":"6281","body":"B","parameters":[]}`,
			wantMsg: "parameters must be an object",
		},
		{
			name:    "order details parameters string",
			path:    "/messages/order-details",
			body:    `{"to":"6281","body":"B","parameters":"nope"}`,
			wantMsg: "parameters must be an object",
		},
		{
			name:    "invalid recipient",
			path:    "/messages/product",
			body:    `{"to":"not-a-phone","catalog_id":"CAT","product_retailer_id":"SKU"}`,
			wantMsg: "Invalid JID: not-a-phone",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)

			rec := cloudRequest(t, srv, http.MethodPost,
				"/api/v1/sessions/cloud-main"+tc.path, []byte(tc.body), true)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
			}
			if msg := decodeErrorEnvelope(t, rec).Error.Message; msg != tc.wantMsg {
				t.Errorf("message = %q, want %q", msg, tc.wantMsg)
			}
			if fg.Count() != 0 {
				t.Errorf("made %d graph calls, want 0", fg.Count())
			}
		})
	}
}

func TestCloudCommerceSendRequiredFields(t *testing.T) {
	cases := []struct {
		name string
		path string
		body string
	}{
		{"product missing catalog id", "/messages/product", `{"to":"6281","product_retailer_id":"SKU"}`},
		{"product list missing sections", "/messages/product-list", `{"to":"6281","catalog_id":"CAT","header":"H","body":"B"}`},
		{"catalog missing body", "/messages/catalog", `{"to":"6281"}`},
		{"order details missing parameters", "/messages/order-details", `{"to":"6281","body":"B"}`},
		{"order status missing reference id", "/messages/order-status", `{"to":"6281","body":"B","status":"shipped"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)
			rec := cloudRequest(t, srv, http.MethodPost,
				"/api/v1/sessions/cloud-main"+tc.path, []byte(tc.body), true)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
			}
			if fg.Count() != 0 {
				t.Errorf("made %d graph calls, want 0", fg.Count())
			}
		})
	}
}

// --- session guard --------------------------------------------------------

var commerceSendBodies = map[string]string{
	"/messages/product":       `{"to":"6281","catalog_id":"CAT","product_retailer_id":"SKU"}`,
	"/messages/product-list":  `{"to":"6281","catalog_id":"CAT","header":"H","body":"B","sections":[{"title":"A","product_retailer_ids":["SKU"]}]}`,
	"/messages/catalog":       `{"to":"6281","body":"Shop"}`,
	"/messages/order-details": `{"to":"6281","body":"B","parameters":{"reference_id":"ref"}}`,
	"/messages/order-status":  `{"to":"6281","body":"B","reference_id":"ref","status":"shipped"}`,
}

func TestCloudCommerceSendSessionGuard(t *testing.T) {
	for path, body := range commerceSendBodies {
		path := path
		body := body

		t.Run("web session "+path, func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)
			rec := cloudRequest(t, srv, http.MethodPost,
				"/api/v1/sessions/web-main"+path, []byte(body), true)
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

		t.Run("unknown session "+path, func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)
			rec := cloudRequest(t, srv, http.MethodPost,
				"/api/v1/sessions/nope"+path, []byte(body), true)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404 (body %s)", rec.Code, rec.Body.String())
			}
			if fg.Count() != 0 {
				t.Errorf("made %d graph calls, want 0", fg.Count())
			}
		})

		t.Run("missing auth "+path, func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)
			rec := cloudRequest(t, srv, http.MethodPost,
				"/api/v1/sessions/cloud-main"+path, []byte(body), false)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401 (body %s)", rec.Code, rec.Body.String())
			}
			if fg.Count() != 0 {
				t.Errorf("made %d graph calls, want 0", fg.Count())
			}
		})
	}
}

// --- Meta failures --------------------------------------------------------

func TestCloudCommerceSendMetaErrors(t *testing.T) {
	for path, body := range commerceSendBodies {
		t.Run("4xx "+path, func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)
			fg.Script(http.StatusBadRequest, `{"error":{"message":"rejected"}}`)

			rec := cloudRequest(t, srv, http.MethodPost,
				"/api/v1/sessions/cloud-main"+path, []byte(body), true)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
			}
			want := `Meta rejected the request (400): {"error":{"message":"rejected"}}`
			if msg := decodeErrorEnvelope(t, rec).Error.Message; msg != want {
				t.Errorf("message = %q, want %q", msg, want)
			}
		})

		t.Run("5xx "+path, func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)
			fg.Script(http.StatusInternalServerError, `boom`)

			rec := cloudRequest(t, srv, http.MethodPost,
				"/api/v1/sessions/cloud-main"+path, []byte(body), true)
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want 500 (body %s)", rec.Code, rec.Body.String())
			}
		})
	}
}
