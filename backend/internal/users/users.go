package users

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/apperr"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/database"
)

const (
	maximumEmailLength       = 254
	maximumDisplayNameLength = 60
)

type User struct {
	ID          uuid.UUID
	Email       string
	DisplayName string
	CreatedAt   time.Time
}

func NormaliseEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func NormaliseDisplayName(name string) string {
	return strings.TrimSpace(name)
}

func CheckEmail(email string, problems map[string]string) {
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > maximumEmailLength {
		problems["email"] = "Enter a valid email address."
	}
}

func CheckDisplayName(name string, problems map[string]string) {
	length := utf8.RuneCountInString(name)
	if length < 1 || length > maximumDisplayNameLength || strings.ContainsFunc(name, unicode.IsControl) {
		problems["display_name"] = fmt.Sprintf("Enter a name of 1 to %d characters.", maximumDisplayNameLength)
	}
}

func Create(ctx context.Context, tx pgx.Tx, email, displayName, passwordHash string) (User, error) {
	user := User{Email: email, DisplayName: displayName}
	err := tx.QueryRow(ctx, `
		INSERT INTO users (email, display_name, password_hash) VALUES ($1, $2, $3)
		RETURNING id, created_at`, email, displayName, passwordHash).Scan(&user.ID, &user.CreatedAt)
	if database.Violates(err, "users_email_unique") {
		return User{}, apperr.EmailTaken()
	}
	if err != nil {
		return User{}, fmt.Errorf("create user: %w", err)
	}
	return user, nil
}

func Find(ctx context.Context, db database.Querier, id uuid.UUID) (User, error) {
	user := User{ID: id}
	err := db.QueryRow(ctx, "SELECT email, display_name, created_at FROM users WHERE id = $1", id).
		Scan(&user.Email, &user.DisplayName, &user.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, apperr.Unauthenticated()
	}
	if err != nil {
		return User{}, fmt.Errorf("find user: %w", err)
	}
	return user, nil
}

func FindCredentials(ctx context.Context, db database.Querier, email string) (User, string, error) {
	user := User{Email: email}
	var hash string
	err := db.QueryRow(ctx, "SELECT id, display_name, created_at, password_hash FROM users WHERE email = $1", email).
		Scan(&user.ID, &user.DisplayName, &user.CreatedAt, &hash)
	if err != nil {
		return User{}, "", fmt.Errorf("find credentials: %w", err)
	}
	return user, hash, nil
}

func Rename(ctx context.Context, db database.Querier, id uuid.UUID, name string) (User, error) {
	name = NormaliseDisplayName(name)
	problems := map[string]string{}
	CheckDisplayName(name, problems)
	if len(problems) > 0 {
		return User{}, apperr.Validation(problems)
	}
	if _, err := db.Exec(ctx, "UPDATE users SET display_name = $2, updated_at = now() WHERE id = $1", id, name); err != nil {
		return User{}, fmt.Errorf("rename user: %w", err)
	}
	return Find(ctx, db, id)
}
