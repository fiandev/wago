package security

import (
	"testing"
	"time"
)

func TestJWTGenerateAndValidate(t *testing.T) {
	auth := NewJWTAuth("test-secret-key", "super-secret")

	if !auth.IsSuperadminToken("super-secret") {
		t.Fatal("expected IsSuperadminToken to match")
	}
	if auth.IsSuperadminToken("wrong") {
		t.Fatal("expected IsSuperadminToken to reject wrong token")
	}

	tok, err := auth.GenerateToken("operator", "superadmin", time.Hour, nil)
	if err != nil {
		t.Fatalf("GenerateToken() error: %v", err)
	}
	claims, err := auth.ValidateToken(tok)
	if err != nil {
		t.Fatalf("ValidateToken() error: %v", err)
	}
	if claims.Subject != "operator" || claims.Role != "superadmin" {
		t.Errorf("unexpected claims: %+v", claims)
	}
}

func TestJWTRejectsExpired(t *testing.T) {
	auth := NewJWTAuth("test-secret-key", "")
	tok, err := auth.GenerateToken("operator", "superadmin", -time.Minute, nil)
	if err != nil {
		t.Fatalf("GenerateToken() error: %v", err)
	}
	if _, err := auth.ValidateToken(tok); err == nil {
		t.Fatal("expected error for expired token")
	}
}
