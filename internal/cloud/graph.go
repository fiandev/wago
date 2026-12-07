package cloud

import "fmt"

// ValidateGraphID accepts a Graph API object ID or similar opaque token (IDs,
// QR codes, template names) and rejects anything that could steer the session's
// access token at an arbitrary Graph path. Allowed: ASCII letters, digits, '_',
// '-' and '.', length 1..128. axum percent-decodes path parameters, so a raw
// '%2F' (and therefore '/') is rejected too.
//
// This mirrors src/cloud/graph.rs::graph_id in the Rust baseline.
func ValidateGraphID(raw string) error {
	if raw == "" {
		return fmt.Errorf("invalid graph id: empty")
	}
	if len(raw) > 128 {
		return fmt.Errorf("invalid graph id: %d chars exceeds 128", len(raw))
	}
	for i := 0; i < len(raw); i++ {
		b := raw[i]
		if b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' {
			continue
		}
		switch b {
		case '_', '-', '.':
			continue
		}
		return fmt.Errorf("invalid graph id %q: character %q is not allowed", raw, b)
	}
	return nil
}
