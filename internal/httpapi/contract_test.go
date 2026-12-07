package httpapi

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
)

type frozenSpec struct {
	OpenAPI string                                `json:"openapi"`
	Paths   map[string]map[string]frozenOperation `json:"paths"`
}

type frozenOperation struct {
	OperationID string              `json:"operationId"`
	Tags        []string            `json:"tags"`
	Security    []map[string]any    `json:"security"`
}

func checkOpenAPIContract(frozen frozenSpec, doc *huma.OpenAPI) []string {
	var diffs []string
	for path, methods := range frozen.Paths {
		pathItem, ok := doc.Paths[path]
		if !ok || pathItem == nil {
			for method, op := range methods {
				diffs = append(diffs, fmt.Sprintf("missing %s %s (operationId=%s)", strings.ToUpper(method), path, op.OperationID))
			}
			continue
		}
		for method, op := range methods {
			var gotOp *huma.Operation
			switch strings.ToLower(method) {
			case "get":
				gotOp = pathItem.Get
			case "post":
				gotOp = pathItem.Post
			case "put":
				gotOp = pathItem.Put
			case "patch":
				gotOp = pathItem.Patch
			case "delete":
				gotOp = pathItem.Delete
			}
			if gotOp == nil {
				diffs = append(diffs, fmt.Sprintf("missing %s %s (operationId=%s)", strings.ToUpper(method), path, op.OperationID))
				continue
			}
			if op.OperationID != "" && gotOp.OperationID != op.OperationID {
				diffs = append(diffs, fmt.Sprintf("operationId mismatch on %s %s: got %q, want %q",
					strings.ToUpper(method), path, gotOp.OperationID, op.OperationID))
			}
		}
	}
	return diffs
}

func TestOpenAPIContract(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "api", "openapi.json"))
	if err != nil {
		t.Fatalf("read api/openapi.json: %v", err)
	}
	var frozen frozenSpec
	if err := json.Unmarshal(raw, &frozen); err != nil {
		t.Fatalf("parse api/openapi.json: %v", err)
	}
	if len(frozen.Paths) == 0 {
		t.Fatal("api/openapi.json has no paths")
	}

	srv, _ := newTestServer(t)
	diffs := checkOpenAPIContract(frozen, srv.API.OpenAPI())

	// In Phase 0, only /api/v1/info is mounted; strict parity is enforced once
	// WAXUM_STRICT_CONTRACT=1 (Phase 7 gate).
	if os.Getenv("WAXUM_STRICT_CONTRACT") == "1" && len(diffs) > 0 {
		t.Fatalf("OpenAPI contract parity failed (%d diffs):\n%s", len(diffs), strings.Join(diffs[:min(len(diffs), 20)], "\n"))
	}
	t.Logf("frozen spec paths: %d, remaining unimplemented operations: %d", len(frozen.Paths), len(diffs))
}

func TestOpenAPIContractMissingPathFails(t *testing.T) {
	frozen := frozenSpec{
		OpenAPI: "3.1.0",
		Paths: map[string]map[string]frozenOperation{
			"/api/v1/does-not-exist": {
				"get": {OperationID: "missing_op"},
			},
		},
	}
	srv, _ := newTestServer(t)
	diffs := checkOpenAPIContract(frozen, srv.API.OpenAPI())
	if len(diffs) != 1 {
		t.Fatalf("expected 1 diff for missing path, got %d: %v", len(diffs), diffs)
	}
}

func TestOpenAPIContractPhase1(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "api", "openapi.json"))
	if err != nil {
		t.Fatalf("read api/openapi.json: %v", err)
	}
	var frozen frozenSpec
	if err := json.Unmarshal(raw, &frozen); err != nil {
		t.Fatalf("parse api/openapi.json: %v", err)
	}

	phase1Paths := make(map[string]map[string]frozenOperation)
	count := 0
	for path, methods := range frozen.Paths {
		for method, op := range methods {
			for _, tag := range op.Tags {
				if tag == "sessions" || tag == "tokens" {
					if phase1Paths[path] == nil {
						phase1Paths[path] = make(map[string]frozenOperation)
					}
					phase1Paths[path][method] = op
					count++
				}
			}
		}
	}
	if count != 24 {
		t.Fatalf("expected 24 Phase 1 operations in frozen spec, got %d", count)
	}

	srv, _ := newTestServer(t)
	diffs := checkOpenAPIContract(frozenSpec{OpenAPI: frozen.OpenAPI, Paths: phase1Paths}, srv.API.OpenAPI())
	if len(diffs) > 0 {
		t.Fatalf("Phase 1 OpenAPI contract failed (%d diffs):\n%s", len(diffs), strings.Join(diffs, "\n"))
	}
}

func TestOpenAPIContractPhase2(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "api", "openapi.json"))
	if err != nil {
		t.Fatalf("read api/openapi.json: %v", err)
	}
	var frozen frozenSpec
	if err := json.Unmarshal(raw, &frozen); err != nil {
		t.Fatalf("parse api/openapi.json: %v", err)
	}

	phase2Ops := map[string]bool{
		"list_webhooks":            true,
		"register_webhook":         true,
		"unregister_webhook":       true,
		"reenable_webhook":         true,
		"list_webhook_dlq":         true,
		"replay_webhook_dlq_entry": true,
		"send_text":                true,
		"send_location":            true,
		"send_contact":             true,
		"send_poll":                true,
		"edit_message":             true,
		"revoke_message":           true,
		"send_reaction":            true,
		"mark_as_read":             true,
		"send_pin_message":         true,
		"forward_message":          true,
	}

	phase2Paths := make(map[string]map[string]frozenOperation)
	count := 0
	for path, methods := range frozen.Paths {
		for method, op := range methods {
			if phase2Ops[op.OperationID] {
				if phase2Paths[path] == nil {
					phase2Paths[path] = make(map[string]frozenOperation)
				}
				phase2Paths[path][method] = op
				count++
			}
		}
	}
	if count != len(phase2Ops) {
		t.Fatalf("expected %d Phase 2 operations in frozen spec, got %d", len(phase2Ops), count)
	}

	srv, _ := newTestServer(t)
	diffs := checkOpenAPIContract(frozenSpec{OpenAPI: frozen.OpenAPI, Paths: phase2Paths}, srv.API.OpenAPI())
	if len(diffs) > 0 {
		t.Fatalf("Phase 2 OpenAPI contract failed (%d diffs):\n%s", len(diffs), strings.Join(diffs, "\n"))
	}
}
