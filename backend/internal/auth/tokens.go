package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/config"
)

const (
	AccessTokenLifetime  = 15 * time.Minute
	RefreshTokenLifetime = 14 * 24 * time.Hour

	tokenIssuer        = "marketlab"
	tokenAudience      = "marketlab-api"
	refreshTokenLength = 32
)

var errInvalidToken = errors.New("invalid access token")

type AccessTokens struct {
	secret []byte
	now    func() time.Time
}

func NewAccessTokens(secret config.Secret, now func() time.Time) *AccessTokens {
	return &AccessTokens{secret: []byte(secret.Reveal()), now: now}
}

func (a *AccessTokens) Issue(userID uuid.UUID) (string, time.Time, error) {
	issuedAt := a.now()
	expiresAt := issuedAt.Add(AccessTokenLifetime)
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Issuer:    tokenIssuer,
		Audience:  jwt.ClaimStrings{tokenAudience},
		Subject:   userID.String(),
		IssuedAt:  jwt.NewNumericDate(issuedAt),
		ExpiresAt: jwt.NewNumericDate(expiresAt),
	}).SignedString(a.secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("sign access token: %w", err)
	}
	return token, expiresAt, nil
}

func (a *AccessTokens) Verify(token string) (uuid.UUID, time.Time, error) {
	var claims jwt.RegisteredClaims
	_, err := jwt.ParseWithClaims(token, &claims,
		func(*jwt.Token) (any, error) { return a.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(tokenIssuer),
		jwt.WithAudience(tokenAudience),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(a.now),
	)
	if err != nil {
		return uuid.Nil, time.Time{}, errInvalidToken
	}
	userID, err := uuid.Parse(claims.Subject)
	if err != nil {
		return uuid.Nil, time.Time{}, errInvalidToken
	}
	return userID, claims.ExpiresAt.Time, nil
}

func newRefreshToken() (string, []byte, error) {
	random := make([]byte, refreshTokenLength)
	if _, err := rand.Read(random); err != nil {
		return "", nil, fmt.Errorf("create refresh token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(random)
	return token, hashRefreshToken(token), nil
}

func hashRefreshToken(token string) []byte {
	hash := sha256.Sum256([]byte(token))
	return hash[:]
}
