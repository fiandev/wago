package security

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Claims mirrors the Rust JWT payload: sub, role, exp, iat, optional jti.
type Claims struct {
	Role string `json:"role"`
	jwt.RegisteredClaims
}

// JWTAuth signs and validates HS256 bearer tokens and checks SUPERADMIN_TOKEN.
type JWTAuth struct {
	secret          []byte
	superadminToken string
}

// NewJWTAuth constructs a JWTAuth with the given HMAC secret and superadmin token.
func NewJWTAuth(secret, superadminToken string) *JWTAuth {
	return &JWTAuth{
		secret:          []byte(secret),
		superadminToken: superadminToken,
	}
}

// IsSuperadminToken compares a presented bearer token against SUPERADMIN_TOKEN in constant time.
func (a *JWTAuth) IsSuperadminToken(token string) bool {
	if a.superadminToken == "" || token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(a.superadminToken)) == 1
}

// GenerateToken mints an HS256 JWT matching the Rust Claims shape.
func (a *JWTAuth) GenerateToken(subject, role string, expiresIn time.Duration, jti *string) (string, error) {
	now := time.Now().UTC()
	claims := jwt.MapClaims{
		"sub":  subject,
		"role": role,
		"exp":  now.Add(expiresIn).Unix(),
		"iat":  now.Unix(),
	}
	if jti != nil {
		claims["jti"] = *jti
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return tok.SignedString(a.secret)
}

// ValidateToken verifies signature and expiration of an HS256 JWT.
func (a *JWTAuth) ValidateToken(tokenString string) (*Claims, error) {
	claims := &Claims{}
	tok, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (any, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return a.secret, nil
	}, jwt.WithExpirationRequired())
	if err != nil {
		return nil, err
	}
	if !tok.Valid {
		return nil, errors.New("invalid token")
	}
	return claims, nil
}
