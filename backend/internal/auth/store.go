package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type storedToken struct {
	id        uuid.UUID
	userID    uuid.UUID
	familyID  uuid.UUID
	expiresAt time.Time
	used      bool
	revoked   bool
}

func lockRefreshToken(ctx context.Context, tx pgx.Tx, hash []byte) (storedToken, error) {
	var stored storedToken
	err := tx.QueryRow(ctx, `
		SELECT u.id FROM users u
		JOIN refresh_tokens t ON t.user_id = u.id
		WHERE t.token_hash = $1
		FOR NO KEY UPDATE OF u`, hash).Scan(&stored.userID)
	if err != nil {
		return storedToken{}, fmt.Errorf("lock refresh token owner: %w", err)
	}
	err = tx.QueryRow(ctx, `
		SELECT id, family_id, expires_at, used_at IS NOT NULL, revoked_at IS NOT NULL
		FROM refresh_tokens WHERE token_hash = $1`, hash).
		Scan(&stored.id, &stored.familyID, &stored.expiresAt, &stored.used, &stored.revoked)
	if err != nil {
		return storedToken{}, fmt.Errorf("read refresh token: %w", err)
	}
	return stored, nil
}

func insertRefreshToken(
	ctx context.Context, tx pgx.Tx, userID, familyID uuid.UUID, hash []byte, createdAt, expiresAt time.Time,
) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO refresh_tokens (user_id, family_id, token_hash, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5)`, userID, familyID, hash, createdAt, expiresAt)
	if err != nil {
		return fmt.Errorf("store refresh token: %w", err)
	}
	return nil
}

func markTokenUsed(ctx context.Context, tx pgx.Tx, id uuid.UUID, now time.Time) error {
	if _, err := tx.Exec(ctx, "UPDATE refresh_tokens SET used_at = $2 WHERE id = $1", id, now); err != nil {
		return fmt.Errorf("mark refresh token used: %w", err)
	}
	return nil
}

func revokeFamily(ctx context.Context, tx pgx.Tx, familyID uuid.UUID, now time.Time) error {
	_, err := tx.Exec(ctx,
		"UPDATE refresh_tokens SET revoked_at = $2 WHERE family_id = $1 AND revoked_at IS NULL", familyID, now)
	if err != nil {
		return fmt.Errorf("revoke refresh token family: %w", err)
	}
	return nil
}

func deleteExpiredTokens(ctx context.Context, tx pgx.Tx, userID uuid.UUID, now time.Time) error {
	_, err := tx.Exec(ctx, "DELETE FROM refresh_tokens WHERE user_id = $1 AND expires_at < $2", userID, now)
	if err != nil {
		return fmt.Errorf("delete expired refresh tokens: %w", err)
	}
	return nil
}
