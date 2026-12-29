package portfolio

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/shreyaabaranwal/Stock-Market-Simulation-System/backend/internal/database"
)

type Wallet struct {
	UserID   uuid.UUID
	Balance  decimal.Decimal
	Reserved decimal.Decimal
}

func (w Wallet) Available() decimal.Decimal {
	return w.Balance.Sub(w.Reserved)
}

type Holding struct {
	Position
	Reserved int64
}

func (h Holding) Available() int64 {
	return h.Quantity - h.Reserved
}

func OpenWallet(ctx context.Context, tx pgx.Tx, userID uuid.UUID, initialCapital decimal.Decimal) error {
	_, err := tx.Exec(ctx,
		"INSERT INTO wallets (user_id, initial_capital, balance) VALUES ($1, $2, $2)", userID, initialCapital)
	if err != nil {
		return fmt.Errorf("create wallet: %w", err)
	}
	return addLedgerEntry(ctx, tx, userID, "INITIAL_CREDIT", initialCapital, initialCapital, nil, nil)
}

func LockWallet(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (Wallet, error) {
	wallet := Wallet{UserID: userID}
	err := tx.QueryRow(ctx, "SELECT balance, reserved FROM wallets WHERE user_id = $1 FOR UPDATE", userID).
		Scan(&wallet.Balance, &wallet.Reserved)
	if err != nil {
		return Wallet{}, fmt.Errorf("lock wallet: %w", err)
	}
	return wallet, nil
}

func SaveWallet(ctx context.Context, tx pgx.Tx, wallet Wallet) error {
	_, err := tx.Exec(ctx, "UPDATE wallets SET balance = $2, reserved = $3, updated_at = now() WHERE user_id = $1",
		wallet.UserID, wallet.Balance, wallet.Reserved)
	if err != nil {
		return fmt.Errorf("save wallet: %w", err)
	}
	return nil
}

func LockHolding(ctx context.Context, tx pgx.Tx, userID uuid.UUID, symbol string) (Holding, error) {
	var holding Holding
	err := tx.QueryRow(ctx, `
		SELECT quantity, reserved_quantity, cost_basis FROM holdings
		WHERE user_id = $1 AND symbol = $2 FOR UPDATE`, userID, symbol).
		Scan(&holding.Quantity, &holding.Reserved, &holding.CostBasis)
	if errors.Is(err, pgx.ErrNoRows) {
		return Holding{}, nil
	}
	if err != nil {
		return Holding{}, fmt.Errorf("lock holding: %w", err)
	}
	return holding, nil
}

func ReadAvailable(ctx context.Context, db database.Querier, userID uuid.UUID, symbol string) (Wallet, Holding, error) {
	wallet := Wallet{UserID: userID}
	var holding Holding
	err := db.QueryRow(ctx, `
		SELECT w.balance, w.reserved, COALESCE(h.quantity, 0), COALESCE(h.reserved_quantity, 0), COALESCE(h.cost_basis, 0)
		FROM wallets w LEFT JOIN holdings h ON h.user_id = w.user_id AND h.symbol = $2
		WHERE w.user_id = $1`, userID, symbol).
		Scan(&wallet.Balance, &wallet.Reserved, &holding.Quantity, &holding.Reserved, &holding.CostBasis)
	if err != nil {
		return Wallet{}, Holding{}, fmt.Errorf("read available funds: %w", err)
	}
	return wallet, holding, nil
}

func SaveHolding(ctx context.Context, tx pgx.Tx, userID uuid.UUID, symbol string, holding Holding) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO holdings (user_id, symbol, quantity, reserved_quantity, cost_basis) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (user_id, symbol) DO UPDATE
		SET quantity = excluded.quantity, reserved_quantity = excluded.reserved_quantity,
			cost_basis = excluded.cost_basis, updated_at = now()`,
		userID, symbol, holding.Quantity, holding.Reserved, holding.CostBasis)
	if err != nil {
		return fmt.Errorf("save holding: %w", err)
	}
	return nil
}

func BookTrade(
	ctx context.Context, tx pgx.Tx, wallet *Wallet, kind string, tradeID int64, gross, fee decimal.Decimal, at time.Time,
) error {
	entries := []struct {
		kind   string
		amount decimal.Decimal
	}{{kind, gross}, {"FEE", fee.Neg()}}
	for _, entry := range entries {
		if entry.amount.IsZero() {
			continue
		}
		wallet.Balance = wallet.Balance.Add(entry.amount)
		if err := addLedgerEntry(ctx, tx, wallet.UserID, entry.kind, entry.amount, wallet.Balance, &tradeID, &at); err != nil {
			return err
		}
	}
	return nil
}

func addLedgerEntry(
	ctx context.Context, tx pgx.Tx, userID uuid.UUID, kind string, amount, balanceAfter decimal.Decimal, tradeID *int64, at *time.Time,
) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO wallet_transactions (user_id, kind, amount, balance_after, trade_id, simulated_at)
		VALUES ($1, $2, $3, $4, $5, $6)`, userID, kind, amount, balanceAfter, tradeID, at)
	if err != nil {
		return fmt.Errorf("add ledger entry: %w", err)
	}
	return nil
}
