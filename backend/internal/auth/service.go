package auth

import (
	"context"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/apperr"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/portfolio"
	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/users"
)

type Service struct {
	pool           *pgxpool.Pool
	hasher         *PasswordHasher
	accessTokens   *AccessTokens
	initialCapital decimal.Decimal
	now            func() time.Time
}

type Session struct {
	User             users.User
	AccessToken      string
	AccessExpiresAt  time.Time
	RefreshToken     string
	RefreshExpiresAt time.Time
}

func NewService(
	pool *pgxpool.Pool, hasher *PasswordHasher, accessTokens *AccessTokens,
	initialCapital decimal.Decimal, now func() time.Time,
) *Service {
	return &Service{pool: pool, hasher: hasher, accessTokens: accessTokens, initialCapital: initialCapital, now: now}
}

func (s *Service) Register(ctx context.Context, email, password, displayName string) (Session, error) {
	email = users.NormaliseEmail(email)
	displayName = users.NormaliseDisplayName(displayName)
	problems := map[string]string{}
	users.CheckEmail(email, problems)
	users.CheckDisplayName(displayName, problems)
	checkPassword(password, problems)
	if len(problems) > 0 {
		return Session{}, apperr.Validation(problems)
	}
	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return Session{}, err
	}

	var session Session
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		user, err := users.Create(ctx, tx, email, displayName, hash)
		if err != nil {
			return err
		}
		if err := portfolio.OpenWallet(ctx, tx, user.ID, s.initialCapital); err != nil {
			return err
		}
		session, err = s.startSession(ctx, tx, user, uuid.New(), s.now().Add(RefreshTokenLifetime))
		return err
	})
	return session, err
}

func (s *Service) Login(ctx context.Context, email, password string) (Session, error) {
	if len(password) > maximumPasswordBytes {
		return Session{}, apperr.InvalidCredentials()
	}
	email = users.NormaliseEmail(email)
	problems := map[string]string{}
	users.CheckEmail(email, problems)
	if len(problems) > 0 {
		return Session{}, s.refuseUnknownEmail(ctx, password)
	}
	user, hash, err := users.FindCredentials(ctx, s.pool, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, s.refuseUnknownEmail(ctx, password)
	}
	if err != nil {
		return Session{}, err
	}
	matches, err := s.hasher.Verify(ctx, password, hash)
	if err != nil {
		return Session{}, err
	}
	if !matches {
		return Session{}, apperr.InvalidCredentials()
	}

	var session Session
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := deleteExpiredTokens(ctx, tx, user.ID, s.now()); err != nil {
			return err
		}
		session, err = s.startSession(ctx, tx, user, uuid.New(), s.now().Add(RefreshTokenLifetime))
		return err
	})
	return session, err
}

func (s *Service) refuseUnknownEmail(ctx context.Context, password string) error {
	if err := s.hasher.VerifyDecoy(ctx, password); err != nil {
		return err
	}
	return apperr.InvalidCredentials()
}

func (s *Service) Refresh(ctx context.Context, token string) (Session, error) {
	var session Session
	accepted := false
	hash := hashRefreshToken(token)
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		stored, err := lockRefreshToken(ctx, tx, hash)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if stored.used || stored.revoked {
			return revokeFamily(ctx, tx, stored.familyID, s.now())
		}
		if !stored.expiresAt.After(s.now()) {
			return nil
		}
		if err := markTokenUsed(ctx, tx, stored.id, s.now()); err != nil {
			return err
		}
		user, err := users.Find(ctx, tx, stored.userID)
		if err != nil {
			return err
		}
		session, err = s.startSession(ctx, tx, user, stored.familyID, stored.expiresAt)
		accepted = err == nil
		return err
	})
	if err != nil {
		return Session{}, err
	}
	if !accepted {
		return Session{}, apperr.SessionExpired()
	}
	return session, nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		stored, err := lockRefreshToken(ctx, tx, hashRefreshToken(token))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return revokeFamily(ctx, tx, stored.familyID, s.now())
	})
}

func (s *Service) startSession(
	ctx context.Context, tx pgx.Tx, user users.User, familyID uuid.UUID, refreshExpiresAt time.Time,
) (Session, error) {
	refreshToken, hash, err := newRefreshToken()
	if err != nil {
		return Session{}, err
	}
	if err := insertRefreshToken(ctx, tx, user.ID, familyID, hash, s.now(), refreshExpiresAt); err != nil {
		return Session{}, err
	}
	accessToken, accessExpiresAt, err := s.accessTokens.Issue(user.ID)
	if err != nil {
		return Session{}, err
	}
	return Session{
		User: user, AccessToken: accessToken, AccessExpiresAt: accessExpiresAt,
		RefreshToken: refreshToken, RefreshExpiresAt: refreshExpiresAt,
	}, nil
}

const (
	minimumPasswordLength = 10
	maximumPasswordBytes  = 128
)

func checkPassword(password string, problems map[string]string) {
	if utf8.RuneCountInString(password) < minimumPasswordLength {
		problems["password"] = fmt.Sprintf("Use at least %d characters.", minimumPasswordLength)
	}
	if len(password) > maximumPasswordBytes {
		problems["password"] = fmt.Sprintf("Use at most %d bytes.", maximumPasswordBytes)
	}
}
