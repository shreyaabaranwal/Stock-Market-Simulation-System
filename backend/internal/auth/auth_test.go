package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const testSecret = "a-test-signing-secret-of-enough-length"

func TestPasswordHashing(t *testing.T) {
	t.Parallel()
	hasher, err := NewPasswordHasher(2)
	if err != nil {
		t.Fatal(err)
	}
	first, err := hasher.Hash(t.Context(), "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	second, err := hasher.Hash(t.Context(), "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if first == second || !strings.HasPrefix(first, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("hashes = %q, %q", first, second)
	}
	for password, expected := range map[string]bool{"correct horse": true, "wrong horse": false, "": false} {
		matches, err := hasher.Verify(t.Context(), password, first)
		if err != nil || matches != expected {
			t.Errorf("%q: matches = %v, error = %v", password, matches, err)
		}
	}
	for _, malformed := range []string{
		"", "plain", "$argon2i$v=19$m=1,t=1,p=1$c2FsdA$a2V5",
		"$argon2id$v=19$m=99999999,t=1,p=1$c2FsdA$a2V5", "$argon2id$v=19$m=0,t=0,p=0$c2FsdA$a2V5",
	} {
		if matches, err := hasher.Verify(t.Context(), "correct horse", malformed); matches || err == nil {
			t.Errorf("%q was accepted", malformed)
		}
	}
}

func TestAccessTokenVerification(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	tokens := NewAccessTokens(testSecret, func() time.Time { return now })
	userID := uuid.New()
	valid, expiresAt, err := tokens.Issue(userID)
	if err != nil {
		t.Fatal(err)
	}
	if expiresAt.Sub(now) != 15*time.Minute {
		t.Fatalf("lifetime = %s", expiresAt.Sub(now))
	}
	if got, _, err := tokens.Verify(valid); err != nil || got != userID {
		t.Fatalf("got %s, %v", got, err)
	}

	claims := jwt.RegisteredClaims{
		Issuer: tokenIssuer, Audience: jwt.ClaimStrings{tokenAudience}, Subject: userID.String(),
		ExpiresAt: jwt.NewNumericDate(now.Add(time.Minute)),
	}
	sign := func(method jwt.SigningMethod, key any, change func(*jwt.RegisteredClaims)) string {
		changed := claims
		change(&changed)
		token, err := jwt.NewWithClaims(method, changed).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	same := func(*jwt.RegisteredClaims) {}
	refused := map[string]string{
		"empty":           "",
		"tampered":        valid[:len(valid)-4] + "AAAA",
		"no algorithm":    sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, same),
		"other algorithm": sign(jwt.SigningMethodHS512, []byte(testSecret), same),
		"other secret":    sign(jwt.SigningMethodHS256, []byte("another-secret-of-enough-length-here"), same),
		"other issuer":    sign(jwt.SigningMethodHS256, []byte(testSecret), func(c *jwt.RegisteredClaims) { c.Issuer = "x" }),
		"other audience":  sign(jwt.SigningMethodHS256, []byte(testSecret), func(c *jwt.RegisteredClaims) { c.Audience = nil }),
		"no expiry":       sign(jwt.SigningMethodHS256, []byte(testSecret), func(c *jwt.RegisteredClaims) { c.ExpiresAt = nil }),
		"bad subject":     sign(jwt.SigningMethodHS256, []byte(testSecret), func(c *jwt.RegisteredClaims) { c.Subject = "7" }),
	}
	for name, token := range refused {
		if _, _, err := tokens.Verify(token); err == nil {
			t.Errorf("%s token was accepted", name)
		}
	}
	now = now.Add(15 * time.Minute)
	if _, _, err := tokens.Verify(valid); err == nil {
		t.Error("expired token was accepted")
	}
}
