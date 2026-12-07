package cloud

import (
	"strings"
	"testing"
)

// Mirrors src/cloud/graph.rs::graph_id tests in the Rust baseline.
func TestValidateGraphID(t *testing.T) {
	valid := []string{
		"102290129340398",
		"seasonal_promo-2.v1",
		"a",
		strings.Repeat("9", 128),
	}
	for _, id := range valid {
		if err := ValidateGraphID(id); err != nil {
			t.Errorf("ValidateGraphID(%q) = %v, want nil", id, err)
		}
	}

	invalid := []string{
		"",
		"a/b",
		"../me",
		"123?fields=x",
		"a b",
		"a%2Fb",
		"é",
		"a&b",
		"a=b",
		"a:b",
		strings.Repeat("9", 129),
	}
	for _, id := range invalid {
		if err := ValidateGraphID(id); err == nil {
			t.Errorf("ValidateGraphID(%q) = nil, want error", id)
		}
	}
}
