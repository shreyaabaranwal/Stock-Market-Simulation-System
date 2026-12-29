package portfolio

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

func OpenWallet(ctx context.Context, tx pgx.Tx, userID uuid.UUID, initialCapital decimal.Decimal) error {
	_, err := tx.Exec(ctx,
		"INSERT INTO wallets (user_id, initial_capital, balance) VALUES ($1, $2, $2)", userID, initialCapital)
	if err != nil {
		return fmt.Errorf("create wallet: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO wallet_transactions (user_id, kind, amount, balance_after)
		VALUES ($1, 'INITIAL_CREDIT', $2, $2)`, userID, initialCapital)
	if err != nil {
		return fmt.Errorf("record initial credit: %w", err)
	}
	return nil
}
